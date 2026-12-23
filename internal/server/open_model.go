package server

import (
	"errors"
	"log"
	"net/http"
	"sync"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/openmodel"
)

// openModelPublisher writes which model the page has open to a file for slidercad-cli. It opens
// that file on first use: the page may report before StartServices gets to it.
type openModelPublisher struct {
	mu     sync.Mutex
	file   *openmodel.Publisher
	closed bool
}

func (p *openModelPublisher) open() (*openmodel.Publisher, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, openmodel.ErrClosed
	}
	if p.file == nil {
		dir, err := config.OpenModelsDir()
		if err != nil {
			return nil, err
		}
		if p.file, err = openmodel.Publish(dir); err != nil {
			return nil, err
		}
	}
	return p.file, nil
}

func (p *openModelPublisher) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	if p.file != nil {
		p.file.Close()
	}
}

// startOpenModel lets slidercad-cli see that the desktop app is running, before any model is open.
func (s *Server) startOpenModel() {
	if !s.hasDesktop() {
		return
	}
	if _, err := s.openModel.open(); err != nil && !errors.Is(err, openmodel.ErrClosed) {
		log.Printf("slidercad-cli will not see the open model: %v", err)
	}
}

// handleSetOpenModel takes the page's report of the model it shows. Only the desktop app has one
// page to speak for it; a server build may serve several people at once.
func (s *Server) handleSetOpenModel(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, "The open model is only kept in the desktop app") {
		return
	}
	var state openmodel.State
	if !decodeJSON(w, r, &state, false) {
		return
	}
	file, err := s.openModel.open()
	if err == nil {
		err = file.Set(state)
	}
	if err != nil && !errors.Is(err, openmodel.ErrClosed) {
		writeError(w, http.StatusInternalServerError, "open_model_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
