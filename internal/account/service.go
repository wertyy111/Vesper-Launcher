package account

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/pbkdf2"
	"vesper-launcher/internal/models"
	"vesper-launcher/internal/netutil"
	"vesper-launcher/internal/platform"
)

const DefaultAPIBaseURL = "https://vesper-account-api.vesper-account-api.workers.dev"

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{3,16}$`)

type AccountSyncConfig struct {
	RegisterUrl       string `json:"RegisterUrl"`
	LoginUrl          string `json:"LoginUrl"`
	CredentialInfoUrl string `json:"CredentialInfoUrl"`
	MeUrl             string `json:"MeUrl"`
	LogoutUrl         string `json:"LogoutUrl"`
}

type CloudSkinInfo struct {
	Username         string `json:"username"`
	UUID             string `json:"uuid"`
	OfflineUUID      string `json:"offlineUuid"`
	TextureValue     string `json:"textureValue"`
	TextureSignature string `json:"textureSignature"`
	TextureURL       string `json:"textureUrl"`
	UpdatedAtUTC     string `json:"updatedAtUtc"`
}

type VesperAccountService struct {
	mu           sync.RWMutex
	client       *http.Client
	config       AccountSyncConfig
	sessionToken string
	nickname     string
	avatarUrl    string
	hasAuth      bool
	onSyncUpdate func(nickname, avatarUrl string, friends []models.FriendEntry, requests []models.FriendRequest)
	onSkinUpdate func(skin *CloudSkinInfo)
	onExpired    func()

	relayMu          sync.Mutex
	hostRelayCancel  context.CancelFunc
	hostRelayRoomID  string
	guestRelayCancel context.CancelFunc
	guestRelayLn     net.Listener
}

func NewVesperAccountService(onSyncUpdate func(string, string, []models.FriendEntry, []models.FriendRequest)) *VesperAccountService {
	s := &VesperAccountService{
		client:       netutil.NewResilientHTTPClient(12 * time.Second),
		onSyncUpdate: onSyncUpdate,
	}
	s.loadConfig()
	s.loadState()
	return s
}

func (s *VesperAccountService) SetCallbacks(onSkinUpdate func(*CloudSkinInfo), onExpired func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onSkinUpdate = onSkinUpdate
	s.onExpired = onExpired
}

func (s *VesperAccountService) loadConfig() {
	candidates := []string{
		"account-sync.json",
		filepath.Join(platform.GetVesperConfigDir(), "account-sync.json"),
	}
	for _, p := range candidates {
		if b, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(b, &s.config)
			if s.config.LoginUrl != "" {
				break
			}
		}
	}
	if s.config.LoginUrl == "" {
		s.config = AccountSyncConfig{
			RegisterUrl:       DefaultAPIBaseURL + "/api/v1/auth/register",
			LoginUrl:          DefaultAPIBaseURL + "/api/v1/auth/login",
			CredentialInfoUrl: DefaultAPIBaseURL + "/api/v1/auth/credential-info",
			MeUrl:             DefaultAPIBaseURL + "/api/v1/auth/me",
			LogoutUrl:         DefaultAPIBaseURL + "/api/v1/auth/logout",
		}
	}
}

func (s *VesperAccountService) APIBaseURL() string {
	s.mu.RLock()
	me := s.config.MeUrl
	login := s.config.LoginUrl
	s.mu.RUnlock()

	for _, raw := range []string{me, login} {
		if raw == "" {
			continue
		}
		if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
			return u.Scheme + "://" + u.Host
		}
	}
	return DefaultAPIBaseURL
}

func (s *VesperAccountService) SessionToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sessionToken
}

func (s *VesperAccountService) loadState() {
	p := filepath.Join(platform.GetVesperConfigDir(), "vesper-account-state.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var data struct {
		Nickname     string `json:"nickname"`
		AvatarUrl    string `json:"avatarUrl"`
		SessionToken string `json:"sessionToken"`
		HasAuth      bool   `json:"hasAuth"`
	}
	if err := json.Unmarshal(b, &data); err == nil && data.SessionToken != "" {
		if data.Nickname == "Steve" {
			data.Nickname = ""
		}
		s.nickname = data.Nickname
		s.avatarUrl = data.AvatarUrl
		s.sessionToken = data.SessionToken
		s.hasAuth = data.HasAuth
	}
}

func (s *VesperAccountService) saveState() {
	dir := platform.GetVesperConfigDir()
	_ = os.MkdirAll(dir, 0755)
	p := filepath.Join(dir, "vesper-account-state.json")
	data := map[string]any{
		"nickname":     s.nickname,
		"avatarUrl":    s.avatarUrl,
		"sessionToken": s.sessionToken,
		"hasAuth":      s.hasAuth,
	}
	b, _ := json.MarshalIndent(data, "", "  ")
	_ = os.WriteFile(p, b, 0600)
}

func (s *VesperAccountService) IsAuthenticated() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hasAuth && s.sessionToken != ""
}

func (s *VesperAccountService) GetNickname() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.nickname
}

func (s *VesperAccountService) GetAvatarUrl() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.avatarUrl
}

func extractToken(jsonBytes []byte) string {
	var root map[string]any
	if err := json.Unmarshal(jsonBytes, &root); err != nil {
		return ""
	}
	candidates := []string{"accessToken", "token", "access_token", "sessionToken"}
	for _, k := range candidates {
		if val, ok := root[k].(string); ok && strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val)
		}
	}
	subContainers := []string{"session", "data", "auth", "result", "user"}
	for _, sub := range subContainers {
		if subObj, ok := root[sub].(map[string]any); ok {
			for _, k := range candidates {
				if val, ok := subObj[k].(string); ok && strings.TrimSpace(val) != "" {
					return strings.TrimSpace(val)
				}
			}
		}
	}
	return ""
}

func extractErrorMessage(jsonBytes []byte) string {
	var root map[string]any
	if err := json.Unmarshal(jsonBytes, &root); err != nil {
		return ""
	}
	candidates := []string{"message", "error", "detail"}
	for _, k := range candidates {
		if val, ok := root[k].(string); ok && strings.TrimSpace(val) != "" {
			msg := strings.TrimSpace(val)
			lower := strings.ToLower(msg)
			switch {
			case strings.Contains(lower, "account not found"):
				return "Аккаунт не найден"
			case strings.Contains(lower, "invalid credentials"):
				return "Неверный логин или пароль"
			case strings.Contains(lower, "invalid username"):
				return "Ник должен содержать 3–16 символов (латиница, цифры, _)"
			case strings.Contains(lower, "username and password are required"):
				return "Введите ник и пароль"
			case strings.Contains(lower, "already taken") || strings.Contains(lower, "already exists"):
				return "Этот никнейм уже занят"
			case strings.Contains(lower, "already friends"):
				return "Вы уже в друзьях"
			case strings.Contains(lower, "friend request already"):
				return "Запрос в друзья уже отправлен"
			case strings.Contains(lower, "cannot add yourself"):
				return "Нельзя добавить себя в друзья"
			case strings.Contains(lower, "friend request not found"):
				return "Заявка в друзья не найдена"
			case strings.Contains(lower, "friend not found"):
				return "Пользователь не найден в друзьях"
			case strings.Contains(lower, "avatar is too large"):
				return "Аватар слишком большой (максимум 256 КБ)"
			case strings.Contains(lower, "unsupported avatar format"):
				return "Неподдерживаемый формат аватара (PNG, JPG, WEBP)"
			case strings.Contains(lower, "token expired") || strings.Contains(lower, "invalid token"):
				return "Сессия истекла, войдите снова"
			default:
				return msg
			}
		}
	}
	return ""
}

func ValidateUsername(username string) error {
	u := strings.TrimSpace(username)
	if u == "" {
		return fmt.Errorf("введите ник")
	}
	if !usernamePattern.MatchString(u) {
		return fmt.Errorf("ник должен быть от 3 до 16 символов: латиница, цифры или _")
	}
	return nil
}

func (s *VesperAccountService) Login(username, password string) error {
	username = strings.TrimSpace(username)
	if err := ValidateUsername(username); err != nil {
		return err
	}
	if password == "" {
		return fmt.Errorf("введите пароль")
	}

	// 1. Fetch credential info (salt and iterations)
	infoUrl := fmt.Sprintf("%s?username=%s", s.config.CredentialInfoUrl, url.QueryEscape(username))
	resp, err := s.client.Get(infoUrl)
	if err != nil {
		return fmt.Errorf("сервер авторизации недоступен")
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("аккаунт '%s' не найден", username)
	}
	if resp.StatusCode != http.StatusOK {
		errMsg := extractErrorMessage(bodyBytes)
		if errMsg == "" {
			errMsg = fmt.Sprintf("код %d", resp.StatusCode)
		}
		return fmt.Errorf("%s", errMsg)
	}

	var credInfo struct {
		PasswordSalt       string `json:"passwordSalt"`
		PasswordIterations int    `json:"passwordIterations"`
	}
	if err := json.Unmarshal(bodyBytes, &credInfo); err != nil || credInfo.PasswordSalt == "" {
		return fmt.Errorf("неверный ответ сервера авторизации")
	}

	saltBytes, err := hex.DecodeString(credInfo.PasswordSalt)
	if err != nil {
		return fmt.Errorf("ошибка формата данных авторизации")
	}

	iters := credInfo.PasswordIterations
	if iters <= 0 {
		iters = 100000
	}

	dk := pbkdf2.Key([]byte(password), saltBytes, iters, 32, sha256.New)
	hashHex := hex.EncodeToString(dk)

	// 2. Submit login
	loginReq := map[string]string{
		"username":     username,
		"passwordHash": hashHex,
	}
	loginBytes, _ := json.Marshal(loginReq)
	loginResp, err := s.client.Post(s.config.LoginUrl, "application/json", bytes.NewReader(loginBytes))
	if err != nil {
		return fmt.Errorf("не удалось отправить запрос на вход")
	}
	defer loginResp.Body.Close()

	loginBody, _ := io.ReadAll(loginResp.Body)
	if loginResp.StatusCode != http.StatusOK {
		errMsg := extractErrorMessage(loginBody)
		if errMsg == "" {
			errMsg = fmt.Sprintf("ошибка входа (код %d)", loginResp.StatusCode)
		}
		return fmt.Errorf("%s", errMsg)
	}

	token := extractToken(loginBody)
	if token == "" {
		return fmt.Errorf("сервер не вернул токен сессии")
	}

	s.mu.Lock()
	s.nickname = username
	s.sessionToken = token
	s.hasAuth = true
	s.saveState()
	s.mu.Unlock()

	go s.RefreshSync(context.Background())
	return nil
}

func (s *VesperAccountService) Register(username, password string) error {
	username = strings.TrimSpace(username)
	if err := ValidateUsername(username); err != nil {
		return err
	}
	if len(password) < 6 {
		return fmt.Errorf("пароль должен содержать минимум 6 символов")
	}

	saltBytes := make([]byte, 16)
	_, _ = rand.Read(saltBytes)
	saltHex := hex.EncodeToString(saltBytes)
	iters := 100000

	dk := pbkdf2.Key([]byte(password), saltBytes, iters, 32, sha256.New)
	hashHex := hex.EncodeToString(dk)

	regReq := map[string]any{
		"username":           username,
		"passwordHash":       hashHex,
		"passwordSalt":       saltHex,
		"passwordIterations": iters,
	}
	regBytes, _ := json.Marshal(regReq)
	regResp, err := s.client.Post(s.config.RegisterUrl, "application/json", bytes.NewReader(regBytes))
	if err != nil {
		return fmt.Errorf("не удалось отправить запрос на регистрацию")
	}
	defer regResp.Body.Close()

	regBody, _ := io.ReadAll(regResp.Body)
	if regResp.StatusCode != http.StatusOK && regResp.StatusCode != http.StatusCreated {
		errMsg := extractErrorMessage(regBody)
		if errMsg == "" {
			errMsg = fmt.Sprintf("ошибка регистрации (код %d)", regResp.StatusCode)
		}
		return fmt.Errorf("%s", errMsg)
	}

	token := extractToken(regBody)
	if token == "" {
		return fmt.Errorf("сервер не вернул токен сессии")
	}

	s.mu.Lock()
	s.nickname = username
	s.sessionToken = token
	s.hasAuth = true
	s.saveState()
	s.mu.Unlock()

	go s.RefreshSync(context.Background())
	return nil
}

func (s *VesperAccountService) Logout() {
	s.mu.Lock()
	token := s.sessionToken
	logoutURL := s.config.LogoutUrl
	s.sessionToken = ""
	s.nickname = ""
	s.avatarUrl = ""
	s.hasAuth = false
	s.saveState()
	s.mu.Unlock()

	if token != "" && logoutURL != "" {
		req, _ := http.NewRequest("POST", logoutURL, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		_, _ = s.client.Do(req)
	}
}

func (s *VesperAccountService) doAuthenticatedPOST(ctx context.Context, path string, payload any) ([]byte, int, error) {
	token := s.SessionToken()
	if token == "" {
		return nil, http.StatusUnauthorized, fmt.Errorf("сначала войдите в аккаунт Vesper")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	endpoint := s.APIBaseURL() + path
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("сервер недоступен")
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractErrorMessage(body)
		if msg == "" {
			msg = fmt.Sprintf("ошибка сервера (код %d)", resp.StatusCode)
		}
		return body, resp.StatusCode, fmt.Errorf("%s", msg)
	}
	return body, resp.StatusCode, nil
}

func (s *VesperAccountService) doAuthenticatedGET(ctx context.Context, path string) ([]byte, int, error) {
	token := s.SessionToken()
	if token == "" {
		return nil, http.StatusUnauthorized, fmt.Errorf("сначала войдите в аккаунт Vesper")
	}
	endpoint := s.APIBaseURL() + path
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("сервер недоступен")
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractErrorMessage(body)
		if msg == "" {
			msg = fmt.Sprintf("ошибка сервера (код %d)", resp.StatusCode)
		}
		return body, resp.StatusCode, fmt.Errorf("%s", msg)
	}
	return body, resp.StatusCode, nil
}

func (s *VesperAccountService) UploadAvatar(imageBytes []byte, contentType string) (string, error) {
	if len(imageBytes) == 0 {
		return "", fmt.Errorf("файл аватара пуст")
	}
	if len(imageBytes) > 256*1024 {
		return "", fmt.Errorf("аватар превышает 256 КБ")
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "image/png"
	}

	payload := map[string]string{
		"contentType": contentType,
		"imageBase64": base64.StdEncoding.EncodeToString(imageBytes),
	}
	body, _, err := s.doAuthenticatedPOST(context.Background(), "/api/v1/profile/avatar", payload)
	if err != nil {
		return "", err
	}

	var parsed struct {
		Avatar any `json:"avatar"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		if avatarStr := extractAvatarUrl(parsed.Avatar); avatarStr != "" {
			s.mu.Lock()
			s.avatarUrl = avatarStr
			s.mu.Unlock()
			return avatarStr, nil
		}
	}
	return "", nil
}

