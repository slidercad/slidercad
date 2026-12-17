package presets

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
)

var storeMu sync.Mutex

// VerificationStatus describes the print-testing state of a preset.
type VerificationStatus string

const (
	StatusUnverified VerificationStatus = "unverified"
	StatusUnusable   VerificationStatus = "unusable"
	StatusUsable     VerificationStatus = "usable"
	StatusVerified   VerificationStatus = "verified"
)

// Verification tracks physical print-testing status and free-text notes for a preset.
type Verification struct {
	Status VerificationStatus `json:"status"`
	Note   string             `json:"note,omitempty"`
}

// ParseVerificationStatus validates a raw status string. Empty string maps to StatusUnverified.
func ParseVerificationStatus(raw string) (VerificationStatus, error) {
	switch VerificationStatus(strings.ToLower(strings.TrimSpace(raw))) {
	case "", StatusUnverified:
		return StatusUnverified, nil
	case StatusUnusable:
		return StatusUnusable, nil
	case StatusUsable:
		return StatusUsable, nil
	case StatusVerified:
		return StatusVerified, nil
	default:
		return "", errors.New("invalid verification status (must be unverified, unusable, usable, or verified)")
	}
}

// NormalizeVerification trims fields and returns nil when unverified with no note
// so empty verification metadata is omitted cleanly from JSON.
func NormalizeVerification(v *Verification) *Verification {
	if v == nil {
		return nil
	}
	status, err := ParseVerificationStatus(string(v.Status))
	if err != nil {
		status = StatusUnverified
	}
	note := strings.TrimSpace(v.Note)
	if status == StatusUnverified && note == "" {
		return nil
	}
	return &Verification{
		Status: status,
		Note:   note,
	}
}

const defaultBaseLabel = "Base"

// BaseSection holds metadata-only overrides for the canonical base preset.
type BaseSection struct {
	Label        string        `json:"label,omitempty"`
	Description  string        `json:"description,omitempty"`
	Tags         []string      `json:"tags,omitempty"`
	Verification *Verification `json:"verification,omitempty"`
}

func (b *BaseSection) isEmpty() bool {
	return b == nil || (b.Label == "" && b.Description == "" && len(b.Tags) == 0 && b.Verification == nil)
}

// PresetEntry is the JSON schema stored for each named preset inside presets.json.
type PresetEntry struct {
	Label            string            `json:"label,omitempty"`
	Description      string            `json:"description,omitempty"`
	Tags             []string          `json:"tags,omitempty"`
	Verification     *Verification     `json:"verification,omitempty"`
	ComponentPresets map[string]string `json:"component_presets,omitempty"`
	Params           map[string]any    `json:"params,omitempty"`
}

// PresetFile is the structure stored on disk in presets.json / <stem>.presets.json / user preset
// files. Unknown keys are ignored on read; there is no version envelope.
type PresetFile struct {
	// Model records the canonical model ID this file belongs to. It is written only in
	// user-scope files, whose filename encodes a path that stops resolving once the model
	// moves; a project-scope file sits beside its model, so its owner is already implied.
	Model string `json:"model,omitempty"`
	// Preferred names the preset this model opens with. A user-scope pin wins over
	// a project-scope one, so a library can ship a recommendation that a user may override.
	Preferred string        `json:"preferred,omitempty"`
	Tags      []string      `json:"tags,omitempty"`
	Base      *BaseSection  `json:"base,omitempty"`
	Presets   PresetEntries `json:"presets,omitzero"`
}

// BaseMeta carries options for the synthesized canonical base preset.
// NoBase marks a spec, whose values all live in its presets: it has no base preset to list.
type BaseMeta struct {
	NoBase bool
}

// Preset is the resolved preset returned to the UI.
type Preset struct {
	Key              string            `json:"key"`
	Label            string            `json:"label"`
	Description      string            `json:"description"`
	Source           string            `json:"source"` // "base", "project", "user"
	Tags             []string          `json:"tags,omitempty"`
	Verification     *Verification     `json:"verification,omitempty"`
	ComponentPresets map[string]string `json:"component_presets,omitempty"`
	Params           map[string]any    `json:"params"`
	// Error is set by the server, never stored: it says why this one preset cannot be applied
	// as saved, so the rest of the model still opens.
	Error string `json:"error,omitempty"`
	// ResolvedParams is set by the server, never stored: every value the preset gives, worked
	// out by the worker's preset engine, so the UI applies a preset without resolving it.
	ResolvedParams map[string]any `json:"resolved_params,omitempty"`
}

// PresetSummary is the lightweight preset metadata attached to ModelInfo listings.
type PresetSummary struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description string   `json:"description,omitempty"`
	Source      string   `json:"source"`
	Tags        []string `json:"tags,omitempty"`
}

