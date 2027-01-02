package server

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/git"
	"github.com/slidercad/slidercad/internal/libraries"
	"github.com/slidercad/slidercad/internal/worker"
)

// msgSourceControlUnavailable is the desktop_unavailable message for everything that runs git.
const msgSourceControlUnavailable = "Source control is unavailable in server mode"

// gitLibraryStatus is the state of the git repository a configured library is in.
//
//ts:export
type gitLibraryStatus struct {
	LibraryID   string `json:"library_id"`
	LibraryName string `json:"library_name"`
	// ReadOnly libraries can be fetched and pulled, but not committed, pushed or synced.
	ReadOnly bool `json:"read_only"`
	git.Status
}

// gitOverviewResponse lists the libraries that are in a git repository, without their commits.
//
//ts:export
type gitOverviewResponse struct {
	Libraries []gitLibraryStatus `json:"libraries"`
}

// gitDiffResponse is how one file differs from the last commit.
//
//ts:export
type gitDiffResponse struct {
	git.DiffResult
}

// gitCommitRequest names the changed files to commit, relative to the library.
//
//ts:export
type gitCommitRequest struct {
	Message string   `json:"message"`
	Paths   []string `json:"paths"`
}

// gitDiscardRequest names a model and its changed files, as the user was shown them.
//
//ts:export
type gitDiscardRequest struct {
	Model string          `json:"model"`
	Files []git.ShownFile `json:"files"`
}

// gitActionResponse answers a git command that did what it was asked.
//
//ts:export
type gitActionResponse struct {
	OK bool `json:"ok"`
	// Output is what git printed.
	Output string `json:"output"`
	// Status is the library's state afterwards.
	Status gitLibraryStatus `json:"status"`
}

func (s *Server) gitStatus(ctx context.Context, lib config.Library, includeLog bool) (gitLibraryStatus, error) {
	st, err := s.git.Status(ctx, lib.Path, includeLog)
	return gitLibraryStatus{LibraryID: lib.ID, LibraryName: lib.Name, ReadOnly: lib.ReadOnly, Status: st}, err
}