func (s *VesperAccountService) SendFriendRequest(targetUsername string) error {
	targetUsername = strings.TrimSpace(targetUsername)
	if err := ValidateUsername(targetUsername); err != nil {
		return err
	}
	_, _, err := s.doAuthenticatedPOST(context.Background(), "/api/v1/friends/request", map[string]string{
		"username": targetUsername,
	})
	if err != nil {
		return err
	}
	go s.RefreshSync(context.Background())
	return nil
}

func (s *VesperAccountService) RespondFriendRequest(requestID string, action string) error {
	var idNum int64
	_, _ = fmt.Sscanf(strings.TrimSpace(requestID), "%d", &idNum)
	if idNum <= 0 {
		return fmt.Errorf("некорректный ID заявки")
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "accept" && action != "decline" {
		return fmt.Errorf("некорректное действие")
	}
	_, _, err := s.doAuthenticatedPOST(context.Background(), "/api/v1/friends/respond", map[string]any{
		"requestId": idNum,
		"action":    action,
	})
	if err != nil {
		return err
	}
	go s.RefreshSync(context.Background())
	return nil
}

func (s *VesperAccountService) RemoveFriend(targetUsername string) error {
	targetUsername = strings.TrimSpace(targetUsername)
	if targetUsername == "" {
		return fmt.Errorf("не указан ник друга")
	}
	_, _, err := s.doAuthenticatedPOST(context.Background(), "/api/v1/friends/remove", map[string]string{
		"username": targetUsername,
	})
	if err != nil {
		return err
	}
	go s.RefreshSync(context.Background())
	return nil
}

func (s *VesperAccountService) PingPresence(ctx context.Context, activityKind, activityName, versionID string) {
	if !s.IsAuthenticated() {
		return
	}
	payload := map[string]any{
		"activityKind": activityKind,
		"isJoinable":   false,
	}
	if activityName != "" {
		payload["activityName"] = activityName
	}
	if versionID != "" {
		payload["versionId"] = versionID
	}
	_, _, _ = s.doAuthenticatedPOST(ctx, "/api/v1/presence/ping", payload)
}

func extractAvatarUrl(avatar any) string {
	if avatar == nil {
		return ""
	}
	if str, ok := avatar.(string); ok {
		return strings.TrimSpace(str)
	}
	m, ok := avatar.(map[string]any)
	if !ok {
		return ""
	}
	for _, k := range []string{"url", "imageUrl"} {
		if u, ok := m[k].(string); ok && strings.TrimSpace(u) != "" {
			return strings.TrimSpace(u)
		}
	}
	if b64, ok := m["imageBase64"].(string); ok && strings.TrimSpace(b64) != "" {
		ct := "image/png"
		if c, ok := m["contentType"].(string); ok && strings.TrimSpace(c) != "" {
			ct = strings.TrimSpace(c)
		}
		return fmt.Sprintf("data:%s;base64,%s", ct, strings.TrimSpace(b64))
	}
	return ""
}

func buildInitials(name string) string {
	t := strings.TrimSpace(name)
	if t == "" {
		return "AV"
	}
	if len(t) >= 2 {
		return strings.ToUpper(t[:2])
	}
	return strings.ToUpper(t)
}

func (s *VesperAccountService) RefreshSync(ctx context.Context) {
	s.mu.RLock()
	token := s.sessionToken
	meUrl := s.config.MeUrl
	onExpired := s.onExpired
	onSkin := s.onSkinUpdate
	s.mu.RUnlock()

	if token == "" || meUrl == "" {
		return
	}

	// 1. Fetch user profile, avatar and skin
	req, err := http.NewRequestWithContext(ctx, "GET", meUrl, nil)
	if err == nil {
		req.Header.Set("Authorization", "Bearer "+token)
		resp, errDo := s.client.Do(req)
		if errDo == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusUnauthorized {
				s.mu.Lock()
				s.sessionToken = ""
				s.hasAuth = false
				s.avatarUrl = ""
				s.saveState()
				s.mu.Unlock()
				if onExpired != nil {
					onExpired()
				}
				return
			}
			if resp.StatusCode == http.StatusOK {
				body, _ := io.ReadAll(resp.Body)
				var profileData struct {
					User struct {
						Username string `json:"username"`
					} `json:"user"`
					Avatar any            `json:"avatar"`
					Skin   *CloudSkinInfo `json:"skin"`
				}
				if json.Unmarshal(body, &profileData) == nil {
					avatarStr := extractAvatarUrl(profileData.Avatar)
					s.mu.Lock()
					if profileData.User.Username != "" {
						s.nickname = profileData.User.Username
					}
					if avatarStr != "" {
						s.avatarUrl = avatarStr
					}
					s.mu.Unlock()
					if profileData.Skin != nil && onSkin != nil {
						onSkin(profileData.Skin)
					}
				}
			}
		}
	}

	// 2. Fetch friends list
	baseMe, errBase := url.Parse(meUrl)
	var friendEntries []models.FriendEntry
	var reqEntries []models.FriendRequest
	if errBase == nil {
		baseMe.Path = "/api/v1/friends"
		friendsUrl := baseMe.String()
		fReq, errFReq := http.NewRequestWithContext(ctx, "GET", friendsUrl, nil)
		if errFReq == nil {
			fReq.Header.Set("Authorization", "Bearer "+token)
			fResp, errFDo := s.client.Do(fReq)
			if errFDo == nil {
				defer fResp.Body.Close()
				if fResp.StatusCode == http.StatusOK {
					fBody, _ := io.ReadAll(fResp.Body)
					var fData struct {
						Friends []struct {
							ID           any    `json:"id"`
							Username     string `json:"username"`
							IsOnline     bool   `json:"isOnline"`
							ActivityKind string `json:"activityKind"`
							ActivityName string `json:"activityName"`
							VersionID    string `json:"versionId"`
							Server       string `json:"server"`
							JoinHost     string `json:"joinHost"`
							JoinPort     any    `json:"joinPort"`
							RelayRoomID  string `json:"relayRoomId"`
							Avatar       any    `json:"avatar"`
						} `json:"friends"`
						IncomingRequests []struct {
							ID   any `json:"id"`
							User struct {
								Username string `json:"username"`
								Avatar   any    `json:"avatar"`
							} `json:"user"`
							CreatedAtUtc string `json:"createdAtUtc"`
						} `json:"incomingRequests"`
					}
					if json.Unmarshal(fBody, &fData) == nil {
						for _, f := range fData.Friends {
							u := strings.TrimSpace(f.Username)
							if u == "" {
								u = "Unknown"
							}
							avatarUrl := extractAvatarUrl(f.Avatar)
							placeholder := buildInitials(u)

							presenceText := "Офлайн"
							activityText := ""
							joinAddr := ""
							if f.JoinHost != "" {
								if f.JoinPort != nil {
									joinAddr = fmt.Sprintf("%s:%v", f.JoinHost, f.JoinPort)
								} else {
									joinAddr = f.JoinHost
								}
							}
							if f.IsOnline {
								presenceText = "В сети"
								if f.ActivityKind == "game" || f.ActivityKind == "in_game" || f.ActivityKind == "singleplayer" || f.ActivityKind == "multiplayer" {
									presenceText = "В игре"
									if f.ActivityName != "" {
										activityText = "Играет в " + f.ActivityName
									} else {
										activityText = "Играет в Minecraft"
									}
								}
							}

							friendEntries = append(friendEntries, models.FriendEntry{
								ID:                fmt.Sprintf("%v", f.ID),
								Nickname:          u,
								Username:          u,
								AvatarUrl:         avatarUrl,
								AvatarPlaceholder: placeholder,
								IsOnline:          f.IsOnline,
								PresenceText:      presenceText,
								ActivityText:      activityText,
								VersionText:       f.VersionID,
								JoinAddressText:   joinAddr,
								CanConnect:        f.IsOnline && (joinAddr != "" || f.RelayRoomID != ""),
								Server:            f.Server,
								RelayRoomId:       f.RelayRoomID,
							})
						}
						for _, r := range fData.IncomingRequests {
							u := strings.TrimSpace(r.User.Username)
							if u == "" {
								u = "Unknown"
							}
							avatarUrl := extractAvatarUrl(r.User.Avatar)
							placeholder := buildInitials(u)
							reqId := fmt.Sprintf("%v", r.ID)
							subtitle := "Запрос в друзья"
							if r.CreatedAtUtc != "" {
								subtitle = "Отправлен " + strings.Split(r.CreatedAtUtc, "T")[0]
							}
							reqEntries = append(reqEntries, models.FriendRequest{
								ID:                reqId,
								RequestId:         reqId,
								Sender:            u,
								Username:          u,
								FromUser:          u,
								AvatarUrl:         avatarUrl,
								AvatarPlaceholder: placeholder,
								SentTime:          r.CreatedAtUtc,
								CreatedAt:         r.CreatedAtUtc,
								SubtitleText:      subtitle,
							})
						}
					}
				}
			}
		}
	}

	if s.onSyncUpdate != nil {
		s.mu.RLock()
		nick := s.nickname
		avatar := s.avatarUrl
		s.mu.RUnlock()
		s.onSyncUpdate(nick, avatar, friendEntries, reqEntries)
	}
}

// StartBackgroundLoop runs the periodic profile, presence, and friend sync every 15 seconds.
func (s *VesperAccountService) StartBackgroundLoop(ctx context.Context) {
	if s.IsAuthenticated() {
		go s.RefreshSync(ctx)
		go s.PingPresence(ctx, "launcher", "", "")
	}

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.IsAuthenticated() {
				s.PingPresence(ctx, "launcher", "", "")
				s.RefreshSync(ctx)
			}
		}
	}
}
