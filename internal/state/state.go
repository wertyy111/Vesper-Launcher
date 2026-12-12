package state

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vesper-launcher/internal/models"
	"vesper-launcher/internal/platform"
)

const (
	DefaultWindowWidth  = 1100
	DefaultWindowHeight = 720
	MinWindowWidth      = 900
	MinWindowHeight     = 580
	MaxWindowWidth      = 3840
	MaxWindowHeight     = 2160
)

type LauncherState struct {
	mu sync.RWMutex

	ActiveSection           string
	ActiveSettingsTab       string
	IsBusy                  bool
	IsGameRunning           bool
	Nickname                string
	AvatarUrl               string
	HasAccount              bool
	AccountType             string
	AccountFormMode         string
	AccountError            string
	AccountMessage          string
	AccountSubmitting       bool
	MicrosoftDeviceCode     string
	MicrosoftVerifyUri      string
	RecentUsernames         []string
	SelectedVersion         string
	StatusText              string
	ProgressText            string
	ProgressOverlay         string
	ProgressPercent         float64
	IsIndeterminate         bool
	JavaMemoryMb            int
	JavaPath                string
	JvmArgs                 string
	ShowJvmArgs             bool
	AutoOptimizeMemory      bool
	AutoMinimizeOnLaunch    bool
	RestoreAfterGameExit    bool
	ClickSoundEnabled       bool
	ShowSnapshotVersions    bool
	ShowBetaVersions        bool
	ShowAlphaVersions       bool
	LanguageCode            string
	SkinModel               string
	DetectedSkinIsSlim      bool
	SkinLabel               string
	SkinCloudSyncStatus     string
	AutoClose               bool
	CurrentBgUrl            string
	CurrentSkinUrl          string
	CurrentSkinPath         string
	SearchQuery             string
	SelectedCategory        string
	ModProvider             string
	IsCatalogLoading        bool
	LoginFormPlacementId    string
	LauncherDirectoryViewId string
	JavaRuntimeMode         string
	WindowWidth             int
	WindowHeight            int
	ModItems                []models.ModItem
	Versions                []models.VersionOption
	Friends                 []models.FriendEntry
	FriendRequests          []models.FriendRequest
	FriendNicknameInput     string
	FriendsError            string
	Updates                 models.UpdatesSnapshot
	News                    []models.NewsItem
	InstalledProjects       map[string]string
	StartupPhase            string
	StartupMessage          string
	StartupDetail           string
	StartupProgress         float64
	StartupIndeterminate    bool
	StartupProgressText     string
}

func NewLauncherState() *LauncherState {
	s := &LauncherState{
		InstalledProjects:       make(map[string]string),
		StartupPhase:            "ready",
		ActiveSection:           "none",
		ActiveSettingsTab:       "launcher",
		AccountFormMode:         "login",
		Nickname:                "",
		AccountType:             "offline",
		StatusText:              "Готов к запуску",
		SelectedVersion:         "1.21.4",
		JavaMemoryMb:            4096,
		ShowJvmArgs:             true,
		AutoMinimizeOnLaunch:    true,
		RestoreAfterGameExit:    true,
		ClickSoundEnabled:       true,
		LanguageCode:            "ru_ru",
		CurrentSkinUrl:          "/assets/steve.png",
		SkinModel:               "auto",
		SkinLabel:               "Стандартный Steve",
		SelectedCategory:        "Моды",
		ModProvider:             "modrinth",
		LoginFormPlacementId:    "center",
		LauncherDirectoryViewId: "current",
		JavaRuntimeMode:         "system",
		WindowWidth:             DefaultWindowWidth,
		WindowHeight:            DefaultWindowHeight,
		Updates: models.UpdatesSnapshot{
			IsAvailable: false,
			Version:     "1.0.67",
		},
		Versions: []models.VersionOption{
			{Key: "1.21.4", DisplayName: "1.21.4 - Ванильная", Category: "release", IsInstalled: false},
			{Key: "1.20.4", DisplayName: "1.20.4 - Ванильная", Category: "release", IsInstalled: false},
			{Key: "1.16.5", DisplayName: "1.16.5 - Ванильная", Category: "release", IsInstalled: false},
			{Key: "1.12.2", DisplayName: "1.12.2 - Ванильная", Category: "release", IsInstalled: false},
		},
	}
	s.updateThemeByTime()
	s.Load()
	return s
}

