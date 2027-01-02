package variables

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
)

// Store manages thread-safe loading, watching, and atomic persistence of <config>/variables.json.
type Store struct {
	mu                sync.RWMutex
	path              string
	file              UserVariablesFile
	loadErr           error
	readFailed        bool
	corruptBackupPath string
	lastBackedUp      []byte
}

// NewFailedStore returns a non-nil Store recording a fatal initialization or read error.
// Reads return empty state with LoadError() and ReadError() set; Reload() retries reading when
// path is non-empty; writes refuse with the recorded error until the file becomes readable.
func NewFailedStore(path string, err error) *Store {
	cleaned := ""
	if strings.TrimSpace(path) != "" {
		cleaned = filepath.Clean(path)
	}
	if err == nil {
		err = errors.New("variables store unavailable")
	}
	return &Store{
		path:       cleaned,
		file:       emptyFile(),
		loadErr:    err,
		readFailed: true,
	}
}

// NewStore opens the user variables file beside config.json.
func NewStore() (*Store, error) {
	p, err := config.VariablesFilePath()
	if err != nil {
		return nil, err
	}
	return NewStoreAt(p)
}

// NewStoreAt opens the user variables file at path without creating it if missing.
// If an existing file is corrupt, NewStoreAt backs it up to <path>.corrupt.<timestamp>,
// preserves the original file on disk, records LoadError(), and initializes empty state in memory.
func NewStoreAt(path string) (*Store, error) {
	s := &Store{
		path: filepath.Clean(path),
		file: emptyFile(),
	}

	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}

	loaded, parseErr := ParseUserVariables(data)
	if parseErr != nil {
		s.loadErr = parseErr
		s.corruptBackupPath = backupCorruptVariables(s.path, data)
		s.lastBackedUp = bytes.Clone(data)
		return s, nil
	}
	s.file = loaded
	return s, nil
}

func emptyFile() UserVariablesFile {
	return UserVariablesFile{
		Global:    map[string]Variable{},
		Libraries: map[string]map[string]Variable{},
	}
}

func backupCorruptVariables(origPath string, data []byte) string {
	ts := time.Now().UTC().Format("20060102T150405Z")
	candidate := fsutil.UniquePath(fmt.Sprintf("%s.corrupt.%s", origPath, ts))
	if err := fsutil.WriteFileAtomic(candidate, data, 0o600); err != nil {
		return ""
	}
	return candidate
}

// Path returns the path of the backing variables.json file.
func (s *Store) Path() string {
	return s.path
}

// LoadError returns any parse/schema or read error encountered when loading or reloading variables.json.
func (s *Store) LoadError() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadErr
}

// ReadError returns the underlying error when variables.json could not be read at all (as opposed to
// corrupt JSON that was backed up), in which case writes are refused until the file becomes readable.
func (s *Store) ReadError() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.readFailed {
		return nil
	}
	return s.loadErr
}

// CorruptBackupPath returns the backup file path created when a corrupt variables.json was detected.
func (s *Store) CorruptBackupPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.corruptBackupPath
}

// Reload re-reads variables.json from disk. If the file was removed, state resets to empty cleanly.
// If the file is corrupt, Reload preserves it on disk, backs it up once, records LoadError(), and
// returns the parse error.
func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.path == "" {
		return s.loadErr
	}

	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			s.file = emptyFile()
			s.loadErr = nil
			s.readFailed = false
			s.corruptBackupPath = ""
			s.lastBackedUp = nil
			return nil
		}
		s.file = emptyFile()
		s.loadErr = err
		s.readFailed = true
		return err
	}

	loaded, parseErr := ParseUserVariables(data)
	if parseErr != nil {
		s.file = emptyFile()
		s.loadErr = parseErr
		s.readFailed = false
		if s.corruptBackupPath == "" || !bytes.Equal(s.lastBackedUp, data) {
			s.corruptBackupPath = backupCorruptVariables(s.path, data)
			s.lastBackedUp = bytes.Clone(data)
		}
		return parseErr
	}
	s.file = loaded
	s.loadErr = nil
	s.readFailed = false
	s.corruptBackupPath = ""
	s.lastBackedUp = nil
	return nil
}

// Get returns a deep copy of the current user variables file.
func (s *Store) Get() UserVariablesFile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneFile(s.file)
}

// GlobalValues returns a flat copy of global variable names to their numeric values.
func (s *Store) GlobalValues() map[string]float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]float64, len(s.file.Global))
	for k, v := range s.file.Global {
		out[k] = v.Value
	}
	return out
}

// CreateGlobal adds a new global variable, rejecting invalid names, non-finite values, and duplicates.
func (s *Store) CreateGlobal(name string, v Variable) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	if err := ValidateValue(v.Value); err != nil {
		return err
	}
	v = normalizeVariable(v)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readFailed {
		return s.loadErr
	}
	if _, exists := s.file.Global[name]; exists {
		return ErrVariableExists
	}
	next := cloneFile(s.file)
	next.Global[name] = v
	return s.commitLocked(next)
}

// UpdateGlobal updates an existing global variable's value, unit, and description.
func (s *Store) UpdateGlobal(name string, v Variable) error {
	if err := ValidateValue(v.Value); err != nil {
		return err
	}
	v = normalizeVariable(v)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readFailed {
		return s.loadErr
	}
	if _, exists := s.file.Global[name]; !exists {
		return ErrVariableNotFound
	}
	next := cloneFile(s.file)
	next.Global[name] = v
	return s.commitLocked(next)
}

// RenameGlobal renames an existing global variable from oldName to newName.
func (s *Store) RenameGlobal(oldName, newName string) error {
	if err := ValidateName(newName); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readFailed {
		return s.loadErr
	}
	existing, exists := s.file.Global[oldName]
	if !exists {
		return ErrVariableNotFound
	}
	if oldName == newName {
		return nil
	}
	if _, taken := s.file.Global[newName]; taken {
		return ErrVariableExists
	}
	next := cloneFile(s.file)
	delete(next.Global, oldName)
	next.Global[newName] = existing
	return s.commitLocked(next)
}

// DeleteGlobal removes an existing global variable and returns its value prior to deletion.
func (s *Store) DeleteGlobal(name string) (Variable, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readFailed {
		return Variable{}, s.loadErr
	}
	existing, exists := s.file.Global[name]
	if !exists {
		return Variable{}, ErrVariableNotFound
	}
	next := cloneFile(s.file)
	delete(next.Global, name)
	if err := s.commitLocked(next); err != nil {
		return Variable{}, err
	}
	return existing, nil
}

func (s *Store) commitLocked(next UserVariablesFile) error {
	if len(next.Global) == 0 && len(next.Libraries) == 0 {
		if err := os.Remove(s.path); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else {
		// Omit empty maps cleanly on disk while preserving any populated libraries map.
		onDisk := UserVariablesFile{}
		if len(next.Global) > 0 {
			onDisk.Global = next.Global
		}
		if len(next.Libraries) > 0 {
			onDisk.Libraries = next.Libraries
		}
		data, err := json.MarshalIndent(onDisk, "", "  ")
		if err != nil {
			return err
		}
		if err := fsutil.WriteFileAtomic(s.path, append(data, '\n'), 0o644); err != nil {
			return err
		}
	}
	s.file = next
	s.loadErr = nil
	s.corruptBackupPath = ""
	s.lastBackedUp = nil
	return nil
}
