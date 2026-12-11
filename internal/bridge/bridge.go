package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/pkg/browser"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"vesper-launcher/internal/account"
	"vesper-launcher/internal/auth"
	"vesper-launcher/internal/minecraft"
	"vesper-launcher/internal/models"
	"vesper-launcher/internal/mods"
	"vesper-launcher/internal/platform"
	"vesper-launcher/internal/skins"
	"vesper-launcher/internal/state"
	"vesper-launcher/internal/updater"
)

type BridgeService struct {
	ctx          context.Context
	state        *state.LauncherState
	account      *account.VesperAccountService
	msaAuth      *auth.MicrosoftAuthService
	msaMu        sync.RWMutex
	msaSession   *auth.MicrosoftSession
	skinRegistry *skins.Registry
	modsClient   *mods.ModrinthClient
	updaterSvc   *updater.UpdateService
}

func NewBridgeService(s *state.LauncherState) *BridgeService {
	b := &BridgeService{
		state:        s,
		msaAuth:      auth.NewMicrosoftAuthService(),
		skinRegistry: skins.NewRegistry(),
		modsClient:   mods.NewModrinthClient(),
		updaterSvc:   updater.NewUpdateService("1.0.66"),
	}

	b.account = account.NewVesperAccountService(func(nick, avatar string, friends []models.FriendEntry, requests []models.FriendRequest) {
		b.state.SetFriends(friends, requests)
		if nick != "" {
			b.state.SetAuth(true, "vesper", nick, avatar)
		}
		b.EmitSnapshot()
	})

	b.account.SetCallbacks(
		func(cloudSkin *account.CloudSkinInfo) {
			b.handleCloudSkinSync(cloudSkin)
		},
		func() {
			b.state.SetAuth(false, "offline", "", "")
			b.state.SetAccountFeedback("Сессия Vesper истекла, войдите снова.", "", false)
			b.EmitSnapshot()
		},
	)

	// Restore cached Microsoft session if no Vesper session is active
	if !b.account.IsAuthenticated() {
		if msa := b.msaAuth.LoadSession(); msa != nil {
			b.msaSession = msa
			b.state.SetAuth(true, "microsoft", msa.Username, "")
			if msa.SkinURL != "" {
				_, curURL, _ := b.state.GetSkinLaunchInfo()
				if curURL == "" || curURL == "/assets/steve.png" {
					b.state.SetSkin(msa.SkinURL, "", "Скин Microsoft", false, "")
				}
			}
		}
	}

	return b
}

func (b *BridgeService) SetContext(ctx context.Context) {
	b.ctx = ctx
	go b.account.StartBackgroundLoop(ctx)
	go b.initBackgroundTasks()
}

func (b *BridgeService) initBackgroundTasks() {
	b.refreshVersionCatalog()
	b.searchMods("", "Моды", "modrinth")

	if up, err := b.updaterSvc.CheckUpdate(); err == nil && up != nil {
		b.state.SetUpdates(*up)
		if news := b.updaterSvc.CachedNews(); len(news) > 0 {
			b.state.SetNews(news)
		}
	}

	b.EmitSnapshot()
}

func (b *BridgeService) handleCloudSkinSync(cloudSkin *account.CloudSkinInfo) {
	if cloudSkin == nil || cloudSkin.TextureURL == "" {
		return
	}
	// Do not overwrite if user already has a local active skin file unless URL matches or local is default
	localPath, curURL, _ := b.state.GetSkinLaunchInfo()
	if localPath != "" && curURL != "" && curURL != "/assets/steve.png" {
		return
	}

	pngBytes, err := b.skinRegistry.DownloadSkinImage(cloudSkin.TextureURL)
	if err != nil || len(pngBytes) == 0 {
		return
	}
	normPNG, detectedSlim, err := skins.NormalizeSkinPNG(pngBytes)
	if err != nil {
		return
	}
	savedPath, _ := skins.SaveActiveSkinFile(normPNG)
	if _, extractedSlim, ok := skins.ExtractSkinDescriptor(cloudSkin.TextureValue); ok {
		detectedSlim = extractedSlim
	}
	dataURI := skins.FileToDataURI(normPNG, "image/png")
	b.state.SetSkin(dataURI, savedPath, "Облачный скин Vesper", detectedSlim, "Синхронизирован")
	b.EmitSnapshot()
}

func (b *BridgeService) syncLocalSkinToCloud() {
	if !b.account.IsAuthenticated() {
		return
	}
	tok := b.account.SessionToken()
	nick := b.account.GetNickname()
	if tok == "" || nick == "" {
		return
	}
	skinPath, _, isSlim := b.state.GetSkinLaunchInfo()
	var pngBytes []byte
	if skinPath != "" {
		pngBytes, _ = os.ReadFile(skinPath)
	}
	if len(pngBytes) == 0 {
		pngBytes, _ = skins.LoadActiveSkinBytes()
	}
	if len(pngBytes) == 0 {
		return
	}

	if _, err := b.skinRegistry.PublishToCloud(b.account.APIBaseURL(), tok, nick, pngBytes, isSlim); err != nil {
		b.state.SetSkin("", skinPath, "", isSlim, "Ошибка синхронизации: "+err.Error())
	} else {
		_, curURL, _ := b.state.GetSkinLaunchInfo()
		b.state.SetSkin(curURL, skinPath, "", isSlim, "Синхронизирован с облаком")
	}
	b.EmitSnapshot()
}

func (b *BridgeService) pullCloudSkinForUser(username string) {
	if strings.TrimSpace(username) == "" {
		return
	}
	entry := b.skinRegistry.GetByUsername(b.account.APIBaseURL(), username)
	if entry == nil || entry.TextureURL == "" {
		return
	}
	pngBytes, err := b.skinRegistry.DownloadSkinImage(entry.TextureURL)
	if err != nil || len(pngBytes) == 0 {
		return
	}
	normPNG, detectedSlim, err := skins.NormalizeSkinPNG(pngBytes)
	if err != nil {
		return
	}
	if entry.IsSlim {
		detectedSlim = true
	}
	savedPath, _ := skins.SaveActiveSkinFile(normPNG)
	b.state.SetSkin(skins.FileToDataURI(normPNG, "image/png"), savedPath, "Облачный скин Vesper", detectedSlim, "Загружен из облака")
	b.EmitSnapshot()
}

