package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSemVerComparison(t *testing.T) {
	tests := []struct {
		a    string
		b    string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.0.0", "1.0.1", -1},
		{"1.1.0", "1.0.99", 1},
		{"2.0.0", "1.99.99", 1},
		{"1.0.65", "1.0.65-beta.46", 1},
		{"1.0.65-beta.47", "1.0.65-beta.46", 1},
		{"v1.0.65-beta.46", "1.0.65-beta.46", 0},
		{"1.0.66", "1.0.65", 1},
	}

	for _, tt := range tests {
		got := IsNewer(tt.a, tt.b)
		expectedNewer := tt.want > 0
		if got != expectedNewer {
			t.Errorf("IsNewer(%q, %q) = %v; want %v", tt.a, tt.b, got, expectedNewer)
		}
	}
}

func TestClientCheckUpdate(t *testing.T) {
	manifest := UpdateManifest{
		SchemaVersion: "1.0",
		Latest: ReleaseInfo{
			Version:     "1.0.66",
			Tag:         "v1.0.66",
			ReleaseDate: time.Now(),
			Title:       "Vesper 1.0.66 Update",
			Changelog:   "- Migrated to Go\n- Full cross-platform support",
			Assets: map[PlatformKey]Asset{
				PlatformLinuxAmd64: {
					Name:   "VesperLauncher-linux-amd64.tar.gz",
					URL:    "http://example.com/download/linux",
					SHA256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
					Size:   1024,
					Kind:   "portable",
				},
			},
		},
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(manifest)
	}))
	defer ts.Close()

	client := NewClient(ts.URL)
	res, err := client.CheckUpdate(context.Background(), "1.0.65")
	if err != nil {
		t.Fatalf("CheckUpdate failed: %v", err)
	}

	if !res.UpdateAvailable {
		t.Errorf("Expected update to be available")
	}
	if res.LatestVersion != "1.0.66" {
		t.Errorf("Expected latest version 1.0.66, got %s", res.LatestVersion)
	}

	// Now check when already on latest
	res2, err := client.CheckUpdate(context.Background(), "1.0.66")
	if err != nil {
		t.Fatalf("CheckUpdate failed: %v", err)
	}
	if res2.UpdateAvailable {
		t.Errorf("Expected update to NOT be available when on latest")
	}
}

func TestApplyBinaryUpdate(t *testing.T) {
	dir := t.TempDir()
	targetExe := filepath.Join(dir, "VesperLauncher")
	if err := os.WriteFile(targetExe, []byte("old-binary-v1.0.67"), 0755); err != nil {
		t.Fatalf("write targetExe: %v", err)
	}

	newBin := filepath.Join(dir, "VesperLauncher-new")
	if err := os.WriteFile(newBin, []byte("new-binary-v1.0.68"), 0644); err != nil {
		t.Fatalf("write newBin: %v", err)
	}

	if err := ApplyBinaryUpdate(newBin, targetExe); err != nil {
		t.Fatalf("ApplyBinaryUpdate failed: %v", err)
	}

	got, err := os.ReadFile(targetExe)
	if err != nil {
		t.Fatalf("read updated targetExe: %v", err)
	}
	if string(got) != "new-binary-v1.0.68" {
		t.Fatalf("expected updated contents, got %q", string(got))
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(targetExe)
		if err != nil {
			t.Fatalf("stat updated targetExe: %v", err)
		}
		if info.Mode().Perm()&0111 == 0 {
			t.Fatalf("expected executable permission bit on %s, got %o", targetExe, info.Mode().Perm())
		}
	}

	// Missing replacement binary should fail cleanly without corrupting targetExe.
	if err := ApplyBinaryUpdate(filepath.Join(dir, "does-not-exist"), targetExe); err == nil {
		t.Fatalf("expected error when newBinary does not exist")
	}
	stillGood, err := os.ReadFile(targetExe)
	if err != nil || string(stillGood) != "new-binary-v1.0.68" {
		t.Fatalf("targetExe unexpectedly altered after failed update: %v %q", err, string(stillGood))
	}
}

