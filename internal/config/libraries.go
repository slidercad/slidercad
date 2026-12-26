package config

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

// Library represents a configured build123d project / model library folder.
//
//ts:export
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
	return cmp.Or(strings.Trim(s, "-"), "library")
}

// NormalizeLibraries cleans paths, drops empty/duplicate paths, assigns sensible display names
// (disambiguating colliding folder basenames when names were auto-derived), and ensures stable
// unique IDs for every library.
func NormalizeLibraries(libs []Library) []Library {
	out := make([]Library, 0, len(libs))
	autoNamed := make(map[string]bool, len(libs)) // by path, which is unique
	seenPaths := make(map[string]struct{}, len(libs))
	for _, lib := range libs {
		lib.Path = ExpandPath(lib.Path)
		if lib.Path == "" {
			continue
		}
		key := fsutil.PathKey(lib.Path)
		if _, dup := seenPaths[key]; dup {
			continue
		}
		seenPaths[key] = struct{}{}

		lib.Name = strings.TrimSpace(lib.Name)
		if lib.Name == "" {
			lib.Name = cmp.Or(folderName(lib.Path), "Library")
			autoNamed[lib.Path] = true
		}
		out = append(out, lib)
	}
	disambiguateNames(out, autoNamed)
	assignIDs(out)
	return out
}

// folderName is the last part of a path, or "" for a root.
func folderName(path string) string {
	base := filepath.Base(path)
	if base == "." || base == string(os.PathSeparator) {
		return ""
	}
	return base
}

// disambiguateNames adds the parent folder to each auto-derived name that another library shares,
// whatever its case (e.g. "code-cad (Documents)").
func disambiguateNames(libs []Library, autoNamed map[string]bool) {
	counts := make(map[string]int, len(libs))
	for _, lib := range libs {
		counts[strings.ToLower(lib.Name)]++
	}
	for i, lib := range libs {
		parent := folderName(filepath.Dir(lib.Path))
		if autoNamed[lib.Path] && counts[strings.ToLower(lib.Name)] > 1 && parent != "" {
			libs[i].Name = fmt.Sprintf("%s (%s)", lib.Name, parent)
		}
	}
}

// assignIDs gives every library a unique ID. It first keeps the valid ones there are, so that renames
// and reorders never churn preset keys, then derives the rest from the library's name.
func assignIDs(libs []Library) {
	used := make(map[string]bool, len(libs))
	for i, lib := range libs {
		libs[i].ID = ""
		if strings.TrimSpace(lib.ID) == "" {
			continue
		}
		if id := slugifyLibraryID(lib.ID); !used[id] {
			libs[i].ID = id
			used[id] = true
		}
	}
	for i := range libs {
		if libs[i].ID != "" {
			continue
		}
		slug := slugifyLibraryID(libs[i].Name)
		if slug == "library" {
			slug = slugifyLibraryID(filepath.Base(libs[i].Path))
		}
		id := slug
		for n := 2; used[id]; n++ {
			id = fmt.Sprintf("%s-%d", slug, n)
		}
		libs[i].ID = id
		used[id] = true
	}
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
