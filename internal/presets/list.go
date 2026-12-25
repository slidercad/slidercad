package presets

import (
	"log"
	"strings"
)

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
	label, description, tags = m.entry.Label, m.entry.Description, m.entry.Tags
	verification = m.entry.Verification
	if m.layer != nil {
		if m.layer.Label != "" {
			label = m.layer.Label
		}
		if m.layer.Description != "" {
			description = m.layer.Description
		}
		if len(m.layer.Tags) > 0 {
			tags = m.layer.Tags
		}
		verification = m.layer.Verification
	}
	if label == "" {
		label = m.key
	}
	return label, description, NormalizeTags(tags), NormalizeVerification(verification)
}

// mergePresetEntries merges library and user preset entries in file order: library presets
// first in their file order, then user-only presets in theirs. A user entry under a library
// preset's key is that preset's user layer.
func mergePresetEntries(libFile, userFile PresetFile) []mergedEntry {
	byKey := make(map[string]mergedEntry)
	for key, entry := range libFile.Presets.All() {
		if key == "base" {
			continue
		}
		byKey[key] = mergedEntry{key: key, source: "library", entry: entry}
	}
	for key, entry := range userFile.Presets.All() {
		if key == "base" {
			continue
		}
		if m, ok := byKey[key]; ok {
			m.layer = &entry
			byKey[key] = m
			continue
		}
		byKey[key] = mergedEntry{key: key, source: "user", entry: entry}
	}

	out := make([]mergedEntry, 0, len(byKey))
	seen := make(map[string]struct{}, len(byKey))
	for _, file := range []PresetFile{libFile, userFile} {
		for key := range file.Presets.All() {
			m, ok := byKey[key]
			if !ok {
				continue
			}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, m)
		}
	}
	return out
}

func baseDisplayFields(base *BaseSection) (label, description string, tags []string, verification *Verification, hasCustomMeta bool) {
	label = defaultBaseLabel
	if base == nil {
		return label, "", nil, nil, false
	}
	l := strings.TrimSpace(base.Label)
	d := strings.TrimSpace(base.Description)
	tags = NormalizeTags(base.Tags)
	verification = NormalizeVerification(base.Verification)
	hasCustomMeta = l != "" || d != "" || len(tags) > 0
	if l != "" {
		label = l
	}
	return label, d, tags, verification, hasCustomMeta
}