func (b *BridgeService) buildVersionCatalog(manifest *minecraft.VersionManifestV2) []models.VersionOption {
	mcDir := platform.GetMinecraftDir()
	versionsDir := filepath.Join(mcDir, "versions")
	installedMap := make(map[string]bool)

	if entries, err := os.ReadDir(versionsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				jsonPath := filepath.Join(versionsDir, e.Name(), e.Name()+".json")
				if _, errJ := os.Stat(jsonPath); errJ == nil {
					installedMap[strings.ToLower(e.Name())] = true
				}
			}
		}
	}

	var catalog []models.VersionOption
	seen := make(map[string]bool)

	addOption := func(opt models.VersionOption) {
		lower := strings.ToLower(opt.Key)
		if seen[lower] {
			return
		}
		seen[lower] = true

		isInstalled := false
		if installedMap[lower] {
			isInstalled = true
		} else if strings.HasPrefix(lower, "forge-") {
			mcVer := strings.TrimPrefix(lower, "forge-")
			for k := range installedMap {
				if strings.Contains(k, "forge") && strings.Contains(k, mcVer) {
					isInstalled = true
					break
				}
			}
		} else if strings.HasPrefix(lower, "fabric-") {
			mcVer := strings.TrimPrefix(lower, "fabric-")
			for k := range installedMap {
				if (strings.Contains(k, "fabric") || strings.HasPrefix(k, "fabric-loader")) && strings.Contains(k, mcVer) {
					isInstalled = true
					break
				}
			}
		} else if strings.HasPrefix(lower, "neoforge-") {
			mcVer := strings.TrimPrefix(lower, "neoforge-")
			for k := range installedMap {
				if strings.Contains(k, "neoforge") && strings.Contains(k, mcVer) {
					isInstalled = true
					break
				}
			}
		}
		opt.IsInstalled = isInstalled
		catalog = append(catalog, opt)
	}

	type loaderSpec struct {
		prefix   string
		name     string
		category string
	}

	targetReleases := []struct {
		mcVersion string
		loaders   []loaderSpec
	}{
		{
			mcVersion: "1.21.4",
			loaders: []loaderSpec{
				{prefix: "fabric", name: "Fabric", category: "fabric"},
				{prefix: "neoforge", name: "NeoForge", category: "neoforge"},
			},
		},
		{
			mcVersion: "1.21.1",
			loaders: []loaderSpec{
				{prefix: "fabric", name: "Fabric", category: "fabric"},
				{prefix: "neoforge", name: "NeoForge", category: "neoforge"},
				{prefix: "forge", name: "Forge", category: "forge"},
			},
		},
		{
			mcVersion: "1.20.4",
			loaders: []loaderSpec{
				{prefix: "fabric", name: "Fabric", category: "fabric"},
				{prefix: "neoforge", name: "NeoForge", category: "neoforge"},
				{prefix: "forge", name: "Forge", category: "forge"},
				{prefix: "optifine", name: "OptiFine", category: "optifine"},
			},
		},
		{
			mcVersion: "1.20.1",
			loaders: []loaderSpec{
				{prefix: "fabric", name: "Fabric", category: "fabric"},
				{prefix: "forge", name: "Forge", category: "forge"},
				{prefix: "neoforge", name: "NeoForge", category: "neoforge"},
				{prefix: "optifine", name: "OptiFine", category: "optifine"},
			},
		},
		{
			mcVersion: "1.19.4",
			loaders: []loaderSpec{
				{prefix: "fabric", name: "Fabric", category: "fabric"},
				{prefix: "forge", name: "Forge", category: "forge"},
				{prefix: "optifine", name: "OptiFine", category: "optifine"},
			},
		},
		{
			mcVersion: "1.19.2",
			loaders: []loaderSpec{
				{prefix: "fabric", name: "Fabric", category: "fabric"},
				{prefix: "forge", name: "Forge", category: "forge"},
				{prefix: "optifine", name: "OptiFine", category: "optifine"},
			},
		},
		{
			mcVersion: "1.18.2",
			loaders: []loaderSpec{
				{prefix: "fabric", name: "Fabric", category: "fabric"},
				{prefix: "forge", name: "Forge", category: "forge"},
				{prefix: "optifine", name: "OptiFine", category: "optifine"},
			},
		},
		{
			mcVersion: "1.16.5",
			loaders: []loaderSpec{
				{prefix: "fabric", name: "Fabric", category: "fabric"},
				{prefix: "forge", name: "Forge", category: "forge"},
				{prefix: "optifine", name: "OptiFine", category: "optifine"},
			},
		},
		{
			mcVersion: "1.12.2",
			loaders: []loaderSpec{
				{prefix: "forge", name: "Forge", category: "forge"},
				{prefix: "optifine", name: "OptiFine", category: "optifine"},
			},
		},
		{
			mcVersion: "1.8.9",
			loaders: []loaderSpec{
				{prefix: "forge", name: "Forge", category: "forge"},
				{prefix: "optifine", name: "OptiFine", category: "optifine"},
			},
		},
		{
			mcVersion: "1.7.10",
			loaders: []loaderSpec{
				{prefix: "forge", name: "Forge", category: "forge"},
			},
		},
	}

	for _, tr := range targetReleases {
		addOption(models.VersionOption{
			Key:         tr.mcVersion,
			DisplayName: tr.mcVersion + " - Ванильная",
			Category:    "release",
		})
		for _, l := range tr.loaders {
			key := fmt.Sprintf("%s-%s", l.prefix, tr.mcVersion)
			addOption(models.VersionOption{
				Key:         key,
				DisplayName: fmt.Sprintf("%s - %s", tr.mcVersion, l.name),
				Category:    l.category,
			})
		}
	}

	showSnapshot, showBeta, showAlpha := b.state.GetVersionFilters()
	if manifest != nil && len(manifest.Versions) > 0 {
		for _, v := range manifest.Versions {
			switch v.Type {
			case "release":
				addOption(models.VersionOption{
					Key:         v.ID,
					DisplayName: v.ID + " - Ванильная",
					Category:    "release",
				})
			case "snapshot":
				if showSnapshot {
					addOption(models.VersionOption{
						Key:         v.ID,
						DisplayName: v.ID + " - Snapshot",
						Category:    "snapshot",
					})
				}
			case "old_beta":
				if showBeta {
					addOption(models.VersionOption{
						Key:         v.ID,
						DisplayName: v.ID + " - Beta",
						Category:    "beta",
					})
				}
			case "old_alpha":
				if showAlpha {
					addOption(models.VersionOption{
						Key:         v.ID,
						DisplayName: v.ID + " - Alpha",
						Category:    "alpha",
					})
				}
			}
		}
	} else {
		popularReleases := []string{"1.21.4", "1.21.3", "1.21.1", "1.20.4", "1.20.1", "1.19.4", "1.18.2", "1.16.5", "1.12.2", "1.8.9"}
		for _, rel := range popularReleases {
			addOption(models.VersionOption{
				Key:         rel,
				DisplayName: rel + " - Ванильная",
				Category:    "release",
			})
		}
	}

	if entries, err := os.ReadDir(versionsDir); err == nil {
		for _, e := range entries {
			name := e.Name()
			lower := strings.ToLower(name)
			if !seen[lower] {
				seen[lower] = true
				catalog = append(catalog, models.VersionOption{
					Key:         name,
					DisplayName: name + " (Локальная)",
					Category:    "custom",
					IsInstalled: true,
				})
			}
		}
	}

	return catalog
}

