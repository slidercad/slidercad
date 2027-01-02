package variables

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

const (
	Global      = "global"
	UserLibrary = "user_library"
	Library     = "library"
)

// Entries is one scope. The same edits can be planned on a copy or committed to disk.
type Entries map[string]Variable

func (entries Entries) Set(name string, v Variable, create bool) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	if err := ValidateValue(v.Value); err != nil {
		return err
	}
	_, found := entries[name]
	if create && found {
		return ErrVariableExists
	}
	if !create && !found {
		return ErrVariableNotFound
	}
	entries[name] = normalizeVariable(v)
	return nil
}

func (entries Entries) Rename(name, target string) error {
	if err := ValidateName(target); err != nil {
		return err
	}
	v, found := entries[name]
	if !found {
		return ErrVariableNotFound
	}
	if _, taken := entries[target]; taken && name != target {
		return ErrVariableExists
	}
	delete(entries, name)
	entries[target] = v
	return nil
}

func (entries Entries) Delete(name string) error {
	if _, found := entries[name]; !found {
		return ErrVariableNotFound
	}
	delete(entries, name)
	return nil
}

func LibraryPath(root string) string { return filepath.Join(root, "variables.json") }

func parseLibrary(data []byte) (Entries, error) {
	root, err := parseObject(bytes.TrimPrefix(data, []byte("\ufeff")), "variables.json")
	if err != nil {
		return nil, err
	}
	if raw, ok := root["variables"]; ok {
		return parseVariableMap(raw, "variables")
	}
	return Entries{}, nil
}

// ReadLibrary preserves a backup of corrupt data only on attempted edits,
// never during discovery or in a read-only library.
func ReadLibrary(root string, forEdit bool) (Entries, error) {
	path := LibraryPath(root)
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Entries{}, nil
	}
	if err != nil {
		return nil, err
	}
	current, err := parseLibrary(raw)
	if err != nil {
		if !forEdit {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		backup := backupCorruptVariables(path, raw)
		if backup == "" {
			return nil, fmt.Errorf("cannot back up %s: %w", path, err)
		}
		return nil, fmt.Errorf("repair %s before editing (backup %s): %w", path, backup, err)
	}
	return current, nil
}

// WriteLibrary checks the file again immediately before writing. A broken shared
// file must be repaired by its owner, even after a successful backup.
func WriteLibrary(root string, before, after Entries) error {
	path := LibraryPath(root)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return fmt.Errorf("library folder %q is unavailable", root)
	}
	current, err := ReadLibrary(root, true)
	if err != nil {
		return err
	}
	if !maps.Equal(current, before) {
		return fmt.Errorf("%s changed since it was read", path)
	}
	if after == nil {
		after = Entries{}
	}
	data, err := json.MarshalIndent(struct {
		Variables Entries `json:"variables"`
	}{after}, "", "  ")
	if err != nil {
		return err
	}
	if _, err := parseLibrary(data); err != nil {
		return err
	}
	return fsutil.WriteFileAtomicIfChanged(path, append(data, '\n'), 0o644)
}

// Catalog is one snapshot for resolving names and preparing worker requests.
type Catalog struct {
	User      UserVariablesFile
	Libraries map[string]Entries
	Errors    map[string]error
}

func (s *Store) Catalog(roots map[string]string) Catalog {
	c := Catalog{User: s.Get(), Libraries: map[string]Entries{}, Errors: map[string]error{}}
	for id, root := range roots {
		entries, err := ReadLibrary(root, false)
		if err != nil {
			c.Errors[id] = err
			entries = Entries{}
		}
		c.Libraries[id] = entries
	}
	return c
}

func (c Catalog) Scope(scope, id string) Entries {
	switch scope {
	case Global:
		return c.User.Global
	case UserLibrary:
		return c.User.Libraries[id]
	case Library:
		return c.Libraries[id]
	}
	return nil
}

func (c Catalog) Resolve(id, name string) (Variable, string) {
	for _, scope := range []string{UserLibrary, Global, Library} {
		if v, ok := c.Scope(scope, id)[name]; ok {
			return v, scope
		}
	}
	return Variable{}, ""
}

func (c Catalog) Overridden(id, name string) bool {
	own, defined := c.Libraries[id][name]
	v, _ := c.Resolve(id, name)
	return defined && v.Value != own.Value
}

// HasOverrides includes foreign libraries since their components may be inherited.
func (c Catalog) HasOverrides() bool {
	for id, entries := range c.Libraries {
		for name := range entries {
			if c.Overridden(id, name) {
				return true
			}
		}
	}
	return false
}

type Values map[string]map[string]float64

// Values returns both maps even for libraries with no definitions of their own.
func (c Catalog) Values() (effective, own Values) {
	effective, own = Values{}, Values{}
	for id, entries := range c.Libraries {
		own[id] = map[string]float64{}
		for name, v := range entries {
			own[id][name] = v.Value
		}
		effective[id] = maps.Clone(own[id])
		for _, user := range []Entries{c.User.Global, c.User.Libraries[id]} {
			for name := range user {
				v, _ := c.Resolve(id, name)
				effective[id][name] = v.Value
			}
		}
	}
	return
}

// Add copies only user-only definitions. Existing shared values require a
// separate, confirmed variable change.
func (c Catalog) Add(id string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	if err := c.Errors[id]; err != nil {
		return err
	}
	entries := c.Libraries[id]
	if entries == nil {
		return errors.New("unknown library")
	}
	for _, name := range names {
		v, scope := c.Resolve(id, name)
		if scope == "" {
			return fmt.Errorf("%s: %w", name, ErrVariableNotFound)
		}
		if err := entries.Set(name, v, true); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// SplitLink resolves the optional library qualifier on a worker link.
func SplitLink(id, link string) (string, string) {
	if lib, name, qualified := strings.Cut(link, "/"); qualified {
		return lib, name
	}
	return id, link
}
