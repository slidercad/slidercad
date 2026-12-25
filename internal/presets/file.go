package presets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

func readPresetFile(path string) (PresetFile, error) {
	var empty PresetFile
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return empty, nil
		}
		return PresetFile{}, err
	}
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

	// A recorded model ID is provenance for the data in the file, so it never keeps an
	// otherwise-empty file alive. A pin or model tags on their own do: a pin may name a
	// preset in the opposite scope, and tags may be set on a model with no presets.
	if file.Base == nil && file.Presets.Len() == 0 && file.Preferred == "" && len(file.Tags) == 0 {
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