func (b *BridgeService) refreshVersionCatalog() {
	cachePath := filepath.Join(platform.GetMinecraftDir(), "version_manifest_v2.json")
	var initialManifest *minecraft.VersionManifestV2
	if data, err := os.ReadFile(cachePath); err == nil {
		var m minecraft.VersionManifestV2
		if err := json.Unmarshal(data, &m); err == nil && len(m.Versions) > 0 {
			initialManifest = &m
		}
	}

	catalog := b.buildVersionCatalog(initialManifest)
	b.state.SetVersionCatalog(catalog)

	go func() {
		manifest, err := minecraft.FetchMojangManifest()
		if err == nil && manifest != nil && len(manifest.Versions) > 0 {
			updated := b.buildVersionCatalog(manifest)
			b.state.SetVersionCatalog(updated)
			b.EmitSnapshot()
		}
	}()
}

func (b *BridgeService) searchMods(query, category, provider string) {
	b.state.SetMods(b.state.ModItems, query, category, provider, true)
	b.EmitSnapshot()

	go func() {
		defer func() {
			b.state.SetMods(b.state.ModItems, query, category, provider, false)
			b.EmitSnapshot()
		}()

		if strings.EqualFold(provider, "curseforge") {
			items := mods.SearchCurseForge(query, category)
			b.state.SetMods(items, query, category, provider, false)
			return
		}

		items, err := b.modsClient.Search(query, category, b.state.SelectedVersion, "", 40)
		if err == nil && len(items) > 0 {
			b.state.SetMods(items, query, category, provider, false)
		}
	}()
}

func (b *BridgeService) EmitSnapshot() {
	if b.ctx == nil {
		return
	}
	snap := b.state.GetSnapshot()
	envelope := map[string]any{
		"type": "snapshot",
		"data": snap,
	}
	wailsRuntime.EventsEmit(b.ctx, "vesper:message", envelope)
	wailsRuntime.EventsEmit(b.ctx, "snapshot", snap)
}

