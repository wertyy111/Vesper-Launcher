package bridge

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var mcVersionPattern = regexp.MustCompile(`\b(1\.\d+(?:\.\d+)?)\b`)

type modpackInfo struct {
	Key             string
	DisplayName     string
	MCVersion       string
	PackName        string
	LaunchVersionID string
}

type modrinthIndex struct {
	Name         string            `json:"name"`
	Dependencies map[string]string `json:"dependencies"`
}

type curseforgeManifest struct {
	Name      string `json:"name"`
	Minecraft struct {
		Version    string `json:"version"`
		ModLoaders []struct {
			ID      string `json:"id"`
			Primary bool   `json:"primary"`
		} `json:"modLoaders"`
	} `json:"minecraft"`
}

func loaderDisplayLabel(launchVersionID, fallbackLoader string) string {
	joined := strings.ToLower(strings.TrimSpace(launchVersionID + " " + fallbackLoader))
	switch {
	case strings.Contains(joined, "neoforge"):
		return "NeoForge"
	case strings.Contains(joined, "forge"):
		return "Forge"
	case strings.Contains(joined, "fabric"):
		return "Fabric"
	default:
		return ""
	}
}

func formatModpackDisplayName(mcVersion, launchVersionID, fallbackLoader, packName string) string {
	loaderLabel := loaderDisplayLabel(launchVersionID, fallbackLoader)
	switch {
	case mcVersion != "" && loaderLabel != "" && packName != "":
		return fmt.Sprintf("%s - %s - %s", mcVersion, loaderLabel, packName)
	case mcVersion != "" && packName != "":
		return fmt.Sprintf("%s - %s", mcVersion, packName)
	default:
		return packName
	}
}

func resolveLoaderVersionID(mcVersion string, loaderTokens ...string) string {
	if mcVersion == "" {
		return ""
	}
	joined := strings.ToLower(strings.Join(loaderTokens, " "))
	switch {
	case strings.Contains(joined, "neoforge"):
		return "neoforge-" + mcVersion
	case strings.Contains(joined, "forge"):
		return "forge-" + mcVersion
	case strings.Contains(joined, "fabric"):
		return "fabric-" + mcVersion
	default:
		return mcVersion
	}
}

func inspectModpackArchive(archivePath string) modpackInfo {
	baseName := filepath.Base(archivePath)
	cleanFallback := strings.TrimSuffix(strings.TrimSuffix(baseName, ".mrpack"), ".zip")
	info := modpackInfo{
		Key:      "modpack:" + baseName,
		PackName: cleanFallback,
	}

	if r, err := zip.OpenReader(archivePath); err == nil {
		defer r.Close()
		for _, f := range r.File {
			switch strings.ToLower(filepath.Base(f.Name)) {
			case "modrinth.index.json":
				if rc, err := f.Open(); err == nil {
					data, _ := io.ReadAll(io.LimitReader(rc, 512*1024))
					rc.Close()
					var idx modrinthIndex
					if json.Unmarshal(data, &idx) == nil {
						if strings.TrimSpace(idx.Name) != "" {
							info.PackName = strings.TrimSpace(idx.Name)
						}
						info.MCVersion = strings.TrimSpace(idx.Dependencies["minecraft"])
						var loaderKeys []string
						for k := range idx.Dependencies {
							if k != "minecraft" {
								loaderKeys = append(loaderKeys, k)
							}
						}
						info.LaunchVersionID = resolveLoaderVersionID(info.MCVersion, loaderKeys...)
					}
				}
			case "manifest.json":
				if rc, err := f.Open(); err == nil {
					data, _ := io.ReadAll(io.LimitReader(rc, 512*1024))
					rc.Close()
					var mf curseforgeManifest
					if json.Unmarshal(data, &mf) == nil {
						if strings.TrimSpace(mf.Name) != "" {
							info.PackName = strings.TrimSpace(mf.Name)
						}
						info.MCVersion = strings.TrimSpace(mf.Minecraft.Version)
						var loaderIDs []string
						for _, ml := range mf.Minecraft.ModLoaders {
							loaderIDs = append(loaderIDs, ml.ID)
						}
						info.LaunchVersionID = resolveLoaderVersionID(info.MCVersion, loaderIDs...)
					}
				}
			}
			if info.MCVersion != "" && info.PackName != "" {
				break
			}
		}
	}

	if info.MCVersion == "" {
		if m := mcVersionPattern.FindStringSubmatch(cleanFallback); len(m) > 1 {
			info.MCVersion = m[1]
			info.LaunchVersionID = resolveLoaderVersionID(info.MCVersion, cleanFallback)
		}
	}

	info.DisplayName = formatModpackDisplayName(info.MCVersion, info.LaunchVersionID, "", info.PackName)
	return info
}

type customPackManifest struct {
	Name            string `json:"name"`
	MCVersion       string `json:"mcVersion"`
	Loader          string `json:"loader"`
	LaunchVersionID string `json:"launchVersionID"`
	InstanceSlug    string `json:"instanceSlug,omitempty"`
}

func resolveCustomInstanceDir(mcDir, selectedVersion string) string {
	if !strings.HasPrefix(selectedVersion, "custom:") {
		return ""
	}
	fileName := filepath.Base(strings.TrimPrefix(selectedVersion, "custom:"))
	slug := strings.TrimSuffix(strings.TrimPrefix(fileName, "custom-"), ".json")
	if raw, err := os.ReadFile(filepath.Join(mcDir, "modpacks", fileName)); err == nil {
		var mf customPackManifest
		if json.Unmarshal(raw, &mf) == nil && strings.TrimSpace(mf.InstanceSlug) != "" {
			slug = strings.TrimSpace(mf.InstanceSlug)
		}
	}
	slug = filepath.Base(slug)
	if slug == "" || slug == "." {
		return ""
	}
	return filepath.Join(mcDir, "instances", slug)
}

