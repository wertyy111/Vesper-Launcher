package account

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"vesper-launcher/internal/models"
)

type relayConnectResponse struct {
	Ok            bool   `json:"ok"`
	Error         string `json:"error"`
	RoomID        string `json:"roomId"`
	ConnectionID  string `json:"connectionId"`
	TransportMode string `json:"transportMode"`
	WebSocketURL  string `json:"webSocketUrl"`
}

type relayHostPendingResponse struct {
	Ok          bool `json:"ok"`
	Connections []struct {
		ConnectionID  string `json:"connectionId"`
		RoomID        string `json:"roomId"`
		GuestUsername string `json:"guestUsername"`
		WebSocketURL  string `json:"webSocketUrl"`
	} `json:"connections"`
}

func randomRoomID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "room-" + hex.EncodeToString(b[:])
}

func (s *VesperAccountService) StartHostRelay(lanPort int, versionID string) (string, error) {
	if !s.IsAuthenticated() {
		return "", fmt.Errorf("войдите в аккаунт Vesper, чтобы делиться миром")
	}
	if lanPort <= 0 || lanPort > 65535 {
		return "", fmt.Errorf("некорректный порт LAN: %d", lanPort)
	}

	s.StopHostRelay()

	roomID := randomRoomID()
	ctx, cancel := context.WithCancel(context.Background())

	s.relayMu.Lock()
	s.hostRelayCancel = cancel
	s.hostRelayRoomID = roomID
	s.relayMu.Unlock()

	payload := map[string]any{
		"activityKind":       "game",
		"activityName":       fmt.Sprintf("LAN (%s)", strings.TrimSpace(versionID)),
		"versionId":          versionID,
		"isJoinable":         true,
		"joinHost":           "relay",
		"joinPort":           lanPort,
		"relayRoomId":        roomID,
		"relayTransportMode": "ws-relay-v1",
	}
	_, _, err := s.doAuthenticatedPOST(ctx, "/api/v1/presence/ping", payload)
	if err != nil {
		cancel()
		return "", err
	}

	go s.runHostRelayLoop(ctx, lanPort)
	return roomID, nil
}

func (s *VesperAccountService) StopHostRelay() {
	s.relayMu.Lock()
	cancel := s.hostRelayCancel
	s.hostRelayCancel = nil
	s.hostRelayRoomID = ""
	s.relayMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if s.IsAuthenticated() {
		go s.PingPresence(context.Background(), "launcher", "", "")
	}
}

func (s *VesperAccountService) runHostRelayLoop(ctx context.Context, lanPort int) {
	seen := make(map[string]struct{})
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			body, status, err := s.doAuthenticatedGET(ctx, "/api/v1/relay/host/pending")
			if err != nil || status != http.StatusOK {
				continue
			}
			var pending relayHostPendingResponse
			if json.Unmarshal(body, &pending) != nil || !pending.Ok {
				continue
			}
			for _, conn := range pending.Connections {
				if conn.ConnectionID == "" || conn.WebSocketURL == "" {
					continue
				}
				if _, exists := seen[conn.ConnectionID]; exists {
					continue
				}
				seen[conn.ConnectionID] = struct{}{}
				go s.handleHostRelayConnection(ctx, conn.WebSocketURL, lanPort)
			}
		}
	}
}

func (s *VesperAccountService) handleHostRelayConnection(ctx context.Context, wsURL string, lanPort int) {
	targetAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(lanPort))
	tcpConn, err := net.DialTimeout("tcp", targetAddr, 5*time.Second)
	if err != nil {
		return
	}
	wsConn, err := s.dialRelayWebSocket(ctx, wsURL)
	if err != nil {
		_ = tcpConn.Close()
		return
	}
	bridgeTCPAndWebSocket(ctx, tcpConn, wsConn)
}

func (s *VesperAccountService) StopGuestRelay() {
	s.relayMu.Lock()
	cancel := s.guestRelayCancel
	ln := s.guestRelayLn
	s.guestRelayCancel = nil
	s.guestRelayLn = nil
	s.relayMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if ln != nil {
		_ = ln.Close()
	}
}

