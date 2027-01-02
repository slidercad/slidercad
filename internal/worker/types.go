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
	// ReadOnly keeps the worker from changing the library's files.
	ReadOnly bool `json:"read_only,omitempty"`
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
	DynamicCallout    DynamicKey = "callout"
)

// CalloutSeverity is the semantic importance of a parameter or group callout.
//
//ts:export
type CalloutSeverity string

const (
	CalloutInfo     CalloutSeverity = "info"
	CalloutWarning  CalloutSeverity = "warning"
	CalloutCritical CalloutSeverity = "critical"
)

// ParamCallout is a short, always-visible note shown under a parameter control or group.
//
//ts:export
type ParamCallout struct {
	Severity CalloutSeverity `json:"severity"`
	Text     string          `json:"text"`
}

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
	// Helpers are the Python files that are not models, for others to import.
	Helpers []HelperInfo `json:"helpers,omitempty"`
	Error   string       `json:"error,omitempty"`
}

// HelperInfo is what discovery knows about a Python file that is not a model.
//
//ts:export
type HelperInfo struct {
	ID           string   `json:"id"`
	LocalID      string   `json:"local_id"`
	LibraryID    string   `json:"library_id"`
	LibraryName  string   `json:"library_name"`
	Folders      []string `json:"folders"`
	FolderLabels []string `json:"folder_labels"`
	Name         string   `json:"name"`
	Path         string   `json:"path"`
	RelPath      string   `json:"rel_path"`
	Description  string   `json:"description"`
	Dir          string   `json:"dir"`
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

// ItemContents is what deleting a model or helper would take with it.
type ItemContents struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Path is the folder or file that goes, from the library's root with forward slashes.
	Path string `json:"path"`
	// IsFolder is true when the item is alone in a folder of its own, which goes with it.
	IsFolder bool `json:"is_folder"`
	// Files names the files that go, from the library's root. FileCount counts them when that is cut short.
	Files     []string `json:"files"`
	FileCount int      `json:"file_count"`
	// Repository is true when the folder holds a .git.
	Repository bool `json:"repository"`
	// ImportedBy lists the Python files elsewhere that import it.
	ImportedBy []FolderImporter `json:"imported_by"`
	// ImportsChecked is false when not every file could be read, so ImportedBy may be short.
	ImportsChecked bool `json:"imports_checked"`
	// Fingerprint changes when the files do.
	Fingerprint string `json:"fingerprint"`
}

// ItemDescription is the worker's answer about one model or helper.
type ItemDescription struct {
	ItemContents
	// TrashPaths are the absolute paths to move to the trash.
	TrashPaths []string `json:"trash_paths"`
}

// CopyItemResponse reports what copying a model or helper created.
//
//ts:export
type CopyItemResponse struct {
	OK         bool   `json:"ok"`
	NewModelID string `json:"new_model_id,omitempty"`
	NewPath    string `json:"new_path"`
}

// RefactorChange says what to rename or move, and to what. A field left out stays as it is.
type RefactorChange struct {
	// Kind is "model", "helper" or "folder".
	Kind string `json:"kind"`
	// ModelID names a model.
	ModelID string `json:"model_id,omitempty"`
	// RelPath names a helper or folder, from the library's root with forward slashes.
	RelPath string `json:"rel_path,omitempty"`
	// Name is a model's new display name.
	Name *string `json:"name,omitempty"`
	// NewName is the new file name without .py, or the folder's new name.
	NewName *string `json:"new_name,omitempty"`
	// TargetLibraryID is the library to move it to.
	TargetLibraryID string `json:"target_library_id,omitempty"`
	// TargetFolder is the folder to move it into, from the root of its library, which is "".
	TargetFolder *string `json:"target_folder,omitempty"`
}

// MovedModel is a model whose ID or name a refactor changes.
type MovedModel struct {
	OldID string `json:"old_id"`
	NewID string `json:"new_id"`
	Name  string `json:"name"`
	// HasUserPresets is set by the server: the user has presets of their own for it, which follow.
	HasUserPresets bool `json:"has_user_presets"`
}

// ImportChange is one line of a file whose imports a refactor rewrites.
type ImportChange struct {
	Line    int    `json:"line"`
	OldText string `json:"old_text"`
	NewText string `json:"new_text"`
}

type ImportRewrite struct {
	FolderImporter
	Changes []ImportChange `json:"changes"`
}

type UnrewritableImport struct {
	FolderImporter
	Reason string `json:"reason"`
}

