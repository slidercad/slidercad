package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/variables"
	"github.com/slidercad/slidercad/internal/worker"
)

// ComponentPresetBundle packages a referenced component/model's presets and defaults
// for parent model preset resolution and inline component preset pickers.
//
//ts:export
type ComponentPresetBundle struct {
	// LibraryID identifies the library that owns the component and its preset links.
	LibraryID    string              `json:"library_id"`
	ID           string              `json:"id"`
	Name         string              `json:"name"`
	Defaults     map[string]any      `json:"defaults"`
	Fields       []worker.ParamField `json:"fields,omitempty"`
	Presets      []presets.Preset    `json:"presets"`
	PresetsError string              `json:"presets_error,omitempty"`
}

func deepCopyAny(v any) any {
	switch val := v.(type) {
	case map[string]any:
		return deepCopyAnyMap(val)
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = deepCopyAny(item)
		}
		return out
	default:
		return v
	}
}

func deepCopyAnyMap(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = deepCopyAny(v)
	}
	return dst
}

// buildSchemaShape returns the schema's defaults with every group a preset may fill in place,
// also those that default to off, so saving a preset knows all valid nested keys.
func buildSchemaShape(schema *worker.SchemaResponse) map[string]any {
	shape := deepCopyAnyMap(schema.Defaults)
	applyFieldGroupDefaults(shape, schema.Fields)
	return shape
}

func applyFieldGroupDefaults(target map[string]any, fields []worker.ParamField) {
	for _, f := range fields {
		if f.Type != worker.FieldGroup {
			// A spec's fields have no default, so the shape holds a placeholder to keep their keys.
			if _, ok := target[f.Name]; !ok {
				target[f.Name] = nil
			}
			continue
		}
		sub, ok := target[f.Name].(map[string]any)
		if !ok {
			sub = deepCopyAnyMap(f.GroupDefaults)
			target[f.Name] = sub
		}
		applyFieldGroupDefaults(sub, f.Children)
	}
}

func isSpec(schema *worker.SchemaResponse) bool {
	return schema.Model.Role == worker.RoleSpec
}

// listPresets lists a model's presets, or fails when one of its presets files cannot be read.
func listPresets(modelID string, schema *worker.SchemaResponse) ([]presets.Preset, error) {
	return presets.ListStrict(modelID, schema.Model.Dir, buildSchemaShape(schema), isSpec(schema))
}

// listLibraryPresets lists only a model's library presets, ignoring its user preset file.
func listLibraryPresets(modelID string, schema *worker.SchemaResponse) ([]presets.Preset, error) {
	return presets.ListLibraryStrict(modelID, schema.Model.Dir, buildSchemaShape(schema), isSpec(schema))
}

// specLinks maps the path of each group that takes a spec to the ID of that spec.
func specLinks(fields []worker.ParamField) map[string]string {
	links := map[string]string{}
	for _, f := range fields {
		if f.Hidden || f.Type != worker.FieldGroup {
			continue
		}
		if f.ComponentID != "" && f.ComponentRole == worker.RoleSpec {
			links[f.Path] = f.ComponentID
		}
		maps.Copy(links, specLinks(f.Children))
	}
	return links
}

// dropDanglingPicks returns picks without those naming a preset their spec does not have, and a
// message for each one dropped.
func dropDanglingPicks(
	picks map[string]string,
	links map[string]string,
	bundles map[string]ComponentPresetBundle,
) (kept map[string]string, problems []string) {
	kept = maps.Clone(picks)
	for _, path := range slices.Sorted(maps.Keys(picks)) {
		key := picks[path]
		bundle, ok := bundles[links[path]]
		if !ok {
			continue
		}
		valid := make([]string, 0, len(bundle.Presets))
		for _, p := range bundle.Presets {
			valid = append(valid, p.Key)
		}
		if slices.Contains(valid, key) {
			continue
		}
		delete(kept, path)
		problems = append(problems, fmt.Sprintf("This preset uses %q of spec %q for %q, but the spec has no preset %q (it has: %s). "+
			"Pick a spec preset and save it again to fix it.",
			key, bundle.Name, path, key, strings.Join(valid, ", ")))
	}
	return kept, problems
}

