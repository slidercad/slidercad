//go:build !server

package desktop

import (
	"runtime"
	"strings"

	"github.com/slidercad/slidercad/internal/agent"
	"github.com/slidercad/slidercad/internal/server"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// wailsDialogs bridges Wails3 native OS dialogs into internal/server.DesktopDialogs. Those that choose a
// path return "" when the user cancels.
type wailsDialogs struct {
	app *application.App
}

func (d *wailsDialogs) ChooseDirectory(title, startDir string) (string, error) {
	return d.open(title, startDir, d.app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false))
}

func (d *wailsDialogs) ChooseFile(title, startDir string) (string, error) {
	return d.open(title, startDir, d.app.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false))
}

func (d *wailsDialogs) open(title, startDir string, dlg *application.OpenFileDialogStruct) (string, error) {
	dlg.SetTitle(title)
	if startDir != "" {
		dlg.SetDirectory(startDir)
	}
	return emptyIfCancelled(dlg.PromptForSingleSelection())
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
	return emptyIfCancelled(dlg.PromptForSingleSelection())
}

func (d *wailsDialogs) Confirm(title, message, action string) bool {
	answer := make(chan bool, 1)
	dlg := d.app.Dialog.Question().SetTitle(title).SetMessage(message)
	// Closing the dialog answers with the cancel button, and with nothing at all if there is none.
	dlg.AddButton("Cancel").SetAsCancel().OnClick(func() { answer <- false })
	dlg.AddButton(action).OnClick(func() { answer <- true })
	dlg.Show()
	return <-answer
}

func emptyIfCancelled(path string, err error) (string, error) {
	if isDialogCancelled(err) {
		return "", nil
	}
	return path, err
}

// isDialogCancelled recognises a cancelled dialog by its message, as Wails has no error value for one.
func isDialogCancelled(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(err.Error())), "canceled", "cancelled")
	return msg == "cancelled" ||
		strings.HasSuffix(msg, ": cancelled") ||
		strings.Contains(msg, "cancelled by user") ||
		strings.Contains(msg, "user cancelled")
}

// wailsWindow bridges Wails3 frameless window controls into internal/server.DesktopWindow.
type wailsWindow struct {
	win *application.WebviewWindow
}

func (w *wailsWindow) Minimise() { w.win.Minimise() }

func (w *wailsWindow) ToggleMaximise() bool {
	w.win.ToggleMaximise()
	return w.win.IsMaximised()
}

func (w *wailsWindow) IsMaximised() bool { return w.win.IsMaximised() }

func (w *wailsWindow) Close() { w.win.Close() }

// NewDialogs returns the native OS dialog bridge for desktop builds.
func NewDialogs() server.DesktopDialogs {
	return &wailsDialogs{}
}

// New builds the Wails desktop application hosting the server core.
func New(opts Options) *application.App {
	devMode := isDevMode()
	id := desktopIdentity(devMode, opts.Icon)
	ensureDesktopIcon(id.iconPNG, id.appName, id.displayName)
	appOpts := application.Options{
		Name:        id.displayName,
		Description: "Model-agnostic parametric GUI for build123d",
		Icon:        id.iconPNG,
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(opts.Assets),
			Middleware: opts.Server.DesktopMiddleware,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		Linux: application.LinuxOptions{
			ApplicationID: id.applicationID,
			ProgramName:   id.appName,
		},
	}
	configureWindowsOptions(&appOpts, devMode)
	logWails(&appOpts, opts.Diagnostics)
	app := application.New(appOpts)
	if wd, ok := opts.Dialogs.(*wailsDialogs); ok {
		wd.app = app
	}
	agentManager := agent.NewManager(opts.Config)
	opts.Server.SetExtraReportFields(agentManager.DiagnosticFields)
	connectPane(app, "agent", agentManager)
	connectPane(app, "terminal", agent.NewTerminalManager(opts.Config))
	return app
}

// connectPane gives the page the program of a pane, the user's AI agent or shell, over a Wails stream. That
// stays inside the webview: unlike the HTTP API, no browser or other program can reach it, in any build.
func connectPane(app *application.App, stream string, manager interface {
	Serve(agent.Conn)
	Close()
}) {
	app.HandleStream(stream, func(conn *application.StreamConn) {
		defer conn.Close()
		manager.Serve(conn)
	})
	app.OnShutdown(manager.Close)
}

// AttachWindow creates the main frameless window and registers its controls
// with the server so the custom titlebar can drive them.
func AttachWindow(app *application.App, srv *server.Server) {
	uncapFrameRate()
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            app.Config().Name,
		Width:            1400,
		Height:           900,
		MinWidth:         1024,
		MinHeight:        680,
		Frameless:        runtime.GOOS != "darwin",
		BackgroundColour: application.NewRGB(40, 42, 54),
		URL:              "/",
		Mac: application.MacWindow{
			TitleBar:                application.MacTitleBarHiddenInset,
			InvisibleTitleBarHeight: 36,
		},
		Windows: application.WindowsWindow{
			NonClientRegionSupport: true,
		},
	})
	if isDevMode() {
		applyDevWindowIcon(win, app.Config().Icon)
	}
	forwardMouseNavigation(win)
	srv.SetWindow(&wailsWindow{win: win})
	srv.SetBrowser(app.Browser)
	srv.SetTrash(newTrash(win))
}