// ModelSummary holds the lightweight model-level tags and preset summaries read
// from a model's project and user preset files.
type ModelSummary struct {
	Tags        []string
	ProjectTags []string
	UserTags    []string
	Presets     []PresetSummary
	// Preferred is the key of the preset the model opens with, as PreferredKey gives it.
	Preferred string
}

// SaveOptions configures saving a preset entry.
type SaveOptions struct {
	Label            string
	Description      string
	Scope            string
	FullSnapshot     bool
	CurrentParams    map[string]any
	Defaults         map[string]any
	SchemaShape      map[string]any
	ComponentPresets map[string]string
	Verification     *Verification
	Tags             []string
	TagsSet          bool
}

func normalizeComponentPresets(raw map[string]string) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		ck := strings.TrimSpace(k)
		cv := strings.TrimSpace(v)
		if ck == "" || cv == "" {
			continue
		}
		out[ck] = cv
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

var (
	nonSlug             = regexp.MustCompile(`[^a-z0-9]+`)
	nonSafeFilenameChar = regexp.MustCompile(`[^a-z0-9_-]+`)
)

// TagSlug normalizes a tag display label into its canonical matching slug.
func TagSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlug.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// NormalizeTags trims display labels, drops empty slugs, deduplicates by slug
// (keeping the first-seen trimmed display label), and sorts alphabetically
// (case-insensitively). Returns nil when empty.
func NormalizeTags(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		label := strings.TrimSpace(item)
		slug := TagSlug(label)
		if slug == "" {
			continue
		}
		if _, ok := seen[slug]; ok {
			continue
		}
		seen[slug] = struct{}{}
		out = append(out, label)
	}
	if len(out) == 0 {
		return nil
	}
	slices.SortFunc(out, func(a, b string) int {
		if c := cmp.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	return out
}

// Slugify converts a human label into a clean preset key.
func Slugify(label string) string {
	s := strings.ToLower(strings.TrimSpace(label))
	s = nonSlug.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" || s == "base" {
		return "custom_preset"
	}
	return s
}

func sanitizeSlugForFilename(raw, fallback string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSafeFilenameChar.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_-")
	if s == "" || s == "." || s == ".." {
		return fallback
	}
	if len(s) > 64 {
		s = strings.Trim(s[:64], "_-")
		if s == "" {
			return fallback
		}
	}
	return s
}

func extractModelStem(modelID string) string {
	s := strings.TrimSpace(modelID)
	if s == "" {
		return ""
	}
	if idx := strings.LastIndex(s, "/"); idx >= 0 {
		s = s[idx+1:]
	} else if _, local, ok := strings.Cut(s, "::"); ok {
		if idx := strings.LastIndex(local, "__"); idx >= 0 {
			s = local[idx+2:]
		} else {
			s = local
		}
	}
	if s == "" || s == "." || s == ".." || strings.ContainsAny(s, `/\:`) {
		return ""
	}
	return s
}

// ProjectPresetPath resolves the project-scope preset file path for a model:
// - Canonical directory (<parent>/<stem>.py where dir base == stem): <modelDir>/presets.json
// - Shared-directory standalone script (dir base != stem): <modelDir>/<stem>.presets.json
func ProjectPresetPath(modelID, modelDir string) string {
	if strings.TrimSpace(modelDir) == "" {
		return ""
	}
	cleanDir := filepath.Clean(modelDir)
	stem := extractModelStem(modelID)
	if stem != "" && filepath.Base(cleanDir) != stem {
		return filepath.Join(cleanDir, stem+".presets.json")
	}
	return filepath.Join(cleanDir, "presets.json")
}

// ProjectPresetPathForScript resolves the project-scope preset file path directly from a .py file path.
func ProjectPresetPathForScript(pyPath string) string {
	trimmed := strings.TrimSpace(pyPath)
	if trimmed == "" {
		return ""
	}
	clean := filepath.Clean(trimmed)
	dir := filepath.Dir(clean)
	base := filepath.Base(clean)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem != "" && filepath.Base(dir) != stem {
		return filepath.Join(dir, stem+".presets.json")
	}
	return filepath.Join(dir, "presets.json")
}

// userPresetsRoot returns the directory holding every library's user-scope preset files.
func userPresetsRoot() (string, error) {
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
	if l, r, ok := strings.Cut(modelID, "::"); ok {
		return l, r
	}
	return "", modelID
}

