package telemetry

import (
	"bytes"
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"vesper-launcher/internal/netutil"
)

const (
	DefaultAPIBaseURL    = "https://vesper-account-api.vesper-account-api.workers.dev"
	maxBreadcrumbs       = 20
	dedupWindow          = 60 * time.Second
	maxMessageLen        = 2000
	maxStackLen          = 4000
	maxBreadcrumbEntries = 20
)

type Breadcrumb struct {
	At      string `json:"at"`
	Section string `json:"section"`
	Action  string `json:"action"`
	Detail  string `json:"detail,omitempty"`
}

type ErrorReport struct {
	AppVersion  string            `json:"appVersion"`
	OS          string            `json:"os"`
	Arch        string            `json:"arch"`
	Username    string            `json:"username,omitempty"`
	Section     string            `json:"section,omitempty"`
	Action      string            `json:"action,omitempty"`
	Source      string            `json:"source"`
	Severity    string            `json:"severity"`
	Message     string            `json:"message"`
	Stack       string            `json:"stack,omitempty"`
	Breadcrumbs []Breadcrumb      `json:"breadcrumbs,omitempty"`
	Context     map[string]string `json:"context,omitempty"`
}

type Reporter struct {
	mu          sync.Mutex
	apiBaseURL  string
	appVersion  string
	client      *http.Client
	breadcrumbs []Breadcrumb
	lastSection string
	lastAction  string
	recentSent  map[string]time.Time
}

func NewReporter(appVersion, apiBaseURL string) *Reporter {
	base := strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	if base == "" {
		base = DefaultAPIBaseURL
	}
	ver := strings.TrimSpace(appVersion)
	if ver == "" {
		ver = "dev"
	}
	return &Reporter{
		apiBaseURL: base,
		appVersion: ver,
		client:     netutil.NewResilientHTTPClient(6 * time.Second),
		recentSent: make(map[string]time.Time),
	}
}

func clampStr(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

// RecordAction stores the user's latest UI/launcher step for bug context.
func (r *Reporter) RecordAction(section, action, detail string) {
	if r == nil {
		return
	}
	sec := clampStr(section, 48)
	act := clampStr(action, 120)
	det := clampStr(detail, 240)
	if act == "" && det == "" {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if sec != "" {
		r.lastSection = sec
	} else {
		sec = r.lastSection
	}
	if act != "" {
		if det != "" {
			r.lastAction = clampStr(act+": "+det, 240)
		} else {
			r.lastAction = act
		}
	}

	r.breadcrumbs = append(r.breadcrumbs, Breadcrumb{
		At:      time.Now().UTC().Format(time.RFC3339),
		Section: sec,
		Action:  act,
		Detail:  det,
	})
	if len(r.breadcrumbs) > maxBreadcrumbs {
		r.breadcrumbs = append([]Breadcrumb(nil), r.breadcrumbs[len(r.breadcrumbs)-maxBreadcrumbs:]...)
	}
}

func sanitizeContext(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string)
	for k, v := range in {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" || strings.Contains(lk, "pass") || strings.Contains(lk, "token") || strings.Contains(lk, "secret") || strings.Contains(lk, "auth") {
			continue
		}
		out[clampStr(k, 48)] = clampStr(v, 240)
		if len(out) >= 16 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (r *Reporter) buildReport(source, severity, actionHint, message, stack, username string, ctx map[string]string) (ErrorReport, bool) {
	msg := clampStr(message, maxMessageLen)
	if msg == "" {
		return ErrorReport{}, false
	}
	src := clampStr(source, 80)
	if src == "" {
		src = "launcher"
	}
	sev := strings.ToLower(strings.TrimSpace(severity))
	if sev != "warn" && sev != "warning" && sev != "fatal" {
		sev = "error"
	}

	now := time.Now()
	dedupKey := src + "|" + msg

	r.mu.Lock()
	defer r.mu.Unlock()

	for k, ts := range r.recentSent {
		if now.Sub(ts) > dedupWindow {
			delete(r.recentSent, k)
		}
	}
	if last, ok := r.recentSent[dedupKey]; ok && now.Sub(last) < dedupWindow {
		return ErrorReport{}, false
	}
	r.recentSent[dedupKey] = now

	crumbs := make([]Breadcrumb, len(r.breadcrumbs))
	copy(crumbs, r.breadcrumbs)
	if len(crumbs) > maxBreadcrumbEntries {
		crumbs = crumbs[len(crumbs)-maxBreadcrumbEntries:]
	}

	act := clampStr(actionHint, 240)
	if act == "" {
		act = r.lastAction
	}

	return ErrorReport{
		AppVersion:  r.appVersion,
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		Username:    clampStr(username, 32),
		Section:     r.lastSection,
		Action:      act,
		Source:      src,
		Severity:    sev,
		Message:     msg,
		Stack:       clampStr(stack, maxStackLen),
		Breadcrumbs: crumbs,
		Context:     sanitizeContext(ctx),
	}, true
}

// ReportError sends a sanitized crash/error report asynchronously to the backend server.
func (r *Reporter) ReportError(source, severity, actionHint, message, stack, username string, ctx map[string]string) {
	if r == nil {
		return
	}
	report, shouldSend := r.buildReport(source, severity, actionHint, message, stack, username, ctx)
	if !shouldSend {
		return
	}
	go func() {
		_ = r.send(report)
	}()
}

// ReportErrorSync sends a report synchronously (primarily for deterministic verification in tests).
func (r *Reporter) ReportErrorSync(source, severity, actionHint, message, stack, username string, ctx map[string]string) (bool, error) {
	if r == nil {
		return false, nil
	}
	report, shouldSend := r.buildReport(source, severity, actionHint, message, stack, username, ctx)
	if !shouldSend {
		return false, nil
	}
	return true, r.send(report)
}

func (r *Reporter) send(report ErrorReport) error {
	payload, err := json.Marshal(report)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, r.apiBaseURL+"/api/v1/telemetry/errors", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "VesperLauncher/"+r.appVersion)

	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}
