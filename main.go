package main

import (
	"embed"
	"os"

	"github.com/getlantern/systray"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"discord-catchup/internal/catchup"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/windows/icon.ico
var trayIcon []byte

func main() {
	if acquireSingleInstanceLock() {
		// Another instance is already running and has just been asked to
		// show its window — nothing left for this launch to do.
		return
	}

	app := NewApp()
	listenForWakeRequests(func() {
		if app.ctx != nil {
			wailsRuntime.WindowShow(app.ctx)
		}
	})

	hidden := hasFlag("--hidden")
	if hidden {
		// The Windows Run-key autostart entry launches with an unrelated
		// working directory, unlike a double-click or shortcut: without
		// this, .env and catchup.db (read as relative paths) silently
		// wouldn't be found.
		if err := catchup.EnsureExecutableWorkingDir(); err != nil {
			println("aviso: não consegui ajustar o diretório de trabalho:", err.Error())
		}
	}

	// Both Wails and systray want the main OS thread on Windows. The
	// standard workaround: start the tray's own message loop in a
	// goroutine *before* wails.Run (which keeps the actual main thread).
	go systray.Run(func() { setupTray(app) }, func() {})

	err := wails.Run(&options.App{
		Title:  "Discord Catchup",
		Width:  1024,
		Height: 768,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 27, G: 38, B: 54, A: 1},
		StartHidden:      hidden,
		OnStartup:        app.startup,
		OnBeforeClose:    app.onBeforeClose,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}

// setupTray builds the tray menu (Abrir/Pausar/Configurações/Sair) and
// runs its event loop for as long as the app is alive. app.ctx may still
// be nil for a brief moment right at startup — every handler guards for
// that instead of assuming Wails has already called OnStartup.
func setupTray(app *App) {
	systray.SetIcon(trayIcon)
	systray.SetTitle("Discord Catchup")
	systray.SetTooltip("Discord Catchup")

	openItem := systray.AddMenuItem("Abrir", "Abrir a janela do Discord Catchup")
	pauseItem := systray.AddMenuItem("Pausar", "Pausar/retomar o monitoramento do Discord")
	settingsItem := systray.AddMenuItem("Configurações", "Escolher canais e configurações")
	systray.AddSeparator()
	quitItem := systray.AddMenuItem("Sair", "Encerrar o Discord Catchup")

	// Pause/Resume make blocking network+IPC calls (reconnecting to
	// Discord). Running them directly in this select loop would freeze the
	// entire tray — including "Abrir" — until they finished, so they run in
	// their own goroutine instead; only the menu label update needs to come
	// back onto this loop's goroutine, via toggled.
	paused := false
	toggled := make(chan bool)
	for {
		select {
		case <-openItem.ClickedCh:
			if app.ctx != nil {
				wailsRuntime.WindowShow(app.ctx)
			}
		case <-settingsItem.ClickedCh:
			if app.ctx != nil {
				wailsRuntime.WindowShow(app.ctx)
			}
		case <-pauseItem.ClickedCh:
			wasPaused := paused
			paused = !paused // reflect the click immediately; reverted below if the call fails
			pauseItem.SetTitle(pauseLabel(paused))
			go func() {
				var err error
				if wasPaused {
					err = app.Resume()
				} else {
					err = app.Pause()
				}
				toggled <- err == nil
			}()
		case ok := <-toggled:
			if !ok {
				paused = !paused // the call failed — undo the optimistic label change
				pauseItem.SetTitle(pauseLabel(paused))
			}
		case <-quitItem.ClickedCh:
			systray.Quit()
			os.Exit(0)
		}
	}
}

func pauseLabel(paused bool) string {
	if paused {
		return "Retomar"
	}
	return "Pausar"
}

func hasFlag(name string) bool {
	for _, arg := range os.Args[1:] {
		if arg == name {
			return true
		}
	}
	return false
}