func (s *LauncherState) isVersionInstalledLocked(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	for _, v := range s.Versions {
		if strings.ToLower(v.Key) == lower && v.IsInstalled {
			return true
		}
	}

	mcDir := platform.GetMinecraftDir()
	versionsDir := filepath.Join(mcDir, "versions")

	checkInstalled := func(dirName string) bool {
		jsonPath := filepath.Join(versionsDir, dirName, dirName+".json")
		if _, err := os.Stat(jsonPath); err != nil {
			return false
		}
		jarPath := filepath.Join(versionsDir, dirName, dirName+".jar")
		if _, err := os.Stat(jarPath); err == nil {
			return true
		}
		if data, err := os.ReadFile(jsonPath); err == nil {
			var meta struct {
				InheritsFrom string `json:"inheritsFrom"`
				Jar          string `json:"jar"`
			}
			if errU := json.Unmarshal(data, &meta); errU == nil {
				parent := meta.Jar
				if parent == "" {
					parent = meta.InheritsFrom
				}
				if parent != "" {
					parentJar := filepath.Join(versionsDir, parent, parent+".jar")
					if _, errP := os.Stat(parentJar); errP == nil {
						return true
					}
				}
			}
		}
		return false
	}

	if checkInstalled(key) || checkInstalled(lower) {
		return true
	}

	if entries, err := os.ReadDir(versionsDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := strings.ToLower(e.Name())
			if name == lower && checkInstalled(e.Name()) {
				return true
			}
			if strings.HasPrefix(lower, "fabric-") {
				mcVer := strings.TrimPrefix(lower, "fabric-")
				if (strings.Contains(name, "fabric") || strings.HasPrefix(name, "fabric-loader")) && strings.Contains(name, mcVer) && checkInstalled(e.Name()) {
					return true
				}
			}
			if strings.HasPrefix(lower, "forge-") {
				mcVer := strings.TrimPrefix(lower, "forge-")
				if strings.Contains(name, "forge") && strings.Contains(name, mcVer) && checkInstalled(e.Name()) {
					return true
				}
			}
			if strings.HasPrefix(lower, "neoforge-") {
				mcVer := strings.TrimPrefix(lower, "neoforge-")
				if strings.Contains(name, "neoforge") && strings.Contains(name, mcVer) && checkInstalled(e.Name()) {
					return true
				}
			}
			if strings.HasPrefix(lower, "optifine-") || strings.HasPrefix(lower, "optifine ") {
				mcVer := strings.TrimPrefix(lower, "optifine-")
				mcVer = strings.TrimPrefix(mcVer, "optifine ")
				if strings.Contains(mcVer, " ") {
					mcVer = strings.Fields(mcVer)[0]
				}
				if strings.Contains(name, "optifine") && strings.Contains(name, mcVer) && checkInstalled(e.Name()) {
					return true
				}
			}
		}
	}

	return false
}

func (s *LauncherState) IsVersionInstalled(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isVersionInstalledLocked(key)
}

func (s *LauncherState) updateThemeByTime() {
	hour := time.Now().Hour()
	if hour >= 6 && hour < 12 {
		s.CurrentBgUrl = "/assets/bg-sunrise.png"
	} else if hour >= 12 && hour < 18 {
		s.CurrentBgUrl = "/assets/bg-day.png"
	} else if hour >= 18 && hour < 23 {
		s.CurrentBgUrl = "/assets/bg-sunset.png"
	} else {
		s.CurrentBgUrl = "/assets/bg-night.png"
	}
}

func (s *LauncherState) resolveEffectiveMemoryLocked() int {
	if s.AutoOptimizeMemory {
		return 4096
	}
	if s.JavaMemoryMb < 1024 {
		return 2048
	}
	return s.JavaMemoryMb
}

func (s *LauncherState) isSlimLocked() bool {
	switch strings.ToLower(strings.TrimSpace(s.SkinModel)) {
	case "slim":
		return true
	case "classic":
		return false
	default:
		return s.DetectedSkinIsSlim
	}
}

func (s *LauncherState) buildBackgroundItemsLocked() []models.BackgroundItem {
	items := []models.BackgroundItem{
		{FileName: "bg-day.png", Label: "День", Url: "/assets/bg-day.png", IsActive: s.CurrentBgUrl == "/assets/bg-day.png"},
		{FileName: "bg-night.png", Label: "Ночь", Url: "/assets/bg-night.png", IsActive: s.CurrentBgUrl == "/assets/bg-night.png"},
		{FileName: "bg-sunrise.png", Label: "Рассвет", Url: "/assets/bg-sunrise.png", IsActive: s.CurrentBgUrl == "/assets/bg-sunrise.png"},
		{FileName: "bg-sunset.png", Label: "Закат", Url: "/assets/bg-sunset.png", IsActive: s.CurrentBgUrl == "/assets/bg-sunset.png"},
	}

	bgDir := filepath.Join(platform.GetVesperConfigDir(), "backgrounds")
	if entries, err := os.ReadDir(bgDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
				continue
			}
			fileURL := "/launcher-file/backgrounds/" + e.Name()
			items = append(items, models.BackgroundItem{
				FileName: "custom:" + e.Name(),
				Label:    strings.TrimSuffix(e.Name(), ext),
				Url:      fileURL,
				IsActive: s.CurrentBgUrl == fileURL,
			})
		}
	}
	return items
}