// userPresetPath resolves a model's user-scope preset file. It creates nothing: writePresetFile
// makes the directory on demand, so a read never leaves an empty folder behind.
func userPresetPath(modelID string) (string, error) {
	baseDir, err := userPresetsRoot()
	if err != nil {
		return "", err
	}
	libID, relLocal := splitModelID(modelID)
	safeLib := "_default"
	if strings.TrimSpace(libID) != "" {
		safeLib = sanitizeSlugForFilename(libID, "_default")
	}
	safeSlug := sanitizeSlugForFilename(relLocal, "model")
	sum := sha256.Sum256([]byte(modelID))
	hex8 := hex.EncodeToString(sum[:4])
	return filepath.Join(baseDir, safeLib, fmt.Sprintf("%s--%s.json", safeSlug, hex8)), nil
}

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

// FilterParams removes keys not present in canonical defaults/shape (recursively for nested maps).
func FilterParams(raw map[string]any, defaults map[string]any) map[string]any {
	res := make(map[string]any)
	for k, defVal := range defaults {
		val, ok := raw[k]
		if !ok {
			continue
		}
		if val == nil {
			res[k] = nil
			continue
		}
		defMap, defIsMap := defVal.(map[string]any)
		valMap, valIsMap := val.(map[string]any)
		if defIsMap && valIsMap {
			nested := FilterParams(valMap, defMap)
			if len(nested) > 0 || len(valMap) == 0 {
				res[k] = nested
			}
		} else {
			res[k] = deepCopyValue(val)
		}
	}
	return res
}

// MergeWithDefaults overlays sparse preset overrides onto canonical defaults.
func MergeWithDefaults(defaults map[string]any, overrides map[string]any) map[string]any {
	merged := deepCopyMap(defaults)
	for k, v := range overrides {
		defVal, exists := merged[k]
		if !exists {
			continue
		}
		defMap, defIsMap := defVal.(map[string]any)
		valMap, valIsMap := v.(map[string]any)
		if defIsMap && valIsMap {
			merged[k] = MergeWithDefaults(defMap, valMap)
		} else {
			merged[k] = deepCopyValue(v)
		}
	}
	return merged
}

// SparseDiff computes only the fields that differ from canonical defaults.
func SparseDiff(current map[string]any, defaults map[string]any) map[string]any {
	return sparseDiffWithShape(current, defaults, defaults)
}

func sparseDiffWithShape(current map[string]any, baseline map[string]any, shape map[string]any) map[string]any {
	diff := make(map[string]any)
	for k, defVal := range baseline {
		curVal, ok := current[k]
		if !ok {
			continue
		}
		defMap, defIsMap := defVal.(map[string]any)
		curMap, curIsMap := curVal.(map[string]any)
		var shapeMap map[string]any
		if shape != nil {
			if sm, sok := shape[k].(map[string]any); sok {
				shapeMap = sm
			}
		}
		if defIsMap && curIsMap {
			sub := sparseDiffWithShape(curMap, defMap, shapeMap)
			if len(sub) > 0 {
				diff[k] = sub
			}
			continue
		}
		if !valuesEqual(curVal, defVal) {
			if curIsMap && shapeMap != nil {
				diff[k] = FilterParams(curMap, shapeMap)
			} else {
				diff[k] = deepCopyValue(curVal)
			}
		}
	}
	return diff
}

func getMapAtPath(root map[string]any, path string) (any, bool) {
	if root == nil || path == "" {
		return nil, false
	}
	parts := strings.Split(path, ".")
	var curr any = root
	for _, part := range parts {
		m, ok := curr.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[part]
		if !exists {
			return nil, false
		}
		curr = v
	}
	return curr, true
}

func setOrDeleteAtPath(root map[string]any, path string, val any, remove bool) {
	if root == nil || path == "" {
		return
	}
	parts := strings.Split(path, ".")
	curr := root
	for i := 0; i < len(parts)-1; i++ {
		next, ok := curr[parts[i]].(map[string]any)
		if !ok {
			if remove {
				return
			}
			next = map[string]any{}
			curr[parts[i]] = next
		}
		curr = next
	}
	last := parts[len(parts)-1]
	if remove {
		delete(curr, last)
	} else {
		curr[last] = val
	}
}

