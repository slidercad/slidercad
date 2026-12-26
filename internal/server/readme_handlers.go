package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/readme"
	"github.com/slidercad/slidercad/internal/worker"
)

// readmeImageTypes are the files a README may show, by extension. SVG is
// served with a CSP that stops it running script when opened on its own.
var readmeImageTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
}

const maxReadmeImageBytes = 20 << 20

// modelReadmeDir returns the model's folder as a slash path from its library
// root when that folder is the model's own (<name>/<name>.py, the layout the
// contract recommends) and holds a README.md; otherwise "". A README beside
// several models, or at the library root, describes those, not this one.
func modelReadmeDir(m worker.ModelInfo) string {
	dir := path.Dir(filepath.ToSlash(m.RelPath))
	stem := strings.TrimSuffix(path.Base(filepath.ToSlash(m.RelPath)), ".py")
	if dir == "." || path.Base(dir) != stem || m.Dir == "" {
		return ""
	}
	if !isRegularFile(filepath.Join(m.Dir, readme.FileName)) {
		return ""
	}
	return dir
}

// librariesWithReadme lists the libraries with a README.md at their root.
func librariesWithReadme(libs []config.Library) []string {
	ids := []string{}
	for _, lib := range libs {
		if lib.Path != "" && isRegularFile(filepath.Join(lib.Path, readme.FileName)) {
			ids = append(ids, lib.ID)
		}
	}
	return ids
}

func isRegularFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// libraryFile resolves a slash path from a library's root to a regular file
// inside it, following symlinks only as far as they stay inside the library.
func libraryFile(lib config.Library, rel string) (string, error) {
	clean, ok := readme.ResolveLibraryPath("", rel)
	if !ok || clean == "" || strings.ContainsRune(rel, '\\') {
		return "", errors.New("path is not inside the library")
	}
	root, err := filepath.EvalSymlinks(lib.Path)
	if err != nil {
		return "", err
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(clean)))
	if err != nil {
		return "", err
	}
	if !isPathInside(target, root) {
		return "", errors.New("path is not inside the library")
	}
	if !isRegularFile(target) {
		return "", errors.New("not a file")
	}
	return target, nil
}

// readmeResponse is a README as the page shows it.
//
//ts:export
type readmeResponse struct {
	OK bool `json:"ok"`
	// HTML is rendered and made safe by the server; see internal/readme.
	HTML string `json:"html"`
	// Parameters are the headings under "## Parameters", each naming the parameter it explains.
	Parameters []readme.Heading `json:"parameters"`
}

// handleLibraryReadme renders the README.md in a library folder: ?dir= is its
// slash path from the root, empty for the library's own README.
func (s *Server) handleLibraryReadme(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.cfgStore.Get().FindLibrary(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "unknown_library", "Unknown library")
		return
	}
	dir := strings.Trim(r.URL.Query().Get("dir"), "/")
	file, err := libraryFile(lib, path.Join(dir, readme.FileName))
	if err != nil {
		writeError(w, http.StatusNotFound, "readme_not_found", "No README.md here")
		return
	}
	src, err := readCapped(file, readme.MaxSize)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "readme_unreadable", err.Error())
		return
	}
	page, err := readme.Render(src, readme.Options{
		Dir: dir,
		ImageURL: func(p string) string {
			return fmt.Sprintf("/api/libraries/%s/image?path=%s", url.PathEscape(lib.ID), url.QueryEscape(p))
		},
	})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "readme_unreadable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, readmeResponse{OK: true, HTML: string(page.HTML), Parameters: page.Parameters})
}

// handleLibraryImage serves an image from inside a library, for a README.
func (s *Server) handleLibraryImage(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.cfgStore.Get().FindLibrary(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	rel := r.URL.Query().Get("path")
	contentType, ok := readmeImageTypes[strings.ToLower(path.Ext(rel))]
	if !ok {
		http.NotFound(w, r)
		return
	}
	file, err := libraryFile(lib, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > maxReadmeImageBytes {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// readCapped reads a whole file, refusing one larger than limit.
func readCapped(file string, limit int64) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, readme.ErrTooLarge
	}
	return data, nil
}
