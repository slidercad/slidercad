package server

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/variables"
	"github.com/slidercad/slidercad/internal/worker"
)

//ts:export
type VariablePresetImpact struct {
	ModelID            string   `json:"model_id"`
	ModelName          string   `json:"model_name"`
	PresetKey          string   `json:"preset_key"`
	PresetLabel        string   `json:"preset_label"`
	FieldPaths         []string `json:"field_paths"`
	ResetsVerification bool     `json:"resets_verification"`
}

//ts:export
type VariableSourceChange struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
}

//ts:export
type VariableImpact struct {
	Presets       []VariablePresetImpact `json:"presets"`
	SourceChanges []VariableSourceChange `json:"source_changes"`
	Problems      []string               `json:"problems"`
	Plan          string                 `json:"plan"`
}

type variableEdit struct {
	Action, Scope, LibraryID, Name, NewName string
	Value                                   variables.Variable
}

func (e variableEdit) shared() bool { return e.Scope == variables.Library || e.Action == "promote" }

type sourceEdit struct {
	ModelID, File, SHA256 string
	Params                map[string]any
}

type variablePlan struct {
	variableEdit
	root          string
	before, after variables.Catalog
	files         presets.LinkFiles
	sources       []sourceEdit
	impact        VariableImpact
	intConflict   bool
}

// editDefinitions changes only the private snapshot. A library rename takes
// its per-library override along, but never renames a global definition.
func (p *variablePlan) editDefinitions() error {
	id, name := p.LibraryID, p.Name
	p.after = p.before
	p.after.User = p.before.User.Clone()
	p.after.Libraries = maps.Clone(p.before.Libraries)
	if id != "" {
		p.after.Libraries[id] = maps.Clone(p.before.Libraries[id])
		if p.after.User.Libraries[id] == nil {
			p.after.User.Libraries[id] = variables.Entries{}
		}
	}
	entries := p.after.Scope(p.Scope, id)
	local := p.after.User.Libraries[id]
	switch p.Action {
	case "promote":
		v, ok := entries[name]
		if !ok {
			return variables.ErrVariableNotFound
		}
		if p.Scope == variables.UserLibrary {
			delete(local, name)
		}
		p.after.Libraries[id][name] = v
	case "rename":
		if p.shared() && name != p.NewName {
			if _, taken := local[p.NewName]; taken {
				return variables.ErrVariableExists
			}
			if _, overrides := local[name]; overrides {
				if err := local.Rename(name, p.NewName); err != nil {
					return err
				}
			}
		}
		return entries.Rename(name, p.NewName)
	case "delete":
		return entries.Delete(name)
	default:
		return entries.Set(name, p.Value, p.Action == "create")
	}
	return nil
}

func (p *variablePlan) problem(format string, args ...any) {
	p.impact.Problems = append(p.impact.Problems, fmt.Sprintf(format, args...))
}

func (p *variablePlan) libraryValueChanged() bool {
	before, ok := p.before.Libraries[p.LibraryID][p.Name]
	after, exists := p.after.Libraries[p.LibraryID][p.Name]
	return exists && (!ok || before.Value != after.Value)
}

func (s *Server) planVariable(ctx context.Context, edit variableEdit, dry bool) (*variablePlan, error) {
	roots := s.libraryRoots()
	p := &variablePlan{variableEdit: edit, root: roots[edit.LibraryID], before: s.varsStore.Catalog(roots),
		impact: VariableImpact{Presets: []VariablePresetImpact{}, SourceChanges: []VariableSourceChange{}, Problems: []string{}}}
	if edit.shared() {
		if err := p.before.Errors[p.LibraryID]; err != nil {
			if !dry {
				// Back up the corrupt input without including the timestamped
				// backup name in the confirmation hash.
				_, _ = variables.ReadLibrary(p.root, true)
			}
			p.problem("%s", err)
		}
		if p.root == "" {
			p.problem("Missing library folder for %s", p.LibraryID)
		} else if err := s.ensureNotReadOnly(p.root); err != nil {
			return nil, err
		}
	}
	if len(p.impact.Problems) == 0 {
		if err := p.editDefinitions(); err != nil {
			return nil, err
		}
		prev := p.before.Scope(p.Scope, p.LibraryID)[p.Name]
		metadataOnly := p.Action == "update" && prev.Value == p.Value.Value
		if !metadataOnly && !(p.Action == "rename" && p.Name == p.NewName) {
			s.planLinks(ctx, p, roots)
		}
	}
	slices.Sort(p.impact.Problems)
	p.impact.Problems = slices.Compact(p.impact.Problems)
	// Bind confirmation to the requested edit, the input files (including
	// verification and notes), and the worker's exact SHA-guarded edits.
	raw, err := json.Marshal([]any{p.variableEdit, p.root, p.before.User, p.before.Libraries[p.LibraryID], p.files, p.sources, p.impact})
	if err != nil {
		return nil, err
	}
	p.impact.Plan = fmt.Sprintf("%x", sha256.Sum256(raw))
	return p, nil
}

