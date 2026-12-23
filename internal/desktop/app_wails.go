//go:build !server

package desktop

import (
	"runtime"
	"strings"

	"github.com/slidercad/slidercad/internal/agent"
	"github.com/slidercad/slidercad/internal/server"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func isDialogCancelled(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	switch msg {
	case "cancelled", "canceled", "cancelled by user", "canceled by user":
		return true
	}
	return strings.Contains(msg, "cancelled by user") ||
		strings.Contains(msg, "canceled by user") ||
		strings.Contains(msg, "user cancelled") ||
		strings.Contains(msg, "user canceled") ||
		strings.HasSuffix(msg, ": cancelled") ||
		strings.HasSuffix(msg, ": canceled")
}

// wailsDialogs bridges Wails3 native OS dialogs into internal/server.DesktopDialogs.
type wailsDialogs struct {
	app *application.App
}

func (d *wailsDialogs) ChooseDirectory(title, startDir string) (string, error) {
	dlg := d.app.Dialog.OpenFile().
		SetTitle(title).
		CanChooseDirectories(true).
		CanChooseFiles(false)
	if startDir != "" {
		dlg.SetDirectory(startDir)
	}
	path, err := dlg.PromptForSingleSelection()
	if isDialogCancelled(err) {
		return "", nil
	}
	return path, err
}

func (d *wailsDialogs) ChooseFile(title, startDir string) (string, error) {
	dlg := d.app.Dialog.OpenFile().
		SetTitle(title).
		CanChooseFiles(true).
		CanChooseDirectories(false)
	if startDir != "" {
		dlg.SetDirectory(startDir)
	}
	path, err := dlg.PromptForSingleSelection()
	if isDialogCancelled(err) {
		return "", nil
	}
	return path, err
}

func (d *wailsDialogs) SaveFile(title, defaultDir, defaultFilename, filterName, filterPattern string) (string, error) {
	dlg := d.app.Dialog.SaveFile().
		SetFilename(defaultFilename).
		AddFilter(filterName, filterPattern)
	if defaultDir != "" {
		dlg.SetDirectory(defaultDir)
	}
	if title != "" {
		dlg.SetMessage(title)
	}
	path, err := dlg.PromptForSingleSelection()
	if isDialogCancelled(err) {
		return "", nil
	}
	return path, err
}

// wailsWindow bridges Wails3 frameless window controls into internal/server.DesktopWindow.
type wailsWindow struct {
	win *application.WebviewWindow
}

func (w *wailsWindow) Minimise() {
	if w.win != nil {
		w.win.Minimise()
	}
}

func (w *wailsWindow) ToggleMaximise() bool {
	if w.win == nil {
		return false
	}
	w.win.ToggleMaximise()
	return w.win.IsMaximised()
}

func (w *wailsWindow) IsMaximised() bool {
	if w.win == nil {
		return false
	}
	return w.win.IsMaximised()
}

func (w *wailsWindow) Close() {
	if w.win != nil {
		w.win.Close()
	}
}

// NewDialogs returns the native OS dialog bridge for desktop builds.
func NewDialogs() server.DesktopDialogs {
	return &wailsDialogs{}
}

// New builds the Wails desktop application hosting the server core.
func New(opts Options) *application.App {
	ensureDesktopIcon(opts.Icon)
	appOpts := application.Options{
		Name:        "SliderCAD",
		Description: "Model-agnostic parametric GUI for build123d",
		Icon:        opts.Icon,
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(opts.Assets),
			Middleware: opts.Server.DesktopMiddleware,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		Linux: application.LinuxOptions{
			ProgramName: "slidercad",
		},
	}
	configureWindowsOptions(&appOpts)
	app := application.New(appOpts)
	if wd, ok := opts.Dialogs.(*wailsDialogs); ok {
		wd.app = app
	}
	connectAgentPane(app, agent.NewManager(opts.Config))
	return app
}

// connectAgentPane gives the page the user's AI agent over a Wails stream. That stays inside the
// webview: unlike the HTTP API, no browser or other program can reach it, in any build.
func connectAgentPane(app *application.App, manager *agent.Manager) {
	app.HandleStream("agent", func(conn *application.StreamConn) {
		defer conn.Close()
		manager.Serve(conn)
	})
	app.OnShutdown(manager.Close)
}

// AttachWindow creates the main frameless window and registers its controls
// with the server so the custom titlebar can drive them.
func AttachWindow(app *application.App, srv *server.Server) {
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "SliderCAD",
		Width:            1400,
		Height:           900,
		MinWidth:         1024,
		MinHeight:        680,
		Frameless:        runtime.GOOS != "darwin",
		BackgroundColour: application.NewRGB(40, 42, 54),
		URL:              "/",
		Mac: application.MacWindow{
			TitleBar:                application.MacTitleBarHiddenInset,
			InvisibleTitleBarHeight: 40,
		},
		Windows: application.WindowsWindow{
			NonClientRegionSupport: true,
		},
	})
	forwardMouseNavigation(win)
	srv.SetWindow(&wailsWindow{win: win})
	srv.SetBrowser(app.Browser)
}
