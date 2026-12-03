package presets

import (
	"bytes"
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
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/config"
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

// DefaultSection holds metadata-only overrides for the canonical default preset.
type DefaultSection struct {
	Verification *Verification `json:"verification,omitempty"`
}

// PresetEntry is the JSON schema stored for each named preset inside presets.json.
type PresetEntry struct {
	Label            string            `json:"label,omitempty"`
	Description      string            `json:"description,omitempty"`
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
	// Preferred names the preset pinned as this model's default. A user-scope pin wins over
	// a project-scope one, so a library can ship a recommendation that a user may override.
	Preferred string                 `json:"preferred,omitempty"`
	Default   *DefaultSection        `json:"default,omitempty"`
	Presets   map[string]PresetEntry `json:"presets,omitempty"`
}

// DefaultMeta carries optional display metadata for the synthesized canonical default preset.
type DefaultMeta struct {
	Label       string
	Description string
}

// Preset is the resolved preset returned to the UI.
type Preset struct {
	Key              string            `json:"key"`
	Label            string            `json:"label"`
	Description      string            `json:"description"`
	Source           string            `json:"source"` // "default", "project", "user"
	Verification     *Verification     `json:"verification,omitempty"`
	ComponentPresets map[string]string `json:"component_presets,omitempty"`
	Params           map[string]any    `json:"params"`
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

// Slugify converts a human label into a clean preset key.
func Slugify(label string) string {
	s := strings.ToLower(strings.TrimSpace(label))
	s = nonSlug.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" || s == "default" {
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
	empty := PresetFile{Presets: map[string]PresetEntry{}}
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
	if file.Presets == nil {
		file.Presets = map[string]PresetEntry{}
	}
	return file, nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err := renameWithRetry(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func renameWithRetry(src, dst string) error {
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		err = os.Rename(src, dst)
		if err == nil {
			return nil
		}
		if runtime.GOOS != "windows" && !os.IsPermission(err) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 15 * time.Millisecond)
	}
	return err
}

func writePresetFile(path string, file PresetFile) error {
	if file.Default != nil {
		file.Default.Verification = NormalizeVerification(file.Default.Verification)
		if file.Default.Verification == nil {
			file.Default = nil
		}
	}
	delete(file.Presets, "default")

	file.Preferred = strings.TrimSpace(file.Preferred)
	if file.Preferred == "default" {
		// The canonical default is the implicit state; recording it as a pin says nothing.
		file.Preferred = ""
	}

	// A recorded model ID is provenance for the data in the file, so it never keeps an
	// otherwise-empty file alive. A pin on its own does: it may name a preset in the
	// opposite scope.
	if file.Default == nil && len(file.Presets) == 0 && file.Preferred == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(data, '\n'), 0o644)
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

func buildPresetList(projFile, userFile PresetFile, defaults map[string]any, defaultMeta *DefaultMeta) []Preset {
	byKey := make(map[string]Preset)
	var defaultVerification *Verification

	if projFile.Default != nil {
		defaultVerification = NormalizeVerification(projFile.Default.Verification)
	}

	for key, entry := range projFile.Presets {
		if key == "default" {
			continue
		}
		label := entry.Label
		if label == "" {
			label = key
		}
		byKey[key] = Preset{
			Key:              key,
			Label:            label,
			Description:      entry.Description,
			Source:           "project",
			Verification:     NormalizeVerification(entry.Verification),
			ComponentPresets: normalizeComponentPresets(entry.ComponentPresets),
			Params:           FilterParams(entry.Params, defaults),
		}
	}

	for key, entry := range userFile.Presets {
		if key == "default" {
			continue
		}
		label := entry.Label
		if label == "" {
			label = key
		}
		byKey[key] = Preset{
			Key:              key,
			Label:            label,
			Description:      entry.Description,
			Source:           "user",
			Verification:     NormalizeVerification(entry.Verification),
			ComponentPresets: normalizeComponentPresets(entry.ComponentPresets),
			Params:           FilterParams(entry.Params, defaults),
		}
	}

	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		li := strings.ToLower(byKey[keys[i]].Label)
		lj := strings.ToLower(byKey[keys[j]].Label)
		if li != lj {
			return li < lj
		}
		return keys[i] < keys[j]
	})

	defaultLabel := "Base"
	defaultDesc := "Parameters defined in the model script"
	if defaultMeta != nil {
		if l := strings.TrimSpace(defaultMeta.Label); l != "" {
			defaultLabel = l
		}
		if d := strings.TrimSpace(defaultMeta.Description); d != "" {
			defaultDesc = d
		}
	}

	result := make([]Preset, 0, len(keys)+1)
	result = append(result, Preset{
		Key:          "default",
		Label:        defaultLabel,
		Description:  defaultDesc,
		Source:       "default",
		Verification: defaultVerification,
		Params:       map[string]any{},
	})
	for _, k := range keys {
		result = append(result, byKey[k])
	}
	return result
}