func (s *Server) planLinks(ctx context.Context, p *variablePlan, roots map[string]string) {
	selected := map[string]string{}
	if p.shared() {
		selected[p.LibraryID] = p.root
	}
	// A fractional override can invalidate an integer link in a library
	// file even if the user has never saved a preset of their own.
	if !p.shared() {
		for id, root := range roots {
			for _, name := range []string{p.Name, p.NewName} {
				if _, ok := p.before.Libraries[id][name]; ok && p.fractionalChange(id, name) {
					selected[id] = root
				}
			}
		}
	}
	files, err := presets.ScanLinks(selected, p.LibraryID)
	if err != nil {
		p.problem("%v", err)
	}
	p.files = files
	libraryFiles := map[string]*presets.LinkFile{}
	for _, file := range files {
		if file.Scope == "library" {
			if p.shared() {
				if err := s.ensureNotReadOnly(file.Path); err != nil {
					p.problem("%s", err)
				}
			}
			libraryFiles[file.ModelID] = file
		}
	}
	if p.shared() && (p.Action != "promote" || p.libraryValueChanged()) {
		s.planLibraryModels(ctx, p, libraryFiles)
	}
	for _, file := range files {
		id := modelLibrary(file.ModelID)
		if file.Scope == "user" {
			s.planUserVerification(ctx, p, file)
		}
		if !p.shared() {
			s.checkUserIntegers(ctx, p, file)
		}
		if p.Action != "rename" && p.Action != "delete" {
			continue
		}
		if file.Scope == "library" {
			if p.shared() && id == p.LibraryID {
				file.Rewrite(p.Name, p.NewName, p.before.Libraries[id][p.Name].Value)
			}
			continue
		}
		v, owner := p.before.Resolve(id, p.Name)
		followsLocal := p.shared() && p.Action == "rename" && owner == variables.UserLibrary
		if owner != p.Scope && !followsLocal {
			continue
		}
		if p.Action == "delete" {
			if _, fallback := p.after.Resolve(id, p.Name); fallback != "" {
				continue
			}
			if p.before.Errors[id] != nil {
				p.problem("%s", p.before.Errors[id])
				continue
			}
		}
		file.Rewrite(p.Name, p.NewName, v.Value)
	}
}

func (s *Server) planLibraryModels(ctx context.Context, p *variablePlan, files map[string]*presets.LinkFile) {
	if err := s.ensureWorkerRunning(); err != nil {
		p.problem("Cannot check %s: %v", p.LibraryID, err)
		return
	}
	models, err := s.worker.ListModels(ctx)
	if err != nil {
		p.problem("Cannot check %s: %v", p.LibraryID, err)
		return
	}
	if !models.OK || models.LibraryErrors[p.LibraryID] != "" {
		p.problem("Cannot check %s: %s", p.LibraryID, cmp.Or(models.LibraryErrors[p.LibraryID], models.Error))
	}
	checked := map[string]bool{}
	slices.SortFunc(models.Models, func(a, b worker.ModelInfo) int { return cmp.Compare(a.ID, b.ID) })
	for _, m := range models.Models {
		if modelLibrary(m.ID) != p.LibraryID {
			continue
		}
		if m.ParseError != "" {
			p.problem("%s: %s", m.ID, m.ParseError)
			continue
		}
		if m.Parametric != nil && !*m.Parametric {
			continue
		}
		checked[m.ID] = true
		if err := s.planLibraryModel(ctx, p, m, files[m.ID]); err != nil {
			p.problem("%s: %v", m.ID, err)
		}
	}
	for id, f := range files {
		if checked[id] {
			continue
		}
		for _, entry := range f.Entries() {
			for _, link := range entry.Links {
				if link == p.Name {
					p.problem("%s: model could not be checked", id)
					break
				}
			}
		}
	}
}

