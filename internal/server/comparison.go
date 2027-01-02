package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/slidercad/slidercad/internal/git"
	"github.com/slidercad/slidercad/internal/worker"
)

// codeComparedModel is the error code of a model that fails as the last commit has it.
const codeComparedModel = "compared_model_error"

// comparisonResponse is a model as the last commit has it.
//
//ts:export
type comparisonResponse struct {
	OK     bool                `json:"ok"`
	Commit git.CommitName      `json:"commit"`
	Detail modelDetailResponse `json:"detail"`
}

// comparisonRenderRequest asks for the last commit's version of a model with the given values.
//
//ts:export
type comparisonRenderRequest struct {
	Params map[string]any `json:"params"`
	// Layout is the key of the export layout to draw; left out, the assembled parts are.
	Layout string `json:"layout,omitempty"`
}

// comparison is a model as the last commit has it, built from a copy of that commit by a worker of its
// own: one interpreter cannot hold two versions of a library without mixing them up.
type comparison struct {
	// modelID is the model's ID as the page knows it.
	modelID string
	worker  *worker.Manager
	// previous is the comparison this one takes the place of, if any.
	previous *comparison
	// cancel makes a start that is under way give up, and started closes once it is over.
	cancel  context.CancelFunc
	started chan struct{}
	// folder holds the copy of the commit. The start sets it, and commit.
	folder string
	commit git.CommitName
	// committedID is the model's ID in the copy, once it is ready. Guarded by Server.comparisonMu.
	committedID string
	// liveRoots lists libraries outside the snapshot. Guarded by Server.comparisonMu.
	liveRoots []string
	// outdated is set when a file there changed since the worker read it.
	outdated  atomic.Bool
	refreshMu sync.Mutex
	stopOnce  sync.Once
}

// refresh reloads data files that the worker cannot track through Python imports.
func (c *comparison) refresh(ctx context.Context) error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	if !c.outdated.Swap(false) {
		return nil
	}
	if err := c.worker.Reload(ctx); err != nil {
		c.outdated.Store(true)
		return refuse(http.StatusBadGateway, "worker_error", "%v", err)
	}
	return nil
}

// stop returns once the worker and the copy of the commit are gone, however far the start came.
func (c *comparison) stop() {
	c.stopOnce.Do(func() {
		c.cancel()
		<-c.started
		c.worker.Stop()
		if c.folder == "" {
			return
		}
		if err := os.RemoveAll(c.folder); err != nil {
			log.Printf("Could not remove the copy of the last commit: %v", err)
		}
	})
}

// outdateComparison tells the comparison of a changed file, "" for any. Its worker is only asked to read it
// with the next request, as it may be busy and nothing else should wait for it.
func (s *Server) outdateComparison(path string) {
	s.comparisonMu.Lock()
	defer s.comparisonMu.Unlock()
	if s.comparison == nil {
		return
	}
	if slices.ContainsFunc(s.comparison.liveRoots, func(root string) bool { return path == "" || isPathInside(path, root) }) {
		s.comparison.outdated.Store(true)
	}
}

func (s *Server) currentComparison() *comparison {
	s.comparisonMu.Lock()
	defer s.comparisonMu.Unlock()
	return s.comparison
}

// stopComparison ends the comparison, if there is one.
func (s *Server) stopComparison() {
	if c := s.currentComparison(); c != nil {
		s.endComparison(c)
	}
}

// endComparison stops c, which stays known until it is gone, so that whoever else ends it waits for that.
func (s *Server) endComparison(c *comparison) {
	c.stop()
	s.comparisonMu.Lock()
	if s.comparison == c {
		s.comparison = nil
	}
	s.comparisonMu.Unlock()
}

// stopWorkers stops every Python that SliderCAD runs for models, before something changes the
// environment they run in.
func (s *Server) stopWorkers() {
	s.stopComparison()
	s.worker.Stop()
}

