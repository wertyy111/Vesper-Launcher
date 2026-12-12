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

const (
	splashWindowWidth  = 440
	splashWindowHeight = 240
)

func parseLaunchFlags(args []string) (splashMode, skipUpdateCheck bool, splashReadyURL string) {
	launchMain := false
	for _, arg := range args {
		switch {
		case arg == "--launch-main":
			launchMain = true
		case arg == "--skip-update-check":
			skipUpdateCheck = true
		case strings.HasPrefix(arg, "--splash-ready-url="):
			splashReadyURL = strings.TrimPrefix(arg, "--splash-ready-url=")
		}
	}
	if os.Getenv("VESPER_SKIP_SPLASH") == "1" {
		launchMain = true
	}
	return !launchMain, skipUpdateCheck, splashReadyURL
}

func main() {
	splashMode, skipUpdateCheck, splashReadyURL := parseLaunchFlags(os.Args[1:])
	app := NewAppWithOptions(splashMode, skipUpdateCheck, splashReadyURL)

	// Native window frame on Linux so tiling/floating WMs (Hyprland/KDE/GNOME) manage sizing normally;
	// frameless custom frame on Windows and macOS.
	isFrameless := runtime.GOOS != "linux"

	width := app.state.WindowWidth
	if width < state.MinWindowWidth || width > state.MaxWindowWidth {
		width = state.DefaultWindowWidth
	}
	height := app.state.WindowHeight
	if height < state.MinWindowHeight || height > state.MaxWindowHeight {
		height = state.DefaultWindowHeight
	}

	appOpts := &options.App{
		Title:             "Vesper Launcher",
		Width:             width,
		Height:            height,
		MinWidth:          state.MinWindowWidth,
		MinHeight:         state.MinWindowHeight,
		MaxWidth:          state.MaxWindowWidth,
		MaxHeight:         state.MaxWindowHeight,
		WindowStartState:  options.Normal,
		DisableResize:     false,
		Frameless:         isFrameless,
		StartHidden:       false,
		HideWindowOnClose: false,
		BackgroundColour:  &options.RGBA{R: 0, G: 0, B: 0, A: 0},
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
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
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
	}

	if splashMode {
		// Compact floating splash popup matching C# StartupUpdateWindow before main window opens.
		appOpts.Width = splashWindowWidth
		appOpts.Height = splashWindowHeight
		appOpts.MinWidth = splashWindowWidth
		appOpts.MinHeight = splashWindowHeight
		appOpts.MaxWidth = splashWindowWidth
		appOpts.MaxHeight = splashWindowHeight
		appOpts.DisableResize = true
		appOpts.Frameless = true
		appOpts.AlwaysOnTop = true
		appOpts.BackgroundColour = &options.RGBA{R: 0, G: 0, B: 0, A: 0}
		appOpts.Windows = &windows.Options{
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			BackdropType:         windows.Acrylic,
		}
		appOpts.Mac = &mac.Options{
			TitleBar:             mac.TitleBarHidden(),
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			DisableZoom:          true,
		}
	}

	err := wails.Run(appOpts)

	if err != nil {
		println("Error:", err.Error())
	}
}