func valuesEqual(a, b any) bool {
	// Normalize int/float64 comparison since JSON numbers decode as float64
	af, aok := toFloat(a)
	bf, bok := toFloat(b)
	if aok && bok {
		return af == bf
	}
	am, amok := a.(map[string]any)
	bm, bmok := b.(map[string]any)
	if amok && bmok {
		if len(am) != len(bm) {
			return false
		}
		for k, av := range am {
			bv, exists := bm[k]
			if !exists || !valuesEqual(av, bv) {
				return false
			}
		}
		return true
	}
	as, asok := a.([]any)
	bs, bsok := b.([]any)
	if asok && bsok {
		if len(as) != len(bs) {
			return false
		}
		for i := range as {
			if !valuesEqual(as[i], bs[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func deepCopyValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		return deepCopyMap(val)
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = deepCopyValue(item)
		}
		return out
	default:
		return v
	}
}

func deepCopyMap(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = deepCopyValue(v)
	}
	return dst
}

type mergedEntry struct {
	key    string
	source string
	entry  PresetEntry
}

// mergePresetEntries merges project and user preset entries in file order: project presets
// first in their file order, then user-only presets in theirs. A user preset overriding a
// project preset keeps the project preset's position.
func mergePresetEntries(projFile, userFile PresetFile) []mergedEntry {
	byKey := make(map[string]mergedEntry)
	for key, entry := range projFile.Presets.All() {
		if key == "base" {
			continue
		}
		byKey[key] = mergedEntry{key: key, source: "project", entry: entry}
	}
	for key, entry := range userFile.Presets.All() {
		if key == "base" {
			continue
		}
		byKey[key] = mergedEntry{key: key, source: "user", entry: entry}
	}

	out := make([]mergedEntry, 0, len(byKey))
	seen := make(map[string]struct{}, len(byKey))
	for _, file := range []PresetFile{projFile, userFile} {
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

func buildPresetList(projFile, userFile PresetFile, defaults map[string]any, baseMeta *BaseMeta) []Preset {
	baseLabel, baseDesc, baseTags, baseVerification, _ := baseDisplayFields(projFile.Base)

	merged := mergePresetEntries(projFile, userFile)

	result := make([]Preset, 0, len(merged)+1)
	if baseMeta == nil || !baseMeta.NoBase {
		result = append(result, Preset{
			Key:          "base",
			Label:        baseLabel,
			Description:  baseDesc,
			Source:       "base",
			Tags:         baseTags,
			Verification: baseVerification,
			Params:       map[string]any{},
		})
	}
	for _, m := range merged {
		label := m.entry.Label
		if label == "" {
			label = m.key
		}
		result = append(result, Preset{
			Key:              m.key,
			Label:            label,
			Description:      m.entry.Description,
			Source:           m.source,
			Tags:             NormalizeTags(m.entry.Tags),
			Verification:     NormalizeVerification(m.entry.Verification),
			ComponentPresets: normalizeComponentPresets(m.entry.ComponentPresets),
			Params:           FilterParams(m.entry.Params, defaults),
		})
	}
	return result
}

func summarizeFiles(projFile, userFile PresetFile, noBase bool) ModelSummary {
	projTags := NormalizeTags(projFile.Tags)
	userTags := NormalizeTags(userFile.Tags)
	var combined []string
	if len(projTags) > 0 || len(userTags) > 0 {
		raw := make([]string, 0, len(projTags)+len(userTags))
		raw = append(raw, projTags...)
		raw = append(raw, userTags...)
		combined = NormalizeTags(raw)
	}
	merged := mergePresetEntries(projFile, userFile)
	baseLabel, baseDesc, baseTags, _, hasBaseMeta := baseDisplayFields(projFile.Base)
	includeBase := !noBase && (len(merged) > 0 || hasBaseMeta)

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
			})
		}
		for _, m := range merged {
			label := m.entry.Label
			if label == "" {
				label = m.key
			}
			summaries = append(summaries, PresetSummary{
				Key:         m.key,
				Label:       label,
				Description: m.entry.Description,
				Source:      m.source,
				Tags:        NormalizeTags(m.entry.Tags),
			})
		}
	}
	return ModelSummary{
		Tags:        combined,
		ProjectTags: projTags,
		UserTags:    userTags,
		Presets:     summaries,
		Preferred:   preferredOf(projFile, userFile),
	}
}

// LoadModelSummary reads a model's project and user preset files and returns its
// normalized tags and lightweight preset summaries. Missing or malformed preset files
// are ignored without logging.
func LoadModelSummary(modelID, modelDir string, noBase bool) ModelSummary {
	storeMu.Lock()
	defer storeMu.Unlock()

	var projFile PresetFile
	if projPath := ProjectPresetPath(modelID, modelDir); projPath != "" {
		if f, err := readPresetFile(projPath); err == nil {
			projFile = f
		}
	}

	var userFile PresetFile
	if upath, err := userPresetPath(modelID); err == nil {
		if f, rerr := readPresetFile(upath); rerr == nil {
			userFile = f
		}
	}

	return summarizeFiles(projFile, userFile, noBase)
}

// ListSummaries returns lightweight preset summaries in exact presets.List order.
// Missing or malformed preset files are ignored without logging.
func ListSummaries(modelID, modelDir string) []PresetSummary {
	return LoadModelSummary(modelID, modelDir, false).Presets
}

