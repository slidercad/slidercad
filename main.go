package main

import (
	"io/fs"
	"log"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/server"
	"github.com/slidercad/slidercad/internal/worker"
)

var appVersion = "dev"

func main() {
	cfgStore, err := config.NewStore()
	if err != nil {
		log.Fatalf("Failed to initialize config store: %v", err)
	}

	workerMgr := worker.NewManager(workerScript)
	dialogs := newDesktopDialogs()

	srv := server.New(cfgStore, workerMgr, dialogs)
	srv.SetVersion(appVersion)
	subDemo, err := fs.Sub(demoProjectFS, "examples/demo_project")
	if err != nil {
		log.Fatalf("Failed to mount embedded demo project: %v", err)
	}
	srv.SetScaffoldAssets(subDemo, canonicalParamsPy)
	subSkill, err := fs.Sub(modelingSkillFS, ".agents/skills/slidercad-modeling")
	if err != nil {
		log.Fatalf("Failed to mount embedded modeling skill: %v", err)
	}
	srv.SetSkillAssets(subSkill)

	app := newApplication(srv, dialogs)

	// Start persistent Python worker & fsnotify watcher in background
	go srv.StartServices()
	defer srv.Shutdown()

	attachDesktopWindow(app, srv)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
