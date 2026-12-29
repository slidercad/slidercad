package server

import (
	"context"
	"net/http"

	"github.com/slidercad/slidercad/internal/worker"
)

// copyItemRequest is the body of POST /api/libraries/{id}/items/copy.
//
//ts:export
type copyItemRequest struct {
	// Kind is "model" or "helper".
	Kind string `json:"kind"`
	// Target is a model ID for models, or a forward-slashed relative path for helpers.
	Target string `json:"target"`
	// NewName is the copied file/folder stem (without .py).
	NewName string `json:"new_name"`
	// Name is an optional display name (MODEL_NAME) for a copied model.
	Name *string `json:"name,omitempty"`
}

func (s *Server) handleCopyItem(w http.ResponseWriter, r *http.Request) {
	var req copyItemRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	resp, err := s.copyItem(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeRequestError(w, err, "copy_failed")
		return
	}
	s.worker.InvalidateSchemas()
	s.broadcastSSE("file-changed", pathEvent{Path: ""})
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) copyItem(ctx context.Context, libraryID string, req copyItemRequest) (*worker.CopyItemResponse, error) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	if _, err := s.writableLibrary(libraryID); err != nil {
		return nil, err
	}
	if req.Kind != "model" && req.Kind != "helper" {
		return nil, refuse(http.StatusBadRequest, "invalid_request", "kind must be model or helper")
	}
	if err := s.ensureWorkerRunning(); err != nil {
		return nil, refuse(http.StatusServiceUnavailable, "worker_unavailable", "%v", err)
	}
	defer s.holdLibraryFiles()()
	return s.worker.CopyItem(context.WithoutCancel(ctx), libraryID, req.Kind, req.Target, req.NewName, req.Name)
}