func (s *LauncherState) GetSnapshot() *models.HostSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	isInstalled := s.isVersionInstalledLocked(s.SelectedVersion)

	launchText := "Играть"
	if s.IsBusy {
		if isInstalled {
			launchText = "Запуск..."
		} else {
			launchText = "Установка..."
		}
	} else if s.IsGameRunning {
		launchText = "Игра запущена"
	} else if !isInstalled {
		launchText = "Установить"
	}

	inlineLabel := s.SelectedVersion
	for _, v := range s.Versions {
		if v.Key == s.SelectedVersion {
			inlineLabel = v.DisplayName
			break
		}
	}

	displayedMem := s.resolveEffectiveMemoryLocked()
	autoMemHint := "Память задана вручную."
	if s.AutoOptimizeMemory {
		autoMemHint = "Лаунчер автоматически подбирает оптимальный объём памяти."
	}

	autoMinimizeHint := "Окно остаётся открытым после запуска игры."
	if s.AutoMinimizeOnLaunch {
		autoMinimizeHint = "Будет скрыт после запуска игры."
	}

	skinURL := strings.TrimSpace(s.CurrentSkinUrl)
	if skinURL == "" {
		skinURL = "/assets/steve.png"
	}
	skinLabel := s.SkinLabel
	if skinLabel == "" {
		if skinURL == "/assets/steve.png" {
			skinLabel = "Стандартный Steve"
		} else {
			skinLabel = "Пользовательский скин"
		}
	}

	vesperNetStatus := "Войдите в аккаунт Vesper, чтобы добавлять друзей и видеть их онлайн."
	if s.HasAccount && s.AccountType == "vesper" {
		vesperNetStatus = "VesperNet синхронизирован с облачным аккаунтом."
	} else if s.HasAccount && s.AccountType == "microsoft" {
		vesperNetStatus = "Для списка друзей Vesper войдите в облачный аккаунт Vesper."
	}

	profileTypeLabel := "Тип входа: оффлайн"
	switch s.AccountType {
	case "vesper":
		if s.HasAccount {
			profileTypeLabel = "Аккаунт Vesper"
		}
	case "microsoft":
		if s.HasAccount {
			profileTypeLabel = "Аккаунт Microsoft"
		}
	}

	phase := strings.TrimSpace(s.StartupPhase)
	if phase == "" {
		phase = "ready"
	}
	updateMsg := s.StartupMessage
	if updateMsg == "" {
		updateMsg = "Лаунчер готов"
	}
	updateDetail := s.StartupDetail
	updatePercent := s.StartupProgress
	if phase == "ready" {
		updatePercent = 100.0
	}
	updateIndeterminate := s.StartupIndeterminate
	updateProgressText := s.StartupProgressText

	return &models.HostSnapshot{
		Phase:        phase,
		ErrorMessage: nil,
		Update: models.UpdateProgress{
			Message:         updateMsg,
			DetailMessage:   updateDetail,
			ProgressPercent: &updatePercent,
			IsIndeterminate: updateIndeterminate,
			ProgressText:    updateProgressText,
		},
		Launcher: &models.LauncherSnapshot{
			ActiveSection:      s.ActiveSection,
			ActiveSettingsTab:  s.ActiveSettingsTab,
			IsBusy:             s.IsBusy,
			IsGameRunning:      s.IsGameRunning,
			CanAccessFriends:   true,
			NotificationsCount: len(s.FriendRequests),
			Notifications:      []map[string]any{},
			Updates:            s.Updates,
			News:               s.News,
			Theme: models.ThemeSnapshot{
				BackgroundUrl: s.CurrentBgUrl,
				LogoUrl:       "/assets/vesper-logo.png",
				WordmarkUrl:   "/assets/vesper-launcher-wordmark.png",
			},
			Main: models.MainSnapshot{
				Nickname:                 s.Nickname,
				StatusText:               s.StatusText,
				ProgressText:             s.ProgressText,
				ProgressOverlayText:      s.ProgressOverlay,
				ProgressPercent:          s.ProgressPercent,
				IsProgressIndeterminate:  s.IsIndeterminate,
				LaunchButtonText:         launchText,
				IsVersionOperationActive: s.IsBusy,
				SelectedVersionKey:       s.SelectedVersion,
				InlineVersionLabel:       inlineLabel,
				Versions:                 s.Versions,
				AvailableVersions:        s.Versions,
				InstalledModFiles:        scanInstalledModFiles(s.SelectedVersion),
				InstalledResourcePacks:   scanInstalledContentFiles(s.SelectedVersion, "resourcepacks", []string{".zip"}, true),
				InstalledShaders:         scanInstalledContentFiles(s.SelectedVersion, "shaderpacks", []string{".zip"}, true),
			},
			Account: func() models.AccountSnapshot {
				accountMode := s.AccountFormMode
				if accountMode != "register" {
					accountMode = "login"
				}
				accountStateText := "Сессия не активна."
				if s.HasAccount {
					accountMode = "summary"
					if s.AccountType == "microsoft" {
						accountStateText = "Лицензионная сессия Microsoft активна."
					} else {
						accountStateText = "Облачная сессия Vesper активна."
					}
				} else if strings.TrimSpace(s.Nickname) != "" {
					accountStateText = "Офлайн режим: " + strings.TrimSpace(s.Nickname)
				}
				avatarPlaceholder := s.buildAvatarPlaceholder()
				nickTrim := strings.TrimSpace(s.Nickname)
				recentUsers := make([]string, 0, len(s.RecentUsernames)+1)
				seenRecent := make(map[string]bool)
				if nickTrim != "" {
					recentUsers = append(recentUsers, nickTrim)
					seenRecent[strings.ToLower(nickTrim)] = true
				}
				for _, r := range s.RecentUsernames {
					rt := strings.TrimSpace(r)
					if rt != "" && !seenRecent[strings.ToLower(rt)] {
						recentUsers = append(recentUsers, rt)
						seenRecent[strings.ToLower(rt)] = true
					}
				}
				return models.AccountSnapshot{
					Mode:                     accountMode,
					NicknameInput:            nickTrim,
					AccountStateText:         accountStateText,
					StatusError:              s.AccountError,
					StatusMessage:            s.AccountMessage,
					CurrentNickname:          nickTrim,
					AvatarUrl:                s.AvatarUrl,
					AvatarPlaceholder:        avatarPlaceholder,
					HasAccount:               s.HasAccount,
					HasAuthenticatedSession:  s.HasAccount,
					AccountType:              s.AccountType,
					RecentUsernames:          recentUsers,
					CanChangeAvatar:          s.HasAccount && s.AccountType == "vesper",
					IsSubmitting:             s.AccountSubmitting,
					MicrosoftDeviceCode:      s.MicrosoftDeviceCode,
					MicrosoftVerificationUri: s.MicrosoftVerifyUri,
				}
			}(),
			Settings: models.SettingsSnapshot{
				ActiveTab:                    s.ActiveSettingsTab,
				MemoryMb:                     s.JavaMemoryMb,
				DisplayedMemoryMb:            displayedMem,
				MinimumMemoryMb:              1024,
				MaximumMemoryMb:              12288,
				JavaMemoryMb:                 s.JavaMemoryMb,
				JavaPath:                     s.JavaPath,
				EffectiveJavaPath:            s.JavaPath,
				JvmArgs:                      s.JvmArgs,
				ExtraJvmArgs:                 s.JvmArgs,
				ShowJvmArgs:                  s.ShowJvmArgs,
				AutoOptimizeMemory:           s.AutoOptimizeMemory,
				AutoMinimizeOnLaunch:         s.AutoMinimizeOnLaunch,
				AutoCloseOnLaunch:            s.AutoClose,
				RestoreLauncherAfterGameExit: s.RestoreAfterGameExit,
				ClickSoundEnabled:            s.ClickSoundEnabled,
				ShowSnapshotVersions:         s.ShowSnapshotVersions,
				ShowBetaVersions:             s.ShowBetaVersions,
				ShowAlphaVersions:            s.ShowAlphaVersions,
				JavaRuntimeMode:              s.JavaRuntimeMode,
				JavaRuntimeOptions: []map[string]string{
					{"id": "auto", "label": "Автоматически"},
					{"id": "system", "label": "Системная Java"},
					{"id": "custom", "label": "Свой путь"},
				},
				LoginFormPlacementId: s.LoginFormPlacementId,
				LoginPlacementOptions: []map[string]string{
					{"id": "center", "label": "Центр"},
					{"id": "left", "label": "Слева"},
				},
				LauncherDirectoryViewId: s.LauncherDirectoryViewId,
				DirectoryViewOptions: []map[string]string{
					{"id": "current", "label": "Текущая"},
					{"id": "minecraft", "label": ".minecraft"},
				},
				JavaModeHint:           s.GetJavaModeHint(),
				AutoMemoryHint:         autoMemHint,
				AutoMinimizeHint:       autoMinimizeHint,
				RestoreHint:            "Лаунчер восстановится после завершения игры.",
				JvmArgsHint:            "Дополнительные параметры запуска виртуальной машины Java.",
				MinecraftLanguageCode:  s.LanguageCode,
				DisplayedGameDirectory: platform.GetMinecraftDir(),
				LanguageOptions: []map[string]string{
					{"id": "auto", "label": "Авто"},
					{"id": "ru_ru", "label": "Русский"},
					{"id": "en_us", "label": "English"},
				},
			},
			Skin: models.SkinSnapshot{
				CurrentSkinUrl:     skinURL,
				SelectedSkinUrl:    skinURL,
				SelectedSkinIsSlim: s.isSlimLocked(),
				ModelPreferenceId:  s.SkinModel,
				SelectedSkinLabel:  skinLabel,
				CloudSyncStatus:    s.SkinCloudSyncStatus,
			},
			Background: models.BackgroundSnapshot{
				CurrentBgUrl:         s.CurrentBgUrl,
				AppliedBackgroundUrl: s.CurrentBgUrl,
				Items:                s.buildBackgroundItemsLocked(),
			},
			Mods: models.ModsSnapshot{
				Provider:           s.ModProvider,
				Items:              s.getDecoratedModItemsLocked(s.ScanInstalledFiles()),
				SearchQuery:        s.SearchQuery,
				SelectedCategory:   s.SelectedCategory,
				IsCatalogLoading:   s.IsCatalogLoading,
				CatalogSummary:     "Популярные модификации для Minecraft",
				InstalledFileNames: s.ScanInstalledFiles(),
			},
			Friends: models.FriendsSnapshot{
				ProfileAvatarUrl:         s.AvatarUrl,
				ProfileAvatarPlaceholder: s.buildAvatarPlaceholder(),
				ProfileNickname:          s.Nickname,
				ProfileType:              profileTypeLabel,
				CanManage:                s.HasAccount && s.AccountType == "vesper",
				FriendNicknameInput:      s.FriendNicknameInput,
				VesperNetStatus:          vesperNetStatus,
				StatusError:              s.FriendsError,
				Friends:                  s.Friends,
				IncomingRequests:         s.FriendRequests,
			},
		},
	}
}

