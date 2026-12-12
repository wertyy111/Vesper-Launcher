package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Client handles checking, downloading, and applying Vesper updates.
type Client struct {
	httpClient *http.Client
	sourceURL  string
	userAgent  string
}

// NewClient creates an updater client.
func NewClient(sourceURL string) *Client {
	if sourceURL == "" {
		sourceURL = "https://raw.githubusercontent.com/wertyy111/Vesper-Launcher/main/manifest.json"
	}
	return &Client{
		httpClient: &http.Client{Timeout: 3 * time.Minute},
		sourceURL:  sourceURL,
		userAgent:  "VesperLauncher-GoUpdater/2.0",
	}
}

// CurrentPlatform returns the current platform key.
func CurrentPlatform() PlatformKey {
	return PlatformKeyFor(runtime.GOOS, runtime.GOARCH)
}

// PlatformKeyFor returns the update platform key for an arbitrary OS and architecture.
func PlatformKeyFor(goos, goarch string) PlatformKey {
	switch strings.ToLower(strings.TrimSpace(goos)) {
	case "windows":
		return PlatformWindowsAmd64
	case "darwin":
		if strings.EqualFold(goarch, "arm64") {
			return PlatformDarwinArm64
		}
		return PlatformDarwinAmd64
	default:
		if strings.EqualFold(goarch, "arm64") {
			return PlatformLinuxArm64
		}
		return PlatformLinuxAmd64
	}
}

// FetchManifest retrieves the update manifest from the configured source.
func (c *Client) FetchManifest(ctx context.Context) (*UpdateManifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.sourceURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch manifest: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bad status from update server: %s", resp.Status)
	}

	var manifest UpdateManifest
	if err := json.NewDecoder(resp.Body).Decode(&manifest); err != nil {
		return nil, fmt.Errorf("decode manifest: %w", err)
	}

	return &manifest, nil
}

// CheckUpdate checks if a new version is available for currentVersion on current platform.
func (c *Client) CheckUpdate(ctx context.Context, currentVersion string) (*CheckUpdateResult, error) {
	manifest, err := c.FetchManifest(ctx)
	if err != nil {
		return nil, err
	}

	latest := manifest.Latest
	isAvail := IsNewer(latest.Version, currentVersion)
	platform := CurrentPlatform()
	asset, hasAsset := latest.Assets[platform]

	result := &CheckUpdateResult{
		UpdateAvailable: isAvail,
		CurrentVersion:  currentVersion,
		LatestVersion:   latest.Version,
		Release:         &latest,
		Mandatory:       latest.Mandatory,
	}

	if hasAsset {
		result.Asset = &asset
	}

	return result, nil
}

// DownloadProgressCallback reports download progress.
type DownloadProgressCallback func(downloadedBytes, totalBytes int64)

// DownloadFile downloads an asset to targetPath with checksum validation and progress reporting.
func (c *Client) DownloadFile(ctx context.Context, url string, expectedSha256 string, targetPath string, progressCb DownloadProgressCallback) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("create download request: %w", err)
	}
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("execute download: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download server returned: %s", resp.Status)
	}

	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return err
	}

	partPath := targetPath + ".part"
	file, err := os.Create(partPath)
	if err != nil {
		return fmt.Errorf("create part file: %w", err)
	}
	defer file.Close()

	hasher := sha256.New()
	totalBytes := resp.ContentLength
	var downloaded int64

	buf := make([]byte, 32*1024)
	for {
		select {
		case <-ctx.Done():
			_ = os.Remove(partPath)
			return ctx.Err()
		default:
		}

		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := file.Write(buf[:n]); werr != nil {
				_ = os.Remove(partPath)
				return werr
			}
			hasher.Write(buf[:n])
			downloaded += int64(n)
			if progressCb != nil {
				progressCb(downloaded, totalBytes)
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			_ = os.Remove(partPath)
			return readErr
		}
	}

	_ = file.Close()

	if expectedSha256 != "" {
		calculated := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(calculated, strings.TrimSpace(expectedSha256)) {
			_ = os.Remove(partPath)
			return fmt.Errorf("checksum mismatch: expected %s, got %s", expectedSha256, calculated)
		}
	}

	if err := os.Rename(partPath, targetPath); err != nil {
		// On Windows rename over existing fails, remove first
		_ = os.Remove(targetPath)
		if err := os.Rename(partPath, targetPath); err != nil {
			return fmt.Errorf("commit download file: %w", err)
		}
	}

	// Ensure executable permissions on Unix
	if runtime.GOOS != "windows" {
		_ = os.Chmod(targetPath, 0755)
	}

	return nil
}

