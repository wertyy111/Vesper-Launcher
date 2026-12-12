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
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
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
	"vesper-launcher/internal/telemetry"
	"vesper-launcher/internal/updater"
	pkgUpdater "vesper-launcher/pkg/updater"
)

type BridgeService struct {
	ctx             context.Context
	state           *state.LauncherState
	account         *account.VesperAccountService
	msaAuth         *auth.MicrosoftAuthService
	msaMu           sync.RWMutex
	msaSession      *auth.MicrosoftSession
	skinRegistry    *skins.Registry
	modsClient      *mods.ModrinthClient
	updaterSvc      *updater.UpdateService
	telemetry       *telemetry.Reporter
	splashMode      bool
	skipUpdateCheck bool
	splashReadyURL  string
	splashReadyOnce sync.Once
	searchSeq       atomic.Uint64
}

func NewBridgeService(s *state.LauncherState) *BridgeService {
	s.Updates.Version = updater.AppVersion
	s.Updates.CurrentVersion = updater.AppVersion
	b := &BridgeService{
		state:        s,
		msaAuth:      auth.NewMicrosoftAuthService(),
		skinRegistry: skins.NewRegistry(),
		modsClient:   mods.NewModrinthClient(),
		updaterSvc:   updater.NewUpdateService(updater.AppVersion),
	}

	b.account = account.NewVesperAccountService(func(nick, avatar string, friends []models.FriendEntry, requests []models.FriendRequest) {
		b.state.SetFriends(friends, requests)
		if nick != "" {
			b.state.SetAuth(true, "vesper", nick, avatar)
		}
		b.EmitSnapshot()
	})
	b.telemetry = telemetry.NewReporter(updater.AppVersion, b.account.APIBaseURL())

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

	// Restore cached Vesper or Microsoft session immediately on startup
	if b.account.IsAuthenticated() {
		if nick := b.account.GetNickname(); nick != "" {
			b.state.SetAuth(true, "vesper", nick, b.account.GetAvatarUrl())
		}
	} else {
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

func (b *BridgeService) SetSplashOptions(splashMode, skipUpdateCheck bool, splashReadyURL string) {
	b.splashMode = splashMode
	b.skipUpdateCheck = skipUpdateCheck
	b.splashReadyURL = strings.TrimSpace(splashReadyURL)
}

func (b *BridgeService) NotifySplashReady() {
	if b.splashReadyURL == "" {
		return
	}
	targetURL := b.splashReadyURL
	b.splashReadyOnce.Do(func() {
		go func() {
			client := &http.Client{Timeout: 1200 * time.Millisecond}
			if resp, err := client.Get(targetURL); err == nil {
				_ = resp.Body.Close()
			}
		}()
	})
}

func (b *BridgeService) SetContext(ctx context.Context) {
	b.ctx = ctx
	cleanupPreviousUpdateBinary()
	if b.splashMode {
		b.state.SetStartupProgress("splash-checking", "Проверяем обновления...", "Подключаемся к серверу обновлений...", 0, true, "Проверка...")
		b.EmitSnapshot()
		go b.runSplashStartupPipeline(ctx)
		return
	}

	b.state.SetStartupProgress("ready", "Лаунчер готов", "", 100, false, "")
	b.EmitSnapshot()
	go b.account.StartBackgroundLoop(ctx)
	go b.initBackgroundTasks()
}

func currentExecutablePath() (string, error) {
	if appImage := strings.TrimSpace(os.Getenv("APPIMAGE")); appImage != "" {
		return appImage, nil
	}
	return os.Executable()
}

func cleanupPreviousUpdateBinary() {
	if exePath, err := currentExecutablePath(); err == nil && exePath != "" {
		pkgUpdater.CleanupPreviousUpdate(exePath)
	}
}

func (b *BridgeService) restartUpdatedExecutable() {
	if exePath, exeErr := currentExecutablePath(); exeErr == nil && exePath != "" {
		time.Sleep(350 * time.Millisecond)
		cmd := exec.Command(exePath, "--launch-main")
		_ = cmd.Start()
		if b.ctx != nil {
			wailsRuntime.Quit(b.ctx)
		}
	}
}

func waitSplashMinimumDuration(ctx context.Context, startedAt time.Time, minDuration time.Duration) bool {
	remaining := minDuration - time.Since(startedAt)
	if remaining <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(remaining)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

func (b *BridgeService) runSplashStartupPipeline(ctx context.Context) {
	startedAt := time.Now()

	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	up, err := b.updaterSvc.CheckUpdateContext(checkCtx)
	cancel()

	if ctx.Err() != nil {
		return
	}

	if err == nil && up != nil {
		b.state.SetUpdates(*up)
		if news := b.updaterSvc.CachedNews(); len(news) > 0 {
			b.state.SetNews(news)
		}

		if up.IsAvailable && b.updaterSvc.IsAutoUpdatableAsset(*up) {
			title := fmt.Sprintf("Обновление до v%s...", up.Version)
			b.state.SetStartupProgress("splash-updating", title, "Скачивание обновления...", 0, false, "0%")
			b.EmitSnapshot()

			lastPct := -1
			applied, _, dlErr := b.updaterSvc.DownloadAndApplyUpdate(*up, func(pct int) {
				if pct == lastPct || ctx.Err() != nil {
					return
				}
				lastPct = pct
				b.state.SetStartupProgress(
					"splash-updating",
					title,
					fmt.Sprintf("Загружаем новую версию (%d%%)...", pct),
					float64(pct),
					false,
					fmt.Sprintf("%d%%", pct),
				)
				b.EmitSnapshot()
			})

			if ctx.Err() != nil {
				return
			}

			if dlErr != nil {
				b.reportTelemetry("updater.startup", "error", "Автообновление при запуске ("+up.Version+")", dlErr.Error(), "", map[string]string{
					"targetVersion": up.Version,
					"assetName":     up.AssetName,
				})
			} else if applied {
				b.state.SetStartupProgress("splash-updating", "Обновление установлено!", "Перезапуск лаунчера...", 100, false, "100%")
				b.EmitSnapshot()
				time.Sleep(300 * time.Millisecond)
				b.handoffSplashToMain(ctx, "--skip-update-check")
				return
			}
		}
	}

	if !waitSplashMinimumDuration(ctx, startedAt, 1100*time.Millisecond) {
		return
	}

	detail := "Обновлений нет. Открываем интерфейс..."
	if err != nil {
		detail = "Сервер обновлений недоступен. Запускаем лаунчер..."
	}
	b.state.SetStartupProgress("splash-launching", "Запуск лаунчера...", detail, 100, false, "Готово")
	b.EmitSnapshot()
	b.handoffSplashToMain(ctx)
}

func (b *BridgeService) handoffSplashToMain(ctx context.Context, extraArgs ...string) {
	if ctx.Err() != nil {
		return
	}

	exePath, err := currentExecutablePath()
	if err != nil || exePath == "" {
		return
	}

	args := append([]string{"--launch-main"}, extraArgs...)
	readyCh := make(chan struct{})
	var srv *http.Server

	if ln, listenErr := net.Listen("tcp", "127.0.0.1:0"); listenErr == nil {
		var readyOnce sync.Once
		mux := http.NewServeMux()
		mux.HandleFunc("/ready", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			readyOnce.Do(func() { close(readyCh) })
		})
		srv = &http.Server{Handler: mux}
		go func() {
			_ = srv.Serve(ln)
		}()
		args = append(args, "--splash-ready-url=http://"+ln.Addr().String()+"/ready")
	}

	cmd := exec.Command(exePath, args...)
	if startErr := cmd.Start(); startErr != nil {
		if srv != nil {
			_ = srv.Close()
		}
		b.state.SetStartupProgress("splash-checking", "Не удалось запустить лаунчер", startErr.Error(), 0, false, "Ошибка")
		b.EmitSnapshot()
		return
	}

	// Keep the splash visible briefly until the main window signals UI readiness.
	waitTimer := time.NewTimer(2600 * time.Millisecond)
	select {
	case <-readyCh:
	case <-waitTimer.C:
	case <-ctx.Done():
	}
	waitTimer.Stop()

	if srv != nil {
		_ = srv.Close()
	}
	if b.ctx != nil {
		wailsRuntime.Quit(b.ctx)
	}
}

func (b *BridgeService) initBackgroundTasks() {
	go b.refreshVersionCatalog()
	go b.searchMods("", "Моды", "modrinth")
	if b.skipUpdateCheck {
		return
	}

	startupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	up, err := b.updaterSvc.CheckUpdateContext(startupCtx)
	cancel()

	if err == nil && up != nil {
		b.state.SetUpdates(*up)
		if news := b.updaterSvc.CachedNews(); len(news) > 0 {
			b.state.SetNews(news)
		}
		b.EmitSnapshot()
	}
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

	for _, mp := range listInstalledModpacks(mcDir) {
		isReady := true
		if mp.LaunchVersionID != "" {
			target := strings.ToLower(mp.LaunchVersionID)
			isReady = installedMap[target]
			if !isReady {
				for k := range installedMap {
					if strings.Contains(k, mp.MCVersion) &&
						((strings.HasPrefix(target, "forge-") && strings.Contains(k, "forge")) ||
							(strings.HasPrefix(target, "fabric-") && strings.Contains(k, "fabric")) ||
							(strings.HasPrefix(target, "neoforge-") && strings.Contains(k, "neoforge"))) {
						isReady = true
						break
					}
				}
			}
		}
		if !seen[strings.ToLower(mp.Key)] {
			seen[strings.ToLower(mp.Key)] = true
			catalog = append(catalog, models.VersionOption{
				Key:         mp.Key,
				DisplayName: mp.DisplayName,
				Category:    "modpack",
				IsInstalled: isReady,
			})
		}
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
	seq := b.searchSeq.Add(1)

	if strings.EqualFold(provider, "curseforge") {
		items := mods.SearchCurseForge(query, category)
		b.state.SetMods(items, query, category, provider, false)
		b.EmitSnapshot()
		return
	}

	selectedVer := resolveLaunchVersionID(platform.GetMinecraftDir(), b.state.SelectedVersion)
	if cached, ok := b.modsClient.TryCachedSearch(query, category, selectedVer, "", 40); ok {
		b.state.SetMods(cached, query, category, provider, false)
		b.EmitSnapshot()
		return
	}

	b.state.SetMods(b.state.ModItems, query, category, provider, true)
	b.EmitSnapshot()

	go func() {
		items, err := b.modsClient.Search(query, category, selectedVer, "", 40)
		if b.searchSeq.Load() != seq {
			return
		}
		if err == nil {
			b.state.SetMods(items, query, category, provider, false)
		} else {
			b.state.SetMods(b.state.ModItems, query, category, provider, false)
		}
		b.EmitSnapshot()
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
}

func (b *BridgeService) recordTelemetryBreadcrumb(norm string, payload map[string]any) {
	if b.telemetry == nil {
		return
	}
	section := ""
	action := ""
	detail := ""
	switch norm {
	case "shell.opensection":
		if sec, _ := payload["section"].(string); sec != "" {
			section = sec
			action = "Открыл раздел"
			detail = sec
		}
	case "shell.closesection":
		section = "main"
		action = "Закрыл боковую панель"
	case "main.selectversionkey":
		section = "main"
		key, _ := payload["key"].(string)
		action = "Выбрал версию Minecraft"
		detail = key
	case "main.deleteversion":
		section = "main"
		key, _ := payload["key"].(string)
		action = "Удалил версию Minecraft"
		detail = key
	case "main.launch":
		section = "main"
		action = "Нажал Запуск / Установить"
		detail = b.state.SelectedVersion
	case "mods.setsearch":
		section = "mods"
		q, _ := payload["value"].(string)
		action = "Искал моды"
		detail = q
	case "mods.selectcategory":
		section = "mods"
		cat, _ := payload["category"].(string)
		action = "Переключил категорию модов"
		detail = cat
	case "mods.setprovider":
		section = "mods"
		prov, _ := payload["value"].(string)
		action = "Сменил источник модов"
		detail = prov
	case "mods.installversion", "mods.toggleitem":
		section = "mods"
		pid, _ := payload["projectId"].(string)
		action = "Установка/удаление дополнения"
		detail = pid
	case "account.submit":
		section = "account"
		mode, _ := payload["mode"].(string)
		action = "Отправил форму аккаунта"
		detail = mode
	case "account.logout":
		section = "account"
		action = "Вышел из аккаунта"
	case "account.pickavatar":
		section = "account"
		action = "Сменил аватар"
	case "skin.importdialog", "skin.apply", "skin.reset":
		section = "skin"
		action = "Изменил скин (" + norm + ")"
	case "friends.add", "friends.respond", "friends.remove", "friends.connect":
		section = "friends"
		action = "Действие с друзьями (" + norm + ")"
	case "updates.check", "updates.install":
		section = "updates"
		action = "Проверка/установка обновления (" + norm + ")"
	}
	if action != "" {
		b.telemetry.RecordAction(section, action, detail)
	}
}

func (b *BridgeService) reportTelemetry(source, severity, actionHint, message, stack string, ctx map[string]string) {
	if b.telemetry == nil {
		return
	}
	b.telemetry.ReportError(source, severity, actionHint, message, stack, b.state.Nickname, ctx)
}

func (b *BridgeService) HandleCommand(command string, payload map[string]any) error {
	norm := strings.TrimSpace(strings.ToLower(command))
	b.recordTelemetryBreadcrumb(norm, payload)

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

	case "main.createcustompack":
		name, _ := payload["name"].(string)
		mcVersion, _ := payload["mcVersion"].(string)
		loader, _ := payload["loader"].(string)
		type packItem struct {
			projectId   string
			contentKind string
		}
		var stagedItems []packItem
		if rawItems, ok := payload["items"].([]any); ok {
			for _, raw := range rawItems {
				if m, ok := raw.(map[string]any); ok {
					pid := strings.TrimSpace(fmt.Sprint(m["projectId"]))
					kind := strings.TrimSpace(fmt.Sprint(m["contentKind"]))
					if kind == "" || kind == "<nil>" {
						kind = "mod"
					}
					if pid != "" && pid != "<nil>" {
						stagedItems = append(stagedItems, packItem{projectId: pid, contentKind: kind})
					}
				}
			}
		} else if rawIds, ok := payload["modIds"].([]any); ok {
			for _, item := range rawIds {
				if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
					stagedItems = append(stagedItems, packItem{projectId: s, contentKind: "mod"})
				}
			}
		}
		go func() {
			mcDir := platform.GetMinecraftDir()
			info, modsDir, err := createCustomModpack(mcDir, name, mcVersion, loader)
			if err != nil {
				b.state.SetStatus("Ошибка создания сборки: "+err.Error(), "", 0, false)
				b.EmitSnapshot()
				return
			}
			b.state.SetSelectedVersion(info.Key)
			b.state.SetSection("none")
			b.refreshVersionCatalog()
			if len(stagedItems) > 0 {
				b.state.SetBusy(true)
				b.state.SetStatus("Сборка «"+info.PackName+"»", "Проверка зависимостей...", 5, true)
				b.EmitSnapshot()

				var modOnlyIds []string
				var nonModItems []packItem
				for _, it := range stagedItems {
					if it.contentKind == "mod" {
						modOnlyIds = append(modOnlyIds, it.projectId)
					} else {
						nonModItems = append(nonModItems, it)
					}
				}

				var downloadQueue []packItem
				seenMod := make(map[string]bool)
				if len(modOnlyIds) > 0 {
					report := b.modsClient.ResolveDependenciesAndCheck(modOnlyIds, mcVersion, loader)
					ids := report.ResolvedOrder
					if len(ids) == 0 {
						ids = modOnlyIds
					}
					for _, id := range ids {
						if id != "" && !seenMod[id] {
							seenMod[id] = true
							downloadQueue = append(downloadQueue, packItem{projectId: id, contentKind: "mod"})
						}
					}
				}
				downloadQueue = append(downloadQueue, nonModItems...)

				failed := 0
				for i, it := range downloadQueue {
					pct := float64(i+1) * 100.0 / float64(len(downloadQueue))
					b.state.SetStatus("Сборка «"+info.PackName+"»", fmt.Sprintf("Загрузка %d/%d...", i+1, len(downloadQueue)), pct, false)
					b.EmitSnapshot()
					targetLoader := loader
					if it.contentKind != "mod" {
						targetLoader = ""
					}
					rv, err := b.modsClient.GetProjectBestVersionFull(it.projectId, mcVersion, targetLoader)
					if err != nil || rv == nil || rv.DownloadURL == "" || rv.FileName == "" {
						failed++
						continue
					}
					destDir := activeContentDir(mcDir, info.Key, it.contentKind)
					if destDir == "" {
						destDir = modsDir
					}
					if err := b.downloadFileToDir(rv.DownloadURL, rv.FileName, destDir); err != nil {
						failed++
					}
				}
				b.state.SetBusy(false)
				if failed > 0 {
					b.state.SetStatus(fmt.Sprintf("Сборка «%s» создана (не удалось скачать: %d)", info.PackName, failed), "", 0, false)
				} else {
					b.state.SetStatus("Сборка «"+info.PackName+"» готова", "", 0, false)
				}
			} else {
				b.state.SetStatus("Сборка «"+info.PackName+"» готова", "", 0, false)
			}
			b.EmitSnapshot()
		}()

	case "packbuilder.check":
		mcVersion, _ := payload["mcVersion"].(string)
		loader, _ := payload["loader"].(string)
		var modIds []string
		if rawIds, ok := payload["modIds"].([]any); ok {
			for _, item := range rawIds {
				if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
					modIds = append(modIds, s)
				}
			}
		}
		go func() {
			report := b.modsClient.ResolveDependenciesAndCheck(modIds, mcVersion, loader)
			if b.ctx != nil {
				wailsRuntime.EventsEmit(b.ctx, "vesper:packbuilder_check", report)
			}
		}()

	case "packbuilder.search":
		query, _ := payload["query"].(string)
		mcVersion, _ := payload["mcVersion"].(string)
		loader, _ := payload["loader"].(string)
		category, _ := payload["category"].(string)
		if strings.TrimSpace(category) == "" {
			category = "Моды"
		}
		offset := 0
		if rawOff, ok := payload["offset"].(float64); ok && rawOff > 0 {
			offset = int(rawOff)
		}
		const pageSize = 50
		go func() {
			verKey := resolveLoaderVersionID(mcVersion, loader)
			if category != "Моды" {
				verKey = mcVersion
			}
			items, totalHits, err := b.modsClient.SearchPage(query, category, verKey, "", pageSize, offset)
			if err != nil {
				items = nil
			}
			hasMore := len(items) == pageSize && (totalHits == 0 || offset+len(items) < totalHits)
			if b.ctx != nil {
				wailsRuntime.EventsEmit(b.ctx, "vesper:packbuilder_results", map[string]any{
					"mcVersion": mcVersion,
					"loader":    loader,
					"query":     query,
					"offset":    offset,
					"totalHits": totalHits,
					"hasMore":   hasMore,
					"items":     items,
				})
			}
		}()

	case "main.togglemodfile":
		if fileName, ok := payload["fileName"].(string); ok && fileName != "" {
			clean := filepath.Base(fileName)
			kind, _ := payload["kind"].(string)
			targetDir := activeContentDir(platform.GetMinecraftDir(), b.state.SelectedVersion, kind)
			src := filepath.Join(targetDir, clean)
			lower := strings.ToLower(clean)
			var dst string
			if strings.HasSuffix(lower, ".disabled") {
				dst = filepath.Join(targetDir, strings.TrimSuffix(clean, ".disabled"))
			} else if strings.HasSuffix(lower, ".jar") || strings.HasSuffix(lower, ".zip") {
				dst = filepath.Join(targetDir, clean+".disabled")
			} else if info, err := os.Stat(src); err == nil && info.IsDir() {
				dst = filepath.Join(targetDir, clean+".disabled")
			}
			if dst != "" {
				_ = os.Rename(src, dst)
				b.EmitSnapshot()
			}
		}

	case "main.deletemodfile":
		if fileName, ok := payload["fileName"].(string); ok && fileName != "" {
			clean := filepath.Base(fileName)
			if clean != "" && clean != "." {
				kind, _ := payload["kind"].(string)
				targetDir := activeContentDir(platform.GetMinecraftDir(), b.state.SelectedVersion, kind)
				_ = os.RemoveAll(filepath.Join(targetDir, clean))
				b.EmitSnapshot()
			}
		}

	case "main.openprofilefolder":
		mcDir := platform.GetMinecraftDir()
		if inst := resolveCustomInstanceDir(mcDir, b.state.SelectedVersion); inst != "" {
			_ = os.MkdirAll(inst, 0755)
			openFolderInExplorer(inst)
		} else {
			openFolderInExplorer(mcDir)
		}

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

	case "friends.connect":
		target, _ := payload["username"].(string)
		go func() {
			b.state.SetFriendsError("")
			host, port, direct, versionHint, err := b.account.ConnectToFriend(target, b.state.Friends)
			if err != nil {
				b.state.SetFriendsError(err.Error())
				b.state.SetStatus(err.Error(), "", 0, false)
				b.EmitSnapshot()
				return
			}
			addr := fmt.Sprintf("%s:%d", host, port)
			if b.ctx != nil {
				_ = wailsRuntime.ClipboardSetText(b.ctx, addr)
			}
			if direct {
				b.state.SetStatus(fmt.Sprintf("Подключение к %s (%s)...", target, addr), "", 0, false)
			} else {
				b.state.SetStatus(fmt.Sprintf("Релей-туннель к %s открыт: %s", target, addr), "", 0, false)
			}
			if versionHint != "" && b.state.IsVersionInstalled(versionHint) {
				b.state.SetSelectedVersion(versionHint)
			}
			b.EmitSnapshot()
			if !b.state.IsGameRunning {
				b.launchWithServer(host, port)
			}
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
					b.reportTelemetry("mods.download", "error", "Скачивание версии дополнения "+filename, err.Error(), "", map[string]string{
						"projectId": projectId,
						"filename":  filename,
						"kind":      contentKind,
					})
				} else {
					if projectId != "" {
						b.state.SetProjectInstalled(projectId, filename)
					}
					b.state.StatusText = fmt.Sprintf("%s успешно скачан", filename)
					if isModpackContentKind(contentKind) {
						b.refreshVersionCatalog()
					}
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
					if strings.HasSuffix(strings.ToLower(installedFile), ".mrpack") || strings.HasSuffix(strings.ToLower(installedFile), ".zip") {
						b.refreshVersionCatalog()
					}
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
					for _, it := range b.state.ModItems {
						if it.ProjectId == pid {
							contentKind = it.ContentKind
							break
						}
					}
					if contentKind == "" {
						contentKind = b.state.SelectedCategory
					}
					launchVer := resolveLaunchVersionID(platform.GetMinecraftDir(), b.state.SelectedVersion)
					rawLoader := ""
					lowerKind := strings.ToLower(strings.TrimSpace(contentKind))
					if lowerKind == "resourcepack" || lowerKind == "resourcepacks" || lowerKind == "ресурспаки" ||
						lowerKind == "shader" || lowerKind == "shaders" || lowerKind == "шейдеры" ||
						isModpackContentKind(contentKind) {
						rawLoader = "vanilla"
					}
					fName, fUrl, err := b.modsClient.GetProjectBestVersion(pid, launchVer, rawLoader)
					if err == nil && fUrl != "" {
						fileName = fName
						fileUrl = fUrl
					}
				}

				if fileUrl == "" || fileName == "" {
					b.state.StatusText = fmt.Sprintf("Не удалось найти файл для установки %s", pid)
					b.reportTelemetry("mods.resolve", "warn", "Поиск файла для "+pid, b.state.StatusText, "", map[string]string{
						"projectId": pid,
						"version":   b.state.SelectedVersion,
					})
					b.EmitSnapshot()
					return
				}

				b.state.StatusText = fmt.Sprintf("Скачивание %s...", fileName)
				b.EmitSnapshot()

				if err := b.downloadModFile(fileUrl, fileName, contentKind); err != nil {
					b.state.StatusText = fmt.Sprintf("Ошибка скачивания: %v", err)
				} else {
					b.state.SetProjectInstalled(pid, fileName)
					if !strings.HasPrefix(pid, "cf-") && !isModpackContentKind(contentKind) &&
						!strings.EqualFold(contentKind, "resourcepack") && !strings.EqualFold(contentKind, "resourcepacks") &&
						!strings.EqualFold(contentKind, "shader") && !strings.EqualFold(contentKind, "shaders") {
						launchVer := resolveLaunchVersionID(platform.GetMinecraftDir(), b.state.SelectedVersion)
						mcVer, ldr := mods.CleanGameVersionAndLoader(launchVer)
						rep := b.modsClient.ResolveDependenciesAndCheck([]string{pid}, mcVer, ldr)
						for _, dep := range rep.RequiredDeps {
							if drv, derr := b.modsClient.GetProjectBestVersionFull(dep.ProjectID, mcVer, ldr); derr == nil && drv != nil {
								_ = b.downloadModFile(drv.DownloadURL, drv.FileName, contentKind)
							}
						}
					}
					b.state.StatusText = fmt.Sprintf("%s успешно скачан", fileName)
					if isModpackContentKind(contentKind) {
						b.refreshVersionCatalog()
					}
				}
				b.EmitSnapshot()
			}()
		}

	case "mods.togglefavorite", "mods.setselectedprojects":
		b.EmitSnapshot()

	case "client.uiready":
		b.NotifySplashReady()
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
				b.state.SetStatus("Обновление установлено! Перезапуск...", "", 0, false)
				b.EmitSnapshot()
				b.restartUpdatedExecutable()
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

	case "mods.loadmore":
		if !strings.EqualFold(b.state.ModProvider, "curseforge") {
			offset := len(b.state.ModItems)
			query := b.state.SearchQuery
			category := b.state.SelectedCategory
			selectedVer := resolveLaunchVersionID(platform.GetMinecraftDir(), b.state.SelectedVersion)
			seq := b.searchSeq.Load()
			go func() {
				items, totalHits, err := b.modsClient.SearchPage(query, category, selectedVer, "", 40, offset)
				if b.searchSeq.Load() != seq {
					return
				}
				if err == nil && len(items) > 0 {
					b.state.AppendMods(items)
					b.EmitSnapshot()
				}
				if b.ctx != nil {
					wailsRuntime.EventsEmit(b.ctx, "vesper:mods_more_done", map[string]any{
						"added":     len(items),
						"totalHits": totalHits,
					})
				}
			}()
		}

	case "mods.translatedetail":
		projectId, _ := payload["projectId"].(string)
		description, _ := payload["description"].(string)
		body, _ := payload["body"].(string)
		targetLang := "ru"
		langCode := strings.ToLower(strings.TrimSpace(b.state.LanguageCode))
		if strings.HasPrefix(langCode, "uk") {
			targetLang = "uk"
		} else if strings.HasPrefix(langCode, "en") {
			targetLang = "en"
		}
		if targetLang != "en" && projectId != "" {
			go func() {
				trDesc := translatePlainOrMarkdown(description, targetLang)
				trBody := translatePlainOrMarkdown(body, targetLang)
				if b.ctx != nil {
					wailsRuntime.EventsEmit(b.ctx, "vesper:mod_translated", map[string]any{
						"projectId":   projectId,
						"description": trDesc,
						"body":        trBody,
					})
				}
			}()
		}

	case "main.launch":
		b.handleLaunch()

	case "host.close":
		if b.ctx != nil {
			wailsRuntime.Quit(b.ctx)
		}

	case "host.minimize":
		if b.ctx != nil {
			if runtime.GOOS != "linux" || os.Getenv("WAYLAND_DISPLAY") == "" {
				wailsRuntime.WindowMinimise(b.ctx)
			}
		}

	case "telemetry.reporterror":
		source, _ := payload["source"].(string)
		severity, _ := payload["severity"].(string)
		actionHint, _ := payload["action"].(string)
		message, _ := payload["message"].(string)
		stack, _ := payload["stack"].(string)
		extra := map[string]string{}
		if rawCtx, ok := payload["context"].(map[string]any); ok {
			for k, v := range rawCtx {
				extra[k] = fmt.Sprint(v)
			}
		}
		b.reportTelemetry(source, severity, actionHint, message, stack, extra)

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
	b.launchWithServer("", 0)
}