func (b *BridgeService) HandleCommand(command string, payload map[string]any) error {
	norm := strings.TrimSpace(strings.ToLower(command))

	switch norm {
	case "host.requestsnapshot", "bridge.requestsnapshot":
		b.EmitSnapshot()

	case "host.windowsize":
		if b.ctx != nil {
			if wailsRuntime.WindowIsMaximised(b.ctx) || wailsRuntime.WindowIsFullscreen(b.ctx) {
				return nil
			}
		}
		w, _ := payload["width"].(float64)
		h, _ := payload["height"].(float64)
		intW := int(w)
		intH := int(h)
		if intW >= state.MinWindowWidth && intW <= state.MaxWindowWidth &&
			intH >= state.MinWindowHeight && intH <= state.MaxWindowHeight {
			b.state.WindowWidth = intW
			b.state.WindowHeight = intH
			b.state.Save()
		}

	case "main.selectversionkey":
		if key, ok := payload["key"].(string); ok && key != "" {
			b.state.SetSelectedVersion(key)
			b.searchMods(b.state.SearchQuery, b.state.SelectedCategory, b.state.ModProvider)
			b.EmitSnapshot()
		}

	case "main.deleteversion":
		if key, ok := payload["key"].(string); ok && key != "" {
			go func() {
				b.deleteMinecraftVersion(key)
				b.refreshVersionCatalog()
				b.EmitSnapshot()
			}()
		}

	case "main.openprofilefolder":
		mcDir := platform.GetMinecraftDir()
		openFolderInExplorer(mcDir)

	case "shell.openexternalurl":
		if u, ok := payload["url"].(string); ok && u != "" {
			_ = browser.OpenURL(u)
		}

	case "account.setmode":
		mode, _ := payload["mode"].(string)
		b.state.SetAccountFormMode(mode)
		b.state.SetSection("account")
		b.EmitSnapshot()

	case "account.submit":
		username, _ := payload["username"].(string)
		password, _ := payload["password"].(string)
		mode, _ := payload["mode"].(string)
		username = strings.TrimSpace(username)

		if username == "" {
			b.state.SetAccountFeedback("Введите никнейм", "", false)
			b.EmitSnapshot()
			return nil
		}

		if mode == "offline" {
			b.account.Logout()
			b.msaAuth.ClearSession()
			b.msaMu.Lock()
			b.msaSession = nil
			b.msaMu.Unlock()
			b.state.SetAuth(false, "offline", username, "")
			b.state.SetAccountFeedback("", "", false)
			b.state.SetSection("none")
			b.state.SetStatus("Офлайн режим: "+username, "", 0, false)
			b.EmitSnapshot()
			return nil
		}

		if mode == "register" {
			if password == "" {
				b.state.SetAccountFeedback("Введите пароль (минимум 6 символов)", "", false)
				b.EmitSnapshot()
				return nil
			}
			go func() {
				b.state.SetAccountFeedback("", "Создание аккаунта...", true)
				b.state.SetStatus("Регистрация в Vesper...", "", 0, true)
				b.EmitSnapshot()

				if err := b.account.Register(username, password); err != nil {
					b.state.SetAccountFeedback(err.Error(), "", false)
					b.state.SetStatus(err.Error(), "", 0, false)
				} else {
					b.msaAuth.ClearSession()
					b.msaMu.Lock()
					b.msaSession = nil
					b.msaMu.Unlock()
					b.state.SetAuth(true, "vesper", username, "")
					b.state.SetAccountFeedback("", "Аккаунт создан!", false)
					b.state.SetSection("none")
					b.state.SetStatus("Аккаунт создан: "+username, "Аккаунт Vesper подключен.", 0, false)
					go b.syncLocalSkinToCloud()
				}
				b.EmitSnapshot()
			}()
			return nil
		}

		// mode == "login" (or default)
		if password == "" {
			b.state.SetAccountFeedback("Введите пароль для входа или нажмите «Играть офлайн»", "", false)
			b.EmitSnapshot()
			return nil
		}

		go func() {
			b.state.SetAccountFeedback("", "Выполняется вход...", true)
			b.state.SetStatus("Вход в аккаунт Vesper...", "", 0, true)
			b.EmitSnapshot()

			if err := b.account.Login(username, password); err != nil {
				b.state.SetAccountFeedback(err.Error(), "", false)
				b.state.SetStatus(err.Error(), "", 0, false)
			} else {
				b.msaAuth.ClearSession()
				b.msaMu.Lock()
				b.msaSession = nil
				b.msaMu.Unlock()
				b.state.SetAuth(true, "vesper", username, "")
				b.state.SetAccountFeedback("", "Вход выполнен!", false)
				b.state.SetSection("none")
				b.state.SetStatus("Вход выполнен: "+username, "Аккаунт Vesper подключен.", 0, false)

				localPath, _, _ := b.state.GetSkinLaunchInfo()
				if localPath != "" {
					go b.syncLocalSkinToCloud()
				} else {
					go b.pullCloudSkinForUser(username)
				}
			}
			b.EmitSnapshot()
		}()

	case "account.logout":
		b.account.Logout()
		b.msaAuth.ClearSession()
		b.msaMu.Lock()
		b.msaSession = nil
		b.msaMu.Unlock()
		b.state.SetAuth(false, "offline", "", "")
		b.state.SetFriends(nil, nil)
		b.state.SetAccountFeedback("", "", false)
		b.state.SetMicrosoftDeviceInfo("", "")
		b.state.SetStatus("Вы вышли из аккаунта", "Сессия сброшена.", 0, false)
		b.EmitSnapshot()

	case "account.microsoft":
		go func() {
			b.state.SetAccountFeedback("", "Запрос кода Microsoft...", true)
			b.EmitSnapshot()

			dcr, err := b.msaAuth.RequestDeviceCode()
			if err != nil {
				b.state.SetAccountFeedback("Ошибка Microsoft: "+err.Error(), "", false)
				b.state.SetStatus("Ошибка авторизации Microsoft: "+err.Error(), "", 0, false)
				b.EmitSnapshot()
				return
			}

			b.state.SetMicrosoftDeviceInfo(dcr.UserCode, dcr.VerificationURI)
			b.state.SetAccountFeedback("", fmt.Sprintf("Код Microsoft: %s — введите его в открывшемся окне браузера", dcr.UserCode), true)
			b.state.SetStatus(fmt.Sprintf("Код Microsoft: %s (открыт браузер)", dcr.UserCode), "", 0, true)
			b.EmitSnapshot()
			_ = browser.OpenURL(dcr.VerificationURI)

			ctxTimeout, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()

			sess, err := b.msaAuth.PollAndAuthenticate(ctxTimeout, dcr)
			b.state.SetMicrosoftDeviceInfo("", "")
			if err != nil {
				b.state.SetAccountFeedback("Вход через Microsoft не завершён: "+err.Error(), "", false)
				b.state.SetStatus("Microsoft вход не удался: "+err.Error(), "", 0, false)
			} else {
				b.account.Logout()
				b.msaMu.Lock()
				b.msaSession = sess
				b.msaMu.Unlock()
				b.state.SetAuth(true, "microsoft", sess.Username, "")
				b.state.SetAccountFeedback("", "Аккаунт Microsoft подключён!", false)
				if sess.SkinURL != "" {
					b.state.SetSkin(sess.SkinURL, "", "Скин Microsoft", false, "")
				}
				b.state.SetSection("none")
				b.state.SetStatus(fmt.Sprintf("Добро пожаловать, %s!", sess.Username), "", 0, false)
			}
			b.EmitSnapshot()
		}()

	case "account.selectrecentusername":
		if u, ok := payload["username"].(string); ok && u != "" {
			b.state.SetNickname(u)
			b.EmitSnapshot()
		}

	case "account.pickavatar":
		go func() {
			if b.ctx == nil {
				return
			}
			filePath, err := wailsRuntime.OpenFileDialog(b.ctx, wailsRuntime.OpenDialogOptions{
				Title: "Выберите аватар (*.png, *.jpg, *.webp)",
				Filters: []wailsRuntime.FileFilter{
					{DisplayName: "Изображение (*.png;*.jpg;*.jpeg;*.webp)", Pattern: "*.png;*.jpg;*.jpeg;*.webp"},
				},
			})
			if err != nil || filePath == "" {
				return
			}
			avatarBytes, contentType, prepErr := prepareAvatarBytes(filePath)
			if prepErr != nil {
				b.state.SetAccountFeedback(prepErr.Error(), "", false)
				b.EmitSnapshot()
				return
			}

			dataURI := fmt.Sprintf("data:%s;base64,%s", contentType, base64.StdEncoding.EncodeToString(avatarBytes))
			b.state.SetAuth(b.state.HasAccount, b.state.AccountType, b.state.Nickname, dataURI)
			b.state.SetAccountFeedback("", "Аватар обновлён", false)
			b.EmitSnapshot()

			if b.account.IsAuthenticated() {
				if remoteURL, upErr := b.account.UploadAvatar(avatarBytes, contentType); upErr != nil {
					b.state.SetAccountFeedback("Аватар сохранён локально, но не загружен в облако: "+upErr.Error(), "", false)
				} else if remoteURL != "" {
					b.state.SetAuth(true, "vesper", b.state.Nickname, remoteURL)
					b.state.SetAccountFeedback("", "Аватар синхронизирован с облаком", false)
				}
				b.EmitSnapshot()
			}
		}()

	case "shell.opensection":
		if sec, ok := payload["section"].(string); ok && sec != "" {
			b.state.SetSection(sec)
		}
		if tab, ok := payload["tabId"].(string); ok && tab != "" {
			b.state.ActiveSettingsTab = tab
		}
		b.EmitSnapshot()

	case "shell.closesection":
		b.state.SetSection("none")
		b.EmitSnapshot()

	case "shell.navigate":
		if sec, ok := payload["section"].(string); ok {
			b.state.SetSection(sec)
			b.EmitSnapshot()
		}

	case "settings.selecttab":
		b.state.SetSection("settings")
		if tab, ok := payload["tabId"].(string); ok && tab != "" {
			b.state.ActiveSettingsTab = tab
		}
		b.EmitSnapshot()

	case "settings.setmemory":
		if val, ok := payload["value"].(float64); ok && val > 0 {
			b.state.JavaMemoryMb = int(val)
			b.state.Save()
			b.EmitSnapshot()
		}

	case "settings.settoggle":
		field, _ := payload["field"].(string)
		val, _ := payload["value"].(bool)
		b.state.SetToggle(field, val)
		if field == "showSnapshotVersions" || field == "showBetaVersions" || field == "showAlphaVersions" {
			b.refreshVersionCatalog()
		}
		b.EmitSnapshot()

	case "settings.settext":
		field, _ := payload["field"].(string)
		val, _ := payload["value"].(string)
		switch field {
		case "javaPath":
			b.state.JavaPath = val
		case "extraJvmArgs", "jvmArgs":
			b.state.JvmArgs = val
		}
		b.state.Save()
		b.EmitSnapshot()

	case "settings.setoption":
		field, _ := payload["field"].(string)
		val, _ := payload["value"].(string)
		switch field {
		case "minecraftLanguageCode":
			b.state.LanguageCode = val
		case "loginFormPlacementId":
			b.state.LoginFormPlacementId = val
		case "launcherDirectoryViewId":
			b.state.LauncherDirectoryViewId = val
		case "javaRuntimeMode":
			b.state.JavaRuntimeMode = val
		}
		b.state.Save()
		b.EmitSnapshot()

	case "settings.opengamedirectory":
		mcDir := platform.GetMinecraftDir()
		openFolderInExplorer(mcDir)

	case "skin.importdialog":
		go func() {
			if b.ctx == nil {
				return
			}
			filePath, err := wailsRuntime.OpenFileDialog(b.ctx, wailsRuntime.OpenDialogOptions{
				Title: "Выберите скин (.png)",
				Filters: []wailsRuntime.FileFilter{
					{DisplayName: "Изображение скина (*.png)", Pattern: "*.png"},
				},
			})
			if err != nil || filePath == "" {
				return
			}
			raw, err := os.ReadFile(filePath)
			if err != nil {
				b.state.SetStatus("Не удалось прочитать файл скина", "", 0, false)
				b.EmitSnapshot()
				return
			}
			normPNG, detectedSlim, valErr := skins.NormalizeSkinPNG(raw)
			if valErr != nil {
				b.state.SetSkin("", "", "", false, valErr.Error())
				b.state.SetStatus(valErr.Error(), "", 0, false)
				b.EmitSnapshot()
				return
			}
			savedPath, saveErr := skins.SaveActiveSkinFile(normPNG)
			if saveErr != nil {
				b.state.SetStatus("Ошибка сохранения скина: "+saveErr.Error(), "", 0, false)
				b.EmitSnapshot()
				return
			}
			dataURI := skins.FileToDataURI(normPNG, "image/png")
			label := filepath.Base(filePath)
			syncMsg := "Сохранён локально"
			if b.account.IsAuthenticated() {
				syncMsg = "Синхронизация с облаком..."
			}
			b.state.SetSkin(dataURI, savedPath, label, detectedSlim, syncMsg)
			b.EmitSnapshot()

			if b.account.IsAuthenticated() {
				go b.syncLocalSkinToCloud()
			}
		}()

	case "skin.openfolder":
		skinsDir := filepath.Join(platform.GetVesperConfigDir(), "skins")
		_ = os.MkdirAll(skinsDir, 0755)
		openFolderInExplorer(skinsDir)

	case "skin.clear":
		skins.RemoveActiveSkinFile()
		b.state.SetSkin("/assets/steve.png", "", "Стандартный Steve", false, "")
		b.EmitSnapshot()
		if b.account.IsAuthenticated() {
			go func() {
				_ = b.skinRegistry.RemoveFromCloud(b.account.APIBaseURL(), b.account.SessionToken(), b.account.GetNickname())
			}()
		}

	case "skin.setmodel":
		if m, ok := payload["modelId"].(string); ok && m != "" {
			b.state.SetSkinModel(m)
			b.EmitSnapshot()
			if b.account.IsAuthenticated() {
				go b.syncLocalSkinToCloud()
			}
		}

	case "skin.selectfile":
		if fn, ok := payload["fileName"].(string); ok && fn != "" {
			if raw, err := os.ReadFile(fn); err == nil {
				if normPNG, detectedSlim, valErr := skins.NormalizeSkinPNG(raw); valErr == nil {
					if savedPath, saveErr := skins.SaveActiveSkinFile(normPNG); saveErr == nil {
						b.state.SetSkin(skins.FileToDataURI(normPNG, "image/png"), savedPath, filepath.Base(fn), detectedSlim, "")
						b.EmitSnapshot()
						if b.account.IsAuthenticated() {
							go b.syncLocalSkinToCloud()
						}
						return nil
					}
				}
			}
		}

	case "background.openfolder":
		bgDir := filepath.Join(platform.GetVesperConfigDir(), "backgrounds")
		_ = os.MkdirAll(bgDir, 0755)
		openFolderInExplorer(bgDir)
		b.EmitSnapshot()

	case "background.reset":
		b.state.SetBackground("/assets/bg-day.png")
		b.EmitSnapshot()

	case "background.setpreset":
		if fn, ok := payload["fileName"].(string); ok && fn != "" {
			if strings.HasPrefix(fn, "custom:") {
				customName := strings.TrimPrefix(fn, "custom:")
				b.state.SetBackground("/launcher-file/backgrounds/" + customName)
			} else {
				b.state.SetBackground("/assets/" + fn)
			}
			b.EmitSnapshot()
		}

	case "friends.setnickname":
		val, _ := payload["value"].(string)
		b.state.SetFriendNicknameInput(val)

	case "friends.add":
		target, _ := payload["username"].(string)
		if strings.TrimSpace(target) == "" {
			target = b.state.FriendNicknameInput
		}
		go func(nick string) {
			b.state.SetFriendsError("")
			if err := b.account.SendFriendRequest(nick); err != nil {
				b.state.SetFriendsError(err.Error())
				b.state.SetStatus(err.Error(), "", 0, false)
			} else {
				b.state.SetFriendNicknameInput("")
				b.state.SetFriendsError("")
				b.state.SetStatus("Запрос в друзья отправлен: "+nick, "", 0, false)
			}
			b.EmitSnapshot()
		}(target)

	case "friends.respond":
		reqID, _ := payload["requestId"].(string)
		action, _ := payload["action"].(string)
		go func() {
			if err := b.account.RespondFriendRequest(reqID, action); err != nil {
				b.state.SetFriendsError(err.Error())
			} else {
				b.state.SetFriendsError("")
			}
			b.EmitSnapshot()
		}()

	case "friends.remove":
		target, _ := payload["username"].(string)
		go func() {
			if err := b.account.RemoveFriend(target); err != nil {
				b.state.SetFriendsError(err.Error())
			} else {
				b.state.SetFriendsError("")
			}
			b.EmitSnapshot()
		}()

	case "mods.installversion":
		projectId, _ := payload["projectId"].(string)
		urlStr, _ := payload["url"].(string)
		filename, _ := payload["filename"].(string)
		contentKind, _ := payload["contentKind"].(string)

		if urlStr != "" && filename != "" {
			go func() {
				b.state.StatusText = fmt.Sprintf("Скачивание %s...", filename)
				b.EmitSnapshot()

				err := b.downloadModFile(urlStr, filename, contentKind)
				if err != nil {
					b.state.StatusText = fmt.Sprintf("Ошибка скачивания %s: %v", filename, err)
				} else {
					if projectId != "" {
						b.state.SetProjectInstalled(projectId, filename)
					}
					b.state.StatusText = fmt.Sprintf("%s успешно скачан", filename)
				}
				b.EmitSnapshot()
			}()
		}

	case "mods.toggleitem":
		if pid, ok := payload["projectId"].(string); ok && pid != "" {
			go func() {
				installedFile := b.state.GetInstalledProjectFile(pid)
				if installedFile != "" || b.state.IsProjectInstalled(pid) {
					b.state.StatusText = fmt.Sprintf("Удаление %s...", pid)
					b.EmitSnapshot()

					b.deleteModFile(pid, installedFile)
					b.state.RemoveProjectInstalled(pid)
					b.state.StatusText = fmt.Sprintf("%s удалён", pid)
					b.EmitSnapshot()
					return
				}

				b.state.StatusText = fmt.Sprintf("Поиск версии для %s...", pid)
				b.EmitSnapshot()

				var fileUrl, fileName, contentKind string
				if strings.HasPrefix(pid, "cf-") {
					for _, it := range mods.CurseForgePreviewCatalog {
						if it.ProjectId == pid {
							contentKind = it.ContentKind
							switch pid {
							case "cf-jei":
								fileName = "jei-1.20.1-forge-15.2.0.27.jar"
								fileUrl = "https://edge.forgecdn.net/files/4712/100/jei-1.20.1-forge-15.2.0.27.jar"
							case "cf-journeymap":
								fileName = "journeymap-1.20.1-5.9.12-forge.jar"
								fileUrl = "https://edge.forgecdn.net/files/4652/389/journeymap-1.20.1-5.9.12-forge.jar"
							case "cf-bop":
								fileName = "BiomesOPlenty-1.20.1-18.0.0.598.jar"
								fileUrl = "https://edge.forgecdn.net/files/4688/542/BiomesOPlenty-1.20.1-18.0.0.598.jar"
							case "cf-tweaks":
								fileName = "MouseTweaks-2.25-mc1.20.1.jar"
								fileUrl = "https://edge.forgecdn.net/files/4574/819/MouseTweaks-2.25-mc1.20.1.jar"
							case "cf-faithful":
								fileName = "Faithful-32x-1.20.1.zip"
								fileUrl = "https://edge.forgecdn.net/files/4580/112/Faithful-32x-1.20.1.zip"
							case "cf-bsl":
								fileName = "BSL_v8.2.09.zip"
								fileUrl = "https://edge.forgecdn.net/files/4620/711/BSL_v8.2.09.zip"
							case "cf-complimentary":
								fileName = "ComplementaryReimagined_r5.0.1.zip"
								fileUrl = "https://edge.forgecdn.net/files/4650/980/ComplementaryReimagined_r5.0.1.zip"
							case "cf-rlcraft":
								fileName = "RLCraft-1.12.2-v2.9.3.zip"
								fileUrl = "https://edge.forgecdn.net/files/4610/500/RLCraft-1.12.2-v2.9.3.zip"
							}
							break
						}
					}
				} else {
					fName, fUrl, err := b.modsClient.GetProjectBestVersion(pid, b.state.SelectedVersion, "")
					if err == nil && fUrl != "" {
						fileName = fName
						fileUrl = fUrl
					}
					for _, it := range b.state.ModItems {
						if it.ProjectId == pid {
							contentKind = it.ContentKind
							break
						}
					}
				}

				if fileUrl == "" || fileName == "" {
					b.state.StatusText = fmt.Sprintf("Не удалось найти файл для установки %s", pid)
					b.EmitSnapshot()
					return
				}

				b.state.StatusText = fmt.Sprintf("Скачивание %s...", fileName)
				b.EmitSnapshot()

				if err := b.downloadModFile(fileUrl, fileName, contentKind); err != nil {
					b.state.StatusText = fmt.Sprintf("Ошибка скачивания: %v", err)
				} else {
					b.state.SetProjectInstalled(pid, fileName)
					b.state.StatusText = fmt.Sprintf("%s успешно установлен", fileName)
				}
				b.EmitSnapshot()
			}()
		}

	case "mods.togglefavorite", "mods.setselectedprojects", "client.uiready":
		b.EmitSnapshot()

	case "updates.check":
		go func() {
			if up, err := b.updaterSvc.CheckUpdate(); err == nil && up != nil {
				b.state.SetUpdates(*up)
				if news := b.updaterSvc.CachedNews(); len(news) > 0 {
					b.state.SetNews(news)
				}
				b.EmitSnapshot()
			}
		}()

	case "updates.install":
		go func() {
			up := b.state.Updates
			up.IsInstalling = true
			up.ProgressPercent = 0
			up.ErrorMessage = nil
			b.state.SetUpdates(up)
			b.EmitSnapshot()

			applied, openURL, err := b.updaterSvc.DownloadAndApplyUpdate(up, func(pct int) {
				cur := b.state.Updates
				cur.IsInstalling = true
				cur.ProgressPercent = pct
				b.state.SetUpdates(cur)
				b.EmitSnapshot()
			})

			cur := b.state.Updates
			cur.IsInstalling = false
			if err != nil {
				msg := err.Error()
				cur.ErrorMessage = &msg
				b.state.SetUpdates(cur)
				b.EmitSnapshot()
				if openURL != "" {
					_ = browser.OpenURL(openURL)
				}
				return
			}

			if applied {
				cur.ProgressPercent = 100
				cur.IsAvailable = false
				b.state.SetUpdates(cur)
				b.state.SetStatus("Обновление установлено! Перезапустите лаунчер.", "", 0, false)
				b.EmitSnapshot()
				return
			}

			b.state.SetUpdates(cur)
			b.EmitSnapshot()
			if openURL != "" {
				_ = browser.OpenURL(openURL)
			} else {
				_ = browser.OpenURL(b.updaterSvc.ReleasesPageURL())
			}
		}()

	case "settings.update":
		if mem, ok := payload["javaMemoryMb"].(float64); ok && mem > 0 {
			b.state.JavaMemoryMb = int(mem)
		}
		if p, ok := payload["javaPath"].(string); ok {
			b.state.JavaPath = p
		}
		if args, ok := payload["jvmArgs"].(string); ok {
			b.state.JvmArgs = args
		}
		b.state.Save()
		b.EmitSnapshot()

	case "background.select":
		if bg, ok := payload["bgUrl"].(string); ok && bg != "" {
			b.state.SetBackground(bg)
			b.EmitSnapshot()
		}

	case "mods.setsearch":
		if q, ok := payload["value"].(string); ok {
			b.searchMods(q, b.state.SelectedCategory, b.state.ModProvider)
		}

	case "mods.selectcategory":
		if cat, ok := payload["category"].(string); ok {
			b.searchMods(b.state.SearchQuery, cat, b.state.ModProvider)
		}

	case "mods.setprovider":
		if prov, ok := payload["value"].(string); ok {
			b.searchMods(b.state.SearchQuery, b.state.SelectedCategory, prov)
		}

	case "main.launch":
		b.handleLaunch()

	case "host.close":
		if b.ctx != nil {
			wailsRuntime.Quit(b.ctx)
		}

	case "host.minimize":
		if b.ctx != nil {
			wailsRuntime.WindowMinimise(b.ctx)
		}

	default:
		// Unknown or benign command
	}

	return nil
}

