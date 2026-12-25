package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/fsutil"
)

// Store manages thread-safe loading and saving of Config.
type Store struct {
	mu                sync.RWMutex
	path              string
	cfg               Config
	loadErr           error
	corruptBackupPath string
}

// Load reads config.json at path for a process that must not write anything, such as
// slidercad-cli. Unlike NewStore it neither creates folders nor backs up a corrupt file.
// A missing file returns an error satisfying errors.Is(err, fs.ErrNotExist).
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return parseConfigBytes(data)
}

func parseConfigBytes(data []byte) (Config, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return Config{}, errors.New("config.json is empty")
	}
	var rawObj map[string]json.RawMessage
	if err := json.Unmarshal(data, &rawObj); err != nil {
		return Config{}, err
	}
	if rawObj == nil {
		return Config{}, errors.New("config.json must contain a JSON object")
	}
	loaded := defaultConfig()
	if err := json.Unmarshal(data, &loaded); err != nil {
		return Config{}, err
	}
	normalizeConfig(&loaded)
	return loaded, nil
}

func backupCorruptConfig(origPath string, data []byte) string {
	ts := time.Now().UTC().Format("20060102T150405Z")
	candidate := fsutil.UniquePath(fmt.Sprintf("%s.corrupt.%s", origPath, ts))
	if err := fsutil.WriteFileAtomic(candidate, data, 0o600); err != nil {
		return ""
	}
	return candidate
}

// NewStore loads existing config from disk or initializes defaults.
// If an existing config.json is corrupt, NewStore backs it up to
// config.json.corrupt.<timestamp>, preserves the original file on disk,
// records LoadError(), and initializes clean defaults in memory.
func NewStore() (*Store, error) {
	if _, err := ConfigDir(); err != nil {
		return nil, err
	}
	p, err := FilePath()
	if err != nil {
		return nil, err
	}
	s := &Store{
		path: p,
		cfg:  defaultConfig(),
	}

	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}

	loaded, parseErr := parseConfigBytes(data)
	if parseErr != nil {
		s.loadErr = parseErr
		s.corruptBackupPath = backupCorruptConfig(p, data)
		return s, nil
	}
	s.cfg = loaded
	return s, nil
}

// LoadError returns any parse/schema error encountered when loading config.json at startup.
func (s *Store) LoadError() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadErr
}

// CorruptBackupPath returns the backup file path created when a corrupt config.json was detected.
func (s *Store) CorruptBackupPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.corruptBackupPath
}

// Get returns a deep copy of the current configuration.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

// Update atomically updates and persists configuration.
func (s *Store) Update(fn func(*Config)) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)
	fn(&next)
	normalizeConfig(&next)

	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return cloneConfig(s.cfg), err
	}
	if err := fsutil.WriteFileAtomic(s.path, append(data, '\n'), 0o644); err != nil {
		return cloneConfig(s.cfg), err
	}
	s.cfg = next
	s.loadErr = nil
	return cloneConfig(s.cfg), nil
}