func (b *BridgeService) launchWithServer(serverHost string, serverPort int) {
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

		mcDir := platform.GetMinecraftDir()
		launchVersionID := resolveLaunchVersionID(mcDir, b.state.SelectedVersion)
		gameDir := resolveCustomInstanceDir(mcDir, b.state.SelectedVersion)
		opts := minecraft.LaunchOptions{
			VersionID:        launchVersionID,
			GameDir:          gameDir,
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
			ServerHost:       serverHost,
			ServerPort:       serverPort,
			OnLANPortDetected: func(port int) {
				go func() {
					if roomID, err := b.account.StartHostRelay(port, launchVersionID); err == nil && roomID != "" {
						b.state.SetStatus(fmt.Sprintf("Мир открыт для друзей (релей %s)", roomID), "", 0, false)
						b.EmitSnapshot()
					}
				}()
			},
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
						if runtime.GOOS == "linux" {
							// Wayland/Hyprland does not support gtk_window_iconify cleanly;
							// hide only when RestoreAfterGameExit will bring it back.
							if b.state.RestoreAfterGameExit {
								wailsRuntime.WindowHide(b.ctx)
							}
						} else {
							wailsRuntime.WindowMinimise(b.ctx)
						}
					}
				}
			},
			OnGameFinish: func(exitCode int) {
				b.state.SetGameRunning(false)
				b.state.SetBusy(false)
				if exitCode != 0 {
					b.state.SetStatus(fmt.Sprintf("Игра завершилась с ошибкой (код %d)", exitCode), "", 0, false)
					b.reportTelemetry("minecraft.exit", "error", "Игра завершилась после запуска "+b.state.SelectedVersion, fmt.Sprintf("Minecraft exit code %d", exitCode), "", map[string]string{
						"version":  b.state.SelectedVersion,
						"memoryMb": fmt.Sprintf("%d", b.state.EffectiveMemoryMb()),
						"javaMode": b.state.JavaRuntimeMode,
					})
				} else {
					b.state.SetStatus("Готов к запуску", "", 0, false)
				}
				b.refreshVersionCatalog()
				b.EmitSnapshot()
				b.account.StopHostRelay()
				b.account.StopGuestRelay()
				go b.account.PingPresence(context.Background(), "launcher", "", "")
				if b.ctx != nil && b.state.RestoreAfterGameExit && !b.state.AutoClose {
					if runtime.GOOS == "linux" {
						wailsRuntime.Show(b.ctx)
					} else {
						wailsRuntime.WindowUnminimise(b.ctx)
						wailsRuntime.Show(b.ctx)
					}
				}
			},
		}

		_, err := minecraft.LaunchGame(opts)
		if err != nil {
			b.state.SetBusy(false)
			b.state.SetStatus("Ошибка запуска: "+err.Error(), "", 0, false)
			b.reportTelemetry("minecraft.launch", "error", "Запуск версии "+b.state.SelectedVersion, err.Error(), "", map[string]string{
				"version":  b.state.SelectedVersion,
				"memoryMb": fmt.Sprintf("%d", b.state.EffectiveMemoryMb()),
				"javaMode": b.state.JavaRuntimeMode,
			})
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

func translatePlainOrMarkdown(input, targetLang string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return input
	}
	const maxChunk = 1800
	var out strings.Builder
	lines := strings.Split(trimmed, "\n")
	var chunk strings.Builder
	flush := func() {
		if chunk.Len() == 0 {
			return
		}
		if translated := callGoogleTranslate(chunk.String(), targetLang); translated != "" {
			out.WriteString(translated)
		} else {
			out.WriteString(chunk.String())
		}
		out.WriteByte('\n')
		chunk.Reset()
	}
	for _, line := range lines {
		t := strings.TrimSpace(line)
		// Keep raw image/HTML-only lines untouched so URLs and attributes are never mangled.
		if strings.HasPrefix(t, "<img") || strings.HasPrefix(t, "![") || strings.HasPrefix(t, "[![") || strings.HasPrefix(t, "<!--") {
			flush()
			out.WriteString(line)
			out.WriteByte('\n')
			continue
		}
		if chunk.Len()+len(line)+1 > maxChunk {
			flush()
		}
		chunk.WriteString(line)
		chunk.WriteByte('\n')
	}
	flush()
	return strings.TrimRight(out.String(), "\n")
}

