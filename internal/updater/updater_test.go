package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"vesper-launcher/internal/models"
	pkgUpdater "vesper-launcher/pkg/updater"
)

type releaseAssetSpec = struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

func currentPlatformAssetNames() (directName, archiveName string) {
	switch runtime.GOOS {
	case "windows":
		return "VesperLauncher-windows-amd64.exe", "VesperLauncher-windows-amd64.zip"
	case "darwin":
		if runtime.GOARCH == "arm64" {
			return "VesperLauncher-darwin-arm64.dmg", "VesperLauncher-darwin-arm64.zip"
		}
		return "VesperLauncher-darwin-amd64.dmg", "VesperLauncher-darwin-amd64.zip"
	default:
		return "VesperLauncher-linux-amd64", "VesperLauncher-linux-amd64.tar.gz"
	}
}

func TestMatchReleaseAssetPrefersDirectBinaryOverArchive(t *testing.T) {
	directName, archiveName := currentPlatformAssetNames()
	assets := []releaseAssetSpec{
		{Name: "appimagetool-x86_64.AppImage", BrowserDownloadURL: "https://example.com/appimagetool", Size: 50},
		{Name: archiveName, BrowserDownloadURL: "https://example.com/" + archiveName, Size: 100},
		{Name: directName, BrowserDownloadURL: "https://example.com/" + directName, Size: 200},
	}

	gotName, gotURL, gotSize := matchReleaseAsset(assets)
	if gotName != directName || !strings.HasSuffix(gotURL, directName) || gotSize != 200 {
		t.Fatalf("expected direct asset %q (200), got %q (%q, %d)", directName, gotName, gotURL, gotSize)
	}

	// Fallback to archive when direct binary is absent.
	onlyArchive := []releaseAssetSpec{
		{Name: archiveName, BrowserDownloadURL: "https://example.com/" + archiveName, Size: 100},
	}
	gotName, gotURL, gotSize = matchReleaseAsset(onlyArchive)
	if gotName != archiveName || !strings.HasSuffix(gotURL, archiveName) || gotSize != 100 {
		t.Fatalf("expected fallback archive %q (100), got %q (%q, %d)", archiveName, gotName, gotURL, gotSize)
	}
}