func (s *LauncherState) buildAvatarPlaceholder() string {
	nickTrim := strings.TrimSpace(s.Nickname)
	if len(nickTrim) >= 2 {
		return strings.ToUpper(nickTrim[:2])
	} else if len(nickTrim) == 1 {
		return strings.ToUpper(nickTrim)
	}
	return "AV"
}

func (s *LauncherState) SetSection(section string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ActiveSection = section
}

func (s *LauncherState) SetAccountFormMode(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if mode == "register" {
		s.AccountFormMode = "register"
	} else {
		s.AccountFormMode = "login"
	}
	s.AccountError = ""
}

func (s *LauncherState) SetAccountFeedback(errMsg, infoMsg string, submitting bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.AccountError = errMsg
	s.AccountMessage = infoMsg
	s.AccountSubmitting = submitting
}

func (s *LauncherState) SetMicrosoftDeviceInfo(code, verifyUri string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.MicrosoftDeviceCode = code
	s.MicrosoftVerifyUri = verifyUri
}

func (s *LauncherState) SetSelectedVersion(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.SelectedVersion = key
	s.Save()
}

func (s *LauncherState) addRecentUsernameLocked(nick string) {
	nick = strings.TrimSpace(nick)
	if nick == "" || nick == "Steve" {
		return
	}
	out := []string{nick}
	for _, existing := range s.RecentUsernames {
		if !strings.EqualFold(strings.TrimSpace(existing), nick) {
			out = append(out, existing)
		}
		if len(out) >= 5 {
			break
		}
	}
	s.RecentUsernames = out
}