// ApplyBinaryUpdate replaces targetExecutable with newBinary.
func ApplyBinaryUpdate(newBinary string, targetExecutable string) error {
	return ApplyBinaryUpdateForOS(runtime.GOOS, newBinary, targetExecutable)
}

// ApplyBinaryUpdateForOS replaces targetExecutable with newBinary using the strategy for goos.
func ApplyBinaryUpdateForOS(goos, newBinary, targetExecutable string) error {
	if strings.EqualFold(goos, "windows") {
		// On Windows running files cannot be replaced directly, rename old to .old first
		oldPath := targetExecutable + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(targetExecutable, oldPath); err != nil {
			return fmt.Errorf("rename running binary: %w", err)
		}
		if err := moveOrCopyFile(newBinary, targetExecutable); err != nil {
			// Rollback
			_ = os.Rename(oldPath, targetExecutable)
			return fmt.Errorf("place new binary: %w", err)
		}
		return nil
	}

	// On Linux / macOS, atomic rename works on same FS; copy+rename handles cross-device swaps (EXDEV).
	if err := os.Chmod(newBinary, 0755); err != nil {
		return err
	}
	if err := moveOrCopyFile(newBinary, targetExecutable); err != nil {
		return fmt.Errorf("atomic binary swap: %w", err)
	}
	return nil
}

// CleanupPreviousUpdate removes leftover .old / .new files from a previous update.
func CleanupPreviousUpdate(targetExecutable string) {
	CleanupPreviousUpdateForOS(runtime.GOOS, targetExecutable)
}

// CleanupPreviousUpdateForOS removes leftover .old / .new artifacts for the specified OS.
func CleanupPreviousUpdateForOS(goos, targetExecutable string) {
	if targetExecutable == "" {
		return
	}
	_ = os.Remove(targetExecutable + ".old")
	_ = os.Remove(targetExecutable + ".new")
	if strings.EqualFold(goos, "darwin") {
		if appRoot := resolveMacAppRoot(targetExecutable); appRoot != "" {
			_ = os.RemoveAll(appRoot + ".old")
		}
	}
}

func resolveMacAppRoot(exePath string) string {
	norm := filepath.ToSlash(exePath)
	idx := strings.Index(strings.ToLower(norm), ".app/contents/macos/")
	if idx < 0 {
		return ""
	}
	return filepath.FromSlash(norm[:idx+4])
}

// ApplyArchiveUpdate extracts a .zip or .tar.gz update archive and applies it to targetExecutable.
func ApplyArchiveUpdate(archivePath, targetExecutable string) error {
	return ApplyArchiveUpdateForOS(runtime.GOOS, archivePath, targetExecutable)
}