// RefactorPreview is what renaming or moving a model, helper or folder would do.
type RefactorPreview struct {
	OK bool `json:"ok"`
	// CanApply is false while something in Unrewritable stands in the way.
	CanApply bool `json:"can_apply"`
	// Changed is false when everything is already as asked.
	Changed bool `json:"changed"`
	// SourcePath and TargetPath are the folder or file, each from the root of its library.
	SourcePath        string       `json:"source_path"`
	TargetPath        string       `json:"target_path"`
	TargetLibraryID   string       `json:"target_library_id"`
	TargetLibraryName string       `json:"target_library_name"`
	MovedModels       []MovedModel `json:"moved_models"`
	// CompanionFiles are the other files that go along.
	CompanionFiles []string `json:"companion_files"`
	// Rewrites are the files whose imports change with it.
	Rewrites []ImportRewrite `json:"rewrites"`
	// ReadOnlyImporters are files in read-only libraries that import it, and would no longer find it.
	ReadOnlyImporters []FolderImporter `json:"read_only_importers"`
	// Unrewritable are the files whose imports cannot be rewritten safely.
	Unrewritable []UnrewritableImport `json:"unrewritable"`
	// ImportsChecked is false when not every file could be read, so these lists may be short.
	ImportsChecked bool `json:"imports_checked"`
	// Fingerprint changes when the plan or the files it was made from do.
	Fingerprint string `json:"fingerprint"`
}

// RefactorResult is what a refactor did.
//
//ts:export
type RefactorResult struct {
	OK             bool             `json:"ok"`
	Changed        bool             `json:"changed"`
	MovedModels    []MovedModel     `json:"moved_models"`
	RewrittenFiles []FolderImporter `json:"rewritten_files"`
	// NewModelID is the model's ID afterwards, "" for a helper or folder.
	NewModelID string `json:"new_model_id"`
	// NewPath is where it is afterwards, from the root of its library.
	NewPath string `json:"new_path"`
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
	// SetParams lists the paths set by group(params=...), relative to this group.
	// Their values do not follow links from the component's preset.
	SetParams []string `json:"set_params,omitempty"`
	// Bind maps a child field to the path of the value it copies, from group(bind=...).
	Bind        map[string]string `json:"bind,omitempty"`
	Hidden      bool              `json:"hidden,omitempty"`
	Description string            `json:"description"`
	Unit        string            `json:"unit,omitempty"`
	Nullable    bool              `json:"nullable,omitempty"`
	When        map[string]any    `json:"when,omitempty"`
	Callout     *ParamCallout     `json:"callout,omitempty"`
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
// traceback, a plain-words summary when the failure is a recognised geometry error, the
// stage that failed when it was not the build itself ("layout" for an export layout), and
// what the model printed before it failed.
type ErrorDetail struct {
	Stage     string `json:"stage,omitempty"`
	Traceback string `json:"traceback,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Output    string `json:"output,omitempty"`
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
	// ViewOutdated says that the page was shown other geometry for these values than what was exported.
	ViewOutdated bool `json:"view_outdated,omitempty"`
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

// DefaultChange describes a source literal or group setting edited by update-defaults.
//
//ts:export
type DefaultChange struct {
	Path       string `json:"path"`
	Line       int    `json:"line"`
	OldValue   any    `json:"old_value"`
	NewValue   any    `json:"new_value"`
	OldLiteral string `json:"old_literal"`
	NewLiteral string `json:"new_literal"`
}

// DefaultLinkChange is one Base link added, changed or removed.
// Before and After are variable names, with an empty string for no link.
//
//ts:export
type DefaultLinkChange struct {
	// Personal marks a change to the user's links, kept on this computer.
	Personal bool   `json:"personal,omitempty"`
	Path     string `json:"path"`
	Before   string `json:"before"`
	After    string `json:"after"`
}

// UnsupportedDefaultChange explains why a field cannot be edited in source.
//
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

// UpdateDefaultsResponse reports the source and Base edits on preview and apply.
//
//ts:export
type UpdateDefaultsResponse struct {
	OK      bool            `json:"ok"`
	File    string          `json:"file,omitempty"`
	RelPath string          `json:"rel_path,omitempty"`
	SHA256  string          `json:"sha256,omitempty"`
	Updated int             `json:"updated,omitempty"`
	Changes []DefaultChange `json:"changes"`
	// LinkChanges is filled in by the server even when no Python literal changes.
	LinkChanges []DefaultLinkChange        `json:"link_changes"`
	Unsupported []UnsupportedDefaultChange `json:"unsupported"`
	Error       string                     `json:"error,omitempty"`
	ErrorDetail
}

//ts:export
type RenameModelResponse struct {
	OK         bool   `json:"ok"`
	OldModelID string `json:"old_model_id"`
	ModelID    string `json:"model_id"`
	Name       string `json:"name"`
	RelPath    string `json:"rel_path"`
	Path       string `json:"path"`
	Changed    bool   `json:"changed"`
}

// QualifyImportsResponse answers /libraries/qualify-imports.
type QualifyImportsResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}
