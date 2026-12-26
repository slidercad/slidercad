//go:build server

package desktop

import (
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/slidercad/slidercad/internal/server"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// NewDialogs reports that no native dialogs exist in headless server builds.
func NewDialogs() server.DesktopDialogs {
	return nil
}

func resolveServerPort() int {
	for _, key := range []string{"WAILS_SERVER_PORT", "PORT"} {
		if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
			if p, err := strconv.Atoi(raw); err == nil && p > 0 && p <= 65535 {
				return p
			}
		}
	}
	return 8080
}

// New builds the headless HTTP/SSE application hosting the server core.
func New(opts Options) *application.App {
	host := strings.TrimSpace(os.Getenv("WAILS_SERVER_HOST"))
	if host == "" {
		host = "localhost"
	}
	port := resolveServerPort()

	log.Printf("Starting SliderCAD server mode on http://%s:%d", host, port)

	closeStreamsOnQuit(opts.Server)
	appOpts := application.Options{
		Name:        "SliderCAD",
		Description: "Model-agnostic parametric GUI for build123d",
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(opts.Assets),
			Middleware: opts.Server.ServerMiddleware,
		},
		Server: application.ServerOptions{
			Host:         host,
			Port:         port,
			WriteTimeout: 5 * time.Minute,
		},
	}
	logWails(&appOpts, opts.Diagnostics)
	return application.New(appOpts)
}

// closeStreamsOnQuit ends the event streams as soon as the process is told to quit. Wails gets the
// same signal and waits up to 30 seconds for open requests, before it runs any OnShutdown hook.
func closeStreamsOnQuit(srv *server.Server) {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-quit
		srv.CloseEventStreams()
	}()
}

// AttachWindow is a no-op in headless server builds.
func AttachWindow(_ *application.App, _ *server.Server) {}