func buildPresetList(libFile, userFile PresetFile, defaults map[string]any, baseMeta *BaseMeta) []Preset {
	baseLabel, baseDesc, baseTags, baseVerification, _ := baseDisplayFields(libFile.Base)

	merged := mergePresetEntries(libFile, userFile)

	result := make([]Preset, 0, len(merged)+1)
	if baseMeta == nil || !baseMeta.NoBase {
		base := Preset{
			Key:          "base",
			Label:        baseLabel,
			Description:  baseDesc,
			Source:       "base",
			Tags:         baseTags,
			Verification: baseVerification,
			Params:       map[string]any{},
		}
		if ub := userFile.Base; ub.hasLayer() {
			layer := userLayer(ub.ComponentPresets, ub.Params, defaults)
			if len(layer.ComponentPresets) > 0 || len(layer.Params) > 0 {
				base.UserLayer = layer
				base.Verification = NormalizeVerification(ub.Verification)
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
		}
		if m.layer != nil {
			layer := userLayer(m.layer.ComponentPresets, m.layer.Params, defaults)
			if len(layer.ComponentPresets) > 0 || len(layer.Params) > 0 {
				preset.UserLayer = layer
			} else {
				preset.Verification = NormalizeVerification(m.entry.Verification)
			}
		}
		result = append(result, preset)
	}
	return result
}

func userLayer(componentPresets map[string]string, params, defaults map[string]any) *Layer {
	return &Layer{
		ComponentPresets: normalizeComponentPresets(componentPresets),
		Params:           FilterParams(params, defaults),
	}
}

func summarizeFiles(libFile, userFile PresetFile, noBase bool) ModelSummary {
	libTags := NormalizeTags(libFile.Tags)
	userTags := NormalizeTags(userFile.Tags)
	var combined []string
	if len(libTags) > 0 || len(userTags) > 0 {
		raw := make([]string, 0, len(libTags)+len(userTags))
		raw = append(raw, libTags...)
		raw = append(raw, userTags...)
		combined = NormalizeTags(raw)
	}
	merged := mergePresetEntries(libFile, userFile)
	baseLabel, baseDesc, baseTags, _, hasBaseMeta := baseDisplayFields(libFile.Base)
	includeBase := !noBase && (len(merged) > 0 || hasBaseMeta || userFile.Base.hasLayer())

	var summaries []PresetSummary
	if includeBase || len(merged) > 0 {
		capLen := len(merged)
		if includeBase {
			capLen++
		}
		summaries = make([]PresetSummary, 0, capLen)
		if includeBase {
			summaries = append(summaries, PresetSummary{
				Key:         "base",
				Label:       baseLabel,
				Description: baseDesc,
				Source:      "base",
				Tags:        baseTags,
				UserLayer:   userFile.Base.hasLayer(),
			})
		}
		for _, m := range merged {
			label, description, tags, _ := m.display()
			summaries = append(summaries, PresetSummary{
				Key:         m.key,
				Label:       label,
				Description: description,
				Source:      m.source,
				Tags:        tags,
				UserLayer:   m.layer != nil,
			})
		}
	}
	return ModelSummary{
		Tags:        combined,
		LibraryTags: libTags,
		UserTags:    userTags,
		Presets:     summaries,
		Preferred:   preferredOf(libFile, userFile),
	}
}

// LoadModelSummary reads a model's library and user preset files and returns its
// normalized tags and lightweight preset summaries. Missing or malformed preset files
// are ignored without logging.
func LoadModelSummary(modelID, modelDir string, noBase bool) ModelSummary {
	storeMu.Lock()
	defer storeMu.Unlock()

	var libFile PresetFile
	if libPath := LibraryPresetPath(modelID, modelDir); libPath != "" {
		if f, err := readPresetFile(libPath); err == nil {
			libFile = f
		}
	}

	var userFile PresetFile
	if upath, err := userPresetPath(modelID); err == nil {
		if f, rerr := readPresetFile(upath); rerr == nil {
			userFile = f
		}
	}

	return summarizeFiles(libFile, userFile, noBase)
}

// ListStrict returns the synthesized base preset followed by library and user presets,
// returning an explicit error if either preset file is malformed or has an unsupported schema version.
func ListStrict(modelID, modelDir string, defaults map[string]any, baseMeta *BaseMeta) ([]Preset, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	var libFile PresetFile
	if libPath := LibraryPresetPath(modelID, modelDir); libPath != "" {
		f, err := readPresetFile(libPath)
		if err != nil {
			return nil, err
		}
		libFile = f
	}

	var userFile PresetFile
	if upath, err := userPresetPath(modelID); err == nil {
		f, rerr := readPresetFile(upath)
		if rerr != nil {
			return nil, rerr
		}
		userFile = f
	}

	return buildPresetList(libFile, userFile, defaults, baseMeta), nil
}

// List returns the synthesized base preset followed by library and user presets.
// If a preset file is malformed, List logs the error and falls back to any valid scope
// without touching files on disk.
func List(modelID, modelDir string, defaults map[string]any, baseMeta *BaseMeta) []Preset {
	storeMu.Lock()
	defer storeMu.Unlock()

	var libFile PresetFile
	if libPath := LibraryPresetPath(modelID, modelDir); libPath != "" {
		f, err := readPresetFile(libPath)
		if err != nil {
			log.Printf("presets.List(%q): %v", modelID, err)
		} else {
			libFile = f
		}
	}

	var userFile PresetFile
	if upath, err := userPresetPath(modelID); err == nil {
		f, rerr := readPresetFile(upath)
		if rerr != nil {
			log.Printf("presets.List(%q): %v", modelID, rerr)
		} else {
			userFile = f
		}
	}

	return buildPresetList(libFile, userFile, defaults, baseMeta)
}
