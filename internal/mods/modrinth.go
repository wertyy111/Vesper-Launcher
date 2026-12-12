package mods

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"vesper-launcher/internal/models"
)

var versionRegex = regexp.MustCompile(`\b\d+\.\d+(?:\.\d+)?\b`)

// CleanGameVersionAndLoader extracts a clean Minecraft version (e.g. "1.19.2") and loader ("fabric", "forge", "neoforge", "quilt").
func CleanGameVersionAndLoader(raw string) (cleanVersion string, loader string) {
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "neoforge") {
		loader = "neoforge"
	} else if strings.Contains(lower, "fabric") {
		loader = "fabric"
	} else if strings.Contains(lower, "forge") {
		loader = "forge"
	} else if strings.Contains(lower, "quilt") {
		loader = "quilt"
	}

	if m := versionRegex.FindString(raw); m != "" {
		cleanVersion = m
	} else {
		cleanVersion = raw
	}
	return cleanVersion, loader
}

type cachedModSearch struct {
	items     []models.ModItem
	totalHits int
	expiresAt time.Time
}

type ModrinthClient struct {
	client      *http.Client
	cacheMu     sync.RWMutex
	searchCache map[string]cachedModSearch
}

func NewModrinthClient() *ModrinthClient {
	return &ModrinthClient{
		client:      &http.Client{Timeout: 5 * time.Second},
		searchCache: make(map[string]cachedModSearch),
	}
}

type modrinthSearchResult struct {
	Hits []struct {
		ProjectID    string   `json:"project_id"`
		Title        string   `json:"title"`
		Description  string   `json:"description"`
		Author       string   `json:"author"`
		IconURL      string   `json:"icon_url"`
		Downloads    int64    `json:"downloads"`
		Followers    int64    `json:"follows"`
		Categories   []string `json:"categories"`
		GameVersions []string `json:"versions"`
		Loaders      []string `json:"loaders"`
		ProjectType  string   `json:"project_type"`
	} `json:"hits"`
	TotalHits int `json:"total_hits"`
}

type ModrinthDependency struct {
	ProjectID      string `json:"project_id"`
	VersionID      string `json:"version_id"`
	DependencyType string `json:"dependency_type"`
}

type modrinthVersion struct {
	ID            string               `json:"id"`
	ProjectID     string               `json:"project_id"`
	Name          string               `json:"name"`
	VersionNumber string               `json:"version_number"`
	GameVersions  []string             `json:"game_versions"`
	Loaders       []string             `json:"loaders"`
	Dependencies  []ModrinthDependency `json:"dependencies"`
	Files         []struct {
		URL      string `json:"url"`
		Filename string `json:"filename"`
		Primary  bool   `json:"primary"`
		Size     int64  `json:"size"`
	} `json:"files"`
}

type ResolvedModVersion struct {
	ProjectID        string
	FileName         string
	DownloadURL      string
	RequiredDeps     []string
	IncompatibleDeps []string
}

type DependencyRef struct {
	ProjectID string `json:"projectId"`
	Name      string `json:"name"`
}

type CompatibilityReport struct {
	Compatible    bool            `json:"compatible"`
	MissingMods   []DependencyRef `json:"missingMods"`
	Conflicts     []string        `json:"conflicts"`
	RequiredDeps  []DependencyRef `json:"requiredDeps"`
	CheckedCount  int             `json:"checkedCount"`
	ResolvedOrder []string        `json:"resolvedOrder"`
}

func modrinthProjectType(category string) string {
	switch category {
	case "Ресурспаки", "Ресурс паки", "resourcepack":
		return "resourcepack"
	case "Сборки", "modpack":
		return "modpack"
	case "Шейдеры", "shader":
		return "shader"
	default:
		return "mod"
	}
}

func modSearchCacheKey(query, category, rawVersion, rawLoader string, limit int) string {
	if limit <= 0 {
		limit = 30
	}
	gameVersion, detectedLoader := CleanGameVersionAndLoader(rawVersion)
	loader := rawLoader
	if loader == "" {
		loader = detectedLoader
	}
	return fmt.Sprintf("%s|%s|%s|%s|%d",
		strings.ToLower(strings.TrimSpace(query)),
		modrinthProjectType(category),
		strings.ToLower(gameVersion),
		strings.ToLower(loader),
		limit,
	)
}

// TryCachedSearch returns fresh in-memory Modrinth search results if already cached.
func (c *ModrinthClient) TryCachedSearch(query, category, rawVersion, rawLoader string, limit int) ([]models.ModItem, bool) {
	if c == nil {
		return nil, false
	}
	key := modSearchCacheKey(query, category, rawVersion, rawLoader, limit)
	c.cacheMu.RLock()
	entry, ok := c.searchCache[key]
	c.cacheMu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	out := make([]models.ModItem, len(entry.items))
	copy(out, entry.items)
	return out, true
}