func (s *Server) planLibraryModel(ctx context.Context, p *variablePlan, m worker.ModelInfo, file *presets.LinkFile) error {
	schema, err := s.worker.GetSchema(ctx, m.ID)
	if err != nil {
		return err
	}
	if !schema.OK {
		return errors.New(cmp.Or(schema.Error, "schema unavailable"))
	}
	list, err := listPresets(m.ID, schema)
	if err != nil {
		return err
	}
	bundles, err := s.loadComponentBundles(ctx, m.ID, schema.Fields)
	if err != nil {
		return err
	}
	// Resolve the library as distributed. A local layer or override must
	// neither conceal an affected preset nor mark an unrelated one.
	catalog := p.before
	if p.libraryValueChanged() {
		catalog = p.after
	}
	resolved, err := s.resolvePresets(ctx, m.ID, schema, list, bundles, catalog, true)
	if err != nil {
		return err
	}
	value := p.before.Libraries[p.LibraryID][p.Name].Value
	if p.libraryValueChanged() {
		value = p.after.Libraries[p.LibraryID][p.Name].Value
	}
	var params map[string]any
	for _, preset := range list {
		if preset.Source == "user" {
			continue
		}
		key := preset.Key
		if resolved.PresetLinks == nil {
			return errors.New("worker did not return resolved links")
		}
		if msg := resolved.PresetErrors[key]; msg != "" {
			p.problem("%s (%s): %s", m.ID, key, msg)
		}
		paths := []string{}
		for path, link := range resolved.PresetLinks[key] {
			if link != p.Name {
				continue
			}
			paths = append(paths, path)
			p.checkInteger(schema, m.ID, key, path, value)
		}
		if key == "base" && p.Action != "rename" {
			params = preset.LinkedDefaults(p.Name, value)
		}
		if len(paths) == 0 {
			continue
		}
		slices.Sort(paths)
		reset := p.libraryValueChanged() && file.ResetVerification(key)
		p.impact.Presets = append(p.impact.Presets, VariablePresetImpact{
			ModelID:   m.ID,
			ModelName: cmp.Or(m.Name, schema.Model.Name, fallbackModelName(m.ID)),
			PresetKey: key, PresetLabel: preset.Label,
			FieldPaths: paths, ResetsVerification: reset,
		})
	}
	if len(params) > 0 {
		return s.planLiterals(ctx, p, m.ID, params)
	}
	return nil
}

func (s *Server) planLiterals(ctx context.Context, p *variablePlan, id string, params map[string]any) error {
	preview, err := s.worker.UpdateDefaults(ctx, id, params, nil, true, "")
	if err != nil {
		return err
	}
	if !preview.OK {
		p.problem("%s: %s", id, cmp.Or(preview.Error, "cannot preview defaults"))
	}
	for _, u := range preview.Unsupported {
		p.problem("%s (%s): %s", id, u.Path, u.Reason)
	}
	if preview.File == "" || preview.SHA256 == "" || !isPathInside(preview.File, p.root) {
		return errors.New("missing or invalid source file or hash")
	}
	if err := s.ensureNotReadOnly(preview.File); err != nil {
		return err
	}
	if err := ensureNoSymlinkTree(p.root, preview.File); err != nil {
		return err
	}
	for _, c := range preview.Changes {
		p.impact.SourceChanges = append(p.impact.SourceChanges, VariableSourceChange{File: preview.File, Line: c.Line, Path: c.Path, Before: c.OldLiteral, After: c.NewLiteral})
	}
	p.sources = append(p.sources, sourceEdit{ModelID: id, File: preview.File, SHA256: preview.SHA256, Params: params})
	return nil
}

func (p *variablePlan) checkInteger(schema *worker.SchemaResponse, id, key, path string, v float64) {
	if field := findFieldByPath(schema.Fields, path); field != nil && field.Type == worker.FieldInt && math.Trunc(v) != v {
		p.intConflict = true
		p.problem("%s (%s): integer field %q cannot use %g", id, key, path, v)
	}
}

func (p *variablePlan) fractionalChange(id, name string) bool {
	before, old := p.before.Resolve(id, name)
	after, next := p.after.Resolve(id, name)
	return next != "" && (old == "" || before.Value != after.Value) && math.Trunc(after.Value) != after.Value
}

