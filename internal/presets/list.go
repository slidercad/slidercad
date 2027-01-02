package presets

import (
	"cmp"
	"log"
	"slices"
	"strings"
)

// mergedEntry is one preset as the library and user files together give it.
type mergedEntry struct {
	key    string
	source string
	entry  PresetEntry
	// layer is the user's entry under a library preset's key: their changes to it.
	layer *PresetEntry
}

// display gives the name, description, tags and verification a merged preset shows. A user
// layer may rename or retag its library preset; its verification is its own, because the
// library's describes values the layer has changed.
func (m mergedEntry) display() (label, description string, tags []string, verification *Verification) {
	label, description = strings.TrimSpace(m.entry.Label), strings.TrimSpace(m.entry.Description)
	tags = NormalizeTags(m.entry.Tags)
	verification = m.entry.Verification
	if m.layer != nil {
		label = cmp.Or(strings.TrimSpace(m.layer.Label), label)
		description = cmp.Or(strings.TrimSpace(m.layer.Description), description)
		if own := NormalizeTags(m.layer.Tags); len(own) > 0 {
			tags = own
		}
		verification = m.layer.Verification
	}
	return cmp.Or(label, m.key), description, tags, NormalizeVerification(verification)
}

// mergePresetEntries merges library and user preset entries in file order: library presets
// first in their file order, then user-only presets in theirs. A user entry under a library
// preset's key is that preset's user layer.
func mergePresetEntries(libFile, userFile PresetFile) []mergedEntry {
	var merged []mergedEntry
	for key, entry := range libFile.Presets.All() {
		if key == "base" {
			continue
		}
		m := mergedEntry{key: key, source: "library", entry: entry}
		if layer, ok := userFile.Presets.Get(key); ok {
			m.layer = &layer
		}
		merged = append(merged, m)
	}
	for key, entry := range userFile.Presets.All() {
		if key == "base" || libFile.Presets.Has(key) {
			continue
		}
		merged = append(merged, mergedEntry{key: key, source: "user", entry: entry})
	}
	return merged
}

// libraryBase is the base preset as the library file describes it. Its values live in the model's code.
func libraryBase(libFile PresetFile) Preset {
	preset := Preset{Key: "base", Label: defaultBaseLabel, Source: "base", Params: map[string]any{}}
	if base := libFile.Base; base != nil {
		preset.Label = cmp.Or(strings.TrimSpace(base.Label), defaultBaseLabel)
		preset.Description = strings.TrimSpace(base.Description)
		preset.Tags = NormalizeTags(base.Tags)
		preset.Verification = NormalizeVerification(base.Verification)
		preset.Links = normalizeLinks(base.Links)
	}
	return preset
}

func buildPresetList(libFile, userFile PresetFile, defaults map[string]any, noBase bool) []Preset {
	merged := mergePresetEntries(libFile, userFile)
	result := make([]Preset, 0, len(merged)+1)
	if !noBase {
		base := libraryBase(libFile)
		if changes := userFile.Base; changes != nil {
			base.userVerification = NormalizeVerification(changes.Verification)
			base.UserLayer = userLayer(changes.ComponentPresets, changes.Params, changes.Links, defaults)
			if base.UserLayer != nil {
				base.Verification = base.userVerification
			}
		}
		result = append(result, base)
	}
	for _, m := range merged {
		label, description, tags, verification := m.display()
		preset := Preset{
			Key:              m.key,
			Label:            label,
			Description:      description,
			Source:           m.source,
			Tags:             tags,
			Verification:     verification,
			ComponentPresets: normalizeComponentPresets(m.entry.ComponentPresets),
			Params:           FilterParams(m.entry.Params, defaults),
			Links:            normalizeLinks(m.entry.Links),
		}
		if m.layer != nil {
			preset.userVerification = NormalizeVerification(m.layer.Verification)
			preset.UserLayer = userLayer(m.layer.ComponentPresets, m.layer.Params, m.layer.Links, defaults)
			if preset.UserLayer == nil {
				preset.Verification = NormalizeVerification(m.entry.Verification)
			}
		}
		result = append(result, preset)
	}
	return result
}

// userLayer is the user's changes to a preset, or nil when none of them is to a field the model
// still has.
func userLayer(componentPresets map[string]string, params map[string]any, links map[string]string, defaults map[string]any) *Layer {
	layer := &Layer{
		ComponentPresets: normalizeComponentPresets(componentPresets),
		Params:           FilterParams(params, defaults),
		Links:            normalizeLinks(links),
	}
	if len(layer.ComponentPresets) == 0 && len(layer.Params) == 0 && len(layer.Links) == 0 {
		return nil
	}
	return layer
}

// The model list has no schema. A direct number, link or component pick
// still tells us which of the model's own Base links have been cleared.
func hidesLink(above *PresetEntry, path string) bool {
	if above == nil {
		return false
	}
	if above.Links[path] != "" {
		return true
	}
	params, prefix := above.Params, ""
	for _, part := range strings.Split(path, ".") {
		prefix += part
		if above.ComponentPresets[prefix] != "" {
			return true
		}
		prefix += "."
		value, ok := params[part]
		params, _ = value.(map[string]any)
		if ok && params == nil {
			return true
		}
	}
	return false
}

