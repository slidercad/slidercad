package presets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

// scopedFile is a model's preset file, in the library or in the user's own folder, read to be changed.
type scopedFile struct {
	PresetFile
	path string
	// owner is the model ID that save records in a user-scope file (see PresetFile.Model).
	owner string
}

// openScope reads the model's preset file in scope: "library", or the user's own for any other.
func openScope(modelID, modelDir, scope string) (*scopedFile, error) {
	if scope == "library" {
		return openLibraryFile(modelID, modelDir)
	}
	return openUserFile(modelID)
}

func openLibraryFile(modelID, modelDir string) (*scopedFile, error) {
	path := LibraryPresetPath(modelID, modelDir)
	if path == "" {
		return nil, errors.New("the model's folder is unavailable")
	}
	file, err := readPresetFile(path)
	if err != nil {
		return nil, err
	}
	return &scopedFile{PresetFile: file, path: path}, nil
}

func openUserFile(modelID string) (*scopedFile, error) {
	path, err := userPresetPath(modelID)
	if err != nil {
		return nil, err
	}
	file, err := readPresetFile(path)
	if err != nil {
		return nil, err
	}
	return &scopedFile{PresetFile: file, path: path, owner: strings.TrimSpace(modelID)}, nil
}

func (f *scopedFile) save() error {
	if f.owner != "" {
		f.Model = f.owner
	}
	f.DeletedAt = ""
	return writePresetFile(f.path, f.PresetFile)
}

// readLibraryFile reads a model's library-scope preset file. It is empty when there is none or when
// it cannot be read, so a caller that can do without it may ignore the error.
func readLibraryFile(modelID, modelDir string) (PresetFile, error) {
	path := LibraryPresetPath(modelID, modelDir)
	if path == "" {
		return PresetFile{}, nil
	}
	return readPresetFile(path)
}

// readUserFile is readLibraryFile for the user-scope file.
func readUserFile(modelID string) (PresetFile, error) {
	path, err := userPresetPath(modelID)
	if err != nil {
		return PresetFile{}, nil
	}
	return readPresetFile(path)
}

func readPresetFile(path string) (PresetFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return PresetFile{}, nil
		}
		return PresetFile{}, err
	}
	return parsePresetFile(path, raw)
}

func parsePresetFile(path string, raw []byte) (PresetFile, error) {
	raw = bytes.TrimPrefix(raw, []byte("\ufeff")) // some editors on Windows write one
	if len(bytes.TrimSpace(raw)) == 0 {
		return PresetFile{}, fmt.Errorf("preset file %s is empty", path)
	}
	var rawObj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawObj); err != nil {
		return PresetFile{}, fmt.Errorf("invalid presets JSON in %s: %w", path, err)
	}
	if rawObj == nil {
		return PresetFile{}, fmt.Errorf("presets file %s must contain a JSON object", path)
	}

	var file PresetFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return PresetFile{}, fmt.Errorf("invalid presets JSON in %s: %w", path, err)
	}
	return file, nil
}

// writePresetFile writes file to path, or removes the file there when nothing is left to keep.
func writePresetFile(path string, file PresetFile) error {
	if file.Base != nil {
		file.Base.Label = strings.TrimSpace(file.Base.Label)
		file.Base.Description = strings.TrimSpace(file.Base.Description)
		file.Base.Tags = NormalizeTags(file.Base.Tags)
		file.Base.Verification = NormalizeVerification(file.Base.Verification)
		if file.Base.isEmpty() {
			file.Base = nil
		}
	}
	file.Presets.Delete("base")

	file.Preferred = strings.TrimSpace(file.Preferred)
	file.Tags = NormalizeTags(file.Tags)

	if file.isEmpty() {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, append(data, '\n'), 0o644)
}