func (s *LauncherState) SetNickname(nick string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	trimmed := strings.TrimSpace(nick)
	s.Nickname = trimmed
	if trimmed != "" {
		s.addRecentUsernameLocked(trimmed)
	}
	s.Save()
}

func (s *LauncherState) SetStatus(status, progress string, percent float64, indeterminate bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.StatusText = status
	s.ProgressText = progress
	s.ProgressPercent = percent
	s.IsIndeterminate = indeterminate
}

func (s *LauncherState) SetStartupProgress(phase, msg, detail string, percent float64, indeterminate bool, progressText string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if phase == "" {
		phase = "ready"
	}
	s.StartupPhase = phase
	s.StartupMessage = msg
	s.StartupDetail = detail
	s.StartupProgress = percent
	s.StartupIndeterminate = indeterminate
	s.StartupProgressText = progressText
}

func (s *LauncherState) SetBusy(busy bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.IsBusy = busy
}

func (s *LauncherState) SetGameRunning(running bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.IsGameRunning = running
	if running {
		s.StatusText = "Игра запущена"
	} else {
		s.StatusText = "Готов к запуску"
	}
}

func (s *LauncherState) SetBackground(bgUrl string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.CurrentBgUrl = bgUrl
	s.Save()
}

func (s *LauncherState) SetSkin(urlOrDataURI, localPath, label string, detectedSlim bool, syncStatus string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if urlOrDataURI != "" {
		s.CurrentSkinUrl = urlOrDataURI
	} else {
		s.CurrentSkinUrl = "/assets/steve.png"
	}
	s.CurrentSkinPath = localPath
	s.DetectedSkinIsSlim = detectedSlim
	if label != "" {
		s.SkinLabel = label
	}
	s.SkinCloudSyncStatus = syncStatus
	s.Save()
}

func (s *LauncherState) SetSkinModel(model string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "slim":
		s.SkinModel = "slim"
	case "classic":
		s.SkinModel = "classic"
	default:
		s.SkinModel = "auto"
	}
	s.Save()
}

func (s *LauncherState) GetSkinLaunchInfo() (skinPath string, skinURL string, isSlim bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.CurrentSkinPath, s.CurrentSkinUrl, s.isSlimLocked()
}

func (s *LauncherState) SetFriendNicknameInput(v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.FriendNicknameInput = v
}

func (s *LauncherState) SetFriendsError(errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.FriendsError = errMsg
}

func (s *LauncherState) SetNews(news []models.NewsItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.News = news
}

func (s *LauncherState) SetToggle(field string, val bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch field {
	case "autoCloseOnLaunch":
		s.AutoClose = val
	case "autoMinimizeOnLaunch":
		s.AutoMinimizeOnLaunch = val
	case "restoreLauncherAfterGameExit":
		s.RestoreAfterGameExit = val
	case "autoOptimizeMemory":
		s.AutoOptimizeMemory = val
	case "clickSoundEnabled":
		s.ClickSoundEnabled = val
	case "showJvmArgs":
		s.ShowJvmArgs = val
	case "showSnapshotVersions":
		s.ShowSnapshotVersions = val
	case "showBetaVersions":
		s.ShowBetaVersions = val
	case "showAlphaVersions":
		s.ShowAlphaVersions = val
	}
	s.Save()
}