// flagSpecPresetRefs sets Error on each preset that names a spec preset the spec does not have
// (in either its own ComponentPresets or its UserLayer's ComponentPresets), and drops those entries
// from the response copy so the group keeps its own preset while the preset's valid picks stay.
// The file on disk is untouched until the user re-saves. A spec's preset keys are its public API,
// so a dangling one is reported rather than silently replaced, but only on that preset: one stale
// preset must not stop the model from opening.
func flagSpecPresetRefs(
	list []presets.Preset,
	fields []worker.ParamField,
	bundles map[string]ComponentPresetBundle,
) {
	links := specLinks(fields)
	for i := range list {
		preset := &list[i]
		kept, problems := dropDanglingPicks(preset.ComponentPresets, links, bundles)
		preset.ComponentPresets = kept
		if preset.UserLayer != nil {
			layer := *preset.UserLayer
			kept, layerProblems := dropDanglingPicks(layer.ComponentPresets, links, bundles)
			layer.ComponentPresets = kept
			preset.UserLayer = &layer
			problems = append(problems, layerProblems...)
		}
		for _, problem := range problems {
			if !strings.Contains(preset.Error, problem) {
				preset.Error = strings.TrimSpace(preset.Error + " " + problem)
			}
		}
	}
}

func newComponentBundle(id string, schema *worker.SchemaResponse, libraryOnly bool) ComponentPresetBundle {
	bundle := ComponentPresetBundle{
		ID: id, LibraryID: modelLibrary(id),
		Name:     schema.Model.Name,
		Defaults: schema.Defaults,
		Fields:   schema.Fields,
	}
	if bundle.Defaults == nil {
		bundle.Defaults = map[string]any{}
	}
	var err error
	if libraryOnly {
		if bundle.Presets, err = listLibraryPresets(id, schema); err != nil {
			bundle.PresetsError = err.Error()
		}
		return bundle
	}
	if bundle.Presets, err = listPresets(id, schema); err != nil {
		// A component with one unreadable presets file still offers the presets in the other.
		bundle.PresetsError = err.Error()
		bundle.Presets = presets.List(id, schema.Model.Dir, buildSchemaShape(schema), isSpec(schema))
	}
	return bundle
}

// loadComponentBundles loads the components and specs the model's groups use, and those they use
// in turn. One that cannot be loaded is left out.
func (s *Server) loadComponentBundles(
	ctx context.Context,
	rootModelID string,
	fields []worker.ParamField,
	libraryOnly bool,
) (map[string]ComponentPresetBundle, error) {
	var problems []error
	bundles := map[string]ComponentPresetBundle{}
	visited := map[string]bool{rootModelID: true}

	var walk func(list []worker.ParamField)
	walk = func(list []worker.ParamField) {
		for _, f := range list {
			if f.Hidden || f.Type != worker.FieldGroup {
				continue
			}
			if id := strings.TrimSpace(f.ComponentID); id != "" && !visited[id] {
				visited[id] = true
				if schema, err := s.worker.CachedSchema(ctx, id); err == nil && schema.OK {
					bundles[id] = newComponentBundle(id, schema, libraryOnly)
					if msg := bundles[id].PresetsError; msg != "" {
						problems = append(problems, fmt.Errorf("%s: %s", id, msg))
					}
					walk(schema.Fields)
				} else if err != nil {
					problems = append(problems, fmt.Errorf("%s: %w", id, err))
				} else {
					problems = append(problems, fmt.Errorf("%s: %s", id, schema.Error))
				}
			}
			walk(f.Children)
		}
	}
	walk(fields)
	return bundles, errors.Join(problems...)
}

