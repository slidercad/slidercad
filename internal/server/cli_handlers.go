package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// cliCommand is the name of the slidercad-cli launcher, which ships beside the app binary.
const cliCommand = "slidercad-cli"

// errCLIInstallCanceled reports that the user dismissed macOS's administrator prompt.
var errCLIInstallCanceled = errors.New("installation canceled")

// cliStatus tells Settings how a terminal reaches slidercad-cli.
//
//ts:export
type cliStatus struct {
	Command string `json:"command"`
	// Path is the launcher beside this app; empty when this build has none (a dev build).
	Path string `json:"path"`
	// OnPath reports whether a terminal finds this launcher by name. On macOS that means the
	// link in /usr/local/bin exists, since a GUI app's own PATH never includes it.
	OnPath bool `json:"on_path"`
	// CanInstall offers macOS's Install Command action, which makes that link.
	CanInstall bool `json:"can_install"`
}

// cliEnv is everything the status and install read from the machine, so tests can fake it.
type cliEnv struct {
	goos     string
	exe      func() (string, error)
	lookPath func(string) (string, error)
	// link is where macOS's Install Command puts its symlink, as VS Code does for `code`.
	link    string
	install func(ctx context.Context, target, link string) error
}

func defaultCLIEnv() cliEnv {
	return cliEnv{
		goos:     runtime.GOOS,
		exe:      os.Executable,
		lookPath: exec.LookPath,
		link:     "/usr/local/bin/" + cliCommand,
		install:  installCLILink,
	}
}

func (e cliEnv) status() cliStatus {
	st := cliStatus{Command: cliCommand}
	exe, err := e.exe()
	if err != nil {
		return st
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	name := cliCommand
	if e.goos == "windows" {
		name += ".exe"
	}
	launcher := filepath.Join(filepath.Dir(exe), name)
	if info, err := os.Stat(launcher); err != nil || info.IsDir() {
		return st
	}
	st.Path = launcher
	if e.goos == "darwin" {
		st.OnPath = sameFile(e.link, launcher)
		st.CanInstall = !st.OnPath
	} else if found, err := e.lookPath(cliCommand); err == nil {
		st.OnPath = sameFile(found, launcher)
	}
	return st
}

// sameFile reports whether a and b name the same file once symlinks are followed.
func sameFile(a, b string) bool {
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

// installCLILink links target into link's folder with administrator rights, which macOS asks
// for with its own password prompt. The paths reach the shell through `quoted form of`, as
// arguments to the script rather than text inside it.
func installCLILink(ctx context.Context, target, link string) error {
	script := []string{
		"on run argv",
		`do shell script "mkdir -p " & quoted form of (item 2 of argv) & " && ln -sf " & quoted form of (item 1 of argv) & " " & quoted form of (item 3 of argv) with administrator privileges`,
		"end run",
	}
	args := make([]string, 0, 2*len(script)+3)
	for _, line := range script {
		args = append(args, "-e", line)
	}
	args = append(args, target, filepath.Dir(link), link)
	out, err := exec.CommandContext(ctx, "osascript", args...).CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "(-128)") {
			return errCLIInstallCanceled
		}
		return fmt.Errorf("osascript: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func (s *Server) handleCLIStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.cli.status())
}

func (s *Server) handleCLIInstall(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgDesktopActionsUnavailable) {
		return
	}
	st := s.cli.status()
	if !st.CanInstall {
		writeError(w, http.StatusBadRequest, "cli_install_unavailable", "There is no slidercad-cli command to install here.")
		return
	}
	// Opened from a quarantined download, macOS runs the app from a random read-only copy
	// that disappears, and a link to it would soon point nowhere.
	if strings.Contains(filepath.ToSlash(st.Path), "/AppTranslocation/") {
		writeError(w, http.StatusConflict, "cli_app_translocated",
			"Move SliderCAD to your Applications folder and open it from there, then try again.")
		return
	}
	if err := s.cli.install(r.Context(), st.Path, s.cli.link); err != nil {
		if errors.Is(err, errCLIInstallCanceled) {
			writeError(w, http.StatusConflict, "cli_install_canceled", "Installation was canceled.")
			return
		}
		writeError(w, http.StatusInternalServerError, "cli_install_failed", "Could not install slidercad-cli: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.cli.status())
}