func summaryOverrides(base map[string]string, entry, layer *PresetEntry, overrides map[string]bool) map[string]string {
	if len(overrides) == 0 {
		return nil
	}
	links := map[string]string{}
	for path, name := range base {
		if overrides[name] && !hidesLink(entry, path) && !hidesLink(layer, path) {
			links[path] = name
		}
	}
	if entry != nil {
		for path, name := range entry.Links {
			if overrides[name] && !hidesLink(layer, path) {
				links[path] = name
			}
		}
	}
	return links
}

// summarizeFiles lists the base preset only when there is something to tell about it or to choose
// it over.
func summarizeFiles(libFile, userFile PresetFile, noBase bool, overrides map[string]bool) ModelSummary {
	merged := mergePresetEntries(libFile, userFile)
	base := libraryBase(libFile)
	baseChanged := userFile.Base.hasLayer()
	baseOverrides := summaryOverrides(base.Links, nil, (*PresetEntry)(userFile.Base), overrides)

	var summaries []PresetSummary
	if !noBase && (len(merged) > 0 || libFile.Base.isDescribed() || baseChanged || len(baseOverrides) > 0) {
		summaries = append(summaries, PresetSummary{
			Key:               base.Key,
			Label:             base.Label,
			Description:       base.Description,
			Source:            base.Source,
			Tags:              base.Tags,
			UserLayer:         baseChanged,
			VariableOverrides: baseOverrides,
		})
	}
	for _, m := range merged {
		label, description, tags, _ := m.display()
		changed := m.layer != nil && (len(m.layer.Params) > 0 || len(m.layer.ComponentPresets) > 0 || len(m.layer.Links) > 0)
		var linked map[string]string
		if m.source == "library" {
			linked = summaryOverrides(base.Links, &m.entry, m.layer, overrides)
		}
		summaries = append(summaries, PresetSummary{
			Key:               m.key,
			Label:             label,
			Description:       description,
			Source:            m.source,
			Tags:              tags,
			UserLayer:         changed,
			VariableOverrides: linked,
		})
	}

	libTags, userTags := NormalizeTags(libFile.Tags), NormalizeTags(userFile.Tags)
	return ModelSummary{
		Tags:        NormalizeTags(slices.Concat(libTags, userTags)),
		LibraryTags: libTags,
		UserTags:    userTags,
		Presets:     summaries,
		Preferred:   preferredOf(libFile, userFile),
	}
}

// LoadModelSummary reads a model's library and user preset files and returns its
// normalized tags and lightweight preset summaries. Missing or malformed preset files
// are ignored without logging.
func LoadModelSummary(modelID, modelDir string, noBase bool, overrides map[string]bool) ModelSummary {
	storeMu.Lock()
	defer storeMu.Unlock()
	return loadModelSummaryLocked(modelID, modelDir, noBase, overrides)
}

func loadModelSummaryLocked(modelID, modelDir string, noBase bool, overrides map[string]bool) ModelSummary {
	libFile, _ := readLibraryFile(modelID, modelDir)
	userFile, _ := readUserFile(modelID)
	return summarizeFiles(libFile, userFile, noBase, overrides)
}

// HasUserPresets reports whether the user has saved presets of their own for a model.
func HasUserPresets(modelID string) bool {
	storeMu.Lock()
	defer storeMu.Unlock()
	file, err := readUserFile(modelID)
	// A file that cannot be read may well hold some.
	return err != nil || file.Presets.Len() > 0
}

// ListStrict returns the synthesized base preset followed by library and user presets,
// or an error if either preset file is malformed. noBase leaves out the base preset, which a
// spec does not have: all its values live in its presets.
func ListStrict(modelID, modelDir string, defaults map[string]any, noBase bool) ([]Preset, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	libFile, err := readLibraryFile(modelID, modelDir)
	if err != nil {
		return nil, err
	}
	userFile, err := readUserFile(modelID)
	if err != nil {
		return nil, err
	}
	return buildPresetList(libFile, userFile, defaults, noBase), nil
}

// ListLibraryStrict returns the synthesized base preset followed by library presets,
// or an error if the library preset file is malformed. It never reads the user preset file.
func ListLibraryStrict(modelID, modelDir string, defaults map[string]any, noBase bool) ([]Preset, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	libFile, err := readLibraryFile(modelID, modelDir)
	if err != nil {
		return nil, err
	}
	return buildPresetList(libFile, PresetFile{}, defaults, noBase), nil
}

// List is ListStrict for a caller that can do with part of the list: a malformed preset file is
// logged and left out, and never touched on disk.
func List(modelID, modelDir string, defaults map[string]any, noBase bool) []Preset {
	storeMu.Lock()
	defer storeMu.Unlock()

	libFile, err := readLibraryFile(modelID, modelDir)
	if err != nil {
		log.Printf("presets.List(%q): %v", modelID, err)
	}
	userFile, err := readUserFile(modelID)
	if err != nil {
		log.Printf("presets.List(%q): %v", modelID, err)
	}
	return buildPresetList(libFile, userFile, defaults, noBase)
}