func (s *LauncherState) GetVersionFilters() (showSnapshot, showBeta, showAlpha bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ShowSnapshotVersions, s.ShowBetaVersions, s.ShowAlphaVersions
}

func (s *LauncherState) EffectiveMemoryMb() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolveEffectiveMemoryLocked()
}

type serializedState struct {
	Nickname                string            `json:"nickname"`
	RecentUsernames         []string          `json:"recentUsernames,omitempty"`
	AvatarUrl               string            `json:"avatarUrl,omitempty"`
	SelectedVersion         string            `json:"selectedVersion"`
	JavaMemoryMb            int               `json:"javaMemoryMb"`
	JavaPath                string            `json:"javaPath"`
	JvmArgs                 string            `json:"jvmArgs"`
	ShowJvmArgs             *bool             `json:"showJvmArgs,omitempty"`
	AutoOptimizeMemory      bool              `json:"autoOptimizeMemory,omitempty"`
	AutoMinimizeOnLaunch    *bool             `json:"autoMinimizeOnLaunch,omitempty"`
	AutoClose               bool              `json:"autoCloseOnLaunch,omitempty"`
	RestoreAfterGameExit    *bool             `json:"restoreLauncherAfterGameExit,omitempty"`
	ClickSoundEnabled       *bool             `json:"clickSoundEnabled,omitempty"`
	ShowSnapshotVersions    bool              `json:"showSnapshotVersions,omitempty"`
	ShowBetaVersions        bool              `json:"showBetaVersions,omitempty"`
	ShowAlphaVersions       bool              `json:"showAlphaVersions,omitempty"`
	LanguageCode            string            `json:"languageCode"`
	CurrentBgUrl            string            `json:"currentBgUrl"`
	CurrentSkinUrl          string            `json:"currentSkinUrl,omitempty"`
	CurrentSkinPath         string            `json:"currentSkinPath,omitempty"`
	SkinModel               string            `json:"skinModel,omitempty"`
	DetectedSkinIsSlim      bool              `json:"detectedSkinIsSlim,omitempty"`
	SkinLabel               string            `json:"skinLabel,omitempty"`
	LoginFormPlacementId    string            `json:"loginFormPlacementId"`
	LauncherDirectoryViewId string            `json:"launcherDirectoryViewId"`
	JavaRuntimeMode         string            `json:"javaRuntimeMode"`
	WindowWidth             int               `json:"windowWidth"`
	WindowHeight            int               `json:"windowHeight"`
	InstalledProjects       map[string]string `json:"installedProjects,omitempty"`
}

func (s *LauncherState) Save() {
	configDir := platform.GetVesperConfigDir()
	_ = os.MkdirAll(configDir, 0755)
	filePath := filepath.Join(configDir, "launcher-state.json")

	showJvm := s.ShowJvmArgs
	autoMin := s.AutoMinimizeOnLaunch
	restore := s.RestoreAfterGameExit
	sound := s.ClickSoundEnabled

	data := serializedState{
		Nickname:                s.Nickname,
		RecentUsernames:         s.RecentUsernames,
		AvatarUrl:               s.AvatarUrl,
		SelectedVersion:         s.SelectedVersion,
		JavaMemoryMb:            s.JavaMemoryMb,
		JavaPath:                s.JavaPath,
		JvmArgs:                 s.JvmArgs,
		ShowJvmArgs:             &showJvm,
		AutoOptimizeMemory:      s.AutoOptimizeMemory,
		AutoMinimizeOnLaunch:    &autoMin,
		AutoClose:               s.AutoClose,
		RestoreAfterGameExit:    &restore,
		ClickSoundEnabled:       &sound,
		ShowSnapshotVersions:    s.ShowSnapshotVersions,
		ShowBetaVersions:        s.ShowBetaVersions,
		ShowAlphaVersions:       s.ShowAlphaVersions,
		LanguageCode:            s.LanguageCode,
		CurrentBgUrl:            s.CurrentBgUrl,
		CurrentSkinUrl:          s.CurrentSkinUrl,
		CurrentSkinPath:         s.CurrentSkinPath,
		SkinModel:               s.SkinModel,
		DetectedSkinIsSlim:      s.DetectedSkinIsSlim,
		SkinLabel:               s.SkinLabel,
		LoginFormPlacementId:    s.LoginFormPlacementId,
		LauncherDirectoryViewId: s.LauncherDirectoryViewId,
		JavaRuntimeMode:         s.JavaRuntimeMode,
		WindowWidth:             s.WindowWidth,
		WindowHeight:            s.WindowHeight,
		InstalledProjects:       s.InstalledProjects,
	}

	b, err := json.MarshalIndent(data, "", "  ")
	if err == nil {
		_ = os.WriteFile(filePath, b, 0644)
	}
}

func filePathToDataURI(path string) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return ""
	}
	ct := http.DetectContentType(b)
	if !strings.HasPrefix(ct, "image/") {
		ct = "image/png"
	}
	return "data:" + ct + ";base64," + base64.StdEncoding.EncodeToString(b)
}

