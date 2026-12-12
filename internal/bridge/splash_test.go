package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"vesper-launcher/internal/state"
)

func TestNotifySplashReadySignalsOnce(t *testing.T) {
	var hits atomic.Int32
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			close(done)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	b := NewBridgeService(state.NewLauncherState())
	b.SetSplashOptions(false, false, srv.URL+"/ready")
	b.NotifySplashReady()
	b.NotifySplashReady()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for NotifySplashReady request")
	}
	time.Sleep(50 * time.Millisecond)
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 ready callback hit, got %d", got)
	}
}

func TestWaitSplashMinimumDurationRespectsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if waitSplashMinimumDuration(ctx, time.Now(), 2*time.Second) {
		t.Fatalf("expected cancelled context to abort waitSplashMinimumDuration immediately")
	}

	if !waitSplashMinimumDuration(context.Background(), time.Now().Add(-2*time.Second), 500*time.Millisecond) {
		t.Fatalf("expected elapsed duration to return true immediately")
	}
}
