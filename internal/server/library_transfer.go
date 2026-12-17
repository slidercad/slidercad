package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/presets"
)

// A read-only library is replaced when it updates, so a model an AI agent wrote there is lost
// unless it moves. Transferring copies model files, and their presets files, into another library
// at the same relative path, points their imports at the library they came from, and (for a move)
// removes the originals. Either every file is transferred or none is.

// maxTransferFiles bounds one request; the notice that offers a move lists far fewer.
const maxTransferFiles = 100

type transferRequest struct {
	// Paths are model files, relative to the library named in the URL, slash-separated.
	Paths       []string `json:"paths"`
	ToLibraryID string   `json:"to_library_id"`
	// DeleteSource makes this a move: the originals are removed once the copies are complete.
	DeleteSource bool `json:"delete_source"`
}

// transferItem is one model file and the presets file beside it, if any.
type transferItem struct {
	rel         string
	src, dst    string
	srcSidecar  string // empty when the model has no presets file
	dstSidecar  string
	srcContent  []byte
	sidecarData []byte
}

// transferError is a refusal with the HTTP answer it maps to.
type transferError struct {
	status  int
	code    string
	message string
}

func (e *transferError) Error() string { return e.message }

func refuse(status int, code, format string, args ...any) *transferError {
	return &transferError{status: status, code: code, message: fmt.Sprintf(format, args...)}
}

// handleTransferFiles serves POST /api/libraries/{id}/transfer-files.
func (s *Server) handleTransferFiles(w http.ResponseWriter, r *http.Request) {
	var req transferRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	// Libraries must not be swapped or re-watched while files move between them.
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()

	items, from, to, err := s.planTransfer(r.PathValue("id"), req)
	if err != nil {
		var te *transferError
		if errors.As(err, &te) {
			writeError(w, te.status, te.code, te.message)
			return
		}
		writeError(w, http.StatusInternalServerError, "transfer_failed", err.Error())
		return
	}

	files, err := s.runTransfer(r, items, from, to, req.DeleteSource)
	if err != nil {
		var te *transferError
		if errors.As(err, &te) {
			writeError(w, te.status, te.code, te.message)
			return
		}
		writeError(w, http.StatusInternalServerError, "transfer_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"from_library_id": from.ID,
		"to_library_id":   to.ID,
		"files":           files,
	})
}