func (c *ModrinthClient) tryCachedSearchWithTotal(query, category, rawVersion, rawLoader string, limit int) ([]models.ModItem, int, bool) {
	if c == nil {
		return nil, 0, false
	}
	key := modSearchCacheKey(query, category, rawVersion, rawLoader, limit)
	c.cacheMu.RLock()
	entry, ok := c.searchCache[key]
	c.cacheMu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, 0, false
	}
	out := make([]models.ModItem, len(entry.items))
	copy(out, entry.items)
	return out, entry.totalHits, true
}

func (c *ModrinthClient) storeSearchCache(query, category, rawVersion, rawLoader string, limit int, items []models.ModItem) {
	c.storeSearchCacheWithTotal(query, category, rawVersion, rawLoader, limit, len(items), items)
}

func (c *ModrinthClient) storeSearchCacheWithTotal(query, category, rawVersion, rawLoader string, limit, totalHits int, items []models.ModItem) {
	if c == nil || len(items) == 0 {
		return
	}
	key := modSearchCacheKey(query, category, rawVersion, rawLoader, limit)
	cloned := make([]models.ModItem, len(items))
	copy(cloned, items)
	c.cacheMu.Lock()
	if c.searchCache == nil {
		c.searchCache = make(map[string]cachedModSearch)
	}
	c.searchCache[key] = cachedModSearch{
		items:     cloned,
		totalHits: totalHits,
		expiresAt: time.Now().Add(3 * time.Minute),
	}
	c.cacheMu.Unlock()
}

// Search queries the Modrinth v2 API for projects.
func (c *ModrinthClient) Search(query, category, rawVersion, rawLoader string, limit int) ([]models.ModItem, error) {
	items, _, err := c.SearchPage(query, category, rawVersion, rawLoader, limit, 0)
	return items, err
}

// SearchPage queries a paginated slice of Modrinth v2 API projects and returns items + total_hits.
func (c *ModrinthClient) SearchPage(query, category, rawVersion, rawLoader string, limit, offset int) ([]models.ModItem, int, error) {
	if limit <= 0 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	if offset == 0 {
		if cached, total, ok := c.tryCachedSearchWithTotal(query, category, rawVersion, rawLoader, limit); ok {
			return cached, total, nil
		}
	}

	gameVersion, detectedLoader := CleanGameVersionAndLoader(rawVersion)
	loader := rawLoader
	if loader == "" {
		loader = detectedLoader
	}

	projectType := modrinthProjectType(category)

	// 1. Initial attempt: with version and loader
	items, total, err := c.doSearch(query, projectType, gameVersion, loader, limit, offset)
	if err == nil && len(items) > 0 {
		if offset == 0 {
			c.storeSearchCacheWithTotal(query, category, rawVersion, rawLoader, limit, total, items)
		}
		return items, total, nil
	}

	// 2. If 0 hits at offset 0 and we had a loader constraint for mods, retry without loader
	if offset == 0 && loader != "" && projectType == "mod" {
		items, total, err = c.doSearch(query, projectType, gameVersion, "", limit, offset)
		if err == nil && len(items) > 0 {
			c.storeSearchCacheWithTotal(query, category, rawVersion, rawLoader, limit, total, items)
			return items, total, nil
		}
	}

	// 3. If still 0 hits at offset 0 and we had a version constraint, retry without version constraint
	if offset == 0 && gameVersion != "" {
		items, total, err = c.doSearch(query, projectType, "", "", limit, offset)
		if err == nil && len(items) > 0 {
			c.storeSearchCacheWithTotal(query, category, rawVersion, rawLoader, limit, total, items)
			return items, total, nil
		}
	}

	return items, total, err
}

