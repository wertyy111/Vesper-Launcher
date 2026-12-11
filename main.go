package main

import (
	"embed"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/logger"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"vesper-launcher/internal/platform"
	"vesper-launcher/internal/state"
)

//go:embed all:frontend/dist
var assets embed.FS

func newLocalAssetHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "/launcher-file/"
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, prefix)
		cleanRel := filepath.Clean(filepath.FromSlash(rel))
		if cleanRel == "." || strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
			http.NotFound(w, r)
			return
		}

		// Allow only backgrounds/ and skins/ inside Vesper config dir
		if !strings.HasPrefix(cleanRel, "backgrounds"+string(filepath.Separator)) &&
			!strings.HasPrefix(cleanRel, "skins"+string(filepath.Separator)) {
			http.NotFound(w, r)
			return
		}

		fullPath := filepath.Join(platform.GetVesperConfigDir(), cleanRel)
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, fullPath)
	})
}

func isTilingLinuxWM() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" ||
		os.Getenv("SWAYSOCK") != "" ||
		os.Getenv("I3SOCK") != "" {
		return true
	}
	desktop := strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP") + " " + os.Getenv("XDG_SESSION_DESKTOP"))
	for _, wm := range []string{"hyprland", "sway", "i3", "bspwm", "river", "niri", "dwm", "awesome"} {
		if strings.Contains(desktop, wm) {
			return true
		}
	}
	return false
}

func main() {
	app := NewApp()

	// Frameless window across platforms to remove native window decoration notch ("челка") and match Windows
	isFrameless := true

	width := app.state.WindowWidth
	if width < state.MinWindowWidth || width > state.MaxWindowWidth {
		width = state.DefaultWindowWidth
	}
	height := app.state.WindowHeight
	if height < state.MinWindowHeight || height > state.MaxWindowHeight {
		height = state.DefaultWindowHeight
	}

	disableResize := isTilingLinuxWM()
	minW, minH := state.MinWindowWidth, state.MinWindowHeight
	maxW, maxH := state.MaxWindowWidth, state.MaxWindowHeight
	if disableResize {
		// Fixed min/max bounds ensure tiling WMs (Hyprland/Sway/i3) float the launcher cleanly at its compact size.
		minW, minH = width, height
		maxW, maxH = width, height
	}

	err := wails.Run(&options.App{
		Title:             "Vesper Launcher",
		Width:             width,
		Height:            height,
		MinWidth:          minW,
		MinHeight:         minH,
		MaxWidth:          maxW,
		MaxHeight:         maxH,
		WindowStartState:  options.Normal,
		DisableResize:     disableResize,
		Frameless:         isFrameless,
		StartHidden:       false,
		HideWindowOnClose: false,
		BackgroundColour:  &options.RGBA{R: 10, G: 17, B: 24, A: 255},
		LogLevel:          logger.ERROR,
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: newLocalAssetHandler(),
		},
		OnStartup:  app.startup,
		OnDomReady: app.domReady,
		Bind: []any{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			BackdropType:         windows.None,
		},
		Mac: &mac.Options{
			TitleBar:             mac.TitleBarDefault(),
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			DisableZoom:          true,
		},
		Linux: &linux.Options{
			Icon:                nil,
			WindowIsTranslucent: true,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
