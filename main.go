package main

import (
	"io/fs"
	"log"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/desktop"
	"github.com/slidercad/slidercad/internal/server"
	"github.com/slidercad/slidercad/internal/worker"
)

var appVersion = "dev"

func main() {
	cfgStore, err := config.NewStore()
	if err != nil {
		log.Fatalf("Failed to initialize config store: %v", err)
	}

	sdk := mustSub(slidercadSDKFS, "python", "slidercad Python package")
	workerMgr := worker.NewManager(workerFS)
	workerMgr.SetSDKAssets(sdk)
	dialogs := desktop.NewDialogs()

	srv := server.New(cfgStore, workerMgr, dialogs)
	srv.SetVersion(appVersion)
	srv.SetScaffoldAssets(mustSub(demoLibraryFS, "examples/demo_library", "demo library"))
	srv.SetSDKAssets(sdk)
	srv.SetCLIAssets(cliFS, workerFS, sdk)
	srv.SetSkillAssets(mustSub(modelingSkillFS, "skills/slidercad-modeling", "modeling skill"))

	app := desktop.New(desktop.Options{
		Server:  srv,
		Config:  cfgStore,
		Dialogs: dialogs,
		Assets:  assets,
		Icon:    appIcon,
	})

	// Start persistent Python worker & fsnotify watcher in background
	go srv.StartServices()
	defer srv.Shutdown()

	desktop.AttachWindow(app, srv)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// mustSub returns the folder dir of an embedded filesystem; what names its content if that fails.
func mustSub(fsys fs.FS, dir, what string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		log.Fatalf("Failed to mount embedded %s: %v", what, err)
	}
	return sub
}
