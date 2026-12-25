package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Library represents a configured build123d project / model library folder.
type Library struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	// ReadOnly stops SliderCAD writing into the library: no new models, renames, source default
	// updates or library presets. User-scope presets live in the config folder and still work.
	// Setup sets it on libraries it downloads; the user can clear it.
	ReadOnly bool `json:"read_only,omitempty"`
	// Origin records where SliderCAD downloaded the library from. Only the server
	// sets it, when it installs, adopts or updates the library; it is never taken
	// from a request.
	Origin LibraryOrigin `json:"origin,omitzero"`
}

// LibraryOrigin is the upstream a downloaded library tracks.
type LibraryOrigin struct {
	// Source is "github.com/<owner>/<repo>".
	Source string `json:"source"`
	// Commit is the full SHA the folder was installed or updated at.
	Commit string `json:"commit"`
	// TreeHash is libraries.TreeHash of the folder as installed, used to detect local edits.
	TreeHash string `json:"tree_hash,omitempty"`
}

var nonLibrarySlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugifyLibraryID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonLibrarySlug.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "library"
	}
	return s
}

// NormalizeLibraries cleans paths, drops empty/duplicate paths, assigns sensible display names
// (disambiguating colliding folder basenames when names were auto-derived), and ensures stable
// unique IDs for every library.
func NormalizeLibraries(libs []Library) []Library {
	type pending struct {
		id        string
		name      string
		path      string
		readOnly  bool
		origin    LibraryOrigin
		autoNamed bool
	}

	seenPaths := make(map[string]struct{}, len(libs))
	items := make([]pending, 0, len(libs))
	for _, lib := range libs {
		p := ExpandPath(lib.Path)
		if p == "" {
			continue
		}
		pk := pathDedupeKey(p)
		if _, dup := seenPaths[pk]; dup {
			continue
		}
		seenPaths[pk] = struct{}{}

		name := strings.TrimSpace(lib.Name)
		autoNamed := false
		if name == "" {
			base := filepath.Base(p)
			if base == "" || base == "." || base == string(os.PathSeparator) {
				base = "Library"
			}
			name = base
			autoNamed = true
		}

		items = append(items, pending{
			id:        strings.TrimSpace(lib.ID),
			name:      name,
			path:      p,
			readOnly:  lib.ReadOnly,
			origin:    lib.Origin,
			autoNamed: autoNamed,
		})
	}

	// If multiple libraries share the same case-insensitive name, disambiguate any
	// auto-named entries using their parent directory name (e.g. "code-cad (Documents)").
	nameCounts := make(map[string]int, len(items))
	for _, it := range items {
		nameCounts[strings.ToLower(it.name)]++
	}
	for i := range items {
		if items[i].autoNamed && nameCounts[strings.ToLower(items[i].name)] > 1 {
			parent := filepath.Base(filepath.Dir(items[i].path))
			if parent != "" && parent != "." && parent != string(os.PathSeparator) {
				items[i].name = fmt.Sprintf("%s (%s)", items[i].name, parent)
			}
		}
	}

	usedIDs := make(map[string]struct{}, len(items))
	out := make([]Library, 0, len(items))

	// First reserve existing valid unique IDs so renames/reorders never churn preset keys.
	reserved := make([]string, len(items))
	for i, it := range items {
		if it.id != "" {
			cand := slugifyLibraryID(it.id)
			if _, exists := usedIDs[cand]; !exists {
				usedIDs[cand] = struct{}{}
				reserved[i] = cand
			}
		}
	}

	for i, it := range items {
		id := reserved[i]
		if id == "" {
			baseSlug := slugifyLibraryID(it.name)
			if baseSlug == "library" {
				baseSlug = slugifyLibraryID(filepath.Base(it.path))
			}
			id = baseSlug
			for n := 2; ; n++ {
				if _, exists := usedIDs[id]; !exists {
					break
				}
				id = fmt.Sprintf("%s-%d", baseSlug, n)
			}
			usedIDs[id] = struct{}{}
		}
		out = append(out, Library{
			ID:       id,
			Name:     it.name,
			Path:     it.path,
			ReadOnly: it.readOnly,
			Origin:   it.origin,
		})
	}

	return out
}

// FindLibrary returns the configured library with the given ID, if present.
func (c Config) FindLibrary(id string) (Library, bool) {
	for _, lib := range c.Libraries {
		if lib.ID == id {
			return lib, true
		}
	}
	return Library{}, false
}

// LibraryReadOnly reports whether the library holding modelID (a canonical
// "<library_id>/<rel_local_id>" ID, or a bare library ID) is read-only. An unknown library is not.
func (c Config) LibraryReadOnly(modelID string) (Library, bool) {
	libID, _, _ := strings.Cut(modelID, "/")
	lib, ok := c.FindLibrary(libID)
	return lib, ok && lib.ReadOnly
}

// LibraryRoots returns all configured library root paths in order.
func (c Config) LibraryRoots() []string {
	roots := make([]string, 0, len(c.Libraries))
	for _, lib := range c.Libraries {
		if lib.Path != "" {
			roots = append(roots, lib.Path)
		}
	}
	return roots
}
