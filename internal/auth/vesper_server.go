package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"vesper-launcher/internal/skins"
)

const (
	vesperAuthBasePath = "/vesper"
	vesperJoinTTL      = 10 * time.Minute
)

type VesperProfile struct {
	Username           string
	UUID               string
	CompactUUID        string
	AccessToken        string
	TextureValue       string
	TextureSignature   string
	UserPropertiesJSON string
	SkinURL            string
}

type PreparedVesperProfile struct {
	Username           string
	UUID               string
	AccessToken        string
	APIBaseURL         string
	UserPropertiesJSON string
}

type vesperJoinSession struct {
	Username    string
	AccessToken string
	ServerID    string
	CreatedAt   time.Time
}

type VesperAuthServer struct {
	mu                 sync.RWMutex
	port               int
	privateKey         *rsa.PrivateKey
	publicKeyPEM       string
	server             *http.Server
	profilesByUUID     map[string]*VesperProfile
	profilesByUsername map[string]*VesperProfile
	profilesByToken    map[string]*VesperProfile
	joinsByKey         map[string]vesperJoinSession
	skinBlobs          map[string][]byte
	allowedDomains     map[string]struct{}
	skinRegistry       *skins.Registry
	cloudBaseURL       string
}

var (
	sharedServerMu sync.Mutex
	sharedServer   *VesperAuthServer
)

func GetOrStartVesperAuthServer(skinReg *skins.Registry, cloudAPIBaseURL string) (*VesperAuthServer, error) {
	sharedServerMu.Lock()
	defer sharedServerMu.Unlock()

	if sharedServer != nil {
		if cloudAPIBaseURL != "" {
			sharedServer.SetCloudBaseURL(cloudAPIBaseURL)
		}
		if skinReg != nil {
			sharedServer.mu.Lock()
			sharedServer.skinRegistry = skinReg
			sharedServer.mu.Unlock()
		}
		return sharedServer, nil
	}

	srv, err := NewVesperAuthServer(skinReg, cloudAPIBaseURL)
	if err != nil {
		return nil, err
	}
	sharedServer = srv
	return sharedServer, nil
}

func NewVesperAuthServer(skinReg *skins.Registry, cloudAPIBaseURL string) (*VesperAuthServer, error) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("failed to generate RSA keypair: %w", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&privKey.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal public key: %w", err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: pubDER,
	}))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("failed to listen on loopback port: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	s := &VesperAuthServer{
		port:               port,
		privateKey:         privKey,
		publicKeyPEM:       pubPEM,
		profilesByUUID:     make(map[string]*VesperProfile),
		profilesByUsername: make(map[string]*VesperProfile),
		profilesByToken:    make(map[string]*VesperProfile),
		joinsByKey:         make(map[string]vesperJoinSession),
		skinBlobs:          make(map[string][]byte),
		allowedDomains: map[string]struct{}{
			"textures.minecraft.net": {},
			"127.0.0.1":              {},
			"localhost":              {},
		},
		skinRegistry: skinReg,
	}
	s.SetCloudBaseURL(cloudAPIBaseURL)

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleRequest)

	s.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = s.server.Serve(ln)
	}()

	return s, nil
}

func (s *VesperAuthServer) Port() int {
	return s.port
}

func (s *VesperAuthServer) APIBaseURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d%s", s.port, vesperAuthBasePath)
}

func (s *VesperAuthServer) SetCloudBaseURL(rawURL string) {
	rawURL = strings.TrimRight(strings.TrimSpace(rawURL), "/")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cloudBaseURL = rawURL
	if rawURL != "" {
		s.addAllowedDomainLocked(rawURL)
	}
}

func (s *VesperAuthServer) addAllowedDomainLocked(rawURL string) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" {
		return
	}
	s.allowedDomains[strings.ToLower(u.Hostname())] = struct{}{}
}

func (s *VesperAuthServer) Close() {
	if s.server != nil {
		_ = s.server.Close()
	}
}

func (s *VesperAuthServer) signBase64(data string) string {
	h := sha1.Sum([]byte(data))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.privateKey, crypto.SHA1, h[:])
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(sig)
}

