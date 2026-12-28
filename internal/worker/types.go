package worker

import (
	"encoding/json"

	"github.com/slidercad/slidercad/internal/presets"
)

// LibrarySpec identifies a model library configured on the Python worker.
type LibrarySpec struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// ModelRole is the part a model plays in composition, declared with __role__.
type ModelRole string

const (
	RoleModel     ModelRole = "model"
	RoleComponent ModelRole = "component"
	RoleSpec      ModelRole = "spec"
)

// FieldType is the kind of value a parameter field holds, which decides its control.
//
//ts:export ParamFieldType
type FieldType string

const (
	FieldBool  FieldType = "bool"
	FieldInt   FieldType = "int"
	FieldFloat FieldType = "float"
	FieldStr   FieldType = "str"
	FieldEnum  FieldType = "enum"
	FieldGroup FieldType = "group"
	FieldList  FieldType = "list"
)

// DynamicKey is a keyword of a field or group that a model may compute with a function.
type DynamicKey string

const (
	DynamicMin        DynamicKey = "min"
	DynamicMax        DynamicKey = "max"
	DynamicWhen       DynamicKey = "when"
	DynamicCompatible DynamicKey = "compatible"
	DynamicPreset     DynamicKey = "preset"
)

// ModelInfo is what discovery knows about one model file, without running it.
//
//ts:export
type ModelInfo struct {
	ID          string `json:"id"`
	LocalID     string `json:"local_id"`
	LibraryID   string `json:"library_id"`
	LibraryName string `json:"library_name"`
	// Role is the part this model plays in composition; declared via __role__.
	Role         ModelRole `json:"role,omitempty"`
	Folders      []string  `json:"folders"`
	FolderLabels []string  `json:"folder_labels"`
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	RelPath      string    `json:"rel_path"`
	PresetsPath  string    `json:"presets_path,omitempty"`
	Description  string    `json:"description"`
	ParamsClass  string    `json:"params_class"`
	Entrypoint   string    `json:"entrypoint"`
	HasPreview   bool      `json:"has_preview,omitempty"`
	// Parametric says whether the model exposes a parameter schema. It is absent for a file that
	// has never parsed, of which nothing is known yet: test for false to find a plain script.
	// A pointer, so false survives the round trip and absent stays distinct from it.
	Parametric *bool  `json:"parametric,omitempty"`
	ParseError string `json:"parse_error,omitempty"`
	// Diagnostics are what discovery noticed that keeps SliderCAD from using the file as its
	// author meant, such as a `build` function that would be the entrypoint if it were `create`.
	Diagnostics []Diagnostic            `json:"diagnostics,omitempty"`
	Tags        []string                `json:"tags,omitempty"`
	LibraryTags []string                `json:"library_tags,omitempty"`
	UserTags    []string                `json:"user_tags,omitempty"`
	Presets     []presets.PresetSummary `json:"presets,omitempty"`
	// PreferredPreset is set by the server: the key of the preset the model
	// opens with, empty for its base preset.
	PreferredPreset string `json:"preferred_preset,omitempty"`
	Dir             string `json:"dir"`
	// HasReadme is set by the server: the model has its own folder holding a README.md.
	HasReadme bool `json:"has_readme,omitempty"`
}

// Diagnostic is one structured hint about a model file, stable enough for a
// UI banner or a future command-line check to share.
//
//ts:export ModelDiagnostic
type Diagnostic struct {
	// Code is entrypoint-misnamed, entrypoint-missing, entrypoint-uncallable, create-shadowed or
	// reference-misnamed.
	Code string `json:"code"`
	// Message says what to do, in a sentence naming the fix.
	Message string `json:"message"`
	// Symbol is the name in the file the hint is about; the module imported for create-shadowed.
	Symbol    string `json:"symbol"`
	Suggested string `json:"suggested"`
}

type ModelsResponse struct {
	OK            bool              `json:"ok"`
	Models        []ModelInfo       `json:"models"`
	LibraryErrors map[string]string `json:"library_errors,omitempty"`
	// Libraries is each library's library.json reading, by library ID.
	Libraries map[string]LibraryInfo `json:"libraries,omitempty"`
	// EmptyFolders are the folders holding nothing, which no model's path shows.
	EmptyFolders []EmptyFolder `json:"empty_folders,omitempty"`
	Error        string        `json:"error,omitempty"`
}