func TestIsDirectBinaryAsset(t *testing.T) {
	svc := NewUpdateService("1.0.67")
	cases := []struct {
		name string
		snap models.UpdatesSnapshot
		want bool
	}{
		{"linux-bin", models.UpdatesSnapshot{AssetName: "VesperLauncher-linux-amd64", DownloadUrl: "https://example.com/bin"}, true},
		{"windows-exe", models.UpdatesSnapshot{AssetName: "VesperLauncher-windows-amd64.exe", DownloadUrl: "https://example.com/exe"}, true},
		{"tar-gz", models.UpdatesSnapshot{AssetName: "VesperLauncher-linux-amd64.tar.gz", DownloadUrl: "https://example.com/tgz"}, false},
		{"zip", models.UpdatesSnapshot{AssetName: "VesperLauncher-windows-amd64.zip", DownloadUrl: "https://example.com/zip"}, false},
		{"dmg", models.UpdatesSnapshot{AssetName: "VesperLauncher-darwin.dmg", DownloadUrl: "https://example.com/dmg"}, false},
		{"pkg", models.UpdatesSnapshot{AssetName: "VesperLauncher.pkg", DownloadUrl: "https://example.com/pkg"}, false},
		{"empty-url", models.UpdatesSnapshot{AssetName: "VesperLauncher-linux-amd64", DownloadUrl: ""}, false},
	}
	for _, tc := range cases {
		if got := svc.IsDirectBinaryAsset(tc.snap); got != tc.want {
			t.Errorf("%s: IsDirectBinaryAsset() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCheckUpdateContextFindsDirectReleaseAndHandlesTimeout(t *testing.T) {
	directName, archiveName := currentPlatformAssetNames()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/manifest.json"):
			manifest := pkgUpdater.UpdateManifest{
				SchemaVersion: "1.0",
				Latest: pkgUpdater.ReleaseInfo{
					Version:     "1.0.67",
					Tag:         "v1.0.67",
					ReleaseDate: time.Now(),
					Title:       "Current",
				},
			}
			_ = json.NewEncoder(w).Encode(manifest)
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			rel := githubRelease{
				TagName: "v1.0.68",
				Name:    "Vesper Launcher 1.0.68",
				Body:    "Auto-update preloader",
				HTMLURL: "https://example.com/releases/v1.0.68",
				Assets: []releaseAssetSpec{
					{Name: archiveName, BrowserDownloadURL: "https://example.com/" + archiveName, Size: 111},
					{Name: directName, BrowserDownloadURL: "https://example.com/" + directName, Size: 222},
				},
			}
			_ = json.NewEncoder(w).Encode(rel)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	svc := NewUpdateService("1.0.67")
	svc.config.Enabled = true
	svc.config.SourceUrl = DefaultRepoURL
	svc.githubWebBase = ts.URL
	svc.rawGitHubBase = ts.URL
	svc.githubAPIBase = ts.URL

	snap, err := svc.CheckUpdateContext(context.Background())
	if err != nil {
		t.Fatalf("CheckUpdateContext failed: %v", err)
	}
	if !snap.IsAvailable {
		t.Fatalf("expected IsAvailable=true for 1.0.68 over 1.0.67")
	}
	if snap.Version != "1.0.68" {
		t.Fatalf("expected version 1.0.68, got %q", snap.Version)
	}
	if snap.AssetName != directName || snap.DownloadUrl != "https://example.com/"+directName {
		t.Fatalf("expected direct release asset %q, got %q (%q)", directName, snap.AssetName, snap.DownloadUrl)
	}

	// Expired context should fall back cleanly without panicking or reporting an available update.
	expiredCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	offlineSnap, err := svc.CheckUpdateContext(expiredCtx)
	if err != nil {
		t.Fatalf("expired CheckUpdateContext returned unexpected error: %v", err)
	}
	if offlineSnap.IsAvailable {
		t.Fatalf("expected IsAvailable=false when request context is already expired")
	}
}

func TestMatchReleaseAssetAllPlatforms(t *testing.T) {
	assets := []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	}{
		{Name: "appimagetool-x86_64.AppImage", BrowserDownloadURL: "https://example.com/tool", Size: 10},
		{Name: "VesperLauncher-linux-amd64", BrowserDownloadURL: "https://example.com/linux-amd64", Size: 100},
		{Name: "VesperLauncher-linux-arm64.tar.gz", BrowserDownloadURL: "https://example.com/linux-arm64.tar.gz", Size: 110},
		{Name: "VesperLauncher-windows-amd64.exe", BrowserDownloadURL: "https://example.com/win.exe", Size: 120},
		{Name: "VesperLauncher-darwin-amd64.zip", BrowserDownloadURL: "https://example.com/mac-amd64.zip", Size: 130},
		{Name: "VesperLauncher-darwin-arm64.zip", BrowserDownloadURL: "https://example.com/mac-arm64.zip", Size: 140},
		{Name: "VesperLauncher-darwin-arm64.dmg", BrowserDownloadURL: "https://example.com/mac-arm64.dmg", Size: 150},
	}

	cases := []struct {
		goos   string
		goarch string
		want   string
	}{
		{"linux", "amd64", "VesperLauncher-linux-amd64"},
		{"linux", "arm64", "VesperLauncher-linux-arm64.tar.gz"},
		{"windows", "amd64", "VesperLauncher-windows-amd64.exe"},
		{"darwin", "amd64", "VesperLauncher-darwin-amd64.zip"},
		{"darwin", "arm64", "VesperLauncher-darwin-arm64.zip"},
	}

	for _, tc := range cases {
		name, dl, _ := matchReleaseAssetForOS(tc.goos, tc.goarch, assets)
		if name != tc.want || dl == "" {
			t.Fatalf("matchReleaseAssetForOS(%s, %s) = (%q, %q), want %q", tc.goos, tc.goarch, name, dl, tc.want)
		}
	}
}

func TestCheckUpdatePreservesManifestSHA256(t *testing.T) {
	const wantSHA = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	plat := string(pkgUpdater.CurrentPlatform())

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/wertyy111/Vesper-Launcher/releases/latest/download/manifest.json",
			"/wertyy111/Vesper-Launcher/main/manifest.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"latest": map[string]any{
					"version": "1.0.70",
					"assets": map[string]any{
						plat: map[string]any{
							"name":   "VesperLauncher-update.zip",
							"url":    "https://example.com/VesperLauncher-update.zip",
							"sha256": wantSHA,
							"size":   2048,
						},
					},
				},
			})
		case "/repos/wertyy111/Vesper-Launcher/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v1.0.70",
				"name":     "Vesper 1.0.70",
				"html_url": "https://example.com/releases/v1.0.70",
				"assets":   []any{},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	svc := NewUpdateService("1.0.69")
	svc.config.Enabled = true
	svc.config.SourceUrl = "https://github.com/wertyy111/Vesper-Launcher"
	svc.githubWebBase = ts.URL
	svc.rawGitHubBase = ts.URL
	svc.githubAPIBase = ts.URL

	snap, err := svc.CheckUpdateContext(context.Background())
	if err != nil {
		t.Fatalf("CheckUpdateContext failed: %v", err)
	}
	if !snap.IsAvailable || snap.Sha256 != wantSHA {
		t.Fatalf("expected IsAvailable=true and preserved Sha256=%q, got available=%v sha=%q", wantSHA, snap.IsAvailable, snap.Sha256)
	}
	if !svc.IsAutoUpdatableAsset(*snap) {
		t.Fatalf("expected .zip asset to be auto-updatable")
	}
}

func TestIsAutoUpdatableAsset(t *testing.T) {
	svc := NewUpdateService("1.0.0")
	cases := []struct {
		name string
		want bool
	}{
		{"VesperLauncher-linux-amd64", true},
		{"VesperLauncher-win.exe", true},
		{"VesperLauncher-darwin-arm64.zip", true},
		{"VesperLauncher-linux-amd64.tar.gz", true},
		{"VesperLauncher-darwin.dmg", false},
		{"VesperLauncher.pkg", false},
		{"VesperLauncher.msi", false},
	}
	for _, tc := range cases {
		snap := models.UpdatesSnapshot{AssetName: tc.name, DownloadUrl: "https://example.com/" + tc.name}
		if got := svc.IsAutoUpdatableAsset(snap); got != tc.want {
			t.Fatalf("IsAutoUpdatableAsset(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}