// handleGitOverview serves GET /api/git/status. A repository git cannot read says so in its own entry.
func (s *Server) handleGitOverview(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgSourceControlUnavailable) {
		return
	}
	libs := s.cfgStore.Get().Libraries
	statuses := make([]gitLibraryStatus, len(libs))
	var wg sync.WaitGroup
	for i, lib := range libs {
		wg.Go(func() { statuses[i], _ = s.gitStatus(r.Context(), lib, false) })
	}
	wg.Wait()
	out := gitOverviewResponse{Libraries: []gitLibraryStatus{}}
	for _, st := range statuses {
		if st.IsGitRepo {
			out.Libraries = append(out.Libraries, st)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// gitLibrary finds the library a source control request names, and writes the error and reports false
// when there is none.
func (s *Server) gitLibrary(w http.ResponseWriter, r *http.Request) (config.Library, bool) {
	if !s.requireDesktop(w, msgSourceControlUnavailable) {
		return config.Library{}, false
	}
	lib, ok := s.cfgStore.Get().FindLibrary(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "library_not_found", "No library with that ID is configured")
	}
	return lib, ok
}

// writableGitLibrary is gitLibrary for what a read-only library does not allow.
func (s *Server) writableGitLibrary(w http.ResponseWriter, r *http.Request) (config.Library, bool) {
	lib, ok := s.gitLibrary(w, r)
	return lib, ok && !s.refuseReadOnly(w, lib.ID)
}

func (s *Server) handleGitStatus(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.gitLibrary(w, r)
	if !ok {
		return
	}
	st, err := s.gitStatus(r.Context(), lib, true)
	if err != nil {
		writeGitError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleGitDiff(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.gitLibrary(w, r)
	if !ok {
		return
	}
	diff, err := s.git.Diff(r.Context(), lib.Path, r.URL.Query().Get("path"))
	if err != nil {
		writeGitError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, gitDiffResponse{DiffResult: diff})
}

func (s *Server) handleGitCommit(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.writableGitLibrary(w, r)
	if !ok {
		return
	}
	var req gitCommitRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	for _, path := range req.Paths {
		// A read-only library may sit inside this one.
		if err := s.ensureNotReadOnly(filepath.Join(lib.Path, filepath.FromSlash(path))); err != nil {
			writeFailure(w, err, git.CodeGitError)
			return
		}
	}
	out, err := s.git.Commit(actionContext(r), lib.Path, req.Message, req.Paths)
	s.answerGitAction(w, r, lib, out.Output, err, "")
}

func (s *Server) handleGitDiscard(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.writableGitLibrary(w, r)
	if !ok {
		return
	}
	var req gitDiscardRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	changed, err := s.discardChanges(actionContext(r), lib.ID, req)
	if changed {
		// Reloads the worker and has the page read the models and presets again.
		s.handleSourceFileChanged(lib.Path)
	}
	s.answerGitAction(w, r, lib, "", err, "")
}

// discardChanges takes a model's files back to the last commit. changed is set when files may be
// different now, also when it failed part of the way.
func (s *Server) discardChanges(ctx context.Context, libraryID string, req gitDiscardRequest) (changed bool, err error) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	lib, err := s.writableLibrary(libraryID)
	if err != nil {
		return false, err
	}
	trash := s.getTrash()
	if trash == nil {
		return false, refuse(http.StatusBadRequest, "desktop_unavailable", msgSourceControlUnavailable)
	}
	resolved := lib
	if resolved.Path, err = resolvePath(lib.Path); err != nil { // ensureRemovable refuses links on the way
		return false, err
	}
	for _, file := range req.Files {
		if err := s.ensureDiscardable(resolved, file); err != nil {
			return false, err
		}
	}
	modelFile, err := s.newModelFile(ctx, lib.ID, req)
	if err != nil {
		return false, err
	}
	committedPath := cmp.Or(modelFile.OrigPath, modelFile.MovedFrom)

	// Until this returns, no user presets are matched up with other models.
	defer s.holdLibraryFiles()()
	modelGone := false
	changed, err = s.git.Discard(ctx, lib.Path, req.Files, func(rel string) error {
		if err := moveToTrash(trash, filepath.Join(resolved.Path, filepath.FromSlash(rel))); err != nil {
			return err
		}
		if rel == modelFile.Path {
			modelGone = true
		}
		return nil
	})
	if modelGone {
		if committedPath == "" || err != nil {
			// A partial discard can leave only the copy in the trash. Keep its presets for recovery.
			markUserPresetsDeleted([]string{req.Model})
		} else {
			s.returnUserPresets(ctx, lib.ID, req.Model, committedPath)
		}
	}
	return changed, err
}

// returnUserPresets uses the restored model's discovered ID, which can change with the file stem.
func (s *Server) returnUserPresets(ctx context.Context, libraryID, modelID, committedPath string) {
	found, err := s.discoverModels(ctx)
	if err != nil {
		log.Printf("Moving the user presets of %q back: %v", modelID, err)
		return
	}
	if restored, ok := modelAt(found.Models, libraryID, committedPath); ok {
		moveUserPresets([]worker.MovedModel{{OldID: modelID, NewID: restored.ID}})
	}
}

// ensureDiscardable checks that SliderCAD may change a file of lib, whose path is a resolved one: a
// read-only library may sit inside this one.
func (s *Server) ensureDiscardable(lib config.Library, file git.ShownFile) error {
	if err := file.Validate(); err != nil {
		return err
	}
	inLibrary := func(rel string) string { return filepath.Join(lib.Path, filepath.FromSlash(rel)) }
	if file.OrigPath != "" {
		if err := s.ensureNotReadOnly(inLibrary(file.OrigPath)); err != nil {
			return err
		}
	}
	if !file.IsNew() {
		return s.ensureNotReadOnly(inLibrary(file.Path))
	}
	err := s.ensureRemovable(lib, inLibrary(file.Path))
	if errors.Is(err, fs.ErrNotExist) {
		return git.ErrFilesChanged
	}
	return err
}

// newModelFile returns the model's own Python file if it will go to the trash. Its rename
// information tells us where to look for the restored model before reconciling user presets.
func (s *Server) newModelFile(ctx context.Context, libraryID string, req gitDiscardRequest) (git.ShownFile, error) {
	var newCode []git.ShownFile
	for _, file := range req.Files {
		if file.IsNew() && strings.HasSuffix(file.Path, ".py") {
			newCode = append(newCode, file)
		}
	}
	if len(newCode) == 0 {
		return git.ShownFile{}, nil
	}
	found, err := s.discoverModels(ctx)
	if err != nil {
		return git.ShownFile{}, err
	}
	for _, file := range newCode {
		if model, ok := modelAt(found.Models, libraryID, file.Path); ok && model.ID == req.Model {
			return file, nil
		}
	}
	return git.ShownFile{}, nil
}

func (s *Server) handleGitFetch(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.gitLibrary(w, r)
	if !ok {
		return
	}
	out, err := s.git.Fetch(actionContext(r), lib.Path)
	s.answerGitAction(w, r, lib, out.Output, err, "")
}

func (s *Server) handleGitPull(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.gitLibrary(w, r)
	if !ok {
		return
	}
	defer s.holdRepository(lib)()
	pulled, err := s.git.Pull(actionContext(r), lib.Path)
	if pulled.Changed {
		s.handleSourceFileChanged(lib.Path)
	}
	s.answerGitAction(w, r, lib, pulled.Output, err, "")
}

func (s *Server) handleGitPush(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.writableGitLibrary(w, r)
	if !ok {
		return
	}
	out, err := s.git.Push(actionContext(r), lib.Path)
	s.answerGitAction(w, r, lib, out.Output, err, "")
}

func (s *Server) handleGitSync(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.writableGitLibrary(w, r)
	if !ok {
		return
	}
	defer s.holdRepository(lib)()
	synced, err := s.git.Sync(actionContext(r), lib.Path)
	if synced.Pulled {
		s.handleSourceFileChanged(lib.Path)
	}
	s.answerGitAction(w, r, lib, synced.Output, err, string(synced.Stage))
}

// actionContext lets a git command that changes something finish when the page that asked goes away.
// Each has a time limit of its own.
func actionContext(r *http.Request) context.Context {
	return context.WithoutCancel(r.Context())
}

// holdRepository keeps a pull from being reported as edits to read-only libraries: it changes files in
// every library of the repository, not only in lib.
func (s *Server) holdRepository(lib config.Library) (release func()) {
	root := libraries.FindGitRoot(lib.Path)
	var releases []func()
	for _, other := range s.cfgStore.Get().Libraries {
		if other.ID == lib.ID || root != "" && config.SamePath(libraries.FindGitRoot(other.Path), root) {
			releases = append(releases, s.readOnly.hold(other.Path))
		}
	}
	return func() {
		for _, release := range releases {
			release()
		}
	}
}

// answerGitAction answers a git command with the library's new state, or with why it failed.
func (s *Server) answerGitAction(w http.ResponseWriter, r *http.Request, lib config.Library, output string, err error, stage string) {
	if err != nil {
		writeGitError(w, err, stage)
		return
	}
	// The command did its work, so a status that cannot be read is said there, not as its failure.
	st, _ := s.gitStatus(r.Context(), lib, true)
	writeJSON(w, http.StatusOK, gitActionResponse{OK: true, Output: output, Status: st})
}

func writeGitError(w http.ResponseWriter, err error, stage string) {
	status, code := http.StatusInternalServerError, git.CodeGitError
	var failed *git.CommandError
	var refused *refusal
	switch {
	case errors.As(err, &refused):
		status, code = refused.status, refused.code
	case errors.Is(err, git.ErrFilesChanged):
		status, code = http.StatusConflict, "files_changed"
	case errors.Is(err, git.ErrInvalidPath):
		status, code = http.StatusBadRequest, "invalid_path"
	case errors.Is(err, git.ErrEmptyMessage):
		status, code = http.StatusBadRequest, "invalid_message"
	case errors.Is(err, git.ErrNotGitRepo):
		status, code = http.StatusConflict, "not_git_repo"
	case errors.Is(err, git.ErrGitNotFound):
		status, code = http.StatusConflict, git.CodeGitNotFound
	case errors.Is(err, git.ErrIndexLocked):
		status, code = http.StatusConflict, git.CodeIndexLocked
	case errors.As(err, &failed):
		status, code = http.StatusUnprocessableEntity, failed.Code
	}
	writeWorkerError(w, status, code, err.Error(), worker.ErrorDetail{Stage: stage})
}
