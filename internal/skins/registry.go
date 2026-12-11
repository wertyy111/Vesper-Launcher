package skins

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vesper-launcher/internal/netutil"
	"vesper-launcher/internal/platform"
)

type SkinEntry struct {
	Username         string    `json:"username"`
	UUID             string    `json:"uuid"`
	PublishedUUID    string    `json:"publishedUuid,omitempty"`
	OfflineUUID      string    `json:"offlineUuid,omitempty"`
	TextureValue     string    `json:"textureValue"`
	TextureSignature string    `json:"textureSignature,omitempty"`
	TextureURL       string    `json:"textureUrl,omitempty"`
	IsSlim           bool      `json:"isSlim,omitempty"`
	UpdatedAtUTC     time.Time `json:"updatedAtUtc"`
}

type skinRegistryState struct {
	Entries map[string]*SkinEntry `json:"entries"`
}

type Registry struct {
	mu       sync.RWMutex
	client   *http.Client
	filePath string
	entries  map[string]*SkinEntry // keyed by lower(username)
}

func NewRegistry() *Registry {
	r := &Registry{
		client:   netutil.NewResilientHTTPClient(8 * time.Second),
		filePath: filepath.Join(platform.GetVesperConfigDir(), "skin-registry.json"),
		entries:  make(map[string]*SkinEntry),
	}
	r.load()
	return r
}

func (r *Registry) load() {
	b, err := os.ReadFile(r.filePath)
	if err != nil {
		return
	}
	var st skinRegistryState
	if err := json.Unmarshal(b, &st); err != nil || st.Entries == nil {
		return
	}
	for _, entry := range st.Entries {
		if entry == nil || strings.TrimSpace(entry.Username) == "" || strings.TrimSpace(entry.TextureValue) == "" {
			continue
		}
		r.entries[strings.ToLower(strings.TrimSpace(entry.Username))] = entry
	}
}

func (r *Registry) saveLocked() {
	dir := filepath.Dir(r.filePath)
	_ = os.MkdirAll(dir, 0755)
	st := skinRegistryState{Entries: make(map[string]*SkinEntry, len(r.entries))}
	for _, entry := range r.entries {
		st.Entries[entry.Username] = entry
	}
	if b, err := json.MarshalIndent(st, "", "  "); err == nil {
		_ = os.WriteFile(r.filePath, b, 0644)
	}
}

// ValidateAndInspectSkinPNG verifies that data is a valid Minecraft skin PNG (64x64, 64x32, or HD multiple)
// and detects whether the skin uses the slim (Alex) arm geometry.
func ValidateAndInspectSkinPNG(data []byte) (isSlim bool, width int, height int, err error) {
	if len(data) == 0 {
		return false, 0, 0, fmt.Errorf("файл скина пуст")
	}
	if len(data) > 1024*1024 {
		return false, 0, 0, fmt.Errorf("файл скина превышает 1 МБ")
	}

	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return false, 0, 0, fmt.Errorf("выбранный файл не является корректным PNG-изображением")
	}

	bounds := img.Bounds()
	width = bounds.Dx()
	height = bounds.Dy()
	if width < 64 || width%64 != 0 || (height != width && height*2 != width) {
		return false, width, height, fmt.Errorf("неподдерживаемый размер скина (%dx%d): нужен 64x64 или 64x32", width, height)
	}

	// Modern 64x64 (or HD square) format: check slim arm cut-out pixels (x=54..55, y=20..31)
	if height == width {
		scale := width / 64
		allTransparent := true
		for y := 20 * scale; y < 32*scale && allTransparent; y++ {
			for x := 54 * scale; x < 56*scale; x++ {
				_, _, _, a := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
				if a != 0 {
					allTransparent = false
					break
				}
			}
		}
		isSlim = allTransparent
	}

	return isSlim, width, height, nil
}

// NormalizeSkinPNG re-encodes valid PNG bytes to strip metadata or converts compatible images.
func NormalizeSkinPNG(data []byte) ([]byte, bool, error) {
	isSlim, _, _, err := ValidateAndInspectSkinPNG(data)
	if err != nil {
		return nil, false, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, isSlim, nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return data, isSlim, nil
	}
	return buf.Bytes(), isSlim, nil
}

func FileToDataURI(data []byte, contentType string) string {
	if len(data) == 0 {
		return ""
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "image/png"
	}
	return fmt.Sprintf("data:%s;base64,%s", contentType, base64.StdEncoding.EncodeToString(data))
}

func ActiveSkinFilePath() string {
	return filepath.Join(platform.GetVesperConfigDir(), "skins", "active-skin.png")
}

func SaveActiveSkinFile(data []byte) (string, error) {
	p := ActiveSkinFilePath()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return "", err
	}
	if err := os.WriteFile(p, data, 0644); err != nil {
		return "", err
	}
	return p, nil
}

func RemoveActiveSkinFile() {
	_ = os.Remove(ActiveSkinFilePath())
}

func LoadActiveSkinBytes() ([]byte, string) {
	p := ActiveSkinFilePath()
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 {
		return nil, ""
	}
	return b, p
}