func activeModsDir(mcDir, selectedVersion string) string {
	return activeContentDir(mcDir, selectedVersion, "mod")
}

func activeContentDir(mcDir, selectedVersion, contentKind string) string {
	baseDir := mcDir
	if inst := resolveCustomInstanceDir(mcDir, selectedVersion); inst != "" {
		baseDir = inst
	}
	switch strings.ToLower(strings.TrimSpace(contentKind)) {
	case "shader", "shaders", "шейдеры":
		return filepath.Join(baseDir, "shaderpacks")
	case "resourcepack", "resourcepacks", "ресурспаки", "ресурс паки":
		return filepath.Join(baseDir, "resourcepacks")
	case "modpack", "modpacks", "сборки":
		return filepath.Join(mcDir, "modpacks")
	default:
		return filepath.Join(baseDir, "mods")
	}
}

func createCustomModpack(mcDir, name, mcVersion, loader string) (modpackInfo, string, error) {
	cleanName := strings.TrimSpace(name)
	cleanVer := strings.TrimSpace(mcVersion)
	if cleanName == "" || cleanVer == "" {
		return modpackInfo{}, "", fmt.Errorf("укажите название и версию сборки")
	}
	launchID := resolveLoaderVersionID(cleanVer, loader)
	slug := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		if r == ' ' || r == '-' || r == '_' {
			return '-'
		}
		return -1
	}, cleanName)
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = fmt.Sprintf("pack-%d", os.Getpid())
	}
	fileName := fmt.Sprintf("custom-%s.json", slug)
	modpacksDir := filepath.Join(mcDir, "modpacks")
	instanceDir := filepath.Join(mcDir, "instances", slug)
	if err := os.MkdirAll(modpacksDir, 0755); err != nil {
		return modpackInfo{}, "", err
	}
	if err := os.MkdirAll(filepath.Join(instanceDir, "mods"), 0755); err != nil {
		return modpackInfo{}, "", err
	}
	manifest := customPackManifest{
		Name:            cleanName,
		MCVersion:       cleanVer,
		Loader:          strings.TrimSpace(loader),
		LaunchVersionID: launchID,
		InstanceSlug:    slug,
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return modpackInfo{}, "", err
	}
	if err := os.WriteFile(filepath.Join(modpacksDir, fileName), raw, 0644); err != nil {
		return modpackInfo{}, "", err
	}
	return modpackInfo{
		Key:             "custom:" + fileName,
		DisplayName:     formatModpackDisplayName(cleanVer, launchID, loader, cleanName),
		MCVersion:       cleanVer,
		PackName:        cleanName,
		LaunchVersionID: launchID,
	}, filepath.Join(instanceDir, "mods"), nil
}

func listInstalledModpacks(mcDir string) []modpackInfo {
	modpacksDir := filepath.Join(mcDir, "modpacks")
	entries, err := os.ReadDir(modpacksDir)
	if err != nil {
		return nil
	}
	var out []modpackInfo
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		if strings.HasPrefix(lower, "custom-") && strings.HasSuffix(lower, ".json") {
			if raw, err := os.ReadFile(filepath.Join(modpacksDir, e.Name())); err == nil {
				var mf customPackManifest
				if json.Unmarshal(raw, &mf) == nil && mf.Name != "" {
					out = append(out, modpackInfo{
						Key:             "custom:" + e.Name(),
						DisplayName:     formatModpackDisplayName(mf.MCVersion, mf.LaunchVersionID, mf.Loader, mf.Name),
						MCVersion:       mf.MCVersion,
						PackName:        mf.Name,
						LaunchVersionID: mf.LaunchVersionID,
					})
				}
			}
			continue
		}
		if !strings.HasSuffix(lower, ".mrpack") && !strings.HasSuffix(lower, ".zip") {
			continue
		}
		out = append(out, inspectModpackArchive(filepath.Join(modpacksDir, e.Name())))
	}
	return out
}

func isModpackContentKind(contentKind string) bool {
	switch strings.ToLower(strings.TrimSpace(contentKind)) {
	case "modpack", "modpacks", "сборки":
		return true
	default:
		return false
	}
}

func resolveLaunchVersionID(mcDir, selectedVersion string) string {
	if strings.HasPrefix(selectedVersion, "custom:") {
		fileName := filepath.Base(strings.TrimPrefix(selectedVersion, "custom:"))
		if raw, err := os.ReadFile(filepath.Join(mcDir, "modpacks", fileName)); err == nil {
			var mf customPackManifest
			if json.Unmarshal(raw, &mf) == nil && mf.LaunchVersionID != "" {
				return mf.LaunchVersionID
			}
		}
		return selectedVersion
	}
	if !strings.HasPrefix(selectedVersion, "modpack:") {
		return selectedVersion
	}
	fileName := filepath.Base(strings.TrimPrefix(selectedVersion, "modpack:"))
	info := inspectModpackArchive(filepath.Join(mcDir, "modpacks", fileName))
	if info.LaunchVersionID != "" {
		return info.LaunchVersionID
	}
	if info.MCVersion != "" {
		return info.MCVersion
	}
	return selectedVersion
}
