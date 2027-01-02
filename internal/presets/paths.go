package presets

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
)

var nonSafeFilenameChar = regexp.MustCompile(`[^a-z0-9_-]+`)

func sanitizeSlugForFilename(raw, fallback string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSafeFilenameChar.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_-")
	if len(s) > 64 {
		s = strings.Trim(s[:64], "_-")
	}
	if s == "" {
		return fallback
	}
	return s
}

// extractModelStem returns the last segment of a model ID, which is its file's name without ".py",
// or "" when that is no file name.
func extractModelStem(modelID string) string {
	s := strings.TrimSpace(modelID)
	s = s[strings.LastIndex(s, "/")+1:]
	if s == "." || s == ".." || strings.ContainsAny(s, `\:`) {
		return ""
	}
	return s
}

// LibraryPresetPath resolves the library-scope preset file path for a model:
// - Canonical directory (<parent>/<stem>.py where dir base == stem): <modelDir>/presets.json
// - Shared-directory standalone script (dir base != stem): <modelDir>/<stem>.presets.json
func LibraryPresetPath(modelID, modelDir string) string {
	if strings.TrimSpace(modelDir) == "" {
		return ""
	}
	return presetPathIn(filepath.Clean(modelDir), extractModelStem(modelID))
}

// LibraryPresetPathForScript resolves the library-scope preset file path directly from a .py file path.
func LibraryPresetPathForScript(pyPath string) string {
	trimmed := strings.TrimSpace(pyPath)
	if trimmed == "" {
		return ""
	}
	clean := filepath.Clean(trimmed)
	file := filepath.Base(clean)
	return presetPathIn(filepath.Dir(clean), strings.TrimSuffix(file, filepath.Ext(file)))
}

// presetPathIn is where the model file <stem>.py in dir keeps its presets.
func presetPathIn(dir, stem string) string {
	if stem != "" && filepath.Base(dir) != stem {
		return filepath.Join(dir, stem+".presets.json")
	}
	return filepath.Join(dir, "presets.json")
}

// UserRoot returns the directory holding every library's user-scope preset files.
func UserRoot() (string, error) {
	cfgDir, err := config.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "presets"), nil
}

// splitModelID separates a canonical model ID into its library slug and library-relative part.
func splitModelID(modelID string) (libID, relLocal string) {
	if l, r, ok := strings.Cut(modelID, "/"); ok {
		return l, r
	}
	return "", modelID
}

// userPresetPath resolves a model's user-scope preset file. It creates nothing: writePresetFile
// makes the directory on demand, so a read never leaves an empty folder behind.
func userPresetPath(modelID string) (string, error) {
	return userPresetPathIn("", modelID)
}

// userPresetPathIn is userPresetPath in another folder than UserRoot, unless root is empty.
func userPresetPathIn(root, modelID string) (string, error) {
	if root == "" {
		var err error
		if root, err = UserRoot(); err != nil {
			return "", err
		}
	}
	libID, relLocal := splitModelID(modelID)
	hash := sha256.Sum256([]byte(modelID))
	return filepath.Join(root, sanitizeSlugForFilename(libID, "_default"),
		fmt.Sprintf("%s--%x.json", sanitizeSlugForFilename(relLocal, "model"), hash[:4])), nil
}