func prepareAvatarBytes(filePath string) ([]byte, string, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil, "", fmt.Errorf("не удалось прочитать файл аватара")
	}
	if len(raw) == 0 {
		return nil, "", fmt.Errorf("файл аватара пуст")
	}

	ct := http.DetectContentType(raw)
	if len(raw) <= 256*1024 && (ct == "image/png" || ct == "image/jpeg" || ct == "image/webp") {
		return raw, ct, nil
	}

	// Decode and downscale PNG/JPEG/GIF to <= 160x160 PNG to guarantee <= 256KB
	img, _, decErr := image.Decode(bytes.NewReader(raw))
	if decErr != nil {
		return nil, "", fmt.Errorf("файл превышает 256 КБ или имеет неподдерживаемый формат")
	}

	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	maxSide := 160
	if w > maxSide || h > maxSide {
		var nw, nh int
		if w >= h {
			nw = maxSide
			nh = max(1, h*maxSide/w)
		} else {
			nh = maxSide
			nw = max(1, w*maxSide/h)
		}
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		for y := 0; y < nh; y++ {
			sy := bounds.Min.Y + y*h/nh
			for x := 0; x < nw; x++ {
				sx := bounds.Min.X + x*w/nw
				dst.Set(x, y, img.At(sx, sy))
			}
		}
		img = dst
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, "", fmt.Errorf("не удалось сжать аватар")
	}
	if out.Len() > 256*1024 {
		return nil, "", fmt.Errorf("аватар слишком большой даже после сжатия")
	}
	return out.Bytes(), "image/png", nil
}

