package desktop

import (
	"errors"
	"log"
	"log/slog"

	"github.com/slidercad/slidercad/internal/diagnostics"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// logWails sends what Wails reports to SliderCAD's log, as its production builds discard their own,
// and has the log note when the app quits.
// Wails recovers panics in its handlers and reports them as errors, a fatal one before it exits.
// Setting PanicHandler instead would keep the app running after those, which Wails does not do.
func logWails(appOpts *application.Options, diag *diagnostics.Diagnostics) {
	appOpts.Logger = slog.New(slog.NewTextHandler(log.Writer(), &slog.HandlerOptions{Level: slog.LevelWarn}))
	appOpts.ErrorHandler = func(err error) {
		var fatal *application.FatalError
		if errors.As(err, &fatal) {
			diag.RecordCrash(err.Error())
			return
		}
		log.Printf("Wails error: %v", err)
	}
	appOpts.OnShutdown = diag.Quitting
}
