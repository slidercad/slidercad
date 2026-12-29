package server

import (
	"context"
	"log"
	"net/http"
	"path/filepath"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/worker"
)

// Renaming and moving models, helpers and folders. The worker plans and makes the change, imports
// included; the server decides what may be changed, and brings the user's presets along.

// refactorRequest is the body of POST /api/libraries/{id}/refactor/preview.
//
//ts:export
type refactorRequest struct {
	worker.RefactorChange
}

// applyRefactorRequest is the body of POST /api/libraries/{id}/refactor/apply.
//
//ts:export
type applyRefactorRequest struct {
	worker.RefactorChange
	// Fingerprint is the preview's.
	Fingerprint string `json:"fingerprint"`
}

// refactorPreviewResponse is what a rename or move would do.
//
//ts:export RefactorPreview
type refactorPreviewResponse struct {
	worker.RefactorPreview
	// UserPresetsCount is how many of the moved models have presets of the user's own.
	UserPresetsCount int `json:"user_presets_count"`
}

func (s *Server) handleRefactorPreview(w http.ResponseWriter, r *http.Request) {
	var req refactorRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	preview, err := s.previewRefactor(r.Context(), r.PathValue("id"), req.RefactorChange)
	if err != nil {
		writeRequestError(w, err, "refactor_failed")
		return
	}
	resp := refactorPreviewResponse{RefactorPreview: *preview}
	for i := range resp.MovedModels {
		moved := &resp.MovedModels[i]
		if moved.HasUserPresets = presets.HasUserPresets(moved.OldID); moved.HasUserPresets {
			resp.UserPresetsCount++
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// previewRefactor checks that a change stays within what SliderCAD may touch, and has the worker plan it.
func (s *Server) previewRefactor(ctx context.Context, libraryID string, change worker.RefactorChange) (*worker.RefactorPreview, error) {
	lib, err := s.writableLibrary(libraryID)
	if err != nil {
		return nil, err
	}
	target := lib
	if change.TargetLibraryID != "" {
		if target, err = s.writableLibrary(change.TargetLibraryID); err != nil {
			return nil, err
		}
	}
	if change.TargetFolder != nil {
		if _, err := s.changeableFolder(target, *change.TargetFolder); err != nil {
			return nil, err
		}
	}
	if change.Kind == "folder" {
		if _, err := s.removableFolder(libraryID, change.RelPath); err != nil {
			return nil, err
		}
		if change.NewName != nil {
			// Whether it is reserved depends on the folder it ends up in, which the worker knows.
			if _, err := validateFolderName(*change.NewName, false); err != nil {
				return nil, refuse(http.StatusBadRequest, "invalid_name", "%v", err)
			}
		}
	}
	if err := s.ensureWorkerRunning(); err != nil {
		return nil, refuse(http.StatusServiceUnavailable, "worker_unavailable", "%v", err)
	}
	preview, err := s.worker.PreviewRefactor(ctx, libraryID, change)
	if err != nil {
		return nil, err
	}
	return preview, s.ensureRefactorAllowed(lib, target, preview)
}

// ensureRefactorAllowed checks the paths that the worker worked out.
func (s *Server) ensureRefactorAllowed(from, to config.Library, preview *worker.RefactorPreview) error {
	source := filepath.Join(from.Path, filepath.FromSlash(preview.SourcePath))
	if err := s.ensureRemovable(from, source); err != nil {
		return err
	}
	destination := filepath.Dir(filepath.Join(to.Path, filepath.FromSlash(preview.TargetPath)))
	if !isPathInside(destination, to.Path) {
		return refuse(http.StatusForbidden, "forbidden_path", "%s is not inside the library", destination)
	}
	if err := ensureNoSymlinkTree(to.Path, destination); err != nil {
		return err
	}
	if err := s.ensureNotReadOnly(destination); err != nil {
		return err
	}
	abs, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	// Unlike a delete, this is done by the worker, so it cannot be stopped for it.
	if s.workerPythonInside(abs) {
		return refuse(http.StatusConflict, "folder_holds_python",
			"This folder holds the Python that SliderCAD runs. Choose another one in Settings first.")
	}
	return nil
}

func (s *Server) handleRefactorApply(w http.ResponseWriter, r *http.Request) {
	var req applyRefactorRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	result, err := s.applyRefactor(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeRequestError(w, err, "refactor_failed")
		return
	}
	if result.Changed {
		// The worker already evicted project modules and re-discovered models during ApplyRefactor,
		// so only drop Go's cached schemas and notify connected clients.
		s.worker.InvalidateSchemas()
		s.broadcastSSE("file-changed", pathEvent{Path: ""})
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) applyRefactor(ctx context.Context, libraryID string, req applyRefactorRequest) (*worker.RefactorResult, error) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	// The libraries may have changed since the user saw the preview.
	if _, err := s.previewRefactor(ctx, libraryID, req.RefactorChange); err != nil {
		return nil, err
	}
	defer s.holdLibraryFiles()()
	// Once begun it is finished, or the user's presets would not follow their models.
	result, err := s.worker.ApplyRefactor(context.WithoutCancel(ctx), libraryID, req.RefactorChange, req.Fingerprint)
	if err != nil {
		return nil, err
	}
	for i := range result.MovedModels {
		result.MovedModels[i].HasUserPresets = presets.HasUserPresets(result.MovedModels[i].OldID)
	}
	moveUserPresets(result.MovedModels)
	return result, nil
}

// moveUserPresets has the user's presets follow their models. One that cannot is only logged: the
// models have moved already, and its presets are still on disk.
func moveUserPresets(moved []worker.MovedModel) {
	for _, model := range moved {
		if err := presets.MoveUserPresets(model.OldID, model.NewID); err != nil {
			log.Printf("Moving the user presets of %q to %q: %v", model.OldID, model.NewID, err)
		}
	}
}
