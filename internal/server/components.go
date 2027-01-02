package server

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/worker"
)

// ComponentPresetBundle packages a referenced component/model's presets and defaults
// for parent model preset resolution and inline component preset pickers.
//
//ts:export
type ComponentPresetBundle struct {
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

// listPresets lists a model's presets, or fails when one of its presets files cannot be read. userID is
// the ID the user's own are kept under.
func listPresets(modelID, userID string, schema *worker.SchemaResponse) ([]presets.Preset, error) {
	return presets.ListStrict(modelID, userID, schema.Model.Dir, buildSchemaShape(schema), isSpec(schema))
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

func newComponentBundle(id string, schema *worker.SchemaResponse) ComponentPresetBundle {
	bundle := ComponentPresetBundle{
		ID:       id,
		Name:     schema.Model.Name,
		Defaults: schema.Defaults,
		Fields:   schema.Fields,
	}
	if bundle.Defaults == nil {
		bundle.Defaults = map[string]any{}
	}
	var err error
	if bundle.Presets, err = listPresets(id, id, schema); err != nil {
		// A component with one unreadable presets file still offers the presets in the other.
		bundle.PresetsError = err.Error()
		bundle.Presets = presets.List(id, schema.Model.Dir, buildSchemaShape(schema), isSpec(schema))
	}
	return bundle
}

// loadComponentBundles loads the components and specs the model's groups use, and those they use
// in turn. One that cannot be loaded is left out.
func loadComponentBundles(
	ctx context.Context,
	from *worker.Manager,
	rootModelID string,
	fields []worker.ParamField,
) map[string]ComponentPresetBundle {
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
				if schema, err := from.CachedSchema(ctx, id); err == nil && schema.OK {
					bundles[id] = newComponentBundle(id, schema)
					walk(schema.Fields)
				}
			}
			walk(f.Children)
		}
	}
	walk(fields)
	return bundles
}

// presetAnswer is resolvePresets for a handler: on failure it writes the error and returns false.
func (s *Server) presetAnswer(
	w http.ResponseWriter,
	r *http.Request,
	modelID string,
	schema *worker.SchemaResponse,
) (*presetsResponse, bool) {
	answer, err := resolvePresets(r.Context(), s.worker, modelID, modelID, schema)
	if err != nil {
		writeFailure(w, err, "worker_error")
		return nil, false
	}
	return answer, true
}

// resolvePresets starts the answer of every route that reports presets: the model's presets, its
// components' bundles and the preset the model opens with. Presets that name a spec preset the
// spec lacks are flagged, and every preset gets the values it resolves to from the worker's preset
// engine, the one place that knows how presets layer. userID is as for listPresets.
func resolvePresets(
	ctx context.Context,
	from *worker.Manager,
	modelID, userID string,
	schema *worker.SchemaResponse,
) (*presetsResponse, error) {
	list, err := listPresets(modelID, userID, schema)
	if err != nil {
		return nil, refuse(http.StatusUnprocessableEntity, "invalid_presets_file", "%v", err)
	}
	bundles := loadComponentBundles(ctx, from, modelID, schema.Fields)
	flagSpecPresetRefs(list, schema.Fields, bundles)
	resolved, err := from.ResolvePresets(ctx, map[string]any{
		"defaults":   schema.Defaults,
		"fields":     schema.Fields,
		"presets":    list,
		"components": bundles,
	})
	if err != nil {
		return nil, refuse(http.StatusBadGateway, "worker_error", "%v", err)
	}
	for i := range list {
		list[i].ResolvedParams = resolved.Presets[list[i].Key]
	}
	for id, bundle := range bundles {
		// bundle is a copy, but its Presets slice shares the map's backing array.
		for i := range bundle.Presets {
			bundle.Presets[i].ResolvedParams = resolved.Components[id][bundle.Presets[i].Key]
		}
	}
	return &presetsResponse{
		OK:           true,
		Presets:      list,
		Components:   bundles,
		PreferredKey: presets.PreferredKey(modelID, schema.Model.Dir),
	}, nil
}