// SetModelTags replaces the model-level tags in the target scope ("project" or "user")
// and returns the refreshed merged ModelSummary.
func SetModelTags(modelID, modelDir, scope string, tags []string) (ModelSummary, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	scope = strings.TrimSpace(scope)
	if scope != "project" && scope != "user" {
		return ModelSummary{}, fmt.Errorf("invalid tag scope %q (expected project or user)", scope)
	}

	var targetPath string
	if scope == "project" {
		targetPath = ProjectPresetPath(modelID, modelDir)
		if targetPath == "" {
			return ModelSummary{}, errors.New("project model directory is unavailable")
		}
	} else {
		p, err := userPresetPath(modelID)
		if err != nil {
			return ModelSummary{}, err
		}
		targetPath = p
	}

	existing, err := readPresetFile(targetPath)
	if err != nil {
		return ModelSummary{}, err
	}
	existing.Tags = NormalizeTags(tags)
	if scope == "user" {
		existing.Model = strings.TrimSpace(modelID)
	}
	if err := writePresetFile(targetPath, existing); err != nil {
		return ModelSummary{}, err
	}

	var projFile, userFile PresetFile
	if scope == "project" {
		projFile = existing
		if upath, uerr := userPresetPath(modelID); uerr == nil {
			if f, rerr := readPresetFile(upath); rerr == nil {
				userFile = f
			}
		}
	} else {
		userFile = existing
		if projPath := ProjectPresetPath(modelID, modelDir); projPath != "" {
			if f, rerr := readPresetFile(projPath); rerr == nil {
				projFile = f
			}
		}
	}
	return summarizeFiles(projFile, userFile, false), nil
}

// ListStrict returns the synthesized base preset followed by project and user presets,
// returning an explicit error if either preset file is malformed or has an unsupported schema version.
func ListStrict(modelID, modelDir string, defaults map[string]any, baseMeta *BaseMeta) ([]Preset, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	var projFile PresetFile
	if projPath := ProjectPresetPath(modelID, modelDir); projPath != "" {
		f, err := readPresetFile(projPath)
		if err != nil {
			return nil, err
		}
		projFile = f
	}

	var userFile PresetFile
	if upath, err := userPresetPath(modelID); err == nil {
		f, rerr := readPresetFile(upath)
		if rerr != nil {
			return nil, rerr
		}
		userFile = f
	}

	return buildPresetList(projFile, userFile, defaults, baseMeta), nil
}

