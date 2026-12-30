package server

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/diagnostics"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/setup"
)

const (
	// maxPageErrors is how many errors in the page are logged per launch: one that repeats must not
	// push everything else out of the log.
	maxPageErrors       = 50
	maxPageMessageBytes = 1 << 10
	maxPageStackBytes   = 8 << 10
	// reportProbeTimeout bounds asking the interpreter for its versions, as a broken one may hang.
	reportProbeTimeout = 10 * time.Second
)

// diagnosticsState is what the server holds for the diagnostics routes.
type diagnosticsState struct {
	// log is nil when there is none, as in most tests.
	log *diagnostics.Diagnostics
	// probePython asks an interpreter for its versions. Tests replace it.
	probePython func(ctx context.Context, path string) setup.PythonCandidate
	// extraFields returns what the desktop shell adds to the report's header. Nil without one.
	extraFields func() []diagnostics.Field

	// The last report built, which is the only text that can be saved.
	mu             sync.Mutex
	report         diagnosticsReportResponse
	pageErrors     atomic.Int32
	crashDismissed atomic.Bool
}

// diagnosticsReportResponse is the text a user shares with a bug report.
//
//ts:export DiagnosticsReport
type diagnosticsReportResponse struct {
	OK       bool   `json:"ok"`
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Text     string `json:"text"`
}

// diagnosticsSaveRequest names the report the user is looking at.
//
//ts:export
type diagnosticsSaveRequest struct {
	ID string `json:"id"`
}

//ts:export
type diagnosticsSaveResponse struct {
	OK        bool   `json:"ok"`
	Cancelled bool   `json:"cancelled"`
	Path      string `json:"path"`
}

// pageErrorRequest describes an error nothing in the page caught.
//
//ts:export PageError
type pageErrorRequest struct {
	Message string `json:"message"`
	Stack   string `json:"stack"`
}

// previousCrash says that the launch before this one ended unexpectedly.
//
//ts:export
type previousCrash struct {
	Time time.Time `json:"time"`
}

// SetDiagnostics attaches this launch's log, which the report is built from.
func (s *Server) SetDiagnostics(d *diagnostics.Diagnostics) {
	s.diag.log = d
}

// SetExtraReportFields adds lines to the header of every report, for what this package knows nothing of.
// fields is called for each report, so it must be quick.
func (s *Server) SetExtraReportFields(fields func() []diagnostics.Field) {
	s.diag.extraFields = fields
}

func probeReportPython(ctx context.Context, path string) setup.PythonCandidate {
	return setup.ProbeExecutable(ctx, path, "configured", "")
}

// previousCrash is what the page should tell the user about, or nil.
func (s *Server) previousCrash() *previousCrash {
	at, crashed := s.diag.log.PreviousCrash()
	if !crashed || s.diag.crashDismissed.Load() {
		return nil
	}
	return &previousCrash{Time: at}
}

func (s *Server) handleDiagnosticsReport(w http.ResponseWriter, r *http.Request) {
	report := diagnosticsReportResponse{
		OK:       true,
		ID:       rand.Text(),
		Filename: "slidercad-diagnostics-" + time.Now().Format("20060102-150405") + ".txt",
		Text:     s.diag.log.Report(s.reportHeader(r.Context()), reportSettings()),
	}
	s.diag.mu.Lock()
	s.diag.report = report
	s.diag.mu.Unlock()
	writeJSON(w, http.StatusOK, report)
}

