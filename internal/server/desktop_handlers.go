package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/setup"
)

// Messages for handlers that only work in the desktop app (see requireDesktop).
const (
	msgDialogsUnavailable        = "Native dialogs are unavailable in server mode"
	msgDesktopActionsUnavailable = "Desktop actions are unavailable in server mode"
)

// nearestExistingDir is p, or the closest folder above it that exists, or else the home folder.
func nearestExistingDir(p string) string {
	cur := setup.ExpandPath(p)
	for cur != "" {
		if info, err := os.Stat(cur); err == nil && info.IsDir() {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return ""
}

func isDialogCancelError(err error) bool {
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

// handleDialog shows a native picker and answers with the path chosen in it. It opens at the
// folder the request names, or at fallback when it names none.
func (s *Server) handleDialog(
	w http.ResponseWriter,
	r *http.Request,
	fallback func(config.Config) string,
	choose func(startDir string) (string, error),
) {
	if !s.requireDesktop(w, msgDialogsUnavailable) {
		return
	}
	var req struct {
		Current string `json:"current"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	startDir := strings.TrimSpace(req.Current)
	if startDir == "" {
		startDir = fallback(s.cfgStore.Get())
	}
	chosen, err := choose(nearestExistingDir(startDir))
	if err != nil && !isDialogCancelError(err) {
		writeError(w, http.StatusInternalServerError, "dialog_error", err.Error())
		return
	}
	if err != nil {
		chosen = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": chosen, "cancelled": chosen == ""})
}

func (s *Server) handleDialogProject(w http.ResponseWriter, r *http.Request) {
	s.handleDialog(w, r, func(cfg config.Config) string {
		if len(cfg.Libraries) > 0 {
			return cfg.Libraries[0].Path
		}
		// Libraries SliderCAD downloads or scaffolds land here, so with nothing better to
		// go on it is where the next one most likely belongs. Without this the picker
		// opened wherever the OS last left it, which contradicted where setup had just put
		// the starter library.
		return config.DefaultWorkspaceDir()
	}, func(startDir string) (string, error) {
		return s.dialogs.ChooseDirectory("Select Model Library Folder", startDir)
	})
}

func (s *Server) handleDialogPython(w http.ResponseWriter, r *http.Request) {
	s.handleDialog(w, r, func(cfg config.Config) string {
		if len(cfg.Libraries) > 0 {
			return cfg.Libraries[0].Path
		}
		return ""
	}, func(startDir string) (string, error) {
		return s.dialogs.ChooseFile("Select Python Interpreter", startDir)
	})
}

func (s *Server) handleDialogExportDir(w http.ResponseWriter, r *http.Request) {
	s.handleDialog(w, r, func(cfg config.Config) string {
		return cfg.ExportDir
	}, func(startDir string) (string, error) {
		return s.dialogs.ChooseDirectory("Select Default Export Folder", startDir)
	})
}

func (s *Server) handleWindowMinimize(w http.ResponseWriter, r *http.Request) {
	if win := s.getWindow(); win != nil {
		win.Minimise()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleWindowToggleMaximize(w http.ResponseWriter, r *http.Request) {
	maximized := false
	if win := s.getWindow(); win != nil {
		maximized = win.ToggleMaximise()
	}
	writeJSON(w, http.StatusOK, map[string]any{"maximized": maximized})
}

func (s *Server) handleWindowState(w http.ResponseWriter, r *http.Request) {
	maximized := false
	if win := s.getWindow(); win != nil {
		maximized = win.IsMaximised()
	}
	writeJSON(w, http.StatusOK, map[string]any{"maximized": maximized})
}

func (s *Server) handleWindowClose(w http.ResponseWriter, r *http.Request) {
	if win := s.getWindow(); win != nil {
		win.Close()
	}
	w.WriteHeader(http.StatusNoContent)
}

func splitCommandTokens(raw string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inToken := false
	inSingle := false
	inDouble := false

	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if inDouble {
			if ch == '\\' && i+1 < len(raw) && (raw[i+1] == '"' || raw[i+1] == '\\') {
				i++
				cur.WriteByte(raw[i])
			} else if ch == '"' {
				inDouble = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		switch ch {
		case ' ', '\t', '\r', '\n':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		case '\'':
			inSingle = true
			inToken = true
		case '"':
			inDouble = true
			inToken = true
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote in command")
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

// containmentRoots resolves the folders a desktop action may touch: the libraries, and the export
// folder when includeExports is set. A folder that does not exist is left out.
func containmentRoots(cfg config.Config, includeExports bool) []string {
	folders := cfg.LibraryRoots()
	if includeExports {
		folders = append(folders, cfg.ExportDir)
	}
	var roots []string
	for _, folder := range folders {
		if folder == "" {
			continue
		}
		if real, err := resolvePath(folder); err == nil {
			roots = append(roots, real)
		}
	}
	return roots
}

// resolvePath makes a path absolute and follows its links.
func resolvePath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// isPathInside reports whether target is root or lies below it. Both must be resolved already.
func isPathInside(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// desktopTarget reads the path a desktop action names and resolves it, or writes the error and
// reports false. The path must exist, inside a library or, with includeExports, the export folder.
func (s *Server) desktopTarget(w http.ResponseWriter, r *http.Request, includeExports, requireFile bool) (string, bool) {
	if !s.requireDesktop(w, msgDesktopActionsUnavailable) {
		return "", false
	}
	var req struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, &req, false) {
		return "", false
	}
	target, err := resolveDesktopTarget(req.Path, containmentRoots(s.cfgStore.Get(), includeExports), requireFile)
	if err != nil {
		writeFailure(w, err, "invalid_path")
		return "", false
	}
	return target, true
}

func resolveDesktopTarget(raw string, roots []string, requireFile bool) (string, error) {
	rawPath := strings.TrimSpace(raw)
	if rawPath == "" {
		return "", refuse(http.StatusBadRequest, "invalid_path", "Path is required")
	}
	target, err := resolvePath(setup.ExpandPath(rawPath))
	if os.IsNotExist(err) {
		return "", refuse(http.StatusNotFound, "path_not_found", "Target path does not exist")
	}
	if err != nil {
		return "", refuse(http.StatusBadRequest, "invalid_path", "%v", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", refuse(http.StatusNotFound, "path_not_found", "%v", err)
	}
	if requireFile && info.IsDir() {
		return "", refuse(http.StatusBadRequest, "invalid_path", "Target path must be a file")
	}
	// EvalSymlinks resolves POSIX symlinks but leaves a Windows junction in
	// place, so anything still a link here would pass containment below while
	// pointing outside the configured roots. Paths *through* a junction already
	// fail EvalSymlinks, so only the final component can reach this point.
	if linkInfo, err := os.Lstat(target); err == nil && fsutil.IsLink(target, linkInfo) {
		return "", refuse(http.StatusConflict, "symlink_not_allowed", "Refusing to act on a directory link")
	}
	if !slices.ContainsFunc(roots, func(root string) bool { return isPathInside(target, root) }) {
		return "", refuse(http.StatusForbidden, "forbidden_path", "Path is outside configured library and export directories")
	}
	return target, nil
}

// openCommand is the program that opens target, and its arguments: the user's own command when one
// is set, with target in place of {file} or {path} or else at the end, or the system's default.
func openCommand(custom, target string) (string, []string, error) {
	tokens, err := splitCommandTokens(custom)
	if err != nil {
		return "", nil, err
	}
	if len(tokens) == 0 {
		switch runtime.GOOS {
		case "darwin":
			return "open", []string{target}, nil
		case "windows":
			return "explorer.exe", []string{target}, nil
		default:
			return "xdg-open", []string{target}, nil
		}
	}
	name, args := tokens[0], tokens[1:]
	placeholders := strings.NewReplacer("{file}", target, "{path}", target)
	placed := false
	for i, arg := range args {
		args[i] = placeholders.Replace(arg)
		placed = placed || args[i] != arg
	}
	if !placed {
		args = append(args, target)
	}
	return name, args, nil
}

// revealCommand is the program that shows target in the system's file manager, and its arguments.
func revealCommand(target string) (string, []string) {
	switch runtime.GOOS {
	case "darwin":
		return "open", []string{"-R", target}
	case "windows":
		return "explorer.exe", []string{"/select," + target}
	default:
		// xdg-open cannot select a file, so it opens the folder that holds it.
		if info, err := os.Stat(target); err == nil && !info.IsDir() {
			target = filepath.Dir(target)
		}
		return "xdg-open", []string{target}
	}
}

func (s *Server) runDesktopCommand(w http.ResponseWriter, name string, args []string) {
	if err := s.desktopRunner(name, args...); err != nil {
		writeError(w, http.StatusInternalServerError, "desktop_launch_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDesktopOpenEditor(w http.ResponseWriter, r *http.Request) {
	target, ok := s.desktopTarget(w, r, false, false)
	if !ok {
		return
	}
	editor := s.cfgStore.Get().EditorCommand
	// The system's default for a folder is its file manager, or on macOS launching it when it is an app.
	if info, err := os.Stat(target); strings.TrimSpace(editor) == "" && (err != nil || info.IsDir()) {
		writeError(w, http.StatusBadRequest, "editor_not_configured", "Set an editor command in Settings to open folders")
		return
	}
	name, args, err := openCommand(editor, target)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_editor_command", err.Error())
		return
	}
	s.runDesktopCommand(w, name, args)
}

func (s *Server) handleDesktopRevealFile(w http.ResponseWriter, r *http.Request) {
	target, ok := s.desktopTarget(w, r, true, false)
	if !ok {
		return
	}
	name, args := revealCommand(target)
	s.runDesktopCommand(w, name, args)
}

func (s *Server) handleDesktopOpenSlicer(w http.ResponseWriter, r *http.Request) {
	target, ok := s.desktopTarget(w, r, true, true)
	if !ok {
		return
	}
	if !isExportFormat(strings.TrimPrefix(strings.ToLower(filepath.Ext(target)), ".")) {
		writeError(w, http.StatusBadRequest, "invalid_slicer_file", "Slicer actions only support .stl, .3mf, .step, or .stp files")
		return
	}
	name, args, err := openCommand(s.cfgStore.Get().SlicerCommand, target)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_slicer_command", err.Error())
		return
	}
	s.runDesktopCommand(w, name, args)
}
