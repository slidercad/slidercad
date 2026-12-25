package presets

import (
	"log"
	"strings"
)

// repointPinsLocked moves Preferred pins naming oldKey to newKey after a rename in scope. A pin
// may name a preset in the other scope, so the user's pin follows a library-scope rename. The
// library file's pin is the library author's: only a library-scope rename moves it, so a
// user-scope operation never writes into the library.
func repointPinsLocked(modelID, modelDir, scope, oldKey, newKey string) {
	oldKey = strings.TrimSpace(oldKey)
	newKey = strings.TrimSpace(newKey)
	if oldKey == "" || oldKey == newKey {
		return
	}

	if scope == "library" {
		if libPath := LibraryPresetPath(modelID, modelDir); libPath != "" {
			if file, err := readPresetFile(libPath); err == nil && strings.TrimSpace(file.Preferred) == oldKey {
				file.Preferred = newKey
				if werr := writePresetFile(libPath, file); werr != nil {
					log.Printf("presets: repointing pin in %s: %v", libPath, werr)
				}
			}
		}
	}

	userPath, err := userPresetPath(modelID)
	if err != nil {
		return
	}
	file, err := readPresetFile(userPath)
	if err != nil || strings.TrimSpace(file.Preferred) != oldKey {
		return
	}
	file.Preferred = newKey
	file.Model = strings.TrimSpace(modelID)
	if werr := writePresetFile(userPath, file); werr != nil {
		log.Printf("presets: repointing pin in %s: %v", userPath, werr)
	}
}

// prunePinsLocked clears any Preferred pin that no longer names an existing preset in either
// scope, so deleting or renaming a preset cannot leave a model pinned to something gone.
// A pin is kept when the key still exists in the opposite scope, since pins cross scopes.
// The library file's pin is only cleared by a library-scope change (see repointPinsLocked).
func prunePinsLocked(modelID, modelDir, scope string) {
	libPath := LibraryPresetPath(modelID, modelDir)
	userPath, userPathErr := userPresetPath(modelID)

	var libFile, userFile PresetFile
	libOK, userOK := false, false
	if libPath != "" {
		if f, err := readPresetFile(libPath); err == nil {
			libFile, libOK = f, true
		}
	}
	if userPathErr == nil {
		if f, err := readPresetFile(userPath); err == nil {
			userFile, userOK = f, true
		}
	}

	keyExists := func(key string) bool {
		if key == "" || key == "base" {
			return true
		}
		if libOK {
			if libFile.Presets.Has(key) {
				return true
			}
		}
		if userOK {
			if userFile.Presets.Has(key) {
				return true
			}
		}
		return false
	}

	if scope == "library" && libOK && !keyExists(strings.TrimSpace(libFile.Preferred)) {
		libFile.Preferred = ""
		if err := writePresetFile(libPath, libFile); err != nil {
			log.Printf("presets: clearing stale pin in %s: %v", libPath, err)
		}
	}
	if userOK && !keyExists(strings.TrimSpace(userFile.Preferred)) {
		userFile.Preferred = ""
		userFile.Model = strings.TrimSpace(modelID)
		if err := writePresetFile(userPath, userFile); err != nil {
			log.Printf("presets: clearing stale pin in %s: %v", userPath, err)
		}
	}
}

// PreferredKey returns the key of the preset this model opens with. A user-scope pin wins
// over a library-scope one (including an explicit "base" pin overriding a library preference
// back to base); an empty result means the model's canonical code defaults.
func PreferredKey(modelID, modelDir string) string {
	storeMu.Lock()
	defer storeMu.Unlock()

	var libFile, userFile PresetFile
	if userPath, err := userPresetPath(modelID); err == nil {
		if f, rerr := readPresetFile(userPath); rerr == nil {
			userFile = f
		}
	}
	if libPath := LibraryPresetPath(modelID, modelDir); libPath != "" {
		if f, rerr := readPresetFile(libPath); rerr == nil {
			libFile = f
		}
	}
	return preferredOf(libFile, userFile)
}

// preferredOf applies PreferredKey's rule to preset files already read.
func preferredOf(libFile, userFile PresetFile) string {
	if k := strings.TrimSpace(userFile.Preferred); k != "" {
		if k == "base" {
			return ""
		}
		return k
	}
	if k := strings.TrimSpace(libFile.Preferred); k != "" && k != "base" {
		return k
	}
	return ""
}

// SetUserPreferred pins the preferred preset in user scope, or resets it to the base
// defaults when key is empty or "base". When the library's own preset file pins a different
// preferred preset, resetting to base records "base" in user scope so the library pin stays overridden;
// otherwise the user pin is cleared. Library-scope pins are authored by a library and are only
// ever read, never written here.
func SetUserPreferred(modelID, modelDir, key string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	path, err := userPresetPath(modelID)
	if err != nil {
		return err
	}
	file, err := readPresetFile(path)
	if err != nil {
		return err
	}
	k := strings.TrimSpace(key)
	if k == "" || k == "base" {
		k = ""
		if libPath := LibraryPresetPath(modelID, modelDir); libPath != "" {
			if libFile, rerr := readPresetFile(libPath); rerr == nil {
				if pk := strings.TrimSpace(libFile.Preferred); pk != "" && pk != "base" {
					k = "base"
				}
			}
		}
	}
	file.Preferred = k
	file.Model = strings.TrimSpace(modelID)
	return writePresetFile(path, file)
}