func (b *BridgeService) handleLaunch() {
	b.state.SetBusy(true)
	isInstalled := b.state.IsVersionInstalled(b.state.SelectedVersion)
	if isInstalled {
		b.state.SetStatus("Подготовка к запуску...", "", 10, true)
	} else {
		b.state.SetStatus("Подготовка к установке...", "", 10, true)
	}
	b.EmitSnapshot()

	go func() {
		nick := strings.TrimSpace(b.state.Nickname)
		if nick == "" {
			nick = "Player"
		}

		b.msaMu.RLock()
		msaSess := b.msaSession
		b.msaMu.RUnlock()

		accType := b.state.AccountType
		if accType == "microsoft" && msaSess != nil {
			if refreshed, err := b.msaAuth.RefreshSession(msaSess); err == nil && refreshed != nil {
				b.msaMu.Lock()
				b.msaSession = refreshed
				b.msaMu.Unlock()
				msaSess = refreshed
			}
		}

		skinPath, skinURL, isSlim := b.state.GetSkinLaunchInfo()
		var skinPNG []byte
		if skinPath != "" {
			skinPNG, _ = os.ReadFile(skinPath)
		}
		if len(skinPNG) == 0 && skinURL != "" && skinURL != "/assets/steve.png" && !strings.HasPrefix(skinURL, "http") {
			skinPNG, _ = skins.LoadActiveSkinBytes()
		}

		opts := minecraft.LaunchOptions{
			VersionID:        b.state.SelectedVersion,
			Nickname:         nick,
			AccountType:      accType,
			MicrosoftSession: msaSess,
			SkinPNG:          skinPNG,
			SkinURL:          skinURL,
			SkinIsSlim:       isSlim,
			SkinRegistry:     b.skinRegistry,
			CloudAPIBaseURL:  b.account.APIBaseURL(),
			MemoryMb:         b.state.EffectiveMemoryMb(),
			JavaRuntimeMode:  b.state.JavaRuntimeMode,
			CustomJava:       b.state.JavaPath,
			CustomJvm:        b.state.JvmArgs,
			OnProgress: func(percent float64, message string) {
				if isInstalled {
					b.state.SetStatus("Загрузка...", message, percent, false)
				} else {
					b.state.SetStatus("Установка...", message, percent, false)
				}
				b.EmitSnapshot()
			},
			OnGameStart: func() {
				b.state.SetBusy(false)
				b.state.SetGameRunning(true)
				b.refreshVersionCatalog()
				b.EmitSnapshot()
				go b.account.PingPresence(context.Background(), "in_game", b.state.SelectedVersion, b.state.SelectedVersion)
				if b.ctx != nil {
					if b.state.AutoClose {
						wailsRuntime.Quit(b.ctx)
					} else if b.state.AutoMinimizeOnLaunch {
						wailsRuntime.WindowMinimise(b.ctx)
					}
				}
			},
			OnGameFinish: func(exitCode int) {
				b.state.SetGameRunning(false)
				b.state.SetBusy(false)
				if exitCode != 0 {
					b.state.SetStatus(fmt.Sprintf("Игра завершилась с ошибкой (код %d)", exitCode), "", 0, false)
				} else {
					b.state.SetStatus("Готов к запуску", "", 0, false)
				}
				b.refreshVersionCatalog()
				b.EmitSnapshot()
				go b.account.PingPresence(context.Background(), "launcher", "", "")
				if b.ctx != nil && b.state.RestoreAfterGameExit && !b.state.AutoClose {
					wailsRuntime.WindowUnminimise(b.ctx)
					wailsRuntime.Show(b.ctx)
				}
			},
		}

		_, err := minecraft.LaunchGame(opts)
		if err != nil {
			b.state.SetBusy(false)
			b.state.SetStatus("Ошибка запуска: "+err.Error(), "", 0, false)
			b.EmitSnapshot()
		}
	}()
}