func NormalizeUUID(raw string) string {
	compact := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), "-", ""))
	if len(compact) != 32 {
		return ""
	}
	for _, c := range compact {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return ""
		}
	}
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		compact[0:8], compact[8:12], compact[12:16], compact[16:20], compact[20:32])
}

func CompactUUID(raw string) string {
	norm := NormalizeUUID(raw)
	if norm == "" {
		return ""
	}
	return strings.ReplaceAll(norm, "-", "")
}

func BuildOfflineUUID(username string) string {
	trimmed := strings.TrimSpace(username)
	if trimmed == "" {
		trimmed = "Steve"
	}
	sum := md5.Sum([]byte("OfflinePlayer:" + trimmed))
	sum[6] = (sum[6] & 0x0f) | 0x30
	sum[8] = (sum[8] & 0x3f) | 0x80
	h := hex.EncodeToString(sum[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}

func BuildTextureValue(username, compactUUID, skinURL string, isSlim bool) string {
	skinObj := map[string]any{
		"url": skinURL,
	}
	if isSlim {
		skinObj["metadata"] = map[string]string{
			"model": "slim",
		}
	}
	payload := map[string]any{
		"timestamp":   time.Now().UnixMilli(),
		"profileId":   compactUUID,
		"profileName": username,
		"textures": map[string]any{
			"SKIN": skinObj,
		},
	}
	raw, _ := json.Marshal(payload)
	return base64.StdEncoding.EncodeToString(raw)
}

func ExtractSkinDescriptor(textureValue string) (skinURL string, isSlim bool, ok bool) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(textureValue))
	if err != nil {
		return "", false, false
	}
	var root struct {
		Textures struct {
			SKIN struct {
				URL      string `json:"url"`
				Metadata struct {
					Model string `json:"model"`
				} `json:"metadata"`
			} `json:"SKIN"`
		} `json:"textures"`
	}
	if err := json.Unmarshal(decoded, &root); err != nil {
		return "", false, false
	}
	u := strings.TrimSpace(root.Textures.SKIN.URL)
	if u == "" {
		return "", false, false
	}
	slim := strings.EqualFold(strings.TrimSpace(root.Textures.SKIN.Metadata.Model), "slim")
	return u, slim, true
}

func (r *Registry) SaveLocalEntry(entry *SkinEntry) {
	if entry == nil || strings.TrimSpace(entry.Username) == "" || strings.TrimSpace(entry.TextureValue) == "" {
		return
	}
	norm := *entry
	norm.Username = strings.TrimSpace(norm.Username)
	norm.UUID = NormalizeUUID(norm.UUID)
	if norm.UUID == "" {
		norm.UUID = BuildOfflineUUID(norm.Username)
	}
	if norm.OfflineUUID == "" {
		norm.OfflineUUID = BuildOfflineUUID(norm.Username)
	}
	if norm.UpdatedAtUTC.IsZero() {
		norm.UpdatedAtUTC = time.Now().UTC()
	}
	if norm.TextureURL == "" {
		if u, slim, ok := ExtractSkinDescriptor(norm.TextureValue); ok {
			norm.TextureURL = u
			norm.IsSlim = slim
		}
	}

	r.mu.Lock()
	r.entries[strings.ToLower(norm.Username)] = &norm
	r.saveLocked()
	r.mu.Unlock()
}