// EmptyFolder is a folder of a library with nothing in it but generated or OS files.
type EmptyFolder struct {
	LibraryID string `json:"library_id"`
	// Path is from the library's root, with forward slashes.
	Path string `json:"path"`
	// Labels are the names the Explorer shows for each segment of Path.
	Labels []string `json:"labels"`
}

// FolderContents is what deleting a folder would take with it.
type FolderContents struct {
	// Empty is true when nothing but generated or OS files is in it.
	Empty      bool          `json:"empty"`
	Models     []FolderModel `json:"models"`
	OtherFiles FolderFiles   `json:"other_files"`
	// Repository is true when it holds a .git, so it is or holds a repository of its own.
	Repository bool `json:"repository"`
	// ImportedBy lists the Python files elsewhere that import from it.
	ImportedBy []FolderImporter `json:"imported_by"`
	// ImportsChecked is false when not every file could be read, so ImportedBy may be short.
	ImportsChecked bool `json:"imports_checked"`
	// Fingerprint changes when the contents do.
	Fingerprint string `json:"fingerprint"`
}

type FolderModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// FolderFiles counts a folder's files that are not models, and names the first few.
type FolderFiles struct {
	Count int      `json:"count"`
	Names []string `json:"names"`
}

type FolderImporter struct {
	LibraryID   string `json:"library_id"`
	LibraryName string `json:"library_name"`
	Path        string `json:"path"`
}

// FolderDescription is the worker's answer about one folder.
type FolderDescription struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	FolderContents
	// Leftovers lists everything in an empty folder, in an order it can be removed in.
	Leftovers []string `json:"leftovers"`
}

// LibraryInfo is what the worker read from a library's library.json, and
// which of its requires no configured library satisfies.
type LibraryInfo struct {
	ManifestID      string               `json:"manifest_id"`
	Source          string               `json:"source"`
	ManifestError   string               `json:"manifest_error"`
	MissingRequires []MissingRequirement `json:"missing_requires"`
}

// MissingRequirement is a library.json requires entry nothing satisfies.
type MissingRequirement struct {
	Alias  string `json:"alias"`
	ID     string `json:"id"`
	Source string `json:"source"`
}

// ParamField is one parameter in a model's schema, or a group of them.
//
//ts:export
type ParamField struct {
	Name  string    `json:"name"`
	Path  string    `json:"path"`
	Label string    `json:"label"`
	Type  FieldType `json:"type"`
	// Default is absent on a spec's fields, which have none: its values live in its presets.
	// RawMessage keeps an explicit null.
	Default         json.RawMessage `json:"default,omitempty"`
	GroupDefaults   map[string]any  `json:"group_defaults,omitempty"`
	ComponentID     string          `json:"component_id,omitempty"`
	ComponentName   string          `json:"component_name,omitempty"`
	ComponentRole   ModelRole       `json:"component_role,omitempty"`
	ComponentPreset string          `json:"component_preset,omitempty"`
	PinnedParams    map[string]any  `json:"pinned_params,omitempty"`
	// Bind maps a child field to the path of the value it copies, from group(bind=...).
	Bind        map[string]string `json:"bind,omitempty"`
	Hidden      bool              `json:"hidden,omitempty"`
	Description string            `json:"description"`
	Unit        string            `json:"unit,omitempty"`
	Nullable    bool              `json:"nullable,omitempty"`
	When        map[string]any    `json:"when,omitempty"`
	Choices     []string          `json:"choices,omitempty"`
	Min         *float64          `json:"min,omitempty"`
	Max         *float64          `json:"max,omitempty"`
	Step        *float64          `json:"step,omitempty"`
	Children    []ParamField      `json:"children,omitempty"`
	Item        *ParamField       `json:"item,omitempty"`
	// Dynamic lists the keywords the model computes from the other values with a function; the
	// fixed key is then absent.
	Dynamic []DynamicKey `json:"dynamic,omitempty"`
}

// LayoutInfo is one of a model's export layouts: its parts as one machine wants them.
//
//ts:export
type LayoutInfo struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	// Arrange says whether SliderCAD sets the parts on the bed, or leaves them where the layout does.
	Arrange bool `json:"arrange"`
}