func (s *Server) checkUserIntegers(ctx context.Context, p *variablePlan, file *presets.LinkFile) {
	id := modelLibrary(file.ModelID)
	for key, e := range file.Entries() {
		for path, name := range e.Links {
			if name != p.Name && name != p.NewName {
				continue
			}
			target := name
			if _, owner := p.before.Resolve(id, name); file.Scope == "user" && owner == p.Scope && name == p.Name && p.Action == "rename" {
				target = p.NewName
			}
			if !p.fractionalChange(id, target) {
				continue
			}
			if err := s.ensureWorkerRunning(); err != nil {
				p.problem("%s: %v", file.ModelID, err)
				return
			}
			schema, err := s.worker.CachedSchema(ctx, file.ModelID)
			if err != nil || !schema.OK {
				p.problem("%s: cannot check integer fields", file.ModelID)
				return
			}
			v, _ := p.after.Resolve(id, target)
			p.checkInteger(schema, file.ModelID, key, path, v.Value)
		}
	}
}

// A user's verification can be on a user preset, a layer, or a library
// preset with only an override. Resolve the full stack for these entries.
func (s *Server) planUserVerification(ctx context.Context, p *variablePlan, file *presets.LinkFile) {
	verified := map[string]presets.PresetEntry{}
	for key, e := range file.Entries() {
		if v := presets.NormalizeVerification(e.Verification); v != nil && v.Status != presets.StatusUnverified {
			verified[key] = e
		}
	}
	if len(verified) == 0 {
		return
	}
	id := file.ModelID
	if err := s.ensureWorkerRunning(); err != nil {
		p.problem("%s: %v", id, err)
		return
	}
	schema, err := s.worker.CachedSchema(ctx, id)
	if err != nil || !schema.OK {
		p.problem("%s: cannot check user verification", id)
		return
	}
	list, err := listPresets(id, schema)
	if err != nil {
		p.problem("%s: %v", id, err)
		return
	}
	bundles, err := s.loadComponentBundles(ctx, id, schema.Fields)
	if err != nil {
		p.problem("%s: %v", id, err)
		return
	}
	resolved, err := s.resolvePresets(ctx, id, schema, list, bundles, p.before, false)
	if err != nil {
		p.problem("%s: %v", id, err)
		return
	}
	for key, entry := range verified {
		for path, link := range resolved.PresetLinks[key] {
			lib, name := variables.SplitLink(modelLibrary(id), link)
			old, was := p.before.Resolve(lib, name)
			// A direct user link follows its definition. An inherited library
			// link stays on the library name when a user override is renamed.
			if p.Action == "rename" && name == p.Name && (p.LibraryID == "" || lib == p.LibraryID) {
				if (entry.Links[path] == name && was == p.Scope) || (p.shared() && (was != variables.Global || entry.Links[path] == "")) {
					name = p.NewName
				}
			}
			next, now := p.after.Resolve(lib, name)
			if now != "" && (was == "" || old.Value != next.Value) {
				file.ResetVerification(key)
				break
			}
		}
	}
}

func (s *Server) applyVariable(ctx context.Context, p *variablePlan) (err error) {
	var undo fsutil.Rollback
	defer undo.Finish(&err)
	if p.shared() {
		for _, edit := range p.sources {
			if err = undo.Capture(edit.File); err != nil {
				return err
			}
			result, err := s.worker.UpdateDefaults(ctx, edit.ModelID, edit.Params, nil, false, edit.SHA256)
			if err != nil {
				return err
			}
			if !result.OK || len(result.Unsupported) > 0 {
				return fmt.Errorf("%s: %s", edit.ModelID, cmp.Or(result.Error, "could not write defaults"))
			}
		}
		if err = undo.Capture(variables.LibraryPath(p.root)); err != nil {
			return err
		}
		if err = variables.WriteLibrary(p.root, p.before.Libraries[p.LibraryID], p.after.Libraries[p.LibraryID]); err != nil {
			return err
		}
	}
	if err = p.files.Apply(&undo); err != nil {
		return err
	}
	id := p.LibraryID
	scope := variables.UserLibrary
	if id == "" {
		scope = variables.Global
	}
	before, after := p.before.Scope(scope, id), p.after.Scope(scope, id)
	if maps.Equal(before, after) {
		return nil
	}
	// A user edit outside the app may have landed while the worker was busy.
	if err := s.varsStore.Reload(); err != nil {
		return err
	}
	return s.varsStore.Edit(id, func(entries variables.Entries) error {
		if !maps.Equal(entries, before) {
			return errors.New("user variables changed while planning")
		}
		clear(entries)
		maps.Copy(entries, after)
		return nil
	})
}
