package presets

import (
	"strings"
	"sync"
)

// storeMu keeps a change to a preset file from working on one that another change is about to write.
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
//
//ts:export PresetVerification
type Verification struct {
	Status VerificationStatus `json:"status"`
	Note   string             `json:"note,omitempty"`
}

const defaultBaseLabel = "Base"

// BaseSection holds the base preset's name, description, tags and verification. In a user-scope
// file it can also hold the user's changes to the base preset's values (see Layer); a library's
// base values live in its code, so a library file's are ignored.
type BaseSection struct {
	Label            string            `json:"label,omitempty"`
	Description      string            `json:"description,omitempty"`
	Tags             []string          `json:"tags,omitempty"`
	Verification     *Verification     `json:"verification,omitempty"`
	ComponentPresets map[string]string `json:"component_presets,omitempty"`
	Params           map[string]any    `json:"params,omitempty"`
	Links            map[string]string `json:"links,omitempty"`
}

func (b *BaseSection) isEmpty() bool {
	return b == nil || PresetEntry(*b).isEmpty()
}

// hasLayer reports whether a user-scope base section holds changes to the base preset's values.
func (b *BaseSection) hasLayer() bool {
	return b != nil && (len(b.Params) > 0 || len(b.ComponentPresets) > 0 || len(b.Links) > 0)
}

// isDescribed reports whether the base preset has a name, description or tags of its own.
func (b *BaseSection) isDescribed() bool {
	return b != nil && (strings.TrimSpace(b.Label) != "" || strings.TrimSpace(b.Description) != "" ||
		len(NormalizeTags(b.Tags)) > 0)
}

// clearLayer drops the user's changes to the base preset's values, and the verification that
// described them.
func (b *BaseSection) clearLayer() {
	b.ComponentPresets, b.Params, b.Links, b.Verification = nil, nil, nil, nil
}

// Layer is a user's changes to a library preset or to the base preset, kept in the user-scope
// file under that preset's key (or in its base section). Its values are a sparse diff against
// the preset below, so the library's later changes to anything else still reach the user.
//
//ts:export PresetLayer
type Layer struct {
	ComponentPresets map[string]string `json:"component_presets,omitempty"`
	Params           map[string]any    `json:"params,omitempty"`
	Links            map[string]string `json:"links,omitempty"`
}

// PresetEntry is the JSON schema stored for each named preset inside presets.json.
type PresetEntry struct {
	Label            string            `json:"label,omitempty"`
	Description      string            `json:"description,omitempty"`
	Tags             []string          `json:"tags,omitempty"`
	Verification     *Verification     `json:"verification,omitempty"`
	ComponentPresets map[string]string `json:"component_presets,omitempty"`
	Params           map[string]any    `json:"params,omitempty"`
	Links            map[string]string `json:"links,omitempty"`
}

func (e PresetEntry) isEmpty() bool {
	return e.Label == "" && e.Description == "" && len(e.Tags) == 0 && e.Verification == nil &&
		len(e.ComponentPresets) == 0 && len(e.Params) == 0 && len(e.Links) == 0
}

// PresetFile is the structure stored on disk in presets.json / <stem>.presets.json / user preset
// files. Unknown keys are ignored on read; there is no version envelope.
type PresetFile struct {
	// Model records the canonical model ID this file belongs to. It is written only in
	// user-scope files, whose filename encodes a path that stops resolving once the model
	// moves; a library-scope file sits beside its model, so its owner is already implied.
	Model string `json:"model,omitempty"`
	// DeletedAt is when SliderCAD deleted the model (RFC 3339), in user-scope files only. The
	// presets are kept for a while in case the model comes back; see ReconcileUserPresets.
	DeletedAt string `json:"deleted_at,omitempty"`
	// Preferred names the preset this model opens with. A user-scope pin wins over
	// a library-scope one, so a library can ship a recommendation that a user may override.
	Preferred string        `json:"preferred,omitempty"`
	Tags      []string      `json:"tags,omitempty"`
	Base      *BaseSection  `json:"base,omitempty"`
	Presets   PresetEntries `json:"presets,omitzero"`
}