// ListStrict returns the synthesized default preset followed by project and user presets,
// returning an explicit error if either preset file is malformed or has an unsupported schema version.
func ListStrict(modelID, modelDir string, defaults map[string]any, defaultMeta *DefaultMeta) ([]Preset, error) {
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

	return buildPresetList(projFile, userFile, defaults, defaultMeta), nil
}

// List returns the synthesized default preset followed by project and user presets.
// If a preset file is malformed, List logs the error and falls back to any valid scope
// without touching files on disk.
func List(modelID, modelDir string, defaults map[string]any, defaultMeta *DefaultMeta) []Preset {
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

	return buildPresetList(projFile, userFile, defaults, defaultMeta)
}

// findMatchingKey locates an existing non-default preset key matching the given label
// (case-insensitive trimmed label match first, then slugified key match).
func findMatchingKey(entries map[string]PresetEntry, label string) (string, bool) {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" || len(entries) == 0 {
		return "", false
	}

	keys := make([]string, 0, len(entries))
	for k := range entries {
		if k == "default" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		if strings.EqualFold(strings.TrimSpace(entries[k].Label), trimmed) {
			return k, true
		}
	}

	slug := Slugify(trimmed)
	if slug != "default" {
		if _, ok := entries[slug]; ok {
			return slug, true
		}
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

	entry := PresetEntry{
		Label:            trimmedLabel,
		Description:      strings.TrimSpace(opts.Description),
		Verification:     NormalizeVerification(opts.Verification),
		ComponentPresets: compPresets,
		Params:           storedParams,
	}

	if isProject {
		if projFile.Presets == nil {
			projFile.Presets = map[string]PresetEntry{}
		}
		projFile.Presets[key] = entry
		if err := writePresetFile(projPath, projFile); err != nil {
			return "", err
		}

		if userPathErr == nil && userReadErr == nil && len(userFile.Presets) > 0 {
			changed := false
			for uk, ue := range userFile.Presets {
				if uk == "default" {
					continue
				}
				if uk == key || strings.EqualFold(strings.TrimSpace(ue.Label), trimmedLabel) {
					delete(userFile.Presets, uk)
					changed = true
				}
			}
			if changed {
				userFile.Model = strings.TrimSpace(modelID)
				_ = writePresetFile(userPath, userFile)
			}
		}
	} else {
		if userFile.Presets == nil {
			userFile.Presets = map[string]PresetEntry{}
		}
		userFile.Presets[key] = entry
		userFile.Model = strings.TrimSpace(modelID)
		if err := writePresetFile(userPath, userFile); err != nil {
			return "", err
		}
	}

	return key, nil
}

