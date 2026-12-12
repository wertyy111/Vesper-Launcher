package telemetry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestReporterCapturesActionBreadcrumbsScrubsSecretsAndDedups(t *testing.T) {
	var hits atomic.Int32
	var received ErrorReport

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/telemetry/errors" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatalf("decode report: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	rep := NewReporter("1.0.68", srv.URL)
	for i := 0; i < 25; i++ {
		rep.RecordAction("mods", "Поиск модов", "sodium")
	}
	rep.RecordAction("main", "Запуск игры", "optifine-1.16.5")

	sent, err := rep.ReportErrorSync(
		"minecraft.launch",
		"error",
		"",
		"Exit code 255",
		"stack trace here",
		"Steve",
		map[string]string{
			"version":  "optifine-1.16.5",
			"password": "should-never-be-sent",
			"token":    "secret-jwt",
		},
	)
	if err != nil || !sent {
		t.Fatalf("ReportErrorSync failed: sent=%v err=%v", sent, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 telemetry POST, got %d", hits.Load())
	}
	if len(received.Breadcrumbs) != maxBreadcrumbs {
		t.Fatalf("expected capped %d breadcrumbs, got %d", maxBreadcrumbs, len(received.Breadcrumbs))
	}
	if received.Section != "main" || received.Action != "Запуск игры: optifine-1.16.5" {
		t.Fatalf("unexpected section/action context: %q / %q", received.Section, received.Action)
	}
	if _, hasPass := received.Context["password"]; hasPass {
		t.Fatalf("expected password key to be scrubbed from context")
	}
	if _, hasTok := received.Context["token"]; hasTok {
		t.Fatalf("expected token key to be scrubbed from context")
	}
	if received.Context["version"] != "optifine-1.16.5" {
		t.Fatalf("expected version context preserved, got %+v", received.Context)
	}

	// Duplicate error within 60s should be deduplicated
	sentDup, err := rep.ReportErrorSync("minecraft.launch", "error", "", "Exit code 255", "", "Steve", nil)
	if err != nil || sentDup {
		t.Fatalf("expected duplicate report to be skipped, got sent=%v err=%v", sentDup, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected hits to remain 1 after dedup, got %d", hits.Load())
	}
}