func (s *VesperAccountService) ConnectToFriend(friendUsername string, friends []models.FriendEntry) (host string, port int, direct bool, versionHint string, err error) {
	target := strings.TrimSpace(friendUsername)
	if target == "" {
		return "", 0, false, "", fmt.Errorf("не указан ник друга")
	}

	var roomID string
	var joinAddr string
	for _, f := range friends {
		if strings.EqualFold(f.Username, target) || strings.EqualFold(f.Nickname, target) {
			roomID = strings.TrimSpace(f.RelayRoomId)
			joinAddr = strings.TrimSpace(f.JoinAddressText)
			versionHint = strings.TrimSpace(f.VersionText)
			break
		}
	}

	if roomID == "" && joinAddr == "" {
		return "", 0, false, versionHint, fmt.Errorf("друг %s сейчас не в открытой игре", target)
	}

	if roomID != "" {
		if !s.IsAuthenticated() {
			return "", 0, false, versionHint, fmt.Errorf("войдите в аккаунт Vesper для подключения через релей")
		}
		firstWS, err := s.requestGuestRelayWS(context.Background(), roomID, target)
		if err != nil {
			return "", 0, false, versionHint, err
		}

		s.StopGuestRelay()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", 0, false, versionHint, fmt.Errorf("не удалось открыть локальный прокси-порт: %w", err)
		}
		ctx, cancel := context.WithCancel(context.Background())

		s.relayMu.Lock()
		s.guestRelayCancel = cancel
		s.guestRelayLn = ln
		s.relayMu.Unlock()

		localPort := ln.Addr().(*net.TCPAddr).Port
		go s.acceptGuestRelayLoop(ctx, ln, roomID, target, firstWS)
		return "127.0.0.1", localPort, false, versionHint, nil
	}

	// Direct IP/host connection
	h, pStr, splitErr := net.SplitHostPort(joinAddr)
	if splitErr != nil {
		return joinAddr, 25565, true, versionHint, nil
	}
	p, convErr := strconv.Atoi(pStr)
	if convErr != nil || p <= 0 {
		p = 25565
	}
	return h, p, true, versionHint, nil
}

func (s *VesperAccountService) requestGuestRelayWS(ctx context.Context, roomID, targetUsername string) (string, error) {
	payload := map[string]string{
		"roomId": roomID,
	}
	if targetUsername != "" {
		payload["targetUsername"] = targetUsername
	}
	body, status, err := s.doAuthenticatedPOST(ctx, "/api/v1/relay/connect", payload)
	if err != nil {
		return "", err
	}
	var res relayConnectResponse
	if json.Unmarshal(body, &res) != nil {
		return "", fmt.Errorf("ошибка ответа релея (%d)", status)
	}
	if !res.Ok || res.WebSocketURL == "" {
		if res.Error != "" {
			return "", fmt.Errorf("%s", res.Error)
		}
		return "", fmt.Errorf("не удалось подключиться к комнате друга (%d)", status)
	}
	return res.WebSocketURL, nil
}

func (s *VesperAccountService) acceptGuestRelayLoop(ctx context.Context, ln net.Listener, roomID, targetUsername, firstWS string) {
	pendingWS := firstWS
	for {
		tcpConn, err := ln.Accept()
		if err != nil {
			return
		}
		wsURL := pendingWS
		pendingWS = ""
		go func(c net.Conn, preURL string) {
			var err error
			if preURL == "" {
				preURL, err = s.requestGuestRelayWS(ctx, roomID, targetUsername)
				if err != nil {
					_ = c.Close()
					return
				}
			}
			wsConn, err := s.dialRelayWebSocket(ctx, preURL)
			if err != nil {
				_ = c.Close()
				return
			}
			bridgeTCPAndWebSocket(ctx, c, wsConn)
		}(tcpConn, wsURL)
	}
}

func (s *VesperAccountService) dialRelayWebSocket(ctx context.Context, wsURL string) (*websocket.Conn, error) {
	token := s.SessionToken()
	headers := http.Header{}
	if token != "" {
		headers.Set("Authorization", "Bearer "+token)
	}
	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	wsConn, _, err := dialer.DialContext(ctx, wsURL, headers)
	if err != nil {
		return nil, err
	}
	return wsConn, nil
}

func bridgeTCPAndWebSocket(ctx context.Context, tcpConn net.Conn, wsConn *websocket.Conn) {
	var once sync.Once
	closeBoth := func() {
		once.Do(func() {
			_ = tcpConn.Close()
			_ = wsConn.Close()
		})
	}
	defer closeBoth()

	done := make(chan struct{}, 2)

	// Cancel watcher
	stopWatch := make(chan struct{})
	defer close(stopWatch)
	go func() {
		select {
		case <-ctx.Done():
			closeBoth()
		case <-stopWatch:
		}
	}()

	// TCP -> WebSocket
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := tcpConn.Read(buf)
			if n > 0 {
				if werr := wsConn.WriteMessage(websocket.BinaryMessage, buf[:n]); werr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		closeBoth()
		done <- struct{}{}
	}()

	// WebSocket -> TCP
	go func() {
		for {
			msgType, data, err := wsConn.ReadMessage()
			if err != nil {
				break
			}
			if msgType != websocket.BinaryMessage && msgType != websocket.TextMessage {
				continue
			}
			if len(data) > 0 {
				if _, werr := writeAll(tcpConn, data); werr != nil {
					break
				}
			}
		}
		closeBoth()
		done <- struct{}{}
	}()

	<-done
	<-done
}

func writeAll(w io.Writer, data []byte) (int, error) {
	written := 0
	for written < len(data) {
		n, err := w.Write(data[written:])
		written += n
		if err != nil {
			return written, err
		}
	}
	return written, nil
}