func (s *VesperAuthServer) HostSkinPNG(pngBytes []byte) string {
	if len(pngBytes) == 0 {
		return ""
	}
	tokBytes := make([]byte, 12)
	_, _ = rand.Read(tokBytes)
	tok := fmt.Sprintf("%x", tokBytes)

	s.mu.Lock()
	s.skinBlobs[tok] = append([]byte(nil), pngBytes...)
	s.mu.Unlock()

	return fmt.Sprintf("http://127.0.0.1:%d%s/skins/%s.png", s.port, vesperAuthBasePath, tok)
}

// RegisterProfile registers a player identity and optionally a custom local/remote skin texture.
func (s *VesperAuthServer) RegisterProfile(username, rawUUID, accessToken, remoteSkinURL string, localSkinPNG []byte, isSlim bool) (*PreparedVesperProfile, error) {
	normUUID := skins.NormalizeUUID(rawUUID)
	if normUUID == "" {
		normUUID = skins.BuildOfflineUUID(username)
	}
	compactUUID := skins.CompactUUID(normUUID)
	if strings.TrimSpace(accessToken) == "" {
		accessToken = compactUUID
	}

	effectiveSkinURL := ""
	if len(localSkinPNG) > 0 {
		effectiveSkinURL = s.HostSkinPNG(localSkinPNG)
	} else if strings.TrimSpace(remoteSkinURL) != "" {
		effectiveSkinURL = strings.TrimSpace(remoteSkinURL)
	}

	var textureValue, textureSignature string
	if effectiveSkinURL != "" {
		textureValue = skins.BuildTextureValue(username, compactUUID, effectiveSkinURL, isSlim)
		textureSignature = s.signBase64(textureValue)
	}

	return s.registerCore(username, normUUID, compactUUID, accessToken, textureValue, textureSignature, effectiveSkinURL), nil
}

func (s *VesperAuthServer) registerCore(username, normUUID, compactUUID, accessToken, textureValue, textureSignature, skinURL string) *PreparedVesperProfile {
	userPropsJSON := "{}"
	if textureValue != "" {
		prop := map[string]string{
			"name":  "textures",
			"value": textureValue,
		}
		if textureSignature != "" {
			prop["signature"] = textureSignature
		}
		b, _ := json.Marshal([]map[string]string{prop})
		userPropsJSON = string(b)
	}

	prof := &VesperProfile{
		Username:           username,
		UUID:               normUUID,
		CompactUUID:        compactUUID,
		AccessToken:        accessToken,
		TextureValue:       textureValue,
		TextureSignature:   textureSignature,
		UserPropertiesJSON: userPropsJSON,
		SkinURL:            skinURL,
	}

	s.mu.Lock()
	if prev, ok := s.profilesByUsername[strings.ToLower(username)]; ok {
		delete(s.profilesByUUID, strings.ToLower(prev.UUID))
		delete(s.profilesByUUID, strings.ToLower(prev.CompactUUID))
		delete(s.profilesByToken, prev.AccessToken)
	}
	s.profilesByUsername[strings.ToLower(username)] = prof
	s.profilesByUUID[strings.ToLower(normUUID)] = prof
	s.profilesByUUID[strings.ToLower(compactUUID)] = prof
	s.profilesByToken[accessToken] = prof
	if skinURL != "" {
		s.addAllowedDomainLocked(skinURL)
	}
	s.mu.Unlock()

	return &PreparedVesperProfile{
		Username:           username,
		UUID:               normUUID,
		AccessToken:        accessToken,
		APIBaseURL:         s.APIBaseURL(),
		UserPropertiesJSON: userPropsJSON,
	}
}

func (s *VesperAuthServer) getAllowedDomains() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.allowedDomains))
	for d := range s.allowedDomains {
		out = append(out, d)
	}
	return out
}

func (s *VesperAuthServer) lookupByUUID(rawUUID string) *VesperProfile {
	norm := skins.NormalizeUUID(rawUUID)
	compact := skins.CompactUUID(rawUUID)

	s.mu.RLock()
	if norm != "" {
		if p, ok := s.profilesByUUID[strings.ToLower(norm)]; ok {
			s.mu.RUnlock()
			return p
		}
	}
	if compact != "" {
		if p, ok := s.profilesByUUID[strings.ToLower(compact)]; ok {
			s.mu.RUnlock()
			return p
		}
	}
	reg := s.skinRegistry
	cloudBase := s.cloudBaseURL
	s.mu.RUnlock()

	if reg != nil && norm != "" {
		if entry := reg.GetByUUID(cloudBase, norm); entry != nil {
			return s.profileFromRegistryEntry(entry, norm)
		}
	}
	return nil
}