func (s *LauncherState) Load() {
	configDir := platform.GetVesperConfigDir()
	filePath := filepath.Join(configDir, "launcher-state.json")

	raw, err := os.ReadFile(filePath)
	if err != nil {
		return
	}

	var data serializedState
	if err := json.Unmarshal(raw, &data); err == nil {
		if data.Nickname != "" && data.Nickname != "Steve" {
			s.Nickname = data.Nickname
		}
		if len(data.RecentUsernames) > 0 {
			s.RecentUsernames = data.RecentUsernames
		}
		if data.AvatarUrl != "" {
			if strings.HasPrefix(data.AvatarUrl, "http") || strings.HasPrefix(data.AvatarUrl, "data:") || strings.HasPrefix(data.AvatarUrl, "/assets/") {
				s.AvatarUrl = data.AvatarUrl
			} else if dataURI := filePathToDataURI(data.AvatarUrl); dataURI != "" {
				s.AvatarUrl = dataURI
			}
		}
		if data.SelectedVersion != "" {
			s.SelectedVersion = data.SelectedVersion
		}
		if data.JavaMemoryMb > 0 {
			s.JavaMemoryMb = data.JavaMemoryMb
		}
		if data.JavaPath != "" {
			s.JavaPath = data.JavaPath
		}
		if data.JvmArgs != "" {
			s.JvmArgs = data.JvmArgs
		}
		if data.ShowJvmArgs != nil {
			s.ShowJvmArgs = *data.ShowJvmArgs
		}
		s.AutoOptimizeMemory = data.AutoOptimizeMemory
		if data.AutoMinimizeOnLaunch != nil {
			s.AutoMinimizeOnLaunch = *data.AutoMinimizeOnLaunch
		}
		s.AutoClose = data.AutoClose
		if data.RestoreAfterGameExit != nil {
			s.RestoreAfterGameExit = *data.RestoreAfterGameExit
		}
		if data.ClickSoundEnabled != nil {
			s.ClickSoundEnabled = *data.ClickSoundEnabled
		}
		s.ShowSnapshotVersions = data.ShowSnapshotVersions
		s.ShowBetaVersions = data.ShowBetaVersions
		s.ShowAlphaVersions = data.ShowAlphaVersions
		if data.LanguageCode != "" {
			s.LanguageCode = data.LanguageCode
		}
		if data.CurrentBgUrl != "" {
			s.CurrentBgUrl = data.CurrentBgUrl
		}
		if data.CurrentSkinPath != "" {
			if _, errStat := os.Stat(data.CurrentSkinPath); errStat == nil {
				s.CurrentSkinPath = data.CurrentSkinPath
			}
		}
		if data.CurrentSkinUrl != "" {
			if strings.HasPrefix(data.CurrentSkinUrl, "http") || strings.HasPrefix(data.CurrentSkinUrl, "data:") || strings.HasPrefix(data.CurrentSkinUrl, "/assets/") {
				s.CurrentSkinUrl = data.CurrentSkinUrl
			} else if dataURI := filePathToDataURI(data.CurrentSkinUrl); dataURI != "" {
				s.CurrentSkinUrl = dataURI
			}
		}
		if data.SkinModel != "" {
			s.SkinModel = data.SkinModel
		}
		s.DetectedSkinIsSlim = data.DetectedSkinIsSlim
		if data.SkinLabel != "" {
			s.SkinLabel = data.SkinLabel
		}
		if data.LoginFormPlacementId != "" {
			s.LoginFormPlacementId = data.LoginFormPlacementId
		}
		if data.LauncherDirectoryViewId != "" {
			s.LauncherDirectoryViewId = data.LauncherDirectoryViewId
		}
		if data.JavaRuntimeMode != "" {
			s.JavaRuntimeMode = data.JavaRuntimeMode
		}
		if data.WindowWidth == 1405 && data.WindowHeight == 840 {
			s.WindowWidth = DefaultWindowWidth
			s.WindowHeight = DefaultWindowHeight
		} else {
			if data.WindowWidth >= MinWindowWidth && data.WindowWidth <= MaxWindowWidth {
				s.WindowWidth = data.WindowWidth
			} else {
				s.WindowWidth = DefaultWindowWidth
			}
			if data.WindowHeight >= MinWindowHeight && data.WindowHeight <= MaxWindowHeight {
				s.WindowHeight = data.WindowHeight
			} else {
				s.WindowHeight = DefaultWindowHeight
			}
		}
		if data.InstalledProjects != nil {
			s.InstalledProjects = data.InstalledProjects
		}
	}
}

func (s *LauncherState) ScanInstalledFiles() []string {
	mcDir := platform.GetMinecraftDir()
	dirs := []string{
		filepath.Join(mcDir, "mods"),
		filepath.Join(mcDir, "resourcepacks"),
		filepath.Join(mcDir, "shaderpacks"),
		filepath.Join(mcDir, "modpacks"),
	}

	seen := make(map[string]bool)
	var files []string

	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				name := e.Name()
				if !seen[name] {
					seen[name] = true
					files = append(files, name)
				}
			}
		}
	}
	return files
}

func scanInstalledModFiles(selectedVersion string) []models.InstalledModFile {
	return scanInstalledContentFiles(selectedVersion, "mods", []string{".jar"}, false)
}

