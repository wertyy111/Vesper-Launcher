package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"vesper-launcher/internal/models"
	"vesper-launcher/internal/netutil"
	"vesper-launcher/internal/platform"
	pkgUpdater "vesper-launcher/pkg/updater"
)

const DefaultRepoURL = "https://github.com/wertyy111/Vesper-Launcher"

type UpdateConfig struct {
	Enabled           bool   `json:"Enabled"`
	CheckOnStartup    bool   `json:"CheckOnStartup"`
	SourceType        string `json:"SourceType"`
	SourceUrl         string `json:"SourceUrl"`
	IncludePrerelease bool   `json:"IncludePrerelease"`
}

type UpdateService struct {
	client         *http.Client
	currentVersion string
	config         UpdateConfig
	cachedNews     []models.NewsItem
}

func NewUpdateService(currentVer string) *UpdateService {
	s := &UpdateService{
		client:         netutil.NewResilientHTTPClient(10 * time.Second),
		currentVersion: currentVer,
	}
	s.loadConfig()
	return s
}

func (s *UpdateService) loadConfig() {
	b, err := os.ReadFile("update-config.json")
	if err == nil {
		_ = json.Unmarshal(b, &s.config)
	}
	if s.config.SourceUrl == "" || strings.Contains(s.config.SourceUrl, "Updates-Vesper") {
		s.config.SourceUrl = DefaultRepoURL
		s.config.Enabled = true
	}
}

func (s *UpdateService) RepoPart() string {
	repoPart := strings.TrimPrefix(s.config.SourceUrl, "https://github.com/")
	repoPart = strings.TrimSuffix(repoPart, "/")
	if repoPart == "" {
		return "wertyy111/Vesper-Launcher"
	}
	return repoPart
}

