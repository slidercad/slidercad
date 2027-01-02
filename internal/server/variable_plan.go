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
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/variables"
	"github.com/slidercad/slidercad/internal/worker"
)

// VariablePresetImpact lists the fields that follow a variable, including hidden
// component fields, and whether changing the value clears verification.
//
//ts:export
type VariablePresetImpact struct {
	ModelID            string   `json:"model_id"`
	ModelName          string   `json:"model_name"`
	PresetKey          string   `json:"preset_key"`
	PresetLabel        string   `json:"preset_label"`
	FieldPaths         []string `json:"field_paths"`
	ResetsVerification bool     `json:"resets_verification"`
}

// VariableSourceChange is a Python literal edit for a direct library Base link.
//
//ts:export
type VariableSourceChange struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// UncheckedModel explains what could not be checked or updated in one model.
//
//ts:export
type UncheckedModel struct {
	// ModelID is empty when the user's own presets file for the model cannot be read.
	ModelID   string `json:"model_id"`
	ModelName string `json:"model_name"`
	Reason    string `json:"reason"`
}

// VariableImpact previews a shared variable edit. Only Problems block the edit.
//
//ts:export
type VariableImpact struct {
	Presets       []VariablePresetImpact `json:"presets"`
	SourceChanges []VariableSourceChange `json:"source_changes"`
	// Unchecked lists incomplete checks and skipped edits for review before confirming.
	Unchecked []UncheckedModel `json:"unchecked"`
	Problems  []string         `json:"problems"`
	// Plan is the hash to send back as expected_plan when confirming this preview.
	Plan string `json:"plan"`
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

func (p *variablePlan) unchecked(m worker.ModelInfo, reason string) {
	p.impact.Unchecked = append(p.impact.Unchecked, UncheckedModel{
		ModelID: m.ID, ModelName: cmp.Or(m.Name, fallbackModelName(m.ID)), Reason: reason,
	})
}

func (p *variablePlan) libraryValueChanged() bool {
	before, ok := p.before.Libraries[p.LibraryID][p.Name]
	after, exists := p.after.Libraries[p.LibraryID][p.Name]
	return exists && (!ok || before.Value != after.Value)
}

func (s *Server) planVariable(ctx context.Context, edit variableEdit, dry bool) (*variablePlan, error) {
	roots := s.libraryRoots()
	p := &variablePlan{
		variableEdit: edit, root: roots[edit.LibraryID], before: s.varsStore.Catalog(roots),
		impact: VariableImpact{
			Presets: []VariablePresetImpact{}, SourceChanges: []VariableSourceChange{},
			Unchecked: []UncheckedModel{}, Problems: []string{},
		},
	}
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
	slices.SortFunc(p.impact.Unchecked, func(a, b UncheckedModel) int {
		return cmp.Or(cmp.Compare(a.ModelID, b.ModelID), cmp.Compare(a.Reason, b.Reason))
	})
	p.impact.Unchecked = slices.CompactFunc(p.impact.Unchecked, func(a, b UncheckedModel) bool {
		return a.ModelID == b.ModelID && a.Reason == b.Reason
	})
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
	files, issues := presets.ScanLinks(selected, "")
	for _, issue := range issues {
		if p.shared() && issue.Path != "" {
			p.unchecked(worker.ModelInfo{ID: issue.ModelID, Name: issue.Name()}, issue.Err.Error())
			continue
		}
		// A folder that cannot be listed may hide any number of links.
		p.problem("%v", issue.Err)
	}
	p.files = files
	libraryFiles := map[string]*presets.LinkFile{}
	linked := false
	userLinked := false
	for _, file := range files {
		if file.Scope == "library" {
			libraryFiles[file.ModelID] = file
			linked = linked || file.Uses(p.Name, false)
		} else if file.Scope == "user" && (p.LibraryID == "" || modelLibrary(file.ModelID) == p.LibraryID) {
			userLinked = userLinked || file.Uses(p.Name, false)
		}
	}
	// Even inherited library links start in one of these files. Without a
	// single reference there is no need to launch Python or load a schema.
	if p.shared() && linked && (p.Action != "promote" || p.libraryValueChanged()) {
		s.planLibraryModels(ctx, p, libraryFiles)
	}
	for _, file := range files {
		id := modelLibrary(file.ModelID)
		if file.Scope == "user" {
			s.planUserVerification(ctx, p, file, !p.shared() || linked || userLinked)
		}
		if p.LibraryID != "" && id != p.LibraryID {
			continue
		}
		if !p.shared() || (p.Action == "promote" && p.Scope == variables.UserLibrary) {
			s.checkUserIntegers(ctx, p, file)
		}
		if p.Action != "rename" && p.Action != "delete" {
			continue
		}
		if file.Scope == "library" {
			if p.shared() {
				file.Rewrite(p.Name, p.NewName, p.before.Libraries[id][p.Name].Value)
			}
			continue
		}
		if !file.Uses(p.Name, false) {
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
	for _, file := range files {
		if file.Scope == "library" && file.Changed() {
			if err := s.ensureNotReadOnly(file.Path); err != nil {
				p.problem("%s", err)
			}
		}
	}
}

func (s *Server) planLibraryModels(ctx context.Context, p *variablePlan, files map[string]*presets.LinkFile) {
	var listed *worker.ModelsResponse
	err := s.ensureWorkerRunning()
	if err == nil {
		listed, err = s.worker.ListModels(ctx)
	}
	// Include models known only from a presets file. Discovery can miss a
	// broken model entirely, even when its Base requires a source edit.
	models := map[string]worker.ModelInfo{}
	var listError string
	if err != nil {
		listError = err.Error()
	} else {
		listError = listed.LibraryErrors[p.LibraryID]
		if !listed.OK {
			listError = cmp.Or(listError, listed.Error, "Cannot list models")
		}
		for _, m := range listed.Models {
			if modelLibrary(m.ID) == p.LibraryID {
				models[m.ID] = m
			}
		}
	}
	for id := range files {
		if _, found := models[id]; !found {
			models[id] = worker.ModelInfo{ID: id, ParseError: cmp.Or(listError, "Model was not listed")}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(models)) {
		m, file := models[id], files[id]
		if m.ParseError == "" && m.Parametric != nil && !*m.Parametric {
			if !file.Uses(p.Name, false) {
				continue
			}
			m.ParseError = "Model has no parameter schema"
		}
		s.planLibraryModel(ctx, p, m, file)
	}
}

func (s *Server) planLibraryModel(ctx context.Context, p *variablePlan, m worker.ModelInfo, file *presets.LinkFile) {
	var schema *worker.SchemaResponse
	reason := m.ParseError
	if reason == "" {
		var err error
		schema, err = s.worker.GetSchema(ctx, m.ID)
		if err != nil {
			reason = err.Error()
		} else if !schema.OK {
			reason = cmp.Or(schema.Error, "Schema unavailable")
		}
	}
	needsDefault := p.Action != "rename" && file.Uses(p.Name, true)
	if reason != "" {
		p.unchecked(m, reason)
		if needsDefault {
			p.problem("%s: cannot check linked Base defaults: %s", m.ID, reason)
		}
		return
	}
	m.Name = cmp.Or(m.Name, schema.Model.Name, fallbackModelName(m.ID))
	value := p.before.Libraries[p.LibraryID][p.Name].Value
	if p.libraryValueChanged() {
		value = p.after.Libraries[p.LibraryID][p.Name].Value
	}
	// A direct Base link is known from disk even when a component cannot
	// resolve. Check its literal separately from the effective preset links.
	changesSource := false
	if needsDefault {
		params, skipped := file.LinkedDefaults(p.Name, value, schema.Defaults)
		skipped = slices.DeleteFunc(skipped, func(path string) bool {
			var literal float64
			field := findFieldByPath(schema.Fields, path)
			return field != nil && json.Unmarshal(field.Default, &literal) == nil && literal == value
		})
		if len(skipped) > 0 {
			p.unchecked(m, fmt.Sprintf("Skipped source changes for %s because the group is off by default", strings.Join(skipped, ", ")))
		}
		if len(params) > 0 {
			var err error
			changesSource, err = s.planLiterals(ctx, p, m.ID, params)
			if err != nil {
				p.problem("%s: %s", m.ID, err)
			}
		}
	}
	if err := s.planLibraryPresets(ctx, p, m, schema, file, value); err != nil {
		p.unchecked(m, err.Error())
		if changesSource {
			p.problem("%s: cannot verify linked Base edits: %s", m.ID, err)
		}
	}
}

func (s *Server) planLibraryPresets(ctx context.Context, p *variablePlan, m worker.ModelInfo, schema *worker.SchemaResponse, file *presets.LinkFile, value float64) error {
	list, err := listLibraryPresets(m.ID, schema)
	if err != nil {
		return err
	}
	bundles, err := s.loadComponentBundles(ctx, m.ID, schema.Fields, true)
	if err != nil {
		return err
	}
	// Resolve the library as distributed. A local layer or override must
	// neither conceal an affected preset nor mark an unrelated one.
	catalog := p.before
	changed := p.libraryValueChanged()
	if changed {
		catalog = p.after
	}
	resolved, err := s.resolvePresets(ctx, m.ID, schema, list, bundles, catalog, true)
	if err != nil {
		return err
	}
	if resolved.PresetLinks == nil {
		return errors.New("worker did not return resolved links")
	}
	// Only this variable's number changes, so the one error that can be new is a
	// fraction in an integer field. With a fraction before, the field had it already.
	before, existed := p.before.Libraries[p.LibraryID][p.Name]
	canBreak := changed && !(existed && math.Trunc(before.Value) != before.Value)
	for _, preset := range list {
		if preset.Source == "user" {
			continue
		}
		key := preset.Key
		var paths []string
		for path, link := range resolved.AllLinks(key) {
			if link != p.Name {
				continue
			}
			paths = append(paths, path)
			// Base's own links also write their number in the source.
			writesLiteral := key == "base" && p.Action != "rename" && preset.Links[path] == p.Name
			if canBreak || writesLiteral {
				p.checkInteger(schema, m.ID, key, path, value)
			}
		}
		if len(paths) == 0 {
			continue
		}
		slices.Sort(paths)
		p.impact.Presets = append(p.impact.Presets, VariablePresetImpact{
			ModelID: m.ID, ModelName: m.Name, PresetKey: key, PresetLabel: preset.Label,
			FieldPaths: paths, ResetsVerification: changed && file.ResetVerification(key),
		})
	}
	return nil
}

func (s *Server) planLiterals(ctx context.Context, p *variablePlan, id string, params map[string]any) (bool, error) {
	preview, err := s.worker.UpdateDefaults(ctx, id, params, nil, nil, true, "")
	if err != nil {
		return false, err
	}
	if !preview.OK {
		p.problem("%s: %s", id, cmp.Or(preview.Error, "cannot preview defaults"))
	}
	for _, u := range preview.Unsupported {
		p.problem("%s (%s): %s", id, u.Path, u.Reason)
	}
	if len(preview.Changes) == 0 {
		return false, nil
	}
	if preview.File == "" || preview.SHA256 == "" || !isPathInside(preview.File, p.root) {
		return false, errors.New("missing or invalid source file or hash")
	}
	if err := s.ensureNotReadOnly(preview.File); err != nil {
		return false, err
	}
	if err := ensureNoSymlinkTree(p.root, preview.File); err != nil {
		return false, err
	}
	for _, c := range preview.Changes {
		p.impact.SourceChanges = append(p.impact.SourceChanges, VariableSourceChange{File: preview.File, Line: c.Line, Path: c.Path, Before: c.OldLiteral, After: c.NewLiteral})
	}
	p.sources = append(p.sources, sourceEdit{ModelID: id, File: preview.File, SHA256: preview.SHA256, Params: params})
	return true, nil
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

func (s *Server) resolveUserPresets(ctx context.Context, id string, catalog variables.Catalog) (*worker.ResolvedPresets, error) {
	if err := s.ensureWorkerRunning(); err != nil {
		return nil, err
	}
	schema, err := s.worker.CachedSchema(ctx, id)
	if err != nil {
		return nil, err
	}
	if !schema.OK {
		return nil, errors.New(cmp.Or(schema.Error, "Schema unavailable"))
	}
	list, err := listPresets(id, schema)
	if err != nil {
		return nil, err
	}
	bundles, err := s.loadComponentBundles(ctx, id, schema.Fields, false)
	if err != nil {
		return nil, err
	}
	return s.resolvePresets(ctx, id, schema, list, bundles, catalog, false)
}

// A user's verification can be on a user preset, a layer, or a library
// preset with only an override. Resolve once if inheritance is possible.
// Direct user links can be checked even without the model's schema.
func (s *Server) planUserVerification(ctx context.Context, p *variablePlan, file *presets.LinkFile, resolve bool) {
	id := file.ModelID
	var resolved *worker.ResolvedPresets
	for key, entry := range file.Entries() {
		if v := presets.NormalizeVerification(entry.Verification); v == nil || v.Status == presets.StatusUnverified {
			continue
		}
		if resolve {
			resolve = false
			var err error
			resolved, err = s.resolveUserPresets(ctx, id, p.before)
			if err != nil {
				p.unchecked(worker.ModelInfo{ID: id}, err.Error())
			}
		}
		links := entry.Links
		if resolved != nil {
			links = resolved.AllLinks(key)
		}
		for path, link := range links {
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
			result, err := s.worker.UpdateDefaults(ctx, edit.ModelID, edit.Params, nil, nil, false, edit.SHA256)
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