func (s *VesperAuthServer) lookupByUsername(username string) *VesperProfile {
	trimmed := strings.TrimSpace(username)
	if trimmed == "" {
		return nil
	}

	s.mu.RLock()
	if p, ok := s.profilesByUsername[strings.ToLower(trimmed)]; ok {
		s.mu.RUnlock()
		return p
	}
	reg := s.skinRegistry
	cloudBase := s.cloudBaseURL
	s.mu.RUnlock()

	if reg != nil {
		if entry := reg.GetByUsername(cloudBase, trimmed); entry != nil {
			return s.profileFromRegistryEntry(entry, skins.BuildOfflineUUID(trimmed))
		}
	}
	return nil
}

func (s *VesperAuthServer) profileFromRegistryEntry(entry *skins.SkinEntry, requestedUUID string) *VesperProfile {
	if entry == nil || entry.Username == "" || entry.TextureValue == "" {
		return nil
	}
	effectiveUUID := skins.NormalizeUUID(entry.UUID)
	if reqNorm := skins.NormalizeUUID(requestedUUID); reqNorm != "" {
		effectiveUUID = reqNorm
	}
	if effectiveUUID == "" {
		effectiveUUID = skins.BuildOfflineUUID(entry.Username)
	}
	compactUUID := skins.CompactUUID(effectiveUUID)

	textureURL := entry.TextureURL
	isSlim := entry.IsSlim
	if extractedURL, extractedSlim, ok := skins.ExtractSkinDescriptor(entry.TextureValue); ok {
		if textureURL == "" {
			textureURL = extractedURL
		}
		isSlim = extractedSlim
	}

	// If textureURL points to remote cloud URL, re-sign with this server's RSA key
	textureValue := entry.TextureValue
	textureSignature := entry.TextureSignature
	if textureURL != "" {
		s.mu.Lock()
		s.addAllowedDomainLocked(textureURL)
		s.mu.Unlock()
		textureValue = skins.BuildTextureValue(entry.Username, compactUUID, textureURL, isSlim)
		textureSignature = s.signBase64(textureValue)
	}

	return &VesperProfile{
		Username:         entry.Username,
		UUID:             effectiveUUID,
		CompactUUID:      compactUUID,
		TextureValue:     textureValue,
		TextureSignature: textureSignature,
		SkinURL:          textureURL,
	}
}

func (s *VesperAuthServer) buildProfileResponse(p *VesperProfile, includeSignature bool) map[string]any {
	props := make([]map[string]string, 0, 1)
	if p.TextureValue != "" {
		prop := map[string]string{
			"name":  "textures",
			"value": p.TextureValue,
		}
		if includeSignature && p.TextureSignature != "" {
			prop["signature"] = p.TextureSignature
		}
		props = append(props, prop)
	}
	return map[string]any{
		"id":         p.CompactUUID,
		"name":       p.Username,
		"properties": props,
	}
}

