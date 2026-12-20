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

// buildSchemaShape returns a defaults map where any nil nullable groups are populated
// with their schema group_defaults so saving a preset knows all valid nested keys.
func buildSchemaShape(defaults map[string]any, fields []worker.ParamField) map[string]any {
	shape := deepCopyAnyMap(defaults)
	applyFieldGroupDefaults(shape, fields)
	return shape
}

func applyFieldGroupDefaults(target map[string]any, fields []worker.ParamField) {
	for _, f := range fields {
		if f.Type != "group" {
			// A spec's fields have no default, so the shape holds a placeholder to keep their keys.
			if _, ok := target[f.Name]; !ok {
				target[f.Name] = nil
			}
			continue
		}
		var sub map[string]any
		if existing, ok := target[f.Name].(map[string]any); ok {
			sub = existing
		} else if len(f.GroupDefaults) > 0 {
			sub = deepCopyAnyMap(f.GroupDefaults)
			target[f.Name] = sub
		} else {
			sub = map[string]any{}
			target[f.Name] = sub
		}
		if len(f.Children) > 0 {
			applyFieldGroupDefaults(sub, f.Children)
		}
	}
}

func collectComponentLinks(fields []worker.ParamField) map[string]worker.ParamField {
	links := map[string]worker.ParamField{}
	var walk func(list []worker.ParamField)
	walk = func(list []worker.ParamField) {
		for _, f := range list {
			if f.Hidden {
				continue
			}
			if f.Type == "group" {
				if strings.TrimSpace(f.ComponentID) != "" {
					links[f.Path] = f
				}
				if len(f.Children) > 0 {
					walk(f.Children)
				}
			}
		}
	}
	walk(fields)
	return links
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
	links := collectComponentLinks(fields)
	check := func(picks map[string]string) (map[string]string, []string) {
		if len(picks) == 0 {
			return picks, nil
		}
		var problems []string
		kept := maps.Clone(picks)
		for _, path := range slices.Sorted(maps.Keys(picks)) {
			key := picks[path]
			link, ok := links[path]
			if !ok || link.ComponentRole != "spec" {
				continue
			}
			bundle, ok := bundles[link.ComponentID]
			if !ok || slices.ContainsFunc(bundle.Presets, func(p presets.Preset) bool { return p.Key == key }) {
				continue
			}
			valid := make([]string, 0, len(bundle.Presets))
			for _, p := range bundle.Presets {
				valid = append(valid, p.Key)
			}
			delete(kept, path)
			problems = append(problems, fmt.Sprintf("This preset uses %q of spec %q for %q, but the spec has no preset %q (it has: %s). "+
				"Pick a spec preset and save it again to fix it.",
				key, bundle.Name, path, key, strings.Join(valid, ", ")))
		}
		return kept, problems
	}
	for i := range list {
		preset := &list[i]
		kept, problems := check(preset.ComponentPresets)
		if len(problems) > 0 {
			preset.ComponentPresets = kept
		}
		if preset.UserLayer != nil {
			keptLayer, layerProblems := check(preset.UserLayer.ComponentPresets)
			if len(layerProblems) > 0 {
				layerCopy := *preset.UserLayer
				layerCopy.ComponentPresets = keptLayer
				preset.UserLayer = &layerCopy
				for _, msg := range layerProblems {
					if !slices.Contains(problems, msg) {
						problems = append(problems, msg)
					}
				}
			}
		}
		if len(problems) > 0 {
			if preset.Error != "" {
				for _, msg := range problems {
					if !strings.Contains(preset.Error, msg) {
						preset.Error += " " + msg
					}
				}
			} else {
				preset.Error = strings.Join(problems, " ")
			}
		}
	}
}

func (s *Server) loadComponentBundles(
	ctx context.Context,
	rootModelID string,
	fields []worker.ParamField,
) map[string]ComponentPresetBundle {
	bundles := map[string]ComponentPresetBundle{}
	visited := map[string]bool{rootModelID: true}

	var walk func(list []worker.ParamField)
	walk = func(list []worker.ParamField) {
		for _, f := range list {
			if f.Hidden || f.Type != "group" {
				continue
			}
			compID := strings.TrimSpace(f.ComponentID)
			if compID != "" && !visited[compID] {
				visited[compID] = true
				compSchema, err := s.worker.CachedSchema(ctx, compID)
				if err == nil && compSchema != nil && compSchema.OK {
					compShape := buildSchemaShape(compSchema.Defaults, compSchema.Fields)
					compPresets, pErr := presets.ListStrict(
						compID,
						compSchema.Model.Dir,
						compShape,
						schemaBasePresetMeta(compSchema),
					)
					presetsErrMsg := ""
					if pErr != nil {
						presetsErrMsg = pErr.Error()
						compPresets = presets.List(
							compID,
							compSchema.Model.Dir,
							compShape,
							schemaBasePresetMeta(compSchema),
						)
					}
					compDefaults := compSchema.Defaults
					if compDefaults == nil {
						compDefaults = map[string]any{}
					}
					bundles[compID] = ComponentPresetBundle{
						ID:           compID,
						Name:         compSchema.Model.Name,
						Defaults:     compDefaults,
						Fields:       compSchema.Fields,
						Presets:      compPresets,
						PresetsError: presetsErrMsg,
					}
					walk(compSchema.Fields)
				}
			}
			if len(f.Children) > 0 {
				walk(f.Children)
			}
		}
	}
	walk(fields)
	return bundles
}

// presetListing loads what every preset response carries: the model's presets and its
// components' bundles. Presets that name a spec preset the spec lacks are flagged, and every
// preset gets the values it resolves to from the worker's preset engine, the one place that
// knows how presets layer. On failure it writes the error response and returns false.
func (s *Server) presetListing(
	w http.ResponseWriter,
	r *http.Request,
	modelID string,
	schema *worker.SchemaResponse,
) ([]presets.Preset, map[string]ComponentPresetBundle, bool) {
	list, err := presets.ListStrict(
		modelID,
		schema.Model.Dir,
		buildSchemaShape(schema.Defaults, schema.Fields),
		schemaBasePresetMeta(schema),
	)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_presets_file", err.Error())
		return nil, nil, false
	}
	bundles := s.loadComponentBundles(r.Context(), modelID, schema.Fields)
	flagSpecPresetRefs(list, schema.Fields, bundles)
	resolved, err := s.worker.ResolvePresets(r.Context(), map[string]any{
		"defaults":   schema.Defaults,
		"fields":     schema.Fields,
		"presets":    list,
		"components": bundles,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return nil, nil, false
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
	return list, bundles, true
}