func (c *ModrinthClient) doSearch(query, projectType, gameVersion, loader string, limit, offset int) ([]models.ModItem, int, error) {
	endpoint := "https://api.modrinth.com/v2/search"
	params := url.Values{}
	if query != "" {
		params.Set("query", query)
	}
	params.Set("limit", fmt.Sprintf("%d", limit))
	if offset > 0 {
		params.Set("offset", fmt.Sprintf("%d", offset))
	}
	if strings.TrimSpace(query) != "" {
		params.Set("index", "relevance")
	} else {
		params.Set("index", "downloads")
	}

	facets := [][]string{
		{fmt.Sprintf("project_type:%s", projectType)},
	}
	if gameVersion != "" {
		facets = append(facets, []string{fmt.Sprintf("versions:%s", gameVersion)})
	}
	if loader != "" && projectType == "mod" {
		facets = append(facets, []string{fmt.Sprintf("categories:%s", loader)})
	}

	facetsJson, _ := json.Marshal(facets)
	params.Set("facets", string(facetsJson))

	reqUrl := fmt.Sprintf("%s?%s", endpoint, params.Encode())
	req, err := http.NewRequest("GET", reqUrl, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "VesperLauncher/1.0 (contact@vesperlauncher.org)")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("modrinth search failed with status %s", resp.Status)
	}

	var res modrinthSearchResult
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, 0, err
	}

	var items []models.ModItem
	for _, hit := range res.Hits {
		items = append(items, models.ModItem{
			ProjectId:    hit.ProjectID,
			DisplayName:  hit.Title,
			Description:  hit.Description,
			Author:       hit.Author,
			IconUrl:      hit.IconURL,
			Downloads:    hit.Downloads,
			Followers:    hit.Followers,
			ContentKind:  hit.ProjectType,
			Categories:   hit.Categories,
			GameVersions: hit.GameVersions,
			Loaders:      hit.Loaders,
			IsInstalled:  false,
			CanInstall:   true,
			ActionText:   "Установить",
		})
	}

	return items, res.TotalHits, nil
}

// GetProjectBestVersion retrieves the primary downloadable file for a project matching version and loader.
func (c *ModrinthClient) GetProjectBestVersion(projectId, rawVersion, rawLoader string) (filename string, downloadUrl string, err error) {
	resolved, err := c.GetProjectBestVersionFull(projectId, rawVersion, rawLoader)
	if err != nil {
		return "", "", err
	}
	return resolved.FileName, resolved.DownloadURL, nil
}

func (c *ModrinthClient) GetProjectBestVersionFull(projectId, rawVersion, rawLoader string) (*ResolvedModVersion, error) {
	gameVersion, detectedLoader := CleanGameVersionAndLoader(rawVersion)
	loader := strings.ToLower(strings.TrimSpace(rawLoader))
	if loader == "" {
		loader = detectedLoader
	}

	params := url.Values{}
	if loader != "" && loader != "vanilla" {
		lJson, _ := json.Marshal([]string{loader})
		params.Set("loaders", string(lJson))
	}
	if gameVersion != "" {
		vJson, _ := json.Marshal([]string{gameVersion})
		params.Set("game_versions", string(vJson))
	}

	endpoint := fmt.Sprintf("https://api.modrinth.com/v2/project/%s/version", url.PathEscape(projectId))
	reqUrl := endpoint
	if len(params) > 0 {
		reqUrl = fmt.Sprintf("%s?%s", endpoint, params.Encode())
	}

	resolved, err := c.fetchPrimaryFileVersionFull(projectId, reqUrl)
	if err == nil && resolved != nil {
		return resolved, nil
	}

	// Only fall back to unfiltered lookup when no loader/version filter was requested.
	if len(params) == 0 {
		return c.fetchPrimaryFileVersionFull(projectId, endpoint)
	}
	return nil, err
}

func (c *ModrinthClient) fetchPrimaryFileVersionFull(projectId, reqUrl string) (*ResolvedModVersion, error) {
	req, err := http.NewRequest("GET", reqUrl, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "VesperLauncher/1.0 (contact@vesperlauncher.org)")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("modrinth version lookup failed with status %s", resp.Status)
	}

	var versions []modrinthVersion
	if err := json.NewDecoder(resp.Body).Decode(&versions); err != nil {
		return nil, err
	}

	if len(versions) == 0 {
		return nil, fmt.Errorf("no versions found")
	}

	for _, ver := range versions {
		if len(ver.Files) == 0 {
			continue
		}
		var fileName, fileURL string
		for _, f := range ver.Files {
			if f.Primary && f.URL != "" && f.Filename != "" {
				fileName = f.Filename
				fileURL = f.URL
				break
			}
		}
		if fileURL == "" && ver.Files[0].URL != "" && ver.Files[0].Filename != "" {
			fileName = ver.Files[0].Filename
			fileURL = ver.Files[0].URL
		}
		if fileURL == "" {
			continue
		}

		res := &ResolvedModVersion{
			ProjectID:   projectId,
			FileName:    fileName,
			DownloadURL: fileURL,
		}
		for _, dep := range ver.Dependencies {
			if dep.ProjectID == "" {
				continue
			}
			switch strings.ToLower(dep.DependencyType) {
			case "required":
				res.RequiredDeps = append(res.RequiredDeps, dep.ProjectID)
			case "incompatible":
				res.IncompatibleDeps = append(res.IncompatibleDeps, dep.ProjectID)
			}
		}
		return res, nil
	}

	return nil, fmt.Errorf("no valid downloadable files found")
}