// startComparison takes the place of an earlier comparison. Nothing is left of one that fails to start,
// or that is stopped before it has.
func (s *Server) startComparison(ctx context.Context, modelID string) (*comparisonResponse, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c := &comparison{modelID: modelID, worker: s.worker.Another(), cancel: cancel, started: make(chan struct{})}
	// Known before it reads any configuration, so that whoever changes that finds it here to stop.
	s.comparisonMu.Lock()
	c.previous, s.comparison = s.comparison, c
	s.comparisonMu.Unlock()

	answer, err := s.prepareComparison(ctx, c)
	if ctx.Err() != nil {
		err = refuse(http.StatusConflict, "comparison_ended", "The comparison was closed")
	}
	if err != nil {
		s.endComparison(c)
		return nil, err
	}
	s.comparisonMu.Lock()
	c.committedID = answer.Detail.Model.ID
	s.comparisonMu.Unlock()
	return answer, nil
}

// prepareComparison copies the last commit, starts the worker on it and reads the model there.
func (s *Server) prepareComparison(ctx context.Context, c *comparison) (*comparisonResponse, error) {
	defer close(c.started)
	if c.previous != nil {
		c.previous.stop()
		c.previous = nil
	}
	if s.shuttingDown.Load() {
		return nil, refuse(http.StatusServiceUnavailable, "worker_unavailable", "SliderCAD is closing")
	}
	if s.envUpgrading.Load() {
		return nil, refuse(http.StatusServiceUnavailable, "worker_unavailable", "%v", errEnvironmentUpgrading)
	}
	found, err := s.discoverModels(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(found.Models, func(m worker.ModelInfo) bool { return m.ID == c.modelID })
	if i < 0 {
		return nil, refuse(http.StatusNotFound, "model_not_found", "model %q not found", c.modelID)
	}
	model := found.Models[i]
	cfg := s.cfgStore.Get()
	lib, ok := cfg.FindLibrary(model.LibraryID)
	if !ok {
		return nil, refuse(http.StatusNotFound, "library_not_found", "No library with that ID is configured")
	}

	if c.folder, err = os.MkdirTemp("", "slidercad-compare-*"); err != nil {
		return nil, err
	}
	roots := make([]string, 0, len(cfg.Libraries))
	for _, other := range cfg.Libraries {
		roots = append(roots, other.Path)
	}
	snapshot, err := s.git.Snapshot(ctx, lib.Path, filepath.ToSlash(model.RelPath), roots, c.folder)
	switch {
	case errors.Is(err, git.ErrNoCommit):
		return nil, refuse(http.StatusConflict, "no_commit_yet", "There is no commit yet to compare this model with")
	case errors.Is(err, git.ErrNotInLastCommit):
		return nil, refuse(http.StatusConflict, "not_in_last_commit", "The last commit does not have this model")
	case err != nil:
		return nil, err
	}

	specs := librarySpecs(cfg)
	var liveRoots []string
	for i := range specs {
		if copied, ok := snapshot.Libraries[specs[i].Path]; ok {
			specs[i].Path = copied
		} else {
			liveRoots = append(liveRoots, specs[i].Path)
		}
	}
	s.comparisonMu.Lock()
	c.liveRoots = liveRoots
	s.comparisonMu.Unlock()
	c.commit = snapshot.Commit
	if err := c.worker.Start(ctx, cfg.ResolvePython(), specs); err != nil {
		return nil, refuse(http.StatusServiceUnavailable, "worker_unavailable", "%v", err)
	}
	committedID, err := c.findModel(ctx, lib.ID, snapshot.File)
	if err != nil {
		return nil, err
	}
	return c.read(ctx, committedID)
}

// read reads the model as the last commit has it, with the presets the user has of their own by now.
func (c *comparison) read(ctx context.Context, committedID string) (*comparisonResponse, error) {
	if err := c.refresh(ctx); err != nil {
		return nil, err
	}
	detail, err := modelDetail(ctx, c.worker, committedID, c.modelID)
	if err != nil {
		return nil, asComparedModelError(err)
	}
	return &comparisonResponse{OK: true, Commit: c.commit, Detail: *detail}, nil
}

// findModel returns the ID that a model file has in the copy of the last commit. It may not be the one
// it has now, which also depends on the files around it.
func (c *comparison) findModel(ctx context.Context, libraryID, file string) (string, error) {
	resp, err := c.worker.ListModels(ctx)
	if err != nil {
		return "", refuse(http.StatusBadGateway, "worker_error", "%v", err)
	}
	if model, ok := modelAt(resp.Models, libraryID, file); ok {
		return model.ID, nil
	}
	return "", refuse(http.StatusUnprocessableEntity, codeComparedModel, "The last commit has %s, but not as a model", file)
}

// asComparedModelError says of a failure in the model's own code that it is about the last commit, as
// its traceback names files that are only there for the comparison.
func asComparedModelError(err error) error {
	var failed *worker.RequestError
	if !errors.As(err, &failed) || failed.Code != "model_error" {
		return err
	}
	return &worker.RequestError{
		Status: failed.Status, Code: codeComparedModel, ErrorDetail: failed.ErrorDetail,
		Message: "The last commit's version of this model does not load: " + failed.Message,
	}
}

func (s *Server) handleStartComparison(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgSourceControlUnavailable) {
		return
	}
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	answer, err := s.startComparison(r.Context(), modelID)
	writeComparison(w, answer, err)
}