func TestPlatformKeyForAllOS(t *testing.T) {
	cases := []struct {
		goos   string
		goarch string
		want   PlatformKey
	}{
		{"linux", "amd64", PlatformLinuxAmd64},
		{"linux", "arm64", PlatformLinuxArm64},
		{"windows", "amd64", PlatformWindowsAmd64},
		{"darwin", "amd64", PlatformDarwinAmd64},
		{"darwin", "arm64", PlatformDarwinArm64},
	}
	for _, tc := range cases {
		if got := PlatformKeyFor(tc.goos, tc.goarch); got != tc.want {
			t.Fatalf("PlatformKeyFor(%q, %q) = %q, want %q", tc.goos, tc.goarch, got, tc.want)
		}
	}
}

func TestCrossPlatformBinaryUpdate(t *testing.T) {
	for _, goos := range []string{"linux", "windows", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			dir := t.TempDir()
			exeName := "VesperLauncher"
			if goos == "windows" {
				exeName = "VesperLauncher.exe"
			}
			targetExe := filepath.Join(dir, exeName)
			if err := os.WriteFile(targetExe, []byte("old-v1"), 0755); err != nil {
				t.Fatalf("write old binary: %v", err)
			}

			stagingDir := filepath.Join(dir, "updates")
			if err := os.MkdirAll(stagingDir, 0755); err != nil {
				t.Fatalf("mkdir staging: %v", err)
			}
			newBin := filepath.Join(stagingDir, exeName)
			if err := os.WriteFile(newBin, []byte("new-v2"), 0644); err != nil {
				t.Fatalf("write new binary: %v", err)
			}

			if err := ApplyBinaryUpdateForOS(goos, newBin, targetExe); err != nil {
				t.Fatalf("ApplyBinaryUpdateForOS(%s) failed: %v", goos, err)
			}

			got, err := os.ReadFile(targetExe)
			if err != nil || string(got) != "new-v2" {
				t.Fatalf("expected updated binary 'new-v2', got %q (err=%v)", string(got), err)
			}

			if goos == "windows" {
				if _, err := os.Stat(targetExe + ".old"); err != nil {
					t.Fatalf("expected .old backup on windows: %v", err)
				}
			}

			// Rollback test when new binary does not exist
			if err := ApplyBinaryUpdateForOS(goos, filepath.Join(dir, "missing"), targetExe); err == nil {
				t.Fatalf("expected error on missing new binary for %s", goos)
			}
			afterFail, err := os.ReadFile(targetExe)
			if err != nil || string(afterFail) != "new-v2" {
				t.Fatalf("expected rollback to preserve 'new-v2', got %q (err=%v)", string(afterFail), err)
			}

			CleanupPreviousUpdateForOS(goos, targetExe)
			if _, err := os.Stat(targetExe + ".old"); !os.IsNotExist(err) {
				t.Fatalf("expected .old file to be cleaned up")
			}
		})
	}
}