func openFolderInExplorer(path string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("explorer", path).Start()
	case "darwin":
		_ = exec.Command("open", path).Start()
	default:
		_ = exec.Command("xdg-open", path).Start()
	}
}

// ExecuteRawCommand parses a JSON command message from the bridge.
func (b *BridgeService) ExecuteRawCommand(messageJson string) {
	var envelope struct {
		Type    string         `json:"type"`
		Command string         `json:"command"`
		Payload map[string]any `json:"payload"`
	}

	if err := json.Unmarshal([]byte(messageJson), &envelope); err == nil {
		_ = b.HandleCommand(envelope.Command, envelope.Payload)
	}
}

func (b *BridgeService) getTargetDirectoryForContent(contentKind string) string {
	mcDir := platform.GetMinecraftDir()
	switch strings.ToLower(contentKind) {
	case "shader", "shaders", "шейдеры":
		return filepath.Join(mcDir, "shaderpacks")
	case "resourcepack", "resourcepacks", "ресурспаки", "ресурс паки":
		return filepath.Join(mcDir, "resourcepacks")
	case "modpack", "modpacks", "сборки":
		return filepath.Join(mcDir, "modpacks")
	default:
		return filepath.Join(mcDir, "mods")
	}
}

func (b *BridgeService) downloadModFile(fileUrl, fileName, contentKind string) error {
	destDir := b.getTargetDirectoryForContent(contentKind)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}

	cleanFileName := filepath.Base(fileName)
	destPath := filepath.Join(destDir, cleanFileName)

	req, err := http.NewRequest("GET", fileUrl, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "VesperLauncher/1.0 (contact@vesperlauncher.org)")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP error %s", resp.Status)
	}

	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, resp.Body)
	return err
}

