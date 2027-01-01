package server

import (
	"context"
	"net/http"

	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/worker"
)

// The Explorer's Delete for a model or helper. The worker says which files it is, and they only ever
// go to the trash.

// itemContentsResponse is what deleting a model or helper would take with it.
//
//ts:export ItemContents
type itemContentsResponse struct {
	OK bool `json:"ok"`
	worker.ItemContents
	// UserPresets is true when the user has presets of their own for the model.
	UserPresets bool `json:"user_presets"`
	// TrashAvailable is false in server builds, which cannot delete a model or helper.
	TrashAvailable bool `json:"trash_available"`
}

// deleteItemRequest is the body of POST /api/libraries/{id}/items/delete.
//
//ts:export
type deleteItemRequest struct {
	// Kind is "model" or "helper".
	Kind string `json:"kind"`
	// Target is a model's ID, or a helper's path from the library's root with forward slashes.
	Target string `json:"target"`
	// Fingerprint is the one the item had when the user was shown its files.
	Fingerprint string `json:"fingerprint"`
}

// describeItem asks the worker what deleting an item takes, and checks that all of it may go.
func (s *Server) describeItem(ctx context.Context, libraryID, kind, target string) (*worker.ItemDescription, error) {
	lib, err := s.writableLibrary(libraryID)
	if err != nil {
		return nil, err
	}
	if err := s.ensureWorkerRunning(); err != nil {
		return nil, refuse(http.StatusServiceUnavailable, "worker_unavailable", "%v", err)
	}
	description, err := s.worker.DescribeItemDelete(ctx, libraryID, kind, target)
	if err != nil {
		return nil, err
	}
	if lib.Path, err = resolvePath(lib.Path); err != nil { // the worker's paths are resolved ones
		return nil, err
	}
	for _, path := range description.TrashPaths {
		if err := s.ensureRemovable(lib, path); err != nil {
			return nil, err
		}
	}
	return description, nil
}

func (s *Server) handleItemContents(w http.ResponseWriter, r *http.Request) {
	kind, target := r.URL.Query().Get("kind"), r.URL.Query().Get("target")
	description, err := s.describeItem(r.Context(), r.PathValue("id"), kind, target)
	if err != nil {
		writeRequestError(w, err, "item_unreadable")
		return
	}
	writeJSON(w, http.StatusOK, itemContentsResponse{
		OK:             true,
		ItemContents:   description.ItemContents,
		UserPresets:    kind == "model" && presets.HasUserPresets(target),
		TrashAvailable: s.getTrash() != nil,
	})
}

func (s *Server) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	var req deleteItemRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	changed, err := s.deleteItem(r.Context(), r.PathValue("id"), req)
	if changed != "" {
		// Reloads the worker (starting it again if it was stopped) and refreshes the page.
		s.handleSourceFileChanged(changed)
	}
	if err != nil {
		writeRequestError(w, err, "item_delete_failed")
		return
	}
	writeJSON(w, http.StatusOK, okResponse{OK: true})
}

// deleteItem moves an item's files to the trash. changed is the path to report as changed, also when
// it failed part of the way, and empty when nothing was touched.
func (s *Server) deleteItem(ctx context.Context, libraryID string, req deleteItemRequest) (changed string, err error) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	if _, err := s.writableLibrary(libraryID); err != nil {
		return "", err
	}
	trash := s.getTrash()
	if trash == nil {
		return "", refuse(http.StatusBadRequest, "desktop_unavailable",
			"Models and helpers cannot be deleted in server mode, which has no %s.", trashName())
	}
	description, err := s.describeItem(ctx, libraryID, req.Kind, req.Target)
	if err != nil {
		return "", err
	}
	if description.Fingerprint != req.Fingerprint {
		return "", refuse(http.StatusConflict, "item_changed", "The files have changed. Check them again.")
	}

	defer s.holdLibraryFiles()()
	for _, path := range description.TrashPaths {
		if description.IsFolder && s.stopWorkerInside(path) {
			changed = path
		}
		if err := moveToTrash(trash, path); err != nil {
			return changed, err
		}
		// The model's own file is the first to go, and the model with it.
		if changed = path; req.Kind == "model" {
			markUserPresetsDeleted([]string{req.Target})
		}
	}
	return changed, nil
}
