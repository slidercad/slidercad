package presets

import (
	"cmp"
	"log"
	"strings"
)

// repointPinsLocked moves Preferred pins naming oldKey to newKey after a rename in scope.
func repointPinsLocked(modelID, modelDir, scope, oldKey, newKey string) {
	changePinsLocked(modelID, modelDir, scope, "repointing pin", func(pin string) string {
		if pin == oldKey {
			return newKey
		}
		return pin
	})
}

// prunePinsLocked clears any Preferred pin that no longer names an existing preset in either
// scope, so deleting or renaming a preset cannot leave a model pinned to something gone.
func prunePinsLocked(modelID, modelDir, scope string) {
	libFile, _ := readLibraryFile(modelID, modelDir)
	userFile, _ := readUserFile(modelID)
	changePinsLocked(modelID, modelDir, scope, "clearing stale pin", func(pin string) string {
		if pin == "base" || libFile.Presets.Has(pin) || userFile.Presets.Has(pin) {
			return pin
		}
		return ""
	})
}

// changePinsLocked passes the pins a change in scope may touch through change, and saves those that
// come back different. A pin may name a preset in the other scope, so the user's pin follows a
// library-scope change. The library file's pin is the library author's: only a library-scope change
// moves it, so a user-scope operation never writes into the library. A file that cannot be read or
// written keeps its pin.
func changePinsLocked(modelID, modelDir, scope, action string, change func(pin string) string) {
	scopes := []string{"user"}
	if scope == "library" {
		scopes = []string{"library", "user"}
	}
	for _, pinScope := range scopes {
		file, err := openScope(modelID, modelDir, pinScope)
		if err != nil {
			continue
		}
		pin := strings.TrimSpace(file.Preferred)
		changed := change(pin)
		if changed == pin {
			continue
		}
		file.Preferred = changed
		if err := file.save(); err != nil {
			log.Printf("presets: %s in %s: %v", action, file.path, err)
		}
	}
}

// PreferredKey returns the key of the preset this model opens with. A user-scope pin wins
// over a library-scope one (including an explicit "base" pin overriding a library preference
// back to base); an empty result means the model's canonical code defaults.
func PreferredKey(modelID, modelDir string) string {
	storeMu.Lock()
	defer storeMu.Unlock()

	libFile, _ := readLibraryFile(modelID, modelDir)
	userFile, _ := readUserFile(modelID)
	return preferredOf(libFile, userFile)
}

// preferredOf applies PreferredKey's rule to preset files already read.
func preferredOf(libFile, userFile PresetFile) string {
	pin := cmp.Or(strings.TrimSpace(userFile.Preferred), strings.TrimSpace(libFile.Preferred))
	if pin == "base" {
		return ""
	}
	return pin
}

// SetUserPreferred pins the preferred preset in user scope, or resets it to the base
// defaults when key is empty or "base". When the library's own preset file pins a different
// preferred preset, resetting to base records "base" in user scope so the library pin stays overridden;
// otherwise the user pin is cleared. Library-scope pins are authored by a library and are only
// ever read, never written here.
func SetUserPreferred(modelID, modelDir, key string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	file, err := openUserFile(modelID)
	if err != nil {
		return err
	}
	pin := strings.TrimSpace(key)
	if pin == "" || pin == "base" {
		pin = ""
		libFile, _ := readLibraryFile(modelID, modelDir)
		if preferredOf(libFile, PresetFile{}) != "" {
			pin = "base"
		}
	}
	file.Preferred = pin
	return file.save()
}