func (s *VesperAuthServer) buildMinecraftServicesProfile(p *VesperProfile) map[string]any {
	skinList := make([]map[string]any, 0, 1)
	if p.SkinURL != "" {
		variant := "CLASSIC"
		if _, slim, ok := skins.ExtractSkinDescriptor(p.TextureValue); ok && slim {
			variant = "SLIM"
		}
		skinList = append(skinList, map[string]any{
			"id":      p.UUID,
			"state":   "ACTIVE",
			"url":     p.SkinURL,
			"variant": variant,
		})
	}
	return map[string]any{
		"id":    p.CompactUUID,
		"name":  p.Username,
		"skins": skinList,
		"capes": []any{},
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *VesperAuthServer) handleRequest(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if !strings.HasPrefix(path, vesperAuthBasePath) {
		http.NotFound(w, r)
		return
	}
	rel := strings.TrimPrefix(path, vesperAuthBasePath)
	if rel == "" {
		rel = "/"
	}

	// 1. Root metadata endpoint
	if r.Method == http.MethodGet && rel == "/" {
		writeJSON(w, http.StatusOK, map[string]any{
			"meta": map[string]any{
				"serverName":                          "Vesper Auth",
				"implementationName":                  "Vesper Launcher",
				"implementationVersion":               "1.0.66",
				"feature.non_email_login":             true,
				"feature.legacy_skin_api":             true,
				"feature.enable_mojang_anti_features": true,
				"feature.enable_profile_key":          false,
				"feature.usernameCheck":               false,
			},
			"skinDomains":        s.getAllowedDomains(),
			"signaturePublickey": s.publicKeyPEM,
		})
		return
	}

	// 2. Hosted local skin PNG
	if r.Method == http.MethodGet && strings.HasPrefix(rel, "/skins/") && strings.HasSuffix(rel, ".png") {
		tok := strings.TrimSuffix(strings.TrimPrefix(rel, "/skins/"), ".png")
		s.mu.RLock()
		pngBytes := s.skinBlobs[tok]
		s.mu.RUnlock()
		if len(pngBytes) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(pngBytes)
		return
	}

	// 3. Session profile by UUID
	const sessionProfilePrefix = "/sessionserver/session/minecraft/profile/"
	if r.Method == http.MethodGet && strings.HasPrefix(strings.ToLower(rel), sessionProfilePrefix) {
		rawUUID, _ := url.PathUnescape(rel[len(sessionProfilePrefix):])
		prof := s.lookupByUUID(rawUUID)
		if prof == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		unsigned := strings.EqualFold(r.URL.Query().Get("unsigned"), "true")
		writeJSON(w, http.StatusOK, s.buildProfileResponse(prof, !unsigned))
		return
	}

	// 4. Session join & hasJoined
	if r.Method == http.MethodPost && strings.EqualFold(rel, "/sessionserver/session/minecraft/join") {
		var body struct {
			AccessToken     string `json:"accessToken"`
			SelectedProfile string `json:"selectedProfile"`
			ServerID        string `json:"serverId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.AccessToken == "" || body.SelectedProfile == "" || body.ServerID == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		s.mu.Lock()
		now := time.Now()
		for k, j := range s.joinsByKey {
			if now.Sub(j.CreatedAt) > vesperJoinTTL {
				delete(s.joinsByKey, k)
			}
		}
		prof, ok := s.profilesByToken[body.AccessToken]
		if !ok || (!strings.EqualFold(prof.CompactUUID, body.SelectedProfile) && !strings.EqualFold(prof.UUID, skins.NormalizeUUID(body.SelectedProfile))) {
			s.mu.Unlock()
			w.WriteHeader(http.StatusForbidden)
			return
		}
		lookupKey := strings.ToLower(prof.Username) + "\x00" + body.ServerID
		s.joinsByKey[lookupKey] = vesperJoinSession{
			Username:    prof.Username,
			AccessToken: body.AccessToken,
			ServerID:    body.ServerID,
			CreatedAt:   now,
		}
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if r.Method == http.MethodGet && strings.EqualFold(rel, "/sessionserver/session/minecraft/hasJoined") {
		username := r.URL.Query().Get("username")
		serverID := r.URL.Query().Get("serverId")
		if strings.TrimSpace(username) == "" || strings.TrimSpace(serverID) == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		var prof *VesperProfile
		s.mu.Lock()
		now := time.Now()
		for k, j := range s.joinsByKey {
			if now.Sub(j.CreatedAt) > vesperJoinTTL {
				delete(s.joinsByKey, k)
			}
		}
		lookupKey := strings.ToLower(strings.TrimSpace(username)) + "\x00" + serverID
		if j, ok := s.joinsByKey[lookupKey]; ok {
			prof = s.profilesByToken[j.AccessToken]
		}
		s.mu.Unlock()

		if prof == nil {
			prof = s.lookupByUsername(username)
		}
		if prof == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, s.buildProfileResponse(prof, true))
		return
	}

	// 5. Public keys & Minecraft Services privileges (enables 1.16.5+ multiplayer)
	if r.Method == http.MethodGet && (strings.EqualFold(rel, "/minecraftservices/publickeys") || strings.EqualFold(rel, "/publickeys")) {
		writeJSON(w, http.StatusOK, map[string]any{
			"profilePropertyKeys": []map[string]string{
				{
					"expiresAt": time.Now().UTC().Add(30 * 24 * time.Hour).Format(time.RFC3339),
					"publicKey": s.publicKeyPEM,
				},
			},
			"playerCertificateKeys": []any{},
		})
		return
	}

	if r.Method == http.MethodGet && (strings.EqualFold(rel, "/minecraftservices/player/attributes") ||
		strings.EqualFold(rel, "/minecraftservices/privileges") ||
		strings.EqualFold(rel, "/privileges")) {
		writeJSON(w, http.StatusOK, map[string]any{
			"privileges": map[string]any{
				"onlineChat":        map[string]bool{"enabled": true},
				"multiplayerServer": map[string]bool{"enabled": true},
				"multiplayerRealms": map[string]bool{"enabled": true},
				"telemetry":         map[string]bool{"enabled": false},
			},
			"profanityFilterPreferences": map[string]bool{
				"profanityFilterOn": false,
			},
		})
		return
	}

	// 6. Ely offline profile lookup
	const elyPrefix = "/ely/profile/"
	if r.Method == http.MethodGet && strings.HasPrefix(strings.ToLower(rel), elyPrefix) {
		name, _ := url.PathUnescape(rel[len(elyPrefix):])
		prof := s.lookupByUsername(name)
		if prof == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, s.buildProfileResponse(prof, true))
		return
	}

	// 7. Minecraft Services profile endpoints
	if r.Method == http.MethodGet && (strings.EqualFold(rel, "/minecraftservices/minecraft/profile") || strings.EqualFold(rel, "/minecraft/profile")) {
		authHdr := r.Header.Get("Authorization")
		token := ""
		if strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
			token = strings.TrimSpace(authHdr[7:])
		}
		s.mu.RLock()
		prof := s.profilesByToken[token]
		s.mu.RUnlock()
		if prof == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "UnauthorizedOperationException"})
			return
		}
		writeJSON(w, http.StatusOK, s.buildMinecraftServicesProfile(prof))
		return
	}

	for _, pfx := range []string{"/minecraftservices/minecraft/profile/name/", "/minecraft/profile/name/"} {
		if r.Method == http.MethodGet && strings.HasPrefix(strings.ToLower(rel), pfx) {
			name, _ := url.PathUnescape(rel[len(pfx):])
			prof := s.lookupByUsername(name)
			if prof == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			writeJSON(w, http.StatusOK, s.buildMinecraftServicesProfile(prof))
			return
		}
	}

	// 8. Profiles bulk lookup
	if r.Method == http.MethodPost && strings.EqualFold(rel, "/api/profiles/minecraft") {
		var names []string
		if err := json.NewDecoder(r.Body).Decode(&names); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		results := make([]map[string]string, 0, len(names))
		for _, n := range names {
			if p := s.lookupByUsername(n); p != nil {
				results = append(results, map[string]string{
					"id":   p.CompactUUID,
					"name": p.Username,
				})
			}
		}
		writeJSON(w, http.StatusOK, results)
		return
	}

	// 9. Authserver endpoints
	if r.Method == http.MethodPost && strings.EqualFold(rel, "/authserver/validate") {
		var body struct {
			AccessToken string `json:"accessToken"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.RLock()
		_, ok := s.profilesByToken[body.AccessToken]
		s.mu.RUnlock()
		if ok {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusForbidden)
		}
		return
	}

	if r.Method == http.MethodPost && (strings.EqualFold(rel, "/authserver/invalidate") || strings.EqualFold(rel, "/authserver/signout")) {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if r.Method == http.MethodPost && (strings.EqualFold(rel, "/authserver/authenticate") || strings.EqualFold(rel, "/authserver/refresh")) {
		var body struct {
			AccessToken string `json:"accessToken"`
			Username    string `json:"username"`
			ClientToken string `json:"clientToken"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)

		var prof *VesperProfile
		s.mu.RLock()
		if body.AccessToken != "" {
			prof = s.profilesByToken[body.AccessToken]
		}
		if prof == nil && body.Username != "" {
			prof = s.profilesByUsername[strings.ToLower(strings.TrimSpace(body.Username))]
		}
		s.mu.RUnlock()

		if prof == nil {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error":        "ForbiddenOperationException",
				"errorMessage": "Unknown Vesper profile.",
			})
			return
		}

		clientToken := body.ClientToken
		if strings.TrimSpace(clientToken) == "" {
			clientToken = prof.CompactUUID
		}
		selected := map[string]string{
			"id":   prof.CompactUUID,
			"name": prof.Username,
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"accessToken":       prof.AccessToken,
			"clientToken":       clientToken,
			"availableProfiles": []map[string]string{selected},
			"selectedProfile":   selected,
		})
		return
	}

	http.NotFound(w, r)
}