func callGoogleTranslate(text, targetLang string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	endpoint := fmt.Sprintf(
		"https://translate.googleapis.com/translate_a/single?client=gtx&sl=auto&tl=%s&dt=t&q=%s",
		url.QueryEscape(targetLang),
		url.QueryEscape(text),
	)
	client := &http.Client{Timeout: 6 * time.Second}
	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "VesperLauncher/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var parsed []any
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed) == 0 {
		return ""
	}
	segments, ok := parsed[0].([]any)
	if !ok {
		return ""
	}
	var sb strings.Builder
	for _, seg := range segments {
		arr, ok := seg.([]any)
		if ok && len(arr) > 0 {
			if s, ok := arr[0].(string); ok {
				sb.WriteString(s)
			}
		}
	}
	return sb.String()
}

func (b *BridgeService) getTargetDirectoryForContent(contentKind string) string {
	return activeContentDir(platform.GetMinecraftDir(), b.state.SelectedVersion, contentKind)
}

func (b *BridgeService) downloadModFile(fileUrl, fileName, contentKind string) error {
	destDir := b.getTargetDirectoryForContent(contentKind)
	return b.downloadFileToDir(fileUrl, fileName, destDir)
}

func (b *BridgeService) downloadFileToDir(fileUrl, fileName, destDir string) error {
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
	if strings.HasPrefix(key, "modpack:") || strings.HasPrefix(key, "custom:") {
		if inst := resolveCustomInstanceDir(mcDir, key); inst != "" {
			_ = os.RemoveAll(inst)
		}
		fileName := strings.TrimPrefix(key, "modpack:")
		fileName = strings.TrimPrefix(fileName, "custom:")
		fileName = filepath.Base(fileName)
		if fileName != "" && fileName != "." {
			_ = os.Remove(filepath.Join(mcDir, "modpacks", fileName))
		}
		return
	}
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
