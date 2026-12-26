package main

import (
	"fmt"
	"io/fs"
	"log"
	"runtime"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/desktop"
	"github.com/slidercad/slidercad/internal/diagnostics"
	"github.com/slidercad/slidercad/internal/server"
	"github.com/slidercad/slidercad/internal/worker"
)

var appVersion = "dev"

func main() {
	// First, so that a failure to start is logged, and reported by the next run.
	logsDir, _ := config.LogsDir()
	diag := diagnostics.Start(logsDir)
	run(diag)
	// Only a run that neither panicked nor failed gets here; see Diagnostics.Close.
	diag.Close()
}

func run(diag *diagnostics.Diagnostics) {
	cfgStore, err := config.NewStore()
	if err != nil {
		diag.Fatalf("Failed to initialize config store: %v", err)
	}

	sdk := mustSub(slidercadSDKFS, "python", "slidercad Python package")
	workerMgr := worker.NewManager(workerFS)
	workerMgr.SetSDKAssets(sdk)
	dialogs := desktop.NewDialogs()
	mode := "desktop"
	if dialogs == nil {
		mode = "server"
	}
	log.Printf("SliderCAD %s starting (%s/%s, %s)", appVersion, runtime.GOOS, runtime.GOARCH, mode)

	srv := server.New(cfgStore, workerMgr, dialogs)
	srv.SetVersion(appVersion)
	srv.SetDiagnostics(diag)
	srv.SetScaffoldAssets(mustSub(demoLibraryFS, "examples/demo_library", "demo library"))
	srv.SetSDKAssets(sdk)
	srv.SetCLIAssets(cliFS, workerFS, sdk)
	srv.SetSkillAssets(mustSub(modelingSkillFS, "skills/slidercad-modeling", "modeling skill"))

	app := desktop.New(desktop.Options{
		Server:      srv,
		Config:      cfgStore,
		Dialogs:     dialogs,
		Assets:      assets,
		Icon:        appIcon,
		Diagnostics: diag,
	})

	// Start persistent Python worker & fsnotify watcher in background
	go srv.StartServices()
	defer srv.Shutdown()

	desktop.AttachWindow(app, srv)

	if err := app.Run(); err != nil {
		diag.Fatalf("SliderCAD stopped: %v", err)
	}
}

// mustSub returns the folder dir of an embedded filesystem; what names its content if that fails,
// which only a broken build can.
func mustSub(fsys fs.FS, dir, what string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(fmt.Sprintf("Failed to mount embedded %s: %v", what, err))
	}
	return sub
}
