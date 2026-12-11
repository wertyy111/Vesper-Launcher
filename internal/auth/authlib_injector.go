package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"vesper-launcher/internal/platform"
)

const (
	authlibInjectorGitHubAPI = "https://api.github.com/repos/yushijinhun/authlib-injector/releases/latest"
	authlibInjectorBMCLAPI   = "https://bmclapi2.bangbang93.com/mirrors/authlib-injector/artifact/latest.json"
)

var authlibInstallMu sync.Mutex

// EnsureAuthlibInjector returns the path to a cached authlib-injector JAR,
// downloading the latest release if not already present locally.
func EnsureAuthlibInjector(ctx context.Context) (string, error) {
	authlibInstallMu.Lock()
	defer authlibInstallMu.Unlock()

	dir := filepath.Join(platform.GetVesperConfigDir(), "authlib-injector")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}

	existingJar := findLatestLocalAuthlibJar(dir)
	if existingJar != "" {
		if info, err := os.Stat(existingJar); err == nil && info.Size() > 100*1024 {
			return existingJar, nil
		}
	}

	client := &http.Client{Timeout: 25 * time.Second}
	fileName, downloadURL, expectedSHA256, err := fetchAuthlibMetadata(ctx, client)
	if err != nil {
		if existingJar != "" {
			return existingJar, nil
		}
		return "", err
	}

	destPath := filepath.Join(dir, filepath.Base(fileName))
	if err := downloadAndVerifyAuthlib(ctx, client, downloadURL, destPath, expectedSHA256); err != nil {
		if existingJar != "" {
			return existingJar, nil
		}
		return "", err
	}
	return destPath, nil
}

func findLatestLocalAuthlibJar(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var jars []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(strings.ToLower(e.Name()), "authlib-injector-") && strings.HasSuffix(strings.ToLower(e.Name()), ".jar") {
			jars = append(jars, filepath.Join(dir, e.Name()))
		}
	}
	if len(jars) == 0 {
		return ""
	}
	sort.Strings(jars)
	return jars[len(jars)-1]
}

func fetchAuthlibMetadata(ctx context.Context, client *http.Client) (fileName, downloadURL, sha256Hex string, err error) {
	// 1. Try BMCLAPI mirror first (no GitHub API rate limit, includes SHA256 directly)
	req, _ := http.NewRequestWithContext(ctx, "GET", authlibInjectorBMCLAPI, nil)
	req.Header.Set("User-Agent", "VesperLauncher/1.0")
	if resp, errDo := client.Do(req); errDo == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			var bmcl struct {
				DownloadURL string            `json:"download_url"`
				Checksums   map[string]string `json:"checksums"`
			}
			if json.NewDecoder(resp.Body).Decode(&bmcl) == nil && bmcl.DownloadURL != "" {
				name := filepath.Base(bmcl.DownloadURL)
				if !strings.HasSuffix(strings.ToLower(name), ".jar") {
					name = "authlib-injector-latest.jar"
				}
				return name, bmcl.DownloadURL, strings.TrimSpace(bmcl.Checksums["sha256"]), nil
			}
		}
	}

	// 2. Fallback to official GitHub releases API
	ghReq, _ := http.NewRequestWithContext(ctx, "GET", authlibInjectorGitHubAPI, nil)
	ghReq.Header.Set("User-Agent", "VesperLauncher/1.0")
	ghResp, errGH := client.Do(ghReq)
	if errGH != nil {
		return "", "", "", fmt.Errorf("не удалось получить authlib-injector: %w", errGH)
	}
	defer ghResp.Body.Close()
	if ghResp.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("authlib-injector GitHub HTTP %d", ghResp.StatusCode)
	}

	var rel struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(ghResp.Body).Decode(&rel); err != nil {
		return "", "", "", err
	}
	for _, a := range rel.Assets {
		if strings.HasSuffix(strings.ToLower(a.Name), ".jar") && a.BrowserDownloadURL != "" {
			return a.Name, a.BrowserDownloadURL, "", nil
		}
	}
	return "", "", "", fmt.Errorf("jar файл authlib-injector не найден в релизе")
}

func downloadAndVerifyAuthlib(ctx context.Context, client *http.Client, dlURL, destPath, expectedSHA256 string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", dlURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "VesperLauncher/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ошибка скачивания authlib-injector: HTTP %d", resp.StatusCode)
	}

	tmpPath := destPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	hasher := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, hasher), resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return closeErr
	}

	if expectedSHA256 != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, expectedSHA256) {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("ошибка контрольной суммы authlib-injector")
		}
	}

	_ = os.Remove(destPath)
	return os.Rename(tmpPath, destPath)
}
