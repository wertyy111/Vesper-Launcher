package main

import (
	"context"
	"runtime"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"vesper-launcher/internal/bridge"
	"vesper-launcher/internal/state"
)

type App struct {
	ctx        context.Context
	state      *state.LauncherState
	bridge     *bridge.BridgeService
	splashMode bool
}

func NewApp() *App {
	return NewAppWithOptions(false, false, "")
}

func NewAppWithOptions(splashMode, skipUpdateCheck bool, splashReadyURL string) *App {
	s := state.NewLauncherState()
	b := bridge.NewBridgeService(s)
	b.SetSplashOptions(splashMode, skipUpdateCheck, splashReadyURL)
	return &App{
		state:      s,
		bridge:     b,
		splashMode: splashMode,
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.bridge.SetContext(ctx)

	// Listen to incoming commands from the frontend via Wails Events
	wailsRuntime.EventsOn(ctx, "vesper:command", func(optionalData ...any) {
		if len(optionalData) == 0 {
			return
		}
		if dataMap, ok := optionalData[0].(map[string]any); ok {
			cmd, _ := dataMap["command"].(string)
			payload, _ := dataMap["payload"].(map[string]any)
			_ = a.bridge.HandleCommand(cmd, payload)
		}
	})

	// Periodic heartbeat snapshot refresh (only as rare fallback, real events push immediately)
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.bridge.EmitSnapshot()
			}
		}
	}()
}

func (a *App) domReady(ctx context.Context) {
	if a.splashMode {
		wailsRuntime.WindowCenter(ctx)
		a.bridge.EmitSnapshot()
		return
	}

	if runtime.GOOS != "linux" {
		if wailsRuntime.WindowIsMaximised(ctx) {
			wailsRuntime.WindowUnmaximise(ctx)
		}
		w := a.state.WindowWidth
		h := a.state.WindowHeight
		if w < state.MinWindowWidth || w > state.MaxWindowWidth {
			w = state.DefaultWindowWidth
		}
		if h < state.MinWindowHeight || h > state.MaxWindowHeight {
			h = state.DefaultWindowHeight
		}
		wailsRuntime.WindowSetSize(ctx, w, h)
		wailsRuntime.WindowCenter(ctx)
	}
	a.bridge.EmitSnapshot()

	go func() {
		timer := time.NewTimer(1200 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			a.bridge.NotifySplashReady()
		}
	}()
}

// SendCommand is exposed to the frontend JS runtime.
func (a *App) SendCommand(command string, payload map[string]any) {
	_ = a.bridge.HandleCommand(command, payload)
}

// SendMessage is exposed for raw JSON command payloads.
func (a *App) SendMessage(jsonMessage string) {
	a.bridge.ExecuteRawCommand(jsonMessage)
}
