package netutil

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type cachedDNS struct {
	ips       []string
	expiresAt time.Time
}

var (
	dnsMu    sync.RWMutex
	dnsCache = make(map[string]cachedDNS)
	dohHTTP  = &http.Client{Timeout: 4 * time.Second}
)

// NewResilientHTTPClient creates an HTTP client that uses standard DNS for localhost/IPs
// and automatically falls back to (or prefers for *.workers.dev) DNS-over-HTTPS (1.1.1.1 / 8.8.8.8)
// when local ISP DNS returns unreachable/poisoned addresses.
func NewResilientHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	transport := &http.Transport{
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return dialer.DialContext(ctx, network, addr)
			}
			lowHost := strings.ToLower(strings.TrimSpace(host))
			if lowHost == "localhost" || net.ParseIP(lowHost) != nil {
				return dialer.DialContext(ctx, network, addr)
			}

			if strings.HasSuffix(lowHost, ".workers.dev") {
				if ips := resolveViaDoHCached(ctx, lowHost); len(ips) > 0 {
					for _, ip := range ips {
						if conn, dialErr := dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ip, port)); dialErr == nil {
							return conn, nil
						}
					}
				}
				return dialer.DialContext(ctx, network, addr)
			}

			conn, dialErr := dialer.DialContext(ctx, network, addr)
			if dialErr == nil {
				return conn, nil
			}
			if ips := resolveViaDoHCached(ctx, lowHost); len(ips) > 0 {
				for _, ip := range ips {
					if c2, err2 := dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ip, port)); err2 == nil {
						return c2, nil
					}
				}
			}
			return nil, dialErr
		},
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

func resolveViaDoHCached(ctx context.Context, host string) []string {
	now := time.Now()
	dnsMu.RLock()
	if entry, ok := dnsCache[host]; ok && now.Before(entry.expiresAt) && len(entry.ips) > 0 {
		out := append([]string(nil), entry.ips...)
		dnsMu.RUnlock()
		return out
	}
	dnsMu.RUnlock()

	endpoints := []string{
		"https://1.1.1.1/dns-query?name=" + host + "&type=A",
		"https://8.8.8.8/resolve?name=" + host + "&type=A",
	}

	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := dohHTTP.Do(req)
		if err != nil {
			continue
		}
		var parsed struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		decErr := json.NewDecoder(resp.Body).Decode(&parsed)
		resp.Body.Close()
		if decErr != nil {
			continue
		}
		var ips []string
		for _, ans := range parsed.Answer {
			if ans.Type == 1 && net.ParseIP(strings.TrimSpace(ans.Data)) != nil {
				ips = append(ips, strings.TrimSpace(ans.Data))
			}
		}
		if len(ips) > 0 {
			dnsMu.Lock()
			dnsCache[host] = cachedDNS{
				ips:       ips,
				expiresAt: now.Add(5 * time.Minute),
			}
			dnsMu.Unlock()
			return ips
		}
	}
	return nil
}