// ApplyArchiveUpdateForOS extracts a .zip or .tar.gz update archive and applies it using the goos strategy.
func ApplyArchiveUpdateForOS(goos, archivePath, targetExecutable string) error {
	tmpDir, err := os.MkdirTemp("", "vesper-update-extract-*")
	if err != nil {
		return fmt.Errorf("create extract dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	lowerArchive := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lowerArchive, ".zip"):
		if err := extractZipArchive(archivePath, tmpDir); err != nil {
			return fmt.Errorf("extract zip: %w", err)
		}
	case strings.HasSuffix(lowerArchive, ".tar.gz") || strings.HasSuffix(lowerArchive, ".tgz"):
		if err := extractTarGzArchive(archivePath, tmpDir); err != nil {
			return fmt.Errorf("extract tar.gz: %w", err)
		}
	default:
		return fmt.Errorf("unsupported archive format: %s", filepath.Base(archivePath))
	}

	if strings.EqualFold(goos, "darwin") {
		if targetApp := resolveMacAppRoot(targetExecutable); targetApp != "" {
			if extractedApp := findExtractedAppBundle(tmpDir); extractedApp != "" {
				return swapMacAppBundle(extractedApp, targetApp)
			}
		}
	}

	binPath, err := findExtractedExecutable(goos, tmpDir, filepath.Base(targetExecutable))
	if err != nil {
		return err
	}
	return ApplyBinaryUpdateForOS(goos, binPath, targetExecutable)
}

func swapMacAppBundle(newAppDir, targetAppDir string) error {
	macOSDir := filepath.Join(newAppDir, "Contents", "MacOS")
	if entries, err := os.ReadDir(macOSDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				_ = os.Chmod(filepath.Join(macOSDir, e.Name()), 0755)
			}
		}
	}

	oldAppDir := targetAppDir + ".old"
	_ = os.RemoveAll(oldAppDir)
	if _, err := os.Stat(targetAppDir); err == nil {
		if err := os.Rename(targetAppDir, oldAppDir); err != nil {
			return fmt.Errorf("backup existing .app bundle: %w", err)
		}
	}
	if err := moveDirOrCopy(newAppDir, targetAppDir); err != nil {
		if _, statErr := os.Stat(oldAppDir); statErr == nil {
			_ = os.Rename(oldAppDir, targetAppDir)
		}
		return fmt.Errorf("place new .app bundle: %w", err)
	}
	return nil
}

func moveDirOrCopy(srcDir, dstDir string) error {
	if err := os.Rename(srcDir, dstDir); err == nil {
		return nil
	}
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyFileWithMode(path, target, info.Mode())
	})
}

func copyFileWithMode(src, dst string, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func findExtractedAppBundle(root string) string {
	var found string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".app") {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func findExtractedExecutable(goos, root, preferredName string) (string, error) {
	var exactMatch string
	var fallback string
	var fallbackSize int64
	isWin := strings.EqualFold(goos, "windows")

	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		lower := strings.ToLower(name)
		if strings.HasPrefix(name, ".") {
			return nil
		}
		if preferredName != "" && strings.EqualFold(name, preferredName) {
			exactMatch = path
			return filepath.SkipAll
		}
		if isWin {
			if strings.HasSuffix(lower, ".exe") {
				info, _ := d.Info()
				sz := int64(0)
				if info != nil {
					sz = info.Size()
				}
				if sz >= fallbackSize {
					fallback = path
					fallbackSize = sz
				}
			}
			return nil
		}
		// Unix: skip obvious non-binary files
		for _, skipExt := range []string{".txt", ".md", ".json", ".sha256", ".sig", ".yml", ".yaml"} {
			if strings.HasSuffix(lower, skipExt) {
				return nil
			}
		}
		info, _ := d.Info()
		if info != nil && info.Size() >= fallbackSize {
			fallback = path
			fallbackSize = info.Size()
		}
		return nil
	})

	if exactMatch != "" {
		return exactMatch, nil
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", fmt.Errorf("no executable found in update archive")
}

func extractZipArchive(archivePath, destDir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer r.Close()

	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	for _, f := range r.File {
		target := filepath.Join(destDir, f.Name)
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDest) && filepath.Clean(target) != filepath.Clean(destDir) {
			return fmt.Errorf("unsafe zip entry path: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode()
		if mode == 0 {
			mode = 0644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return err
		}
		if _, err := io.Copy(out, rc); err != nil {
			_ = out.Close()
			_ = rc.Close()
			return err
		}
		_ = out.Close()
		_ = rc.Close()
	}
	return nil
}

func extractTarGzArchive(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target := filepath.Join(destDir, hdr.Name)
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDest) && filepath.Clean(target) != filepath.Clean(destDir) {
			return fmt.Errorf("unsafe tar entry path: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			mode := fs.FileMode(hdr.Mode)
			if mode == 0 {
				mode = 0644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				return err
			}
			_ = out.Close()
		}
	}
	return nil
}

func moveOrCopyFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmpDst := dst + ".new"
	out, err := os.OpenFile(tmpDst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpDst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmpDst, 0755)
	}
	if err := os.Rename(tmpDst, dst); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	_ = os.Remove(src)
	return nil
}
