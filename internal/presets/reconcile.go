package presets

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// MoveUserPresets migrates a model's user-scope preset file when its canonical model ID changes.
func MoveUserPresets(oldModelID, newModelID string) error {
	oldID := strings.TrimSpace(oldModelID)
	newID := strings.TrimSpace(newModelID)
	if oldID == "" || newID == "" || oldID == newID {
		return nil
	}
	oldPath, err := userPresetPath(oldID)
	if err != nil {
		return err
	}
	if _, err := os.Stat(oldPath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	newPath, err := userPresetPath(newID)
	if err != nil {
		return err
	}
	if _, err := os.Stat(newPath); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
		return err
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		return err
	}
	// Keep provenance in step with the move, so a later reconciliation pass does not see
	// this file as stranded by a model ID that no longer exists.
	file, err := readPresetFile(newPath)
	if err != nil {
		return nil
	}
	if strings.TrimSpace(file.Model) == newID {
		return nil
	}
	file.Model = newID
	return writePresetFile(newPath, file)
}

// ReconcileResult reports what a reconciliation pass changed.
type ReconcileResult struct {
	// Adopted maps a model's current ID to the ID its preset file previously recorded.
	Adopted map[string]string
	// Ambiguous lists recorded IDs that matched more than one candidate and were left alone.
	Ambiguous []string
}

// ReconcileUserPresets re-attaches user-scope preset files whose model has moved on disk.
// A file is orphaned when the model ID it records is no longer discovered; it is adopted by a
// discovered model in the same library with the same file stem and no user presets of its own.
// Only an unambiguous match is adopted, and no file holding presets is ever deleted: a stranded
// file is recoverable, so the pass errs towards leaving it in place.
func ReconcileUserPresets(knownModelIDs []string) (ReconcileResult, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	res := ReconcileResult{Adopted: map[string]string{}}

	root, err := UserRoot()
	if err != nil {
		return res, err
	}
	libDirs, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return res, nil
		}
		return res, fmt.Errorf("read user preset root %s: %w", root, err)
	}

	known := make(map[string]struct{}, len(knownModelIDs))
	for _, id := range knownModelIDs {
		if t := strings.TrimSpace(id); t != "" {
			known[t] = struct{}{}
		}
	}

	type orphan struct {
		path    string
		modelID string
	}
	var orphans []orphan
	for _, libDir := range libDirs {
		if !libDir.IsDir() {
			continue
		}
		dir := filepath.Join(root, libDir.Name())
		files, ferr := os.ReadDir(dir)
		if ferr != nil {
			log.Printf("presets: skipping %s: %v", dir, ferr)
			continue
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
				continue
			}
			path := filepath.Join(dir, f.Name())
			file, rerr := readPresetFile(path)
			if rerr != nil {
				continue
			}
			recorded := strings.TrimSpace(file.Model)
			if recorded == "" {
				// Written before provenance was recorded; there is nothing to match on.
				continue
			}
			if _, stillKnown := known[recorded]; stillKnown {
				continue
			}
			if file.Base == nil && file.Presets.Len() == 0 && strings.TrimSpace(file.Preferred) == "" && len(file.Tags) == 0 {
				continue
			}
			orphans = append(orphans, orphan{path: path, modelID: recorded})
		}
	}
	if len(orphans) == 0 {
		return res, nil
	}

	// Only discovered models that hold no user presets of their own can adopt an orphan.
	type candidate struct {
		id   string
		lib  string
		stem string
	}
	var candidates []candidate
	for _, id := range knownModelIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		path, perr := userPresetPath(id)
		if perr != nil {
			continue
		}
		if _, serr := os.Stat(path); serr == nil {
			continue
		}
		lib, _ := splitModelID(id)
		candidates = append(candidates, candidate{id: id, lib: lib, stem: extractModelStem(id)})
	}

	claimed := make(map[string]struct{})
	for _, o := range orphans {
		orphanLib, _ := splitModelID(o.modelID)
		orphanStem := extractModelStem(o.modelID)
		if orphanStem == "" {
			continue
		}
		var matches []string
		for _, c := range candidates {
			if c.lib != orphanLib || c.stem != orphanStem {
				continue
			}
			if _, taken := claimed[c.id]; taken {
				continue
			}
			matches = append(matches, c.id)
		}
		if len(matches) > 1 {
			res.Ambiguous = append(res.Ambiguous, o.modelID)
			continue
		}
		if len(matches) == 0 {
			continue
		}

		newID := matches[0]
		newPath, perr := userPresetPath(newID)
		if perr != nil {
			continue
		}
		file, rerr := readPresetFile(o.path)
		if rerr != nil {
			continue
		}
		file.Model = newID
		if err := writePresetFile(newPath, file); err != nil {
			log.Printf("presets: adopting %s as %s: %v", o.path, newID, err)
			continue
		}
		if rmErr := os.Remove(o.path); rmErr != nil && !os.IsNotExist(rmErr) {
			// The adopted copy is already in place, so leaving the original costs nothing.
			log.Printf("presets: could not remove adopted file %s: %v", o.path, rmErr)
		}
		claimed[newID] = struct{}{}
		res.Adopted[newID] = o.modelID
	}
	return res, nil
}