func TestCrossPlatformArchiveUpdate(t *testing.T) {
	t.Run("windows-zip", func(t *testing.T) {
		dir := t.TempDir()
		targetExe := filepath.Join(dir, "VesperLauncher.exe")
		if err := os.WriteFile(targetExe, []byte("old-win"), 0755); err != nil {
			t.Fatal(err)
		}

		zipPath := filepath.Join(dir, "vesper-win.zip")
		writeTestZip(t, zipPath, map[string]string{
			"README.txt":         "release notes",
			"VesperLauncher.exe": "new-win-v2",
		})

		if err := ApplyArchiveUpdateForOS("windows", zipPath, targetExe); err != nil {
			t.Fatalf("ApplyArchiveUpdateForOS(windows) failed: %v", err)
		}
		got, err := os.ReadFile(targetExe)
		if err != nil || string(got) != "new-win-v2" {
			t.Fatalf("expected 'new-win-v2', got %q (err=%v)", string(got), err)
		}
		CleanupPreviousUpdateForOS("windows", targetExe)
	})

	t.Run("linux-targz", func(t *testing.T) {
		dir := t.TempDir()
		targetExe := filepath.Join(dir, "VesperLauncher")
		if err := os.WriteFile(targetExe, []byte("old-linux"), 0755); err != nil {
			t.Fatal(err)
		}

		tgzPath := filepath.Join(dir, "vesper-linux.tar.gz")
		writeTestTarGz(t, tgzPath, map[string]string{
			"VesperLauncher": "new-linux-v2",
			"manifest.json":  "{}",
		})

		if err := ApplyArchiveUpdateForOS("linux", tgzPath, targetExe); err != nil {
			t.Fatalf("ApplyArchiveUpdateForOS(linux) failed: %v", err)
		}
		got, err := os.ReadFile(targetExe)
		if err != nil || string(got) != "new-linux-v2" {
			t.Fatalf("expected 'new-linux-v2', got %q (err=%v)", string(got), err)
		}
	})

	t.Run("darwin-app-zip", func(t *testing.T) {
		dir := t.TempDir()
		appDir := filepath.Join(dir, "VesperLauncher.app")
		macOSDir := filepath.Join(appDir, "Contents", "MacOS")
		if err := os.MkdirAll(macOSDir, 0755); err != nil {
			t.Fatal(err)
		}
		targetExe := filepath.Join(macOSDir, "VesperLauncher")
		if err := os.WriteFile(targetExe, []byte("old-mac"), 0755); err != nil {
			t.Fatal(err)
		}

		zipPath := filepath.Join(dir, "vesper-darwin-arm64.zip")
		writeTestZip(t, zipPath, map[string]string{
			"VesperLauncher.app/Contents/Info.plist":           "<plist>2.0</plist>",
			"VesperLauncher.app/Contents/MacOS/VesperLauncher": "new-mac-v2",
		})

		if err := ApplyArchiveUpdateForOS("darwin", zipPath, targetExe); err != nil {
			t.Fatalf("ApplyArchiveUpdateForOS(darwin) failed: %v", err)
		}
		got, err := os.ReadFile(targetExe)
		if err != nil || string(got) != "new-mac-v2" {
			t.Fatalf("expected 'new-mac-v2', got %q (err=%v)", string(got), err)
		}
		plist, err := os.ReadFile(filepath.Join(appDir, "Contents", "Info.plist"))
		if err != nil || string(plist) != "<plist>2.0</plist>" {
			t.Fatalf("expected updated Info.plist, got %q (err=%v)", string(plist), err)
		}

		CleanupPreviousUpdateForOS("darwin", targetExe)
		if _, err := os.Stat(appDir + ".old"); !os.IsNotExist(err) {
			t.Fatalf("expected .app.old to be cleaned up")
		}
	})
}

func TestDownloadFileSHA256Verification(t *testing.T) {
	payload := []byte("vesper-binary-release-payload")
	sum := sha256.Sum256(payload)
	validHex := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	client := NewClient("")
	goodPath := filepath.Join(dir, "good.bin")
	if err := client.DownloadFile(context.Background(), srv.URL, validHex, goodPath, nil); err != nil {
		t.Fatalf("DownloadFile with valid sha256 failed: %v", err)
	}

	badPath := filepath.Join(dir, "bad.bin")
	if err := client.DownloadFile(context.Background(), srv.URL, "deadbeef", badPath, nil); err == nil {
		t.Fatalf("expected checksum mismatch error")
	}
	if _, err := os.Stat(badPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf("expected .part file to be removed on checksum mismatch")
	}
}

func writeTestZip(t *testing.T, zipPath string, files map[string]string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeTestTarGz(t *testing.T, tgzPath string, files map[string]string) {
	t.Helper()
	f, err := os.Create(tgzPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	for name, content := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0755,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
}
