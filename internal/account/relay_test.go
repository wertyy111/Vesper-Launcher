package account

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"vesper-launcher/internal/models"
)

func TestFriendRelayEndToEnd(t *testing.T) {
	// 1. Mock Host's Minecraft LAN TCP server (echoes with prefix)
	lanLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lanLn.Close()
	lanPort := lanLn.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			c, err := lanLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 1024)
				n, err := conn.Read(buf)
				if err == nil && n > 0 {
					_, _ = conn.Write(append([]byte("ECHO:"), buf[:n]...))
				}
			}(c)
		}
	}()

	// 2. Mock Cloudflare Worker Relay Server (HTTP + WebSocket pair)
	var mu sync.Mutex
	var activeRoomID string
	pendingConns := []map[string]any{}
	type peerPair struct {
		host  *websocket.Conn
		guest *websocket.Conn
	}
	pairs := make(map[string]*peerPair)
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/presence/ping":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			if rid, _ := body["relayRoomId"].(string); rid != "" {
				activeRoomID = rid
			}
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))

		case "/api/v1/relay/connect":
			mu.Lock()
			rid := activeRoomID
			connID := "conn-1"
			wsBase := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/relay/ws"
			pendingConns = append(pendingConns, map[string]any{
				"connectionId": connID,
				"roomId":       rid,
				"webSocketUrl": wsBase + "?connectionId=" + connID + "&role=host",
			})
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":           true,
				"roomId":       rid,
				"connectionId": connID,
				"webSocketUrl": wsBase + "?connectionId=" + connID + "&role=guest",
			})

		case "/api/v1/relay/host/pending":
			mu.Lock()
			list := append([]map[string]any(nil), pendingConns...)
			pendingConns = nil
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":          true,
				"connections": list,
			})

		case "/api/v1/relay/ws":
			connID := r.URL.Query().Get("connectionId")
			role := r.URL.Query().Get("role")
			ws, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			mu.Lock()
			p, ok := pairs[connID]
			if !ok {
				p = &peerPair{}
				pairs[connID] = p
			}
			if role == "host" {
				p.host = ws
			} else {
				p.guest = ws
			}
			hostWS, guestWS := p.host, p.guest
			mu.Unlock()

			if hostWS != nil && guestWS != nil {
				pipe := func(src, dst *websocket.Conn) {
					for {
						mt, data, err := src.ReadMessage()
						if err != nil {
							_ = dst.Close()
							return
						}
						if err := dst.WriteMessage(mt, data); err != nil {
							return
						}
					}
				}
				go pipe(hostWS, guestWS)
				go pipe(guestWS, hostWS)
			}

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 3. Start Host Relay & Guest Proxy
	hostSvc := &VesperAccountService{
		client:       srv.Client(),
		config:       AccountSyncConfig{MeUrl: srv.URL + "/api/v1/auth/me"},
		sessionToken: "host-tok",
		nickname:     "HostPlayer",
		hasAuth:      true,
	}
	roomID, err := hostSvc.StartHostRelay(lanPort, "1.21.4")
	if err != nil {
		t.Fatalf("StartHostRelay failed: %v", err)
	}
	defer hostSvc.StopHostRelay()

	guestSvc := &VesperAccountService{
		client:       srv.Client(),
		config:       AccountSyncConfig{MeUrl: srv.URL + "/api/v1/auth/me"},
		sessionToken: "guest-tok",
		nickname:     "GuestPlayer",
		hasAuth:      true,
	}
	friends := []models.FriendEntry{
		{
			Username:    "HostPlayer",
			IsOnline:    true,
			RelayRoomId: roomID,
			VersionText: "1.21.4",
		},
	}

	gHost, gPort, direct, ver, err := guestSvc.ConnectToFriend("HostPlayer", friends)
	if err != nil {
		t.Fatalf("ConnectToFriend failed: %v", err)
	}
	defer guestSvc.StopGuestRelay()
	if direct || gHost != "127.0.0.1" || gPort <= 0 || ver != "1.21.4" {
		t.Fatalf("unexpected ConnectToFriend result: host=%s port=%d direct=%v ver=%s", gHost, gPort, direct, ver)
	}

	// 4. Dial guest local proxy and verify data round-trips through relay to Host LAN server
	clientConn, err := net.DialTimeout("tcp", net.JoinHostPort(gHost, strconv.Itoa(gPort)), 3*time.Second)
	if err != nil {
		t.Fatalf("dial guest proxy failed: %v", err)
	}
	defer clientConn.Close()
	_ = clientConn.SetDeadline(time.Now().Add(5 * time.Second))

	if _, err := clientConn.Write([]byte("HELLO-MINECRAFT")); err != nil {
		t.Fatalf("write to guest proxy failed: %v", err)
	}
	respBytes, err := io.ReadAll(clientConn)
	if err != nil && len(respBytes) == 0 {
		t.Fatalf("read from guest proxy failed: %v", err)
	}
	if string(respBytes) != "ECHO:HELLO-MINECRAFT" {
		t.Fatalf("expected 'ECHO:HELLO-MINECRAFT', got %q", string(respBytes))
	}
}

func TestConnectToFriendDirectIP(t *testing.T) {
	svc := &VesperAccountService{}
	friends := []models.FriendEntry{
		{
			Username:        "DirectHost",
			IsOnline:        true,
			JoinAddressText: "mc.example.org:25577",
			VersionText:     "1.20.1",
		},
	}
	host, port, direct, ver, err := svc.ConnectToFriend("DirectHost", friends)
	if err != nil {
		t.Fatalf("ConnectToFriend direct failed: %v", err)
	}
	if !direct || host != "mc.example.org" || port != 25577 || ver != "1.20.1" {
		t.Fatalf("unexpected direct result: host=%s port=%d direct=%v ver=%s", host, port, direct, ver)
	}
}