func (r *Registry) PublishToCloud(apiBaseURL, bearerToken, username string, pngBytes []byte, isSlim bool) (*SkinEntry, error) {
	apiBaseURL = strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	username = strings.TrimSpace(username)
	if apiBaseURL == "" || bearerToken == "" || username == "" || len(pngBytes) == 0 {
		return nil, fmt.Errorf("недостаточно данных для публикации скина")
	}

	offlineUUID := BuildOfflineUUID(username)
	compactUUID := CompactUUID(offlineUUID)
	placeholderURL := fmt.Sprintf("%s/api/v1/profile/skin/image/by-username?username=%s", apiBaseURL, url.QueryEscape(username))
	textureValue := BuildTextureValue(username, compactUUID, placeholderURL, isSlim)

	reqBody := map[string]any{
		"publishedUuid":    offlineUUID,
		"offlineUuid":      offlineUUID,
		"textureValue":     textureValue,
		"textureUrl":       placeholderURL,
		"imageBase64":      base64.StdEncoding.EncodeToString(pngBytes),
		"imageContentType": "image/png",
	}
	raw, _ := json.Marshal(reqBody)

	req, err := http.NewRequest("POST", apiBaseURL+"/api/v1/profile/skin", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("ошибка загрузки скина (HTTP %d)", resp.StatusCode)
	}

	var parsed struct {
		Ok   bool `json:"ok"`
		Skin struct {
			Username         string `json:"username"`
			UUID             string `json:"uuid"`
			OfflineUUID      string `json:"offlineUuid"`
			TextureValue     string `json:"textureValue"`
			TextureSignature string `json:"textureSignature"`
			TextureURL       string `json:"textureUrl"`
			UpdatedAtUTC     string `json:"updatedAtUtc"`
		} `json:"skin"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	effectiveURL := parsed.Skin.TextureURL
	if effectiveURL == "" {
		effectiveURL = placeholderURL
	}
	// Rebuild textureValue with the canonical timestamped cloud URL and slim metadata
	finalTextureValue := BuildTextureValue(username, compactUUID, effectiveURL, isSlim)
	ts, _ := time.Parse(time.RFC3339Nano, parsed.Skin.UpdatedAtUTC)
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	entry := &SkinEntry{
		Username:         username,
		UUID:             offlineUUID,
		PublishedUUID:    parsed.Skin.UUID,
		OfflineUUID:      offlineUUID,
		TextureValue:     finalTextureValue,
		TextureSignature: parsed.Skin.TextureSignature,
		TextureURL:       effectiveURL,
		IsSlim:           isSlim,
		UpdatedAtUTC:     ts,
	}
	r.SaveLocalEntry(entry)
	return entry, nil
}

func (r *Registry) RemoveFromCloud(apiBaseURL, bearerToken, username string) error {
	apiBaseURL = strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	if username != "" {
		r.mu.Lock()
		delete(r.entries, strings.ToLower(strings.TrimSpace(username)))
		r.saveLocked()
		r.mu.Unlock()
	}
	if apiBaseURL == "" || bearerToken == "" {
		return nil
	}

	raw, _ := json.Marshal(map[string]any{"remove": true})
	req, err := http.NewRequest("POST", apiBaseURL+"/api/v1/profile/skin", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func (r *Registry) GetByUsername(apiBaseURL, username string) *SkinEntry {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil
	}

	r.mu.RLock()
	local := r.entries[strings.ToLower(username)]
	r.mu.RUnlock()

	if apiBaseURL != "" {
		endpoint := strings.TrimRight(apiBaseURL, "/") + "/api/v1/profile/skin/by-username?username=" + url.QueryEscape(username)
		if remote := r.fetchRemoteEntry(endpoint); remote != nil {
			if local == nil || !remote.UpdatedAtUTC.Before(local.UpdatedAtUTC) {
				r.SaveLocalEntry(remote)
				return remote
			}
		}
	}
	return local
}

func (r *Registry) GetByUUID(apiBaseURL, rawUUID string) *SkinEntry {
	norm := NormalizeUUID(rawUUID)
	if norm == "" {
		return nil
	}

	r.mu.RLock()
	var local *SkinEntry
	for _, e := range r.entries {
		if strings.EqualFold(e.UUID, norm) ||
			strings.EqualFold(e.OfflineUUID, norm) ||
			strings.EqualFold(e.PublishedUUID, norm) {
			local = e
			break
		}
	}
	r.mu.RUnlock()

	if apiBaseURL != "" {
		endpoint := strings.TrimRight(apiBaseURL, "/") + "/api/v1/profile/skin/by-uuid?uuid=" + url.QueryEscape(norm)
		if remote := r.fetchRemoteEntry(endpoint); remote != nil {
			if local == nil || !remote.UpdatedAtUTC.Before(local.UpdatedAtUTC) {
				r.SaveLocalEntry(remote)
				return remote
			}
		}
	}
	return local
}

func (r *Registry) DownloadSkinImage(skinURL string) ([]byte, error) {
	if strings.TrimSpace(skinURL) == "" {
		return nil, fmt.Errorf("empty skin url")
	}
	resp, err := r.client.Get(skinURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
}

func (r *Registry) fetchRemoteEntry(endpoint string) *SkinEntry {
	resp, err := r.client.Get(endpoint)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var parsed struct {
		Ok    bool `json:"ok"`
		Entry struct {
			Username         string `json:"username"`
			UUID             string `json:"uuid"`
			OfflineUUID      string `json:"offlineUuid"`
			TextureValue     string `json:"textureValue"`
			TextureSignature string `json:"textureSignature"`
			TextureURL       string `json:"textureUrl"`
			UpdatedAtUTC     string `json:"updatedAtUtc"`
		} `json:"entry"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || !parsed.Ok || parsed.Entry.Username == "" {
		return nil
	}

	u := parsed.Entry.TextureURL
	_, isSlim, ok := ExtractSkinDescriptor(parsed.Entry.TextureValue)
	if !ok && u == "" {
		return nil
	}
	if u == "" {
		u, _, _ = ExtractSkinDescriptor(parsed.Entry.TextureValue)
	}

	ts, _ := time.Parse(time.RFC3339Nano, parsed.Entry.UpdatedAtUTC)
	offUUID := NormalizeUUID(parsed.Entry.OfflineUUID)
	if offUUID == "" {
		offUUID = BuildOfflineUUID(parsed.Entry.Username)
	}
	pubUUID := NormalizeUUID(parsed.Entry.UUID)
	if pubUUID == "" {
		pubUUID = offUUID
	}

	return &SkinEntry{
		Username:         parsed.Entry.Username,
		UUID:             offUUID,
		PublishedUUID:    pubUUID,
		OfflineUUID:      offUUID,
		TextureValue:     parsed.Entry.TextureValue,
		TextureSignature: parsed.Entry.TextureSignature,
		TextureURL:       u,
		IsSlim:           isSlim,
		UpdatedAtUTC:     ts,
	}
}
