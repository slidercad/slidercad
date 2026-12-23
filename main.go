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

	subSDK, err := fs.Sub(slidercadSDKFS, "python")
	if err != nil {
		log.Fatalf("Failed to mount embedded slidercad Python package: %v", err)
	}

	workerMgr := worker.NewManager(workerFS)
	workerMgr.SetSDKAssets(subSDK)
	dialogs := desktop.NewDialogs()

	srv := server.New(cfgStore, workerMgr, dialogs)
	srv.SetVersion(appVersion)
	subDemo, err := fs.Sub(demoLibraryFS, "examples/demo_library")
	if err != nil {
		log.Fatalf("Failed to mount embedded demo library: %v", err)
	}
	srv.SetScaffoldAssets(subDemo)
	srv.SetSDKAssets(subSDK)
	srv.SetCLIAssets(cliFS, workerFS, subSDK)
	subSkill, err := fs.Sub(modelingSkillFS, "skills/slidercad-modeling")
	if err != nil {
		log.Fatalf("Failed to mount embedded modeling skill: %v", err)
	}
	srv.SetSkillAssets(subSkill)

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