// List returns the synthesized base preset followed by project and user presets.
// If a preset file is malformed, List logs the error and falls back to any valid scope
// without touching files on disk.
func List(modelID, modelDir string, defaults map[string]any, baseMeta *BaseMeta) []Preset {
	storeMu.Lock()
	defer storeMu.Unlock()

	var projFile PresetFile
	if projPath := ProjectPresetPath(modelID, modelDir); projPath != "" {
		f, err := readPresetFile(projPath)
		if err != nil {
			log.Printf("presets.List(%q): %v", modelID, err)
		} else {
			projFile = f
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

	return buildPresetList(projFile, userFile, defaults, baseMeta)
}

// findMatchingKey locates an existing non-base preset key matching the given label
// (case-insensitive trimmed label match first, then slugified key match).
func findMatchingKey(entries PresetEntries, label string) (string, bool) {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" || entries.Len() == 0 {
		return "", false
	}

	for k, e := range entries.All() {
		if k != "base" && strings.EqualFold(strings.TrimSpace(e.Label), trimmed) {
			return k, true
		}
	}

	slug := Slugify(trimmed)
	if slug != "base" && entries.Has(slug) {
		return slug, true
	}
	return "", false
}

// Save writes a preset (sparse diff or full snapshot) to either "project" (presets.json / <stem>.presets.json)
// or "user" (<ConfigDir>/presets/...). If a preset with the same name (or slugified key) already exists, its
// existing key is preserved and updated in-place rather than creating a duplicate entry. Saving to
// "project" also removes any identically keyed or identically named user preset so a stale local
// copy cannot silently shadow or duplicate the shared project preset.
func Save(modelID, modelDir string, opts SaveOptions) (string, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	trimmedLabel := strings.TrimSpace(opts.Label)
	projPath := ProjectPresetPath(modelID, modelDir)
	isProject := opts.Scope == "project" && projPath != ""

	var projFile PresetFile
	var projErr error
	if projPath != "" {
		projFile, projErr = readPresetFile(projPath)
		if isProject && projErr != nil {
			return "", projErr
		}
	}

	userPath, userPathErr := userPresetPath(modelID)
	if !isProject && userPathErr != nil {
		return "", userPathErr
	}
	var userFile PresetFile
	var userReadErr error
	if userPathErr == nil {
		userFile, userReadErr = readPresetFile(userPath)
		if !isProject && userReadErr != nil {
			return "", userReadErr
		}
	}

	var key string
	if isProject {
		if k, ok := findMatchingKey(projFile.Presets, trimmedLabel); ok {
			key = k
		} else if userReadErr == nil {
			if k, ok := findMatchingKey(userFile.Presets, trimmedLabel); ok {
				key = k
			} else {
				key = Slugify(trimmedLabel)
			}
		} else {
			key = Slugify(trimmedLabel)
		}
	} else {
		if k, ok := findMatchingKey(userFile.Presets, trimmedLabel); ok {
			key = k
		} else if projErr == nil {
			if k, ok := findMatchingKey(projFile.Presets, trimmedLabel); ok {
				key = k
			} else {
				key = Slugify(trimmedLabel)
			}
		} else {
			key = Slugify(trimmedLabel)
		}
	}

	shape := opts.SchemaShape
	if shape == nil {
		shape = opts.Defaults
	}
	compPresets := normalizeComponentPresets(opts.ComponentPresets)

	var storedParams map[string]any
	if opts.FullSnapshot {
		storedParams = FilterParams(opts.CurrentParams, shape)
		// Preserve sparse inheritance for groups explicitly referencing a component preset.
		for compPath := range compPresets {
			curSub, curOk := getMapAtPath(opts.CurrentParams, compPath)
			defSub, defOk := getMapAtPath(opts.Defaults, compPath)
			shapeSub, _ := getMapAtPath(shape, compPath)
			curMap, curIsMap := curSub.(map[string]any)
			defMap, defIsMap := defSub.(map[string]any)
			shapeMap, _ := shapeSub.(map[string]any)
			if curOk && defOk && curIsMap && defIsMap {
				subDiff := sparseDiffWithShape(curMap, defMap, shapeMap)
				if len(subDiff) == 0 {
					setOrDeleteAtPath(storedParams, compPath, nil, true)
				} else {
					setOrDeleteAtPath(storedParams, compPath, subDiff, false)
				}
			}
		}
	} else {
		storedParams = sparseDiffWithShape(opts.CurrentParams, opts.Defaults, shape)
	}

	var tags []string
	if opts.TagsSet {
		tags = NormalizeTags(opts.Tags)
	} else {
		targetFile := userFile
		if isProject {
			targetFile = projFile
		}
		if prevEntry, ok := targetFile.Presets.Get(key); ok {
			tags = NormalizeTags(prevEntry.Tags)
		}
	}

	entry := PresetEntry{
		Label:            trimmedLabel,
		Description:      strings.TrimSpace(opts.Description),
		Tags:             tags,
		Verification:     NormalizeVerification(opts.Verification),
		ComponentPresets: compPresets,
		Params:           storedParams,
	}

	if isProject {
		projFile.Presets.Set(key, entry)
		if err := writePresetFile(projPath, projFile); err != nil {
			return "", err
		}

		if userPathErr == nil && userReadErr == nil && userFile.Presets.Len() > 0 {
			var shadowed []string
			for uk, ue := range userFile.Presets.All() {
				if uk != "base" && (uk == key || strings.EqualFold(strings.TrimSpace(ue.Label), trimmedLabel)) {
					shadowed = append(shadowed, uk)
				}
			}
			for _, uk := range shadowed {
				userFile.Presets.Delete(uk)
			}
			changed := len(shadowed) > 0
			if changed {
				userFile.Model = strings.TrimSpace(modelID)
				_ = writePresetFile(userPath, userFile)
			}
		}
	} else {
		userFile.Presets.Set(key, entry)
		userFile.Model = strings.TrimSpace(modelID)
		if err := writePresetFile(userPath, userFile); err != nil {
			return "", err
		}
	}

	return key, nil
}

// SetVerification updates verification metadata for a preset in its owning scope.
// For the canonical "base" preset, verification is stored in the top-level "base"
// section of the project preset file and removed when cleared.
func SetVerification(modelID, modelDir, key, scope string, v *Verification) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("preset key is required")
	}

	norm := NormalizeVerification(v)

	if key == "base" {
		targetPath := ProjectPresetPath(modelID, modelDir)
		if targetPath == "" {
			return errors.New("project model directory is unavailable")
		}
		existing, err := readPresetFile(targetPath)
		if err != nil {
			return err
		}
		if existing.Base == nil {
			existing.Base = &BaseSection{}
		}
		existing.Base.Verification = norm
		if existing.Base.isEmpty() {
			existing.Base = nil
		}
		return writePresetFile(targetPath, existing)
	}

	var targetPath string
	if scope == "project" {
		targetPath = ProjectPresetPath(modelID, modelDir)
		if targetPath == "" {
			return errors.New("project model directory is unavailable")
		}
	} else {
		p, err := userPresetPath(modelID)
		if err != nil {
			return err
		}
		targetPath = p
	}

	existing, err := readPresetFile(targetPath)
	if err != nil {
		return err
	}
	entry, ok := existing.Presets.Get(key)
	if !ok {
		return errors.New("preset not found in target scope")
	}
	entry.Verification = norm
	existing.Presets.Set(key, entry)
	if scope != "project" {
		existing.Model = strings.TrimSpace(modelID)
	}
	return writePresetFile(targetPath, existing)
}