func (b *BridgeService) deleteModFile(projectId, fileName string) {
	mcDir := platform.GetMinecraftDir()
	dirs := []string{
		filepath.Join(mcDir, "mods"),
		filepath.Join(mcDir, "resourcepacks"),
		filepath.Join(mcDir, "shaderpacks"),
		filepath.Join(mcDir, "modpacks"),
	}

	cleanTarget := filepath.Base(fileName)
	for _, d := range dirs {
		if cleanTarget != "" && cleanTarget != "." {
			targetPath := filepath.Join(d, cleanTarget)
			if _, err := os.Stat(targetPath); err == nil {
				_ = os.Remove(targetPath)
				return
			}
		}

		if projectId != "" {
			entries, err := os.ReadDir(d)
			if err == nil {
				cleanPid := strings.TrimPrefix(strings.ToLower(projectId), "cf-")
				for _, e := range entries {
					if !e.IsDir() && strings.Contains(strings.ToLower(e.Name()), cleanPid) {
						_ = os.Remove(filepath.Join(d, e.Name()))
						return
					}
				}
			}
		}
	}
}

func (b *BridgeService) deleteMinecraftVersion(key string) {
	mcDir := platform.GetMinecraftDir()
	versionsDir := filepath.Join(mcDir, "versions")

	lowerKey := strings.ToLower(strings.TrimSpace(key))
	if lowerKey == "" {
		return
	}

	exactPath := filepath.Join(versionsDir, key)
	if _, err := os.Stat(exactPath); err == nil {
		_ = os.RemoveAll(exactPath)
	}

	entries, err := os.ReadDir(versionsDir)
	if err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			nameLower := strings.ToLower(e.Name())
			if nameLower == lowerKey {
				_ = os.RemoveAll(filepath.Join(versionsDir, e.Name()))
				continue
			}

			if strings.HasPrefix(lowerKey, "forge-") {
				mcVer := strings.TrimPrefix(lowerKey, "forge-")
				if strings.Contains(nameLower, "forge") && strings.Contains(nameLower, mcVer) {
					_ = os.RemoveAll(filepath.Join(versionsDir, e.Name()))
				}
			} else if strings.HasPrefix(lowerKey, "fabric-") {
				mcVer := strings.TrimPrefix(lowerKey, "fabric-")
				if (strings.Contains(nameLower, "fabric") || strings.HasPrefix(nameLower, "fabric-loader")) && strings.Contains(nameLower, mcVer) {
					_ = os.RemoveAll(filepath.Join(versionsDir, e.Name()))
				}
			} else if strings.HasPrefix(lowerKey, "neoforge-") {
				mcVer := strings.TrimPrefix(lowerKey, "neoforge-")
				if strings.Contains(nameLower, "neoforge") && strings.Contains(nameLower, mcVer) {
					_ = os.RemoveAll(filepath.Join(versionsDir, e.Name()))
				}
			} else if strings.HasPrefix(lowerKey, "optifine-") {
				mcVer := strings.TrimPrefix(lowerKey, "optifine-")
				if strings.Contains(nameLower, "optifine") && strings.Contains(nameLower, mcVer) {
					_ = os.RemoveAll(filepath.Join(versionsDir, e.Name()))
				}
			}
		}
	}

	b.state.StatusText = fmt.Sprintf("Версия %s удалена", key)
}