// SetVerification updates verification metadata for a preset in its owning scope.
// For the canonical "default" preset, verification is stored in the top-level "default"
// section of the project preset file and removed when cleared.
func SetVerification(modelID, modelDir, key, scope string, v *Verification) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("preset key is required")
	}

	norm := NormalizeVerification(v)

	if key == "default" {
		targetPath := ProjectPresetPath(modelID, modelDir)
		if targetPath == "" {
			return errors.New("project model directory is unavailable")
		}
		existing, err := readPresetFile(targetPath)
		if err != nil {
			return err
		}
		if norm == nil {
			existing.Default = nil
		} else {
			existing.Default = &DefaultSection{
				Verification: norm,
			}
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
	entry, ok := existing.Presets[key]
	if !ok {
		return errors.New("preset not found in target scope")
	}
	entry.Verification = norm
	existing.Presets[key] = entry
	if scope != "project" {
		existing.Model = strings.TrimSpace(modelID)
	}
	return writePresetFile(targetPath, existing)
}

func downgradeDefaultVerificationAtPathLocked(targetPath string) error {
	if targetPath == "" {
		return nil
	}
	existing, err := readPresetFile(targetPath)
	if err != nil {
		return err
	}
	if existing.Default == nil {
		return nil
	}
	norm := NormalizeVerification(existing.Default.Verification)
	if norm == nil || norm.Status == StatusUnverified {
		return nil
	}
	if norm.Note == "" {
		existing.Default = nil
	} else {
		existing.Default = &DefaultSection{
			Verification: &Verification{
				Status: StatusUnverified,
				Note:   norm.Note,
			},
		}
	}
	return writePresetFile(targetPath, existing)
}

// DowngradeDefaultVerification resets the canonical "default" preset's verification status
// in <modelDir>/presets.json to "unverified" while preserving any print note.
func DowngradeDefaultVerification(modelDir string) error {
	storeMu.Lock()
	defer storeMu.Unlock()
	if strings.TrimSpace(modelDir) == "" {
		return nil
	}
	return downgradeDefaultVerificationAtPathLocked(filepath.Join(filepath.Clean(modelDir), "presets.json"))
}

// DowngradeDefaultVerificationForFile resets the canonical "default" preset's verification status
// in the project preset file corresponding to pyPath (presets.json or <stem>.presets.json).
func DowngradeDefaultVerificationForFile(pyPath string) error {
	storeMu.Lock()
	defer storeMu.Unlock()
	return downgradeDefaultVerificationAtPathLocked(ProjectPresetPathForScript(pyPath))
}

// Delete removes a preset key from either "project" or "user" storage.
func Delete(modelID, modelDir, key, scope string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	if key == "" || key == "default" {
		return errors.New("cannot delete canonical default preset")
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
	if _, ok := existing.Presets[key]; !ok {
		return errors.New("preset not found in target scope")
	}
	delete(existing.Presets, key)
	if scope != "project" {
		existing.Model = strings.TrimSpace(modelID)
	}
	if err := writePresetFile(targetPath, existing); err != nil {
		return err
	}
	prunePinsLocked(modelID, modelDir)
	return nil
}

// Rename updates a preset's label (and optional description) within its scope,
// migrating its JSON key to the slugified new label while preserving its params.
func Rename(modelID, modelDir, oldKey, scope, newLabel, newDescription string) (string, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	oldKey = strings.TrimSpace(oldKey)
	if oldKey == "" || oldKey == "default" {
		return "", errors.New("cannot rename canonical default preset")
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
	entry, ok := existing.Presets[oldKey]
	if !ok {
		return "", errors.New("preset not found in target scope")
	}

	newKey := oldKey
	if !strings.EqualFold(strings.TrimSpace(entry.Label), trimmedLabel) {
		newKey = Slugify(trimmedLabel)
	}
	for k, e := range existing.Presets {
		if k == oldKey || k == "default" {
			continue
		}
		if k == newKey || strings.EqualFold(strings.TrimSpace(e.Label), trimmedLabel) {
			return "", errors.New("a preset with that name already exists")
		}
	}
	if newKey != oldKey {
		delete(existing.Presets, oldKey)
	}

	entry.Label = trimmedLabel
	entry.Description = strings.TrimSpace(newDescription)
	existing.Presets[newKey] = entry
	if scope != "project" {
		existing.Model = strings.TrimSpace(modelID)
	}

	if err := writePresetFile(targetPath, existing); err != nil {
		return "", err
	}
	repointPinsLocked(modelID, modelDir, oldKey, newKey)
	prunePinsLocked(modelID, modelDir)
	return newKey, nil
}

// repointPinsLocked moves any Preferred pin naming oldKey to newKey in both scopes, because a
// pin may live in one scope and name a preset that lives in the other.
func repointPinsLocked(modelID, modelDir, oldKey, newKey string) {
	oldKey = strings.TrimSpace(oldKey)
	newKey = strings.TrimSpace(newKey)
	if oldKey == "" || oldKey == newKey {
		return
	}

	userPath, userPathErr := userPresetPath(modelID)
	paths := make([]string, 0, 2)
	if projPath := ProjectPresetPath(modelID, modelDir); projPath != "" {
		paths = append(paths, projPath)
	}
	if userPathErr == nil {
		paths = append(paths, userPath)
	}

	for _, path := range paths {
		file, rerr := readPresetFile(path)
		if rerr != nil || strings.TrimSpace(file.Preferred) != oldKey {
			continue
		}
		file.Preferred = newKey
		if userPathErr == nil && path == userPath {
			file.Model = strings.TrimSpace(modelID)
		}
		if werr := writePresetFile(path, file); werr != nil {
			log.Printf("presets: repointing pin in %s: %v", path, werr)
		}
	}
}

// prunePinsLocked clears any Preferred pin that no longer names an existing preset in either
// scope, so deleting or renaming a preset cannot leave a model pinned to something gone.
// A pin is kept when the key still exists in the opposite scope, since pins cross scopes.
func prunePinsLocked(modelID, modelDir string) {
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
		if key == "" {
			return true
		}
		if projOK {
			if _, ok := projFile.Presets[key]; ok {
				return true
			}
		}
		if userOK {
			if _, ok := userFile.Presets[key]; ok {
				return true
			}
		}
		return false
	}

	if projOK && !keyExists(strings.TrimSpace(projFile.Preferred)) {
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

// PreferredKey returns the preset key pinned as this model's default. A user-scope pin wins
// over a project-scope one; an empty result means the model's canonical code defaults.
func PreferredKey(modelID, modelDir string) string {
	storeMu.Lock()
	defer storeMu.Unlock()

	if userPath, err := userPresetPath(modelID); err == nil {
		if f, rerr := readPresetFile(userPath); rerr == nil {
			if k := strings.TrimSpace(f.Preferred); k != "" {
				return k
			}
		}
	}
	if projPath := ProjectPresetPath(modelID, modelDir); projPath != "" {
		if f, rerr := readPresetFile(projPath); rerr == nil {
			if k := strings.TrimSpace(f.Preferred); k != "" {
				return k
			}
		}
	}
	return ""
}

// SetUserPreferred pins the model's default preset in user scope, or clears that pin when key
// is empty or names the canonical default. Project-scope pins are authored by a library and
// are only ever read, never written here.
func SetUserPreferred(modelID, key string) error {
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
	file.Preferred = strings.TrimSpace(key)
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
			if file.Default == nil && len(file.Presets) == 0 && strings.TrimSpace(file.Preferred) == "" {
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

// MigrateLegacyDefaultPresets moves default-preset pins out of a legacy config.json
// "default_presets" map and into the per-model user preset files that now own them. The config
// key is no longer read into Config, so it disappears from disk the next time config is saved.
// Safe to call on every start: a model that already carries a pin is left untouched.
func MigrateLegacyDefaultPresets() error {
	cfgDir, err := config.ConfigDir()
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(cfgDir, "config.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read config for preset pin migration: %w", err)
	}
	var legacy struct {
		DefaultPresets map[string]string `json:"default_presets"`
	}
	if err := json.Unmarshal(raw, &legacy); err != nil {
		// A malformed config is reported by the config store itself; nothing to migrate here.
		return nil
	}
	if len(legacy.DefaultPresets) == 0 {
		return nil
	}

	ids := make([]string, 0, len(legacy.DefaultPresets))
	for id := range legacy.DefaultPresets {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	storeMu.Lock()
	defer storeMu.Unlock()
	for _, modelID := range ids {
		key := strings.TrimSpace(legacy.DefaultPresets[modelID])
		if strings.TrimSpace(modelID) == "" || key == "" {
			continue
		}
		path, perr := userPresetPath(modelID)
		if perr != nil {
			continue
		}
		file, rerr := readPresetFile(path)
		if rerr != nil {
			continue
		}
		if strings.TrimSpace(file.Preferred) != "" {
			continue
		}
		file.Preferred = key
		file.Model = strings.TrimSpace(modelID)
		if werr := writePresetFile(path, file); werr != nil {
			log.Printf("presets: migrating pin for %s: %v", modelID, werr)
		}
	}
	return nil
}