func downgradeBaseVerificationAtPathLocked(targetPath string) error {
	if targetPath == "" {
		return nil
	}
	existing, err := readPresetFile(targetPath)
	if err != nil {
		return err
	}
	if existing.Base == nil {
		return nil
	}
	norm := NormalizeVerification(existing.Base.Verification)
	if norm == nil || norm.Status == StatusUnverified {
		return nil
	}
	if norm.Note == "" {
		existing.Base.Verification = nil
	} else {
		existing.Base.Verification = &Verification{
			Status: StatusUnverified,
			Note:   norm.Note,
		}
	}
	if existing.Base.isEmpty() {
		existing.Base = nil
	}
	return writePresetFile(targetPath, existing)
}

// DowngradeBaseVerification resets the canonical "base" preset's verification status
// in <modelDir>/presets.json to "unverified" while preserving any print note.
func DowngradeBaseVerification(modelDir string) error {
	storeMu.Lock()
	defer storeMu.Unlock()
	if strings.TrimSpace(modelDir) == "" {
		return nil
	}
	return downgradeBaseVerificationAtPathLocked(filepath.Join(filepath.Clean(modelDir), "presets.json"))
}

// DowngradeBaseVerificationForFile resets the canonical "base" preset's verification status
// in the project preset file corresponding to pyPath (presets.json or <stem>.presets.json).
func DowngradeBaseVerificationForFile(pyPath string) error {
	storeMu.Lock()
	defer storeMu.Unlock()
	return downgradeBaseVerificationAtPathLocked(ProjectPresetPathForScript(pyPath))
}

// Delete removes a preset key from either "project" or "user" storage.
func Delete(modelID, modelDir, key, scope string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	if key == "" || key == "base" {
		return errors.New("cannot delete canonical base preset")
	}

	var targetPath string
	if scope == "project" {
		targetPath = ProjectPresetPath(modelID, modelDir)
		if targetPath == "" {
			return errors.New("project model directory is unavailable")
		}
	} else {
		p, err := userPresetPath(modelID)
		if err != nil {
			return err
		}
		targetPath = p
	}

	existing, err := readPresetFile(targetPath)
	if err != nil {
		return err
	}
	if !existing.Presets.Has(key) {
		return errors.New("preset not found in target scope")
	}
	existing.Presets.Delete(key)
	if scope != "project" {
		existing.Model = strings.TrimSpace(modelID)
	}
	if err := writePresetFile(targetPath, existing); err != nil {
		return err
	}
	prunePinsLocked(modelID, modelDir, scope)
	return nil
}

// Rename updates a preset's label (and optional description and tags) within its scope,
// migrating its JSON key to the slugified new label while preserving its params.
func Rename(modelID, modelDir, oldKey, scope, newLabel, newDescription string, tags *[]string) (string, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	oldKey = strings.TrimSpace(oldKey)
	if oldKey == "" {
		return "", errors.New("preset key is required")
	}
	if oldKey == "base" {
		targetPath := ProjectPresetPath(modelID, modelDir)
		if targetPath == "" {
			return "", errors.New("project model directory is unavailable")
		}
		existing, err := readPresetFile(targetPath)
		if err != nil {
			return "", err
		}
		if existing.Base == nil {
			existing.Base = &BaseSection{}
		}
		trimmedLabel := strings.TrimSpace(newLabel)
		if strings.EqualFold(trimmedLabel, defaultBaseLabel) {
			trimmedLabel = ""
		}
		existing.Base.Label = trimmedLabel
		existing.Base.Description = strings.TrimSpace(newDescription)
		if tags != nil {
			existing.Base.Tags = NormalizeTags(*tags)
		}
		if existing.Base.isEmpty() {
			existing.Base = nil
		}
		if err := writePresetFile(targetPath, existing); err != nil {
			return "", err
		}
		return "base", nil
	}
	trimmedLabel := strings.TrimSpace(newLabel)
	if trimmedLabel == "" {
		return "", errors.New("preset name is required")
	}

	var targetPath string
	if scope == "project" {
		targetPath = ProjectPresetPath(modelID, modelDir)
		if targetPath == "" {
			return "", errors.New("project model directory is unavailable")
		}
	} else {
		p, err := userPresetPath(modelID)
		if err != nil {
			return "", err
		}
		targetPath = p
	}

	existing, err := readPresetFile(targetPath)
	if err != nil {
		return "", err
	}
	entry, ok := existing.Presets.Get(oldKey)
	if !ok {
		return "", errors.New("preset not found in target scope")
	}

	newKey := oldKey
	if !strings.EqualFold(strings.TrimSpace(entry.Label), trimmedLabel) {
		newKey = Slugify(trimmedLabel)
	}
	for k, e := range existing.Presets.All() {
		if k == oldKey || k == "base" {
			continue
		}
		if k == newKey || strings.EqualFold(strings.TrimSpace(e.Label), trimmedLabel) {
			return "", errors.New("a preset with that name already exists")
		}
	}
	entry.Label = trimmedLabel
	entry.Description = strings.TrimSpace(newDescription)
	if tags != nil {
		entry.Tags = NormalizeTags(*tags)
	}
	existing.Presets.Rename(oldKey, newKey)
	existing.Presets.Set(newKey, entry)
	if scope != "project" {
		existing.Model = strings.TrimSpace(modelID)
	}

	if err := writePresetFile(targetPath, existing); err != nil {
		return "", err
	}
	repointPinsLocked(modelID, modelDir, scope, oldKey, newKey)
	prunePinsLocked(modelID, modelDir, scope)
	return newKey, nil
}

