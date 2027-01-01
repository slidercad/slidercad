package server

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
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
	switch {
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