func scanInstalledContentFiles(selectedVersion, subDir string, exts []string, allowDirs bool) []models.InstalledModFile {
	mcDir := platform.GetMinecraftDir()
	targetDir := filepath.Join(mcDir, subDir)
	if strings.HasPrefix(selectedVersion, "custom:") {
		fileName := filepath.Base(strings.TrimPrefix(selectedVersion, "custom:"))
		slug := strings.TrimSuffix(strings.TrimPrefix(fileName, "custom-"), ".json")
		if slug != "" && slug != "." {
			targetDir = filepath.Join(mcDir, "instances", slug, subDir)
		}
	}
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return nil
	}
	var out []models.InstalledModFile
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		lower := strings.ToLower(name)
		if e.IsDir() {
			if !allowDirs {
				continue
			}
			if strings.HasSuffix(lower, ".disabled") {
				out = append(out, models.InstalledModFile{FileName: name, Enabled: false})
			} else {
				out = append(out, models.InstalledModFile{FileName: name, Enabled: true})
			}
			continue
		}
		for _, ext := range exts {
			if strings.HasSuffix(lower, ext) {
				out = append(out, models.InstalledModFile{FileName: name, Enabled: true})
				break
			} else if strings.HasSuffix(lower, ext+".disabled") {
				out = append(out, models.InstalledModFile{FileName: name, Enabled: false})
				break
			}
		}
	}
	return out
}

func (s *LauncherState) getDecoratedModItemsLocked(installedFiles []string) []models.ModItem {
	lowerFiles := make([]string, len(installedFiles))
	for i, f := range installedFiles {
		lowerFiles[i] = strings.ToLower(f)
	}

	result := make([]models.ModItem, len(s.ModItems))
	for i, it := range s.ModItems {
		itemCopy := it
		isInstalled := false

		if s.InstalledProjects != nil {
			if f, ok := s.InstalledProjects[it.ProjectId]; ok && f != "" {
				isInstalled = true
			}
		}

		if !isInstalled && it.ProjectId != "" {
			pidLower := strings.ToLower(it.ProjectId)
			cleanPid := strings.TrimPrefix(pidLower, "cf-")
			for _, f := range lowerFiles {
				if strings.Contains(f, cleanPid) {
					isInstalled = true
					break
				}
			}
		}

		itemCopy.IsInstalled = isInstalled
		if isInstalled {
			itemCopy.ActionText = "Удалить"
		} else {
			itemCopy.ActionText = "Установить"
		}
		result[i] = itemCopy
	}
	return result
}

func (s *LauncherState) SetProjectInstalled(projectId, filename string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.InstalledProjects == nil {
		s.InstalledProjects = make(map[string]string)
	}
	s.InstalledProjects[projectId] = filename
	s.Save()
}

func (s *LauncherState) RemoveProjectInstalled(projectId string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.InstalledProjects != nil {
		delete(s.InstalledProjects, projectId)
	}
	s.Save()
}

func (s *LauncherState) IsProjectInstalled(projectId string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.InstalledProjects == nil {
		return false
	}
	_, ok := s.InstalledProjects[projectId]
	return ok
}

func (s *LauncherState) GetInstalledProjectFile(projectId string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.InstalledProjects == nil {
		return ""
	}
	return s.InstalledProjects[projectId]
}

func (s *LauncherState) SetVersionCatalog(versions []models.VersionOption) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Versions = versions
}

func (s *LauncherState) SetMods(items []models.ModItem, query, category, provider string, loading bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ModItems = items
	s.SearchQuery = query
	s.SelectedCategory = category
	if provider != "" {
		s.ModProvider = provider
	}
	s.IsCatalogLoading = loading
}

func (s *LauncherState) AppendMods(more []models.ModItem) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := make(map[string]bool, len(s.ModItems))
	for _, it := range s.ModItems {
		seen[it.ProjectId] = true
	}
	for _, it := range more {
		if it.ProjectId != "" && !seen[it.ProjectId] {
			seen[it.ProjectId] = true
			s.ModItems = append(s.ModItems, it)
		}
	}
	return len(s.ModItems)
}

func (s *LauncherState) SetFriends(friends []models.FriendEntry, requests []models.FriendRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Friends = friends
	s.FriendRequests = requests
}

func (s *LauncherState) SetUpdates(up models.UpdatesSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Updates = up
}

func (s *LauncherState) SetAuth(hasAuth bool, accountType, nick, avatar string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.HasAccount = hasAuth
	s.AccountType = accountType
	if nick != "" {
		s.Nickname = nick
		s.addRecentUsernameLocked(nick)
	} else if !hasAuth && accountType == "offline" && nick == "" {
		s.Nickname = ""
	}
	if avatar != "" || !hasAuth {
		s.AvatarUrl = avatar
	}
	s.Save()
}

func (s *LauncherState) GetJavaModeHint() string {
	switch s.JavaRuntimeMode {
	case "auto":
		return "Автоматический выбор подходящей версии Java (Java 8 / 17 / 21) под версию игры."
	case "system":
		return "Использовать системную Java по умолчанию из PATH."
	case "custom":
		return "Использовать указанный вручную путь к исполняемому файлу Java."
	default:
		return "Лаунчер использует системную или указанную Java для запуска Minecraft."
	}
}