// repointPinsLocked moves Preferred pins naming oldKey to newKey after a rename in scope. A pin
// may name a preset in the other scope, so the user's pin follows a project-scope rename, except
// when the user has their own preset under oldKey, which the pin then names and which still
// exists. The project file's pin is the library author's: only a project-scope rename moves it,
// so a user-scope operation never writes into the library.
func repointPinsLocked(modelID, modelDir, scope, oldKey, newKey string) {
	oldKey = strings.TrimSpace(oldKey)
	newKey = strings.TrimSpace(newKey)
	if oldKey == "" || oldKey == newKey {
		return
	}

	if scope == "project" {
		if projPath := ProjectPresetPath(modelID, modelDir); projPath != "" {
			if file, err := readPresetFile(projPath); err == nil && strings.TrimSpace(file.Preferred) == oldKey {
				file.Preferred = newKey
				if werr := writePresetFile(projPath, file); werr != nil {
					log.Printf("presets: repointing pin in %s: %v", projPath, werr)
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
	if scope == "project" && file.Presets.Has(oldKey) {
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
// The project file's pin is only cleared by a project-scope change (see repointPinsLocked).
func prunePinsLocked(modelID, modelDir, scope string) {
	projPath := ProjectPresetPath(modelID, modelDir)
	userPath, userPathErr := userPresetPath(modelID)

	var projFile, userFile PresetFile
	projOK, userOK := false, false
	if projPath != "" {
		if f, err := readPresetFile(projPath); err == nil {
			projFile, projOK = f, true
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
		if projOK {
			if projFile.Presets.Has(key) {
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

	if scope == "project" && projOK && !keyExists(strings.TrimSpace(projFile.Preferred)) {
		projFile.Preferred = ""
		if err := writePresetFile(projPath, projFile); err != nil {
			log.Printf("presets: clearing stale pin in %s: %v", projPath, err)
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
// over a project-scope one (including an explicit "base" pin overriding a library preference
// back to base); an empty result means the model's canonical code defaults.
func PreferredKey(modelID, modelDir string) string {
	storeMu.Lock()
	defer storeMu.Unlock()

	var projFile, userFile PresetFile
	if userPath, err := userPresetPath(modelID); err == nil {
		if f, rerr := readPresetFile(userPath); rerr == nil {
			userFile = f
		}
	}
	if projPath := ProjectPresetPath(modelID, modelDir); projPath != "" {
		if f, rerr := readPresetFile(projPath); rerr == nil {
			projFile = f
		}
	}
	return preferredOf(projFile, userFile)
}

// preferredOf applies PreferredKey's rule to preset files already read.
func preferredOf(projFile, userFile PresetFile) string {
	if k := strings.TrimSpace(userFile.Preferred); k != "" {
		if k == "base" {
			return ""
		}
		return k
	}
	if k := strings.TrimSpace(projFile.Preferred); k != "" && k != "base" {
		return k
	}
	return ""
}

// SetUserPreferred pins the preferred preset in user scope, or resets it to the base
// defaults when key is empty or "base". When the library's own preset file pins a different
// preferred preset, resetting to base records "base" in user scope so the library pin stays overridden;
// otherwise the user pin is cleared. Project-scope pins are authored by a library and are only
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
		if projPath := ProjectPresetPath(modelID, modelDir); projPath != "" {
			if projFile, rerr := readPresetFile(projPath); rerr == nil {
				if pk := strings.TrimSpace(projFile.Preferred); pk != "" && pk != "base" {
					k = "base"
				}
			}
		}
	}
	file.Preferred = k
	file.Model = strings.TrimSpace(modelID)
	return writePresetFile(path, file)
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

	root, err := userPresetsRoot()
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