func (c *ModrinthClient) GetProjectTitles(projectIds []string) map[string]string {
	titles := make(map[string]string)
	if len(projectIds) == 0 {
		return titles
	}
	rawIds, _ := json.Marshal(projectIds)
	reqUrl := "https://api.modrinth.com/v2/projects?ids=" + url.QueryEscape(string(rawIds))
	req, err := http.NewRequest("GET", reqUrl, nil)
	if err != nil {
		return titles
	}
	req.Header.Set("User-Agent", "VesperLauncher/1.0 (contact@vesperlauncher.org)")
	resp, err := c.client.Do(req)
	if err != nil {
		return titles
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return titles
	}
	var projects []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	if json.NewDecoder(resp.Body).Decode(&projects) == nil {
		for _, p := range projects {
			if p.ID != "" && p.Title != "" {
				titles[p.ID] = p.Title
			}
		}
	}
	return titles
}

func (c *ModrinthClient) ResolveDependenciesAndCheck(projectIds []string, mcVersion, loader string) CompatibilityReport {
	report := CompatibilityReport{
		Compatible: true,
	}
	if len(projectIds) == 0 || strings.EqualFold(loader, "vanilla") {
		return report
	}

	selectedSet := make(map[string]bool, len(projectIds))
	for _, id := range projectIds {
		if id != "" {
			selectedSet[id] = true
		}
	}

	resolvedMap := make(map[string]*ResolvedModVersion)
	missingIds := make([]string, 0)
	queue := append([]string(nil), projectIds...)
	visited := make(map[string]bool)

	for depth := 0; depth < 3 && len(queue) > 0; depth++ {
		var batch []string
		for _, id := range queue {
			if id != "" && !visited[id] {
				visited[id] = true
				batch = append(batch, id)
			}
		}
		queue = nil
		if len(batch) == 0 {
			break
		}

		type resItem struct {
			id  string
			ver *ResolvedModVersion
			err error
		}
		ch := make(chan resItem, len(batch))
		var wg sync.WaitGroup
		for _, id := range batch {
			wg.Add(1)
			go func(pid string) {
				defer wg.Done()
				v, err := c.GetProjectBestVersionFull(pid, mcVersion, loader)
				ch <- resItem{id: pid, ver: v, err: err}
			}(id)
		}
		wg.Wait()
		close(ch)

		for item := range ch {
			if item.err != nil || item.ver == nil {
				missingIds = append(missingIds, item.id)
				continue
			}
			resolvedMap[item.id] = item.ver
			for _, depId := range item.ver.RequiredDeps {
				if !visited[depId] {
					queue = append(queue, depId)
				}
			}
		}
	}

	var allLookupIds []string
	allLookupSet := make(map[string]bool)
	addLookup := func(id string) {
		if id != "" && !allLookupSet[id] {
			allLookupSet[id] = true
			allLookupIds = append(allLookupIds, id)
		}
	}
	for _, id := range missingIds {
		addLookup(id)
	}
	for id, rv := range resolvedMap {
		addLookup(id)
		for _, depId := range rv.RequiredDeps {
			addLookup(depId)
		}
		for _, incId := range rv.IncompatibleDeps {
			addLookup(incId)
		}
	}
	titles := c.GetProjectTitles(allLookupIds)
	titleOf := func(id string) string {
		if t := titles[id]; t != "" {
			return t
		}
		return id
	}

	for _, id := range missingIds {
		report.MissingMods = append(report.MissingMods, DependencyRef{
			ProjectID: id,
			Name:      titleOf(id),
		})
	}

	seenConflict := make(map[string]bool)
	for id, rv := range resolvedMap {
		report.ResolvedOrder = append(report.ResolvedOrder, id)
		if !selectedSet[id] {
			report.RequiredDeps = append(report.RequiredDeps, DependencyRef{
				ProjectID: id,
				Name:      titleOf(id),
			})
		}
		for _, incId := range rv.IncompatibleDeps {
			if selectedSet[incId] || resolvedMap[incId] != nil {
				key := id + ":" + incId
				if id > incId {
					key = incId + ":" + id
				}
				if !seenConflict[key] {
					seenConflict[key] = true
					report.Conflicts = append(report.Conflicts, fmt.Sprintf("%s несовместим с %s", titleOf(id), titleOf(incId)))
				}
			}
		}
	}

	report.CheckedCount = len(resolvedMap) + len(missingIds)
	if len(report.MissingMods) > 0 || len(report.Conflicts) > 0 {
		report.Compatible = false
	}
	return report
}