// cleanLibraryRelPath validates a slash-separated path inside a library: relative, free of "..",
// drive letters and NULs, naming a Python file.
func cleanLibraryRelPath(raw string) (string, bool) {
	slashed := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	if slashed == "" || strings.ContainsAny(slashed, "\x00:") || strings.HasPrefix(slashed, "/") {
		return "", false
	}
	clean := path.Clean(slashed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || !strings.HasSuffix(clean, ".py") {
		return "", false
	}
	return clean, true
}

// resolvedLibraryRoot is the library folder with symlinks resolved, as containment is judged against.
func resolvedLibraryRoot(lib config.Library) (string, error) {
	abs, err := filepath.Abs(lib.Path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// planTransfer checks every path against the libraries' real locations and returns what to copy.
// Nothing on disk changes.
func (s *Server) planTransfer(fromID string, req transferRequest) ([]transferItem, config.Library, config.Library, error) {
	cfg := s.cfgStore.Get()
	from, ok := cfg.FindLibrary(fromID)
	if !ok {
		return nil, from, from, refuse(http.StatusNotFound, "library_not_found", "No library with that ID is configured")
	}
	to, ok := cfg.FindLibrary(req.ToLibraryID)
	if !ok {
		return nil, from, to, refuse(http.StatusNotFound, "library_not_found", "No library with that ID is configured")
	}
	if from.ID == to.ID {
		return nil, from, to, refuse(http.StatusBadRequest, "same_library", "Choose a different library to transfer to")
	}
	if to.ReadOnly {
		return nil, from, to, refuse(http.StatusForbidden, "library_read_only", "%s", readOnlyMessage(to))
	}
	if len(req.Paths) == 0 || len(req.Paths) > maxTransferFiles {
		return nil, from, to, refuse(http.StatusBadRequest, "invalid_path", "Name between 1 and %d files to transfer", maxTransferFiles)
	}
	srcRoot, err := resolvedLibraryRoot(from)
	if err != nil {
		return nil, from, to, refuse(http.StatusNotFound, "path_not_found", "The library folder is not available")
	}
	dstRoot, err := resolvedLibraryRoot(to)
	if err != nil {
		return nil, from, to, refuse(http.StatusNotFound, "path_not_found", "The destination library folder is not available")
	}

	seen := make(map[string]bool, len(req.Paths))
	items := make([]transferItem, 0, len(req.Paths))
	for _, raw := range req.Paths {
		rel, ok := cleanLibraryRelPath(raw)
		if !ok {
			return nil, from, to, refuse(http.StatusBadRequest, "invalid_path", "%q is not a Python file path inside the library", raw)
		}
		if seen[strings.ToLower(rel)] {
			continue
		}
		seen[strings.ToLower(rel)] = true
		item, err := s.planTransferItem(rel, srcRoot, dstRoot)
		if err != nil {
			return nil, from, to, err
		}
		items = append(items, item)
	}
	return items, from, to, nil
}

func (s *Server) planTransferItem(rel, srcRoot, dstRoot string) (transferItem, error) {
	item := transferItem{rel: rel}
	src := filepath.Join(srcRoot, filepath.FromSlash(rel))
	real, err := filepath.EvalSymlinks(src)
	if err != nil {
		if os.IsNotExist(err) {
			return item, refuse(http.StatusNotFound, "path_not_found", "%s does not exist", rel)
		}
		return item, refuse(http.StatusBadRequest, "invalid_path", "%s: %v", rel, err)
	}
	if !isPathContainedInAny(real, []string{srcRoot}) {
		return item, refuse(http.StatusForbidden, "forbidden_path", "%s is outside the library", rel)
	}
	if !regularFile(src) {
		return item, refuse(http.StatusConflict, "symlink_not_allowed", "%s is not a plain file", rel)
	}
	item.src = src
	if sidecar := presets.LibraryPresetPathForScript(src); regularFile(sidecar) {
		item.srcSidecar = sidecar
	}

	dst := filepath.Join(dstRoot, filepath.FromSlash(rel))
	// A folder of the destination that is a link could lead out of it; the file is not there yet,
	// so judge the nearest part that is.
	if !isPathContainedInAny(resolvePathWithMissingTail(dst), []string{dstRoot}) {
		return item, refuse(http.StatusForbidden, "forbidden_path", "%s would land outside the destination library", rel)
	}
	item.dst = dst
	item.dstSidecar = presets.LibraryPresetPathForScript(dst)
	for _, p := range []string{item.dst, item.dstSidecar} {
		if _, err := os.Lstat(p); err == nil {
			return item, refuse(http.StatusConflict, "already_exists", "%s already exists in the destination library", filepath.ToSlash(strings.TrimPrefix(p, dstRoot+string(filepath.Separator))))
		}
	}
	return item, nil
}

func regularFile(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && info.Mode().IsRegular() && !fsutil.IsLink(p, info)
}

// transferJournal remembers what a transfer wrote and removed, so a failure can put things back.
type transferJournal struct {
	createdFiles []string
	createdDirs  []string // outermost first
	removed      []removedFile
}

type removedFile struct {
	path string
	data []byte
}

func (j *transferJournal) rollback() {
	for _, f := range j.removed {
		_ = fsutil.WriteFileAtomic(f.path, f.data, 0o644)
	}
	for i := len(j.createdFiles) - 1; i >= 0; i-- {
		_ = os.Remove(j.createdFiles[i])
	}
	for i := len(j.createdDirs) - 1; i >= 0; i-- {
		_ = os.Remove(j.createdDirs[i]) // fails, harmlessly, if something else has since been put there
	}
}

// mkdirAllTracked creates dir and any missing parents, noting each one it made.
func (j *transferJournal) mkdirAllTracked(dir string) error {
	var missing []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); err == nil {
			break
		}
		missing = append(missing, d)
		if filepath.Dir(d) == d {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0o755); err != nil && !os.IsExist(err) {
			return err
		}
		j.createdDirs = append(j.createdDirs, missing[i])
	}
	return nil
}

func (j *transferJournal) write(dst string, data []byte) error {
	if err := j.mkdirAllTracked(filepath.Dir(dst)); err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(dst, data, 0o644); err != nil {
		return err
	}
	j.createdFiles = append(j.createdFiles, dst)
	return nil
}

// runTransfer copies the planned files, fixes their imports, and removes the originals for a move.
// On any failure the destination is left as it was and the originals are restored.
func (s *Server) runTransfer(r *http.Request, items []transferItem, from, to config.Library, deleteSource bool) (files []string, err error) {
	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		return nil, refuse(http.StatusServiceUnavailable, "worker_unavailable", "%v", err)
	}
	j := &transferJournal{}
	defer func() {
		if err != nil {
			j.rollback()
		}
	}()

	var moving []string
	if deleteSource {
		for _, it := range items {
			moving = append(moving, it.rel)
		}
	}
	for i := range items {
		it := &items[i]
		if it.srcContent, err = os.ReadFile(it.src); err != nil {
			return nil, fmt.Errorf("read %s: %w", it.rel, err)
		}
		if err = j.write(it.dst, it.srcContent); err != nil {
			return nil, fmt.Errorf("copy %s: %w", it.rel, err)
		}
		files = append(files, it.rel)
		if it.srcSidecar != "" {
			if it.sidecarData, err = os.ReadFile(it.srcSidecar); err != nil {
				return nil, fmt.Errorf("read presets of %s: %w", it.rel, err)
			}
			if err = j.write(it.dstSidecar, it.sidecarData); err != nil {
				return nil, fmt.Errorf("copy presets of %s: %w", it.rel, err)
			}
			files = append(files, path.Join(path.Dir(it.rel), filepath.Base(it.dstSidecar)))
		}
		resp, werr := s.worker.QualifyImports(r.Context(), it.dst, from.ID, moving)
		switch {
		case werr != nil:
			return nil, refuse(http.StatusBadGateway, "worker_error", "%v", werr)
		case !resp.OK:
			return nil, refuse(http.StatusUnprocessableEntity, "import_rewrite_failed", "%s", resp.Error)
		}
	}

	if deleteSource {
		if err = removeTransferredSources(j, items); err != nil {
			return nil, fmt.Errorf("remove the originals: %w", err)
		}
		if root, rerr := resolvedLibraryRoot(from); rerr == nil {
			for _, it := range items {
				removeEmptyParents(filepath.Dir(it.src), root)
			}
		}
	}
	return files, nil
}

// removeTransferredSources deletes the originals, each remembered so it can be restored.
//
// This is the one place SliderCAD changes a read-only library's files itself. Read-only means
// SliderCAD does not write there on its own; here the user has asked, in so many words, to move a
// file out, and a move that left the original behind would leave the model in both libraries.
func removeTransferredSources(j *transferJournal, items []transferItem) error {
	for _, it := range items {
		for _, f := range []struct {
			path string
			data []byte
		}{{it.src, it.srcContent}, {it.srcSidecar, it.sidecarData}} {
			if f.path == "" {
				continue
			}
			if err := os.Remove(f.path); err != nil {
				return err
			}
			j.removed = append(j.removed, removedFile{path: f.path, data: f.data})
		}
	}
	return nil
}

// removeEmptyParents removes dir and its parents while they are empty, stopping at root.
func removeEmptyParents(dir, root string) {
	for isPathContainedInAny(dir, []string{root}) && !config.SamePath(dir, root) {
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}