// isEmpty reports whether the file holds nothing worth keeping. A recorded model ID and
// deletion time only describe the data in the file, so they never keep an otherwise-empty file alive. A pin or model tags
// on their own do: a pin may name a preset in the opposite scope, and tags may be set on a model
// with no presets.
func (f PresetFile) isEmpty() bool {
	return f.Base == nil && f.Presets.Len() == 0 && strings.TrimSpace(f.Preferred) == "" && len(f.Tags) == 0
}

// Preset is the resolved preset returned to the UI.
//
//ts:export
type Preset struct {
	Key              string            `json:"key"`
	Label            string            `json:"label"`
	Description      string            `json:"description"`
	Source           string            `json:"source"` // "base", "library", "user"
	Tags             []string          `json:"tags,omitempty"`
	Verification     *Verification     `json:"verification,omitempty"`
	ComponentPresets map[string]string `json:"component_presets,omitempty"`
	Params           map[string]any    `json:"params"`
	Links            map[string]string `json:"links,omitempty"`
	// Error is set by the server, never stored: it says why this one preset cannot be applied
	// as saved, so the rest of the model still opens.
	Error string `json:"error,omitempty"`
	// UserLayer holds the user's changes to this library or base preset, when they have saved
	// some; the preset engine lays them over Params. The preset keeps its source, and
	// ResolvedParams already includes the changes.
	UserLayer *Layer `json:"user_layer,omitempty"`
	// Below holds the resolved values and links a revert would restore, only for a preset with a user layer.
	Below *Layer `json:"below,omitempty"`
	// ResolvedParams is set by the server, never stored: every value the preset gives, worked
	// out by the worker's preset engine, so the UI applies a preset without resolving it.
	// Absent only when it would be empty.
	ResolvedParams map[string]any `json:"resolved_params,omitempty"`
	// ResolvedLinks maps editable field paths to the links in effect, including inherited
	// links. A link is "name" in the displayed model's library or "<library_id>/<name>" outside it.
	ResolvedLinks map[string]string `json:"resolved_links,omitzero"`
	// VariableOverrides maps paths to library links whose effective values differ from the
	// library's own numbers. It uses the same names as ResolvedLinks and includes hidden fields.
	VariableOverrides map[string]string `json:"variable_overrides,omitzero"`
	userVerification  *Verification
}

// Resolve attaches the worker's answer. A verification-only user entry
// applies only while a variable actually overrides a library value.
func (p *Preset) Resolve(params map[string]any, links, overrides map[string]string) {
	if links == nil {
		links = map[string]string{}
	}
	if overrides == nil {
		overrides = map[string]string{}
	}
	p.ResolvedParams, p.ResolvedLinks, p.VariableOverrides = params, links, overrides
	if p.Source != "user" && len(overrides) > 0 {
		p.Verification = p.userVerification
	}
}

// PresetSummary is the lightweight preset metadata attached to ModelInfo listings.
type PresetSummary struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description string   `json:"description,omitempty"`
	Source      string   `json:"source"`
	Tags        []string `json:"tags,omitempty"`
	// UserLayer is set when the user has saved changes to this library or base preset.
	UserLayer bool `json:"user_layer,omitempty"`
	// VariableOverrides identifies overridden links visible without loading a schema.
	VariableOverrides map[string]string `json:"variable_overrides,omitempty"`
}

// ModelSummary holds the lightweight model-level tags and preset summaries read
// from a model's library and user preset files.
type ModelSummary struct {
	Tags        []string
	LibraryTags []string
	UserTags    []string
	Presets     []PresetSummary
	// Preferred is the key of the preset the model opens with, as PreferredKey gives it.
	Preferred string
}