func (s *Server) libraryRoots() map[string]string {
	roots := map[string]string{}
	for _, lib := range s.cfgStore.Get().Libraries {
		if lib.Path != "" {
			roots[lib.ID] = lib.Path
		}
	}
	return roots
}

func (s *Server) variableCatalog() variables.Catalog { return s.varsStore.Catalog(s.libraryRoots()) }

func modelLibrary(id string) string {
	lib, _, _ := strings.Cut(id, "/")
	return lib
}

// presetBody is shared by resolve and prepare-save. Library-only previews
// exclude the user's layers, even on nested components.
func presetBody(modelID string, schema *worker.SchemaResponse, bundles map[string]ComponentPresetBundle, catalog variables.Catalog) map[string]any {
	effective, own := catalog.Values()
	return map[string]any{
		"defaults":          schema.Defaults,
		"fields":            schema.Fields,
		"components":        bundles,
		"library_id":        modelLibrary(modelID),
		"variables":         effective,
		"library_variables": own,
	}
}

func libraryPresets(list []presets.Preset) []presets.Preset {
	out := make([]presets.Preset, 0, len(list))
	for _, p := range list {
		if p.Source != "user" {
			p.UserLayer = nil
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) resolvePresets(ctx context.Context, modelID string, schema *worker.SchemaResponse, list []presets.Preset, bundles map[string]ComponentPresetBundle, catalog variables.Catalog, libraryOnly bool) (*worker.ResolvedPresets, error) {
	if libraryOnly {
		list = libraryPresets(list)
		bundles = maps.Clone(bundles)
		for id, bundle := range bundles {
			bundle.Presets = libraryPresets(bundle.Presets)
			bundles[id] = bundle
		}
		catalog.User = variables.UserVariablesFile{}
	}
	body := presetBody(modelID, schema, bundles, catalog)
	body["presets"] = list
	return s.worker.ResolvePresets(ctx, body)
}

// presetAnswer starts the answer of every route that reports presets: the model's presets, its
// components' bundles and the preset the model opens with. Presets that name a spec preset the
// spec lacks are flagged, and every preset gets the values it resolves to from the worker's preset
// engine, the one place that knows how presets layer. On failure it writes the error response and
// returns false.
func (s *Server) presetAnswer(
	w http.ResponseWriter,
	r *http.Request,
	modelID string,
	schema *worker.SchemaResponse,
) (*presetsResponse, bool) {
	list, err := listPresets(modelID, schema)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_presets_file", err.Error())
		return nil, false
	}
	bundles, _ := s.loadComponentBundles(r.Context(), modelID, schema.Fields, false)
	flagSpecPresetRefs(list, schema.Fields, bundles)
	catalog := s.variableCatalog()
	resolved, err := s.resolvePresets(r.Context(), modelID, schema, list, bundles, catalog, false)
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return nil, false
	}
	for i := range list {
		key := list[i].Key
		list[i].Below = resolved.Below[key]
		list[i].Resolve(resolved.Presets[key], resolved.PresetLinks[key], resolved.VariableOverrides[key])
		if linkErr := strings.TrimSpace(resolved.PresetErrors[list[i].Key]); linkErr != "" && !strings.Contains(list[i].Error, linkErr) {
			list[i].Error = strings.TrimSpace(list[i].Error + " " + linkErr)
		}
	}
	for id, bundle := range bundles {
		// bundle is a copy, but its Presets slice shares the map's backing array.
		for i := range bundle.Presets {
			p := &bundle.Presets[i]
			p.Resolve(resolved.Components[id][p.Key], resolved.ComponentLinks[id][p.Key], resolved.ComponentOverrides[id][p.Key])
		}
	}
	return &presetsResponse{
		OK:           true,
		Presets:      list,
		Components:   bundles,
		GroupStarts:  resolved.GroupStarts,
		PreferredKey: presets.PreferredKey(modelID, schema.Model.Dir),
	}, true
}