func writeComparison(w http.ResponseWriter, answer *comparisonResponse, err error) {
	var failed *worker.RequestError
	switch {
	case errors.As(err, &failed):
		writeRequestError(w, err, failed.Code)
	case err != nil:
		writeGitError(w, err, "")
	default:
		writeJSON(w, http.StatusOK, answer)
	}
}

// readyComparison finds the comparison a request is about and the model's ID in it, or writes the error
// and reports false.
func (s *Server) readyComparison(w http.ResponseWriter, r *http.Request) (c *comparison, committedID string, ok bool) {
	if !s.requireDesktop(w, msgSourceControlUnavailable) {
		return nil, "", false
	}
	modelID, ok := extractModelID(w, r)
	if !ok {
		return nil, "", false
	}
	s.comparisonMu.Lock()
	defer s.comparisonMu.Unlock()
	if c = s.comparison; c == nil || c.modelID != modelID || c.committedID == "" {
		writeError(w, http.StatusConflict, "comparison_ended", "This model is no longer compared with the last commit")
		return nil, "", false
	}
	return c, c.committedID, true
}

// handleReadComparison answers as the start did, for when the user's own presets have changed since.
func (s *Server) handleReadComparison(w http.ResponseWriter, r *http.Request) {
	c, committedID, ok := s.readyComparison(w, r)
	if !ok {
		return
	}
	answer, err := c.read(r.Context(), committedID)
	writeComparison(w, answer, err)
}

func (s *Server) handleRenderComparison(w http.ResponseWriter, r *http.Request) {
	c, committedID, ok := s.readyComparison(w, r)
	if !ok {
		return
	}
	var req comparisonRenderRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if err := c.refresh(r.Context()); err != nil {
		writeComparison(w, nil, err)
		return
	}
	status, raw, err := c.worker.RenderRaw(r.Context(), committedID, req.Params, worker.RenderOptions{Layout: req.Layout})
	if err == nil && isModelFailure(status) {
		message, detail := readWorkerFailure(raw, status, "render")
		writeWorkerError(w, http.StatusUnprocessableEntity, codeComparedModel,
			"The last commit's version of this model does not build: "+message, detail)
		return
	}
	relayWorkerAnswer(w, r, status, raw, err, codeComparedModel, "render")
}

func (s *Server) handleStopComparison(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgSourceControlUnavailable) {
		return
	}
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	if c := s.currentComparison(); c != nil && c.modelID == modelID {
		s.endComparison(c)
	}
	writeJSON(w, http.StatusOK, okResponse{OK: true})
}