// reportHeader describes the app and the Python environment it runs models in.
func (s *Server) reportHeader(ctx context.Context) []diagnostics.Field {
	mode := "server"
	if s.hasDesktop() {
		mode = "desktop"
	}
	python := s.worker.PythonPath()
	if python == "" {
		python = s.cfgStore.Get().ResolvePython()
	}
	header := []diagnostics.Field{
		{Name: "Created", Value: time.Now().Format(time.RFC1123Z)},
		{Name: "SliderCAD", Value: s.Version()},
		{Name: "System", Value: runtime.GOOS + "/" + runtime.GOARCH},
		{Name: "Mode", Value: mode},
		{Name: "Python", Value: python},
	}

	ctx, cancel := context.WithTimeout(ctx, reportProbeTimeout)
	defer cancel()
	probe := s.diag.probePython(ctx, python)
	if probe.Error != "" {
		header = append(header, diagnostics.Field{Name: "Python check failed", Value: probe.Error})
	} else {
		installed := func(found bool, version string) string {
			if !found {
				return "not installed"
			}
			if version == "" {
				return "installed, version unknown"
			}
			return version
		}
		header = append(header,
			diagnostics.Field{Name: "Python version", Value: probe.Version},
			diagnostics.Field{Name: "build123d", Value: installed(probe.HasBuild123d, probe.Build123dVersion)},
			diagnostics.Field{Name: "ocp_tessellate", Value: installed(probe.HasOCPTessellate, probe.OCPTessellateVersion)},
		)
	}

	running, lastErr := s.worker.Status()
	state := "not running"
	if running {
		state = "running"
	}
	header = append(header, diagnostics.Field{Name: "Worker", Value: state})
	if lastErr != "" {
		header = append(header, diagnostics.Field{Name: "Worker error", Value: lastErr})
	}
	if err := s.cfgStore.LoadError(); err != nil {
		header = append(header, diagnostics.Field{Name: "Settings error", Value: err.Error()})
	}
	if s.diag.extraFields != nil {
		header = append(header, s.diag.extraFields()...)
	}
	return header
}

// reportSettings is config.json as it is on disk, which is what matters when it cannot be read.
func reportSettings() string {
	path, err := config.FilePath()
	if err != nil {
		return err.Error()
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "None yet: SliderCAD is using its defaults."
	}
	if err != nil {
		return err.Error()
	}
	return string(data)
}

// handleDiagnosticsSave writes the report the user is looking at to a file they choose. The page
// names the report and never sends its text or a path.
func (s *Server) handleDiagnosticsSave(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgDialogsUnavailable) {
		return
	}
	var req diagnosticsSaveRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	s.diag.mu.Lock()
	report := s.diag.report
	s.diag.mu.Unlock()
	if req.ID == "" || req.ID != report.ID {
		writeError(w, http.StatusConflict, "stale_report", "This report is out of date. Close it and open it again.")
		return
	}
	path, err := s.dialogs.SaveFile("Save Diagnostics", nearestExistingDir(""), report.Filename, "Text files", "*.txt")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "dialog_error", err.Error())
		return
	}
	if path == "" {
		writeJSON(w, http.StatusOK, diagnosticsSaveResponse{Cancelled: true})
		return
	}
	if err := fsutil.WriteFileAtomic(path, []byte(report.Text), 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, "save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, diagnosticsSaveResponse{OK: true, Path: path})
}

func (s *Server) handleDiagnosticsOpenFolder(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgDesktopActionsUnavailable) {
		return
	}
	dir := s.diag.log.Dir()
	if dir == "" {
		writeError(w, http.StatusNotFound, "no_logs", "No log is being saved")
		return
	}
	// The system's own way, as for any folder: the user's editor command is not a file manager.
	name, args, err := openCommand("", dir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "desktop_launch_failed", err.Error())
		return
	}
	s.runDesktopCommand(w, name, args)
}

// handlePageError logs an error nothing in the page caught.
func (s *Server) handlePageError(w http.ResponseWriter, r *http.Request) {
	var req pageErrorRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if s.diag.pageErrors.Add(1) <= maxPageErrors {
		entry := "[page] " + cleanPageText(req.Message, maxPageMessageBytes, false)
		if stack := cleanPageText(req.Stack, maxPageStackBytes, true); stack != "" {
			// Indented, so that no line of it can pass for an entry of its own.
			entry += "\n    " + strings.ReplaceAll(stack, "\n", "\n    ")
		}
		log.Print(entry)
	}
	writeJSON(w, http.StatusOK, okResponse{OK: true})
}

// cleanPageText cuts text from the page to limit bytes and blanks what could forge or garble log
// entries: control and line separator characters, keeping newlines only if keepLines is set.
func cleanPageText(text string, limit int, keepLines bool) string {
	if len(text) > limit {
		end := limit
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' && keepLines {
			return r
		}
		if unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) {
			return ' '
		}
		return r
	}, text))
}

func (s *Server) handleDismissCrash(w http.ResponseWriter, r *http.Request) {
	s.diag.crashDismissed.Store(true)
	writeJSON(w, http.StatusOK, okResponse{OK: true})
}