func (s *UpdateService) ReleasesPageURL() string {
	return "https://github.com/" + s.RepoPart() + "/releases/latest"
}

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	Prerelease  bool   `json:"prerelease"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	} `json:"assets"`
}

func (s *UpdateService) CachedNews() []models.NewsItem {
	return append([]models.NewsItem(nil), s.cachedNews...)
}

// CheckUpdate checks manifest.json and GitHub Releases for updates and news.
func (s *UpdateService) CheckUpdate() (*models.UpdatesSnapshot, error) {
	if !s.config.Enabled {
		return &models.UpdatesSnapshot{
			IsAvailable:    false,
			Version:        s.currentVersion,
			ReleasePageUrl: s.ReleasesPageURL(),
		}, nil
	}

	repoPart := s.RepoPart()
	manifestURLs := []string{
		fmt.Sprintf("https://github.com/%s/releases/latest/download/manifest.json", repoPart),
		fmt.Sprintf("https://raw.githubusercontent.com/%s/main/manifest.json", repoPart),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var manifestSnap *models.UpdatesSnapshot
	for _, mURL := range manifestURLs {
		pkgClient := pkgUpdater.NewClient(mURL)
		manifest, err := pkgClient.FetchManifest(ctx)
		if err != nil || manifest == nil {
			continue
		}
		var newsList []models.NewsItem
		for _, n := range manifest.News {
			pub := ""
			if !n.PublishedAt.IsZero() {
				pub = n.PublishedAt.Format("2006-01-02")
			}
			newsList = append(newsList, models.NewsItem{
				ID:          n.ID,
				Title:       n.Title,
				Summary:     n.Summary,
				ContentUrl:  n.ContentURL,
				PublishedAt: pub,
				Badge:       n.Badge,
			})
		}
		if len(newsList) > 0 {
			s.cachedNews = newsList
		}

		latestVer := strings.TrimPrefix(strings.TrimSpace(manifest.Latest.Version), "v")
		isNewer := pkgUpdater.IsNewer(latestVer, s.currentVersion)
		plat := pkgUpdater.CurrentPlatform()
		asset, hasAsset := manifest.Latest.Assets[plat]
		snap := &models.UpdatesSnapshot{
			IsAvailable:    isNewer,
			Version:        latestVer,
			Title:          manifest.Latest.Title,
			ReleaseNotes:   manifest.Latest.Changelog,
			ReleasePageUrl: s.ReleasesPageURL(),
		}
		if hasAsset && asset.URL != "" {
			snap.DownloadUrl = asset.URL
			snap.AssetName = asset.Name
			snap.Sha256 = asset.SHA256
			snap.DownloadBytes = asset.Size
			snap.FullPackageBytes = asset.Size
		}
		manifestSnap = snap
		if hasAsset && asset.SHA256 != "" {
			break
		}
	}

	// Also check GitHub Releases API to match published assets (especially if manifest has placeholder or older version)
	apiUrl := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repoPart)
	if req, err := http.NewRequestWithContext(ctx, "GET", apiUrl, nil); err == nil {
		req.Header.Set("User-Agent", "VesperLauncher/1.0")
		if resp, err := s.client.Do(req); err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var rel githubRelease
				if json.NewDecoder(resp.Body).Decode(&rel) == nil {
					latestVer := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
					if latestVer != "" && (s.config.IncludePrerelease || !rel.Prerelease) {
						isNewer := isVersionNewer(latestVer, s.currentVersion)
						assetName, assetURL, assetSize := matchReleaseAsset(rel.Assets)
						pageURL := rel.HTMLURL
						if pageURL == "" {
							pageURL = s.ReleasesPageURL()
						}
						// Prefer GitHub Release if its version is >= manifest version and has a real release asset
						if manifestSnap == nil || isVersionNewer(latestVer, manifestSnap.Version) || (latestVer == manifestSnap.Version && assetURL != "") {
							snap := &models.UpdatesSnapshot{
								IsAvailable:      isNewer,
								Version:          latestVer,
								Title:            rel.Name,
								ReleaseNotes:     rel.Body,
								DownloadUrl:      assetURL,
								ReleasePageUrl:   pageURL,
								AssetName:        assetName,
								DownloadBytes:    assetSize,
								FullPackageBytes: assetSize,
							}
							return snap, nil
						}
					}
				}
			}
		}
	}

	if manifestSnap != nil {
		return manifestSnap, nil
	}

	return &models.UpdatesSnapshot{
		IsAvailable:    false,
		Version:        s.currentVersion,
		ReleasePageUrl: s.ReleasesPageURL(),
	}, nil
}

// DownloadAndApplyUpdate downloads a direct platform update binary if available and swaps it atomically.
// Returns (appliedDirectBinary, fallbackOpenURL, error).
func (s *UpdateService) DownloadAndApplyUpdate(snap models.UpdatesSnapshot, progressCb func(percent int)) (bool, string, error) {
	if snap.DownloadUrl == "" {
		page := snap.ReleasePageUrl
		if page == "" {
			page = s.ReleasesPageURL()
		}
		return false, page, nil
	}

	lowerName := strings.ToLower(snap.AssetName)
	isDirectExecutable := !strings.HasSuffix(lowerName, ".zip") &&
		!strings.HasSuffix(lowerName, ".tar.gz") &&
		!strings.HasSuffix(lowerName, ".dmg") &&
		!strings.HasSuffix(lowerName, ".pkg")

	if !isDirectExecutable {
		// For archives/installers (.zip, .tar.gz, .dmg), download to Downloads or open release URL cleanly
		return false, snap.DownloadUrl, nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return false, snap.ReleasePageUrl, err
	}

	updatesDir := filepath.Join(platform.GetVesperConfigDir(), "updates")
	_ = os.MkdirAll(updatesDir, 0755)
	targetFile := filepath.Join(updatesDir, filepath.Base(snap.AssetName))
	if targetFile == updatesDir || filepath.Base(targetFile) == "." {
		targetFile = filepath.Join(updatesDir, "VesperLauncher-update")
	}

	client := pkgUpdater.NewClient("")
	expectedHash := snap.Sha256
	// Ignore placeholder hashes from template manifests
	if strings.HasSuffix(expectedHash, "000000000000000000000000000000000000") {
		expectedHash = ""
	}

	err = client.DownloadFile(context.Background(), snap.DownloadUrl, expectedHash, targetFile, func(downloaded, total int64) {
		if progressCb != nil && total > 0 {
			pct := int(float64(downloaded) * 100 / float64(total))
			if pct > 100 {
				pct = 100
			}
			progressCb(pct)
		}
	})
	if err != nil {
		return false, snap.ReleasePageUrl, err
	}

	if err := pkgUpdater.ApplyBinaryUpdate(targetFile, exePath); err != nil {
		return false, targetFile, err
	}
	return true, "", nil
}

func matchReleaseAsset(assets []struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}) (name, dlURL string, size int64) {
	for _, a := range assets {
		low := strings.ToLower(a.Name)
		switch runtime.GOOS {
		case "windows":
			if strings.Contains(low, "win") || strings.HasSuffix(low, ".exe") || strings.HasSuffix(low, "windows-amd64.zip") {
				return a.Name, a.BrowserDownloadURL, a.Size
			}
		case "darwin":
			if runtime.GOARCH == "arm64" && (strings.Contains(low, "darwin-arm64") || strings.Contains(low, "arm64.dmg")) {
				return a.Name, a.BrowserDownloadURL, a.Size
			}
			if runtime.GOARCH == "amd64" && (strings.Contains(low, "darwin-amd64") || strings.Contains(low, "x64.dmg")) {
				return a.Name, a.BrowserDownloadURL, a.Size
			}
			if strings.Contains(low, "darwin") || strings.HasSuffix(low, ".dmg") {
				return a.Name, a.BrowserDownloadURL, a.Size
			}
		default:
			if strings.Contains(low, "linux") || strings.HasSuffix(low, ".appimage") {
				if !strings.Contains(low, "appimagetool") {
					return a.Name, a.BrowserDownloadURL, a.Size
				}
			}
		}
	}
	return "", "", 0
}

func isVersionNewer(latest, current string) bool {
	latest = strings.TrimSpace(strings.TrimPrefix(latest, "v"))
	current = strings.TrimSpace(strings.TrimPrefix(current, "v"))
	if latest == "" || current == "" {
		return false
	}
	if latest == current {
		return false
	}

	lParts := strings.Split(strings.Split(latest, "-")[0], ".")
	cParts := strings.Split(strings.Split(current, "-")[0], ".")

	for i := 0; i < len(lParts) && i < len(cParts); i++ {
		lNum, err1 := strconv.Atoi(lParts[i])
		cNum, err2 := strconv.Atoi(cParts[i])
		if err1 == nil && err2 == nil {
			if lNum > cNum {
				return true
			}
			if lNum < cNum {
				return false
			}
		}
	}

	return len(lParts) > len(cParts)
}