// ErrorDetail is what the worker adds to a failure beyond its message: the Python
// traceback, a plain-words summary when the failure is a recognised geometry error, and
// the stage that failed when it was not the build itself ("layout" for an export layout).
type ErrorDetail struct {
	Stage     string `json:"stage,omitempty"`
	Traceback string `json:"traceback,omitempty"`
	Summary   string `json:"summary,omitempty"`
}

type SchemaResponse struct {
	OK       bool           `json:"ok"`
	Model    ModelInfo      `json:"model"`
	Fields   []ParamField   `json:"fields"`
	Defaults map[string]any `json:"defaults"`
	// Layouts are the model's export layouts, in the order it defines them.
	Layouts []LayoutInfo `json:"layouts,omitempty"`
	Error   string       `json:"error,omitempty"`
	ErrorDetail
}

type ExportNameResponse struct {
	OK             bool   `json:"ok"`
	ExportFilename string `json:"export_filename,omitempty"`
	LibraryID      string `json:"library_id,omitempty"`
}

// ExportResponse says where an export went: Path and Size for a single file, OutputDir and Files
// when each part got its own.
type ExportResponse struct {
	OK        bool           `json:"ok"`
	Path      string         `json:"path,omitempty"`
	Size      int64          `json:"size,omitempty"`
	OutputDir string         `json:"output_dir,omitempty"`
	Files     []ExportedFile `json:"files,omitempty"`
}

// ExportedFile is the file one part was exported to.
//
//ts:export
type ExportedFile struct {
	Part string `json:"part"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// ExportOptions configures what an export holds, its format, destination, and tessellation quality.
type ExportOptions struct {
	Format            string   `json:"format"`
	OutputPath        string   `json:"output_path,omitempty"`
	Quality           string   `json:"quality,omitempty"`
	LinearDeflection  *float64 `json:"linear_deflection,omitempty"`
	AngularDeflection *float64 `json:"angular_deflection,omitempty"`
	// Layout is the key of the export layout, empty for the assembled parts.
	Layout string `json:"layout,omitempty"`
	// Parts are the names of the parts to export, nil for all of them.
	Parts []string `json:"parts,omitempty"`
	// SeparateFiles gives each part a file of its own, in OutputDir or else in a zip.
	SeparateFiles bool   `json:"separate_files,omitempty"`
	OutputDir     string `json:"output_dir,omitempty"`
	// ReplaceExisting lets separate files replace those already in OutputDir. Without it such an export
	// writes nothing and fails with an ExportError that names them.
	ReplaceExisting bool `json:"replace_existing,omitempty"`
	// StemOverride starts the names of separate files, in place of the model's own name for the export.
	StemOverride string `json:"stem_override,omitempty"`
}

//ts:export
type DefaultChange struct {
	Path       string `json:"path"`
	Line       int    `json:"line"`
	OldValue   any    `json:"old_value"`
	NewValue   any    `json:"new_value"`
	OldLiteral string `json:"old_literal"`
	NewLiteral string `json:"new_literal"`
}

//ts:export
type UnsupportedDefaultChange struct {
	Path          string `json:"path"`
	Reason        string `json:"reason"`
	ReasonCode    string `json:"reason_code,omitempty"`
	OwnerClass    string `json:"owner_class,omitempty"`
	SourceFile    string `json:"source_file,omitempty"`
	SourceRelPath string `json:"source_rel_path,omitempty"`
	InLibrary     bool   `json:"in_library,omitempty"`
}

//ts:export
type UpdateDefaultsResponse struct {
	OK          bool                       `json:"ok"`
	File        string                     `json:"file,omitempty"`
	RelPath     string                     `json:"rel_path,omitempty"`
	SHA256      string                     `json:"sha256,omitempty"`
	Updated     int                        `json:"updated,omitempty"`
	Changes     []DefaultChange            `json:"changes"`
	Unsupported []UnsupportedDefaultChange `json:"unsupported"`
	Error       string                     `json:"error,omitempty"`
	ErrorDetail
}

//ts:export
type RenameModelResponse struct {
	OK         bool   `json:"ok"`
	OldModelID string `json:"old_model_id,omitempty"`
	ModelID    string `json:"model_id,omitempty"`
	Name       string `json:"name,omitempty"`
	RelPath    string `json:"rel_path,omitempty"`
	Path       string `json:"path,omitempty"`
	Changed    bool   `json:"changed"`
	Error      string `json:"error,omitempty"`
	ErrorDetail
}

// QualifyImportsResponse answers /libraries/qualify-imports.
type QualifyImportsResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}
