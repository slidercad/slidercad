// Package openmodel lets slidercad-cli see which model is open in the desktop app.
//
// Each running app keeps a small state file, and beside it a lock file that it holds locked until it
// quits. The system releases the lock however the app ends, so a state file left by a crash is never
// taken for a running app.
package openmodel

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/filelock"
	"github.com/slidercad/slidercad/internal/fsutil"
)

const (
	lockSuffix  = ".lock"
	stateSuffix = ".json"
)

// ErrClosed is returned by Set once the app is quitting.
var ErrClosed = errors.New("the open model is no longer published")

// State is the model on screen. The zero value means that none is open.
//
//ts:export OpenModelReport
type State struct {
	Model string `json:"model"`
	// Preset is the key of the selected preset, "base" for Base. Empty while the model is loading or
	// when it could not be loaded.
	Preset string `json:"preset,omitempty"`
	// Layout is the key of the export layout on screen, empty for the assembled parts.
	Layout string `json:"layout,omitempty"`
	// Params are the current values, whole rather than only the changed ones.
	Params json.RawMessage `json:"params,omitempty"`
	// ComponentPresets is the preset each linked component or spec group is on, by the group's path.
	ComponentPresets map[string]string `json:"component_presets,omitempty"`
	// Error is what the app says failed, absent when nothing has or a build is still running.
	Error *ScreenError `json:"error,omitempty"`
	// Selection holds the faces or edges selected in the 3D viewport, empty when nothing is selected.
	Selection []SelectedElement `json:"selection,omitempty"`
}

// SelectedKind is the topology kind of a viewport selection.
//
//ts:export SelectedKind
type SelectedKind string

const (
	// SelectedFace is a B-Rep face selected in the viewport.
	SelectedFace SelectedKind = "face"
	// SelectedEdge is a B-Rep edge selected in the viewport.
	SelectedEdge SelectedKind = "edge"
)

// SelectedBounds is the world-space axis-aligned bounding box of a selected element, in mm.
//
//ts:export SelectedBounds
type SelectedBounds struct {
	Min  []float64 `json:"min"`
	Max  []float64 `json:"max"`
	Size []float64 `json:"size"`
}

// SelectedElement describes one face or edge selected in the 3D viewport, from exact B-Rep inspection.
//
//ts:export SelectedElement
type SelectedElement struct {
	Part      string          `json:"part"`
	PartID    string          `json:"part_id"`
	Reference bool            `json:"reference,omitempty"`
	Kind      SelectedKind    `json:"kind"`
	Index     int             `json:"index"`
	Geometry  string          `json:"geometry"`
	Bounds    *SelectedBounds `json:"bounds,omitempty"`
	Center    []float64       `json:"center,omitempty"`
	Normal    []float64       `json:"normal,omitempty"`
	Axis      []float64       `json:"axis,omitempty"`
	Direction []float64       `json:"direction,omitempty"`
	Start     []float64       `json:"start,omitempty"`
	End       []float64       `json:"end,omitempty"`
	Area      *float64        `json:"area,omitempty"`
	Length    *float64        `json:"length,omitempty"`
	Radius    *float64        `json:"radius,omitempty"`
	Diameter  *float64        `json:"diameter,omitempty"`
	// MinDiameter and MaxDiameter are those of a cone at its two ends, which has no single one.
	MinDiameter *float64 `json:"min_diameter,omitempty"`
	MaxDiameter *float64 `json:"max_diameter,omitempty"`
	MajorRadius *float64 `json:"major_radius,omitempty"`
	MinorRadius *float64 `json:"minor_radius,omitempty"`
	ArcDegrees  *float64 `json:"arc_degrees,omitempty"`
	Curvature   string   `json:"curvature,omitempty"`
}

// ScreenErrorStage is what failed.
type ScreenErrorStage string

const (
	// StageLoad is a model that could not be read or imported.
	StageLoad ScreenErrorStage = "load"
	// StageBuild is a build of the values on screen that failed.
	StageBuild ScreenErrorStage = "build"
	// StageLayout is an export layout that failed on parts that built.
	StageLayout ScreenErrorStage = "layout"
	// StageReference is reference geometry that failed beside a part that built.
	StageReference ScreenErrorStage = "reference"
)

// ScreenError is a failure of the model on screen.
type ScreenError struct {
	Stage   ScreenErrorStage `json:"stage"`
	Message string           `json:"message"`
	// Summary says in plain words what a geometry failure the app recognises usually means.
	Summary   string `json:"summary,omitempty"`
	Traceback string `json:"traceback,omitempty"`
}

// Publisher is this app's state file.
type Publisher struct {
	mu        sync.Mutex
	lock      *os.File // nil once closed
	statePath string
}

// Publish starts a state file in dir, with no model open, and clears away what crashed apps left there.
func Publish(dir string) (*Publisher, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	removeLeftovers(dir)
	lock, err := createLock(dir)
	if err != nil {
		return nil, err
	}
	p := &Publisher{lock: lock, statePath: statePathFor(lock.Name())}
	if err := p.Set(State{}); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// createLock makes a lock file in dir and locks it.
func createLock(dir string) (*os.File, error) {
	for {
		lock, err := os.CreateTemp(dir, "app-*"+lockSuffix)
		if err != nil {
			return nil, err
		}
		if err := filelock.Exclusive(lock, true); err != nil {
			_ = lock.Close()
			_ = os.Remove(lock.Name())
			return nil, fmt.Errorf("lock %s: %w", lock.Name(), err)
		}
		// Until it was locked, another app that is starting could take it for a leftover and remove it.
		if _, err := os.Stat(lock.Name()); !errors.Is(err, fs.ErrNotExist) {
			return lock, nil
		}
		_ = lock.Close()
	}
}

// Set replaces the published state.
func (p *Publisher) Set(state State) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lock == nil {
		return ErrClosed
	}
	return fsutil.WriteFileAtomic(p.statePath, data, 0o600)
}

// Close removes the state file and gives up the lock.
func (p *Publisher) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lock == nil {
		return
	}
	_ = os.Remove(p.statePath)
	_ = p.lock.Close()
	_ = os.Remove(p.lock.Name())
	p.lock = nil
}

// Latest returns the state file in dir of the running app whose open model changed last, or "" when
// no app is running.
func Latest(dir string) string {
	latest, latestChange := "", time.Time{}
	for _, lockPath := range lockFiles(dir) {
		statePath := statePathFor(lockPath)
		info, err := os.Stat(statePath)
		if err != nil || !isHeld(lockPath) {
			continue
		}
		if latest == "" || info.ModTime().After(latestChange) {
			latest, latestChange = statePath, info.ModTime()
		}
	}
	return latest
}

func statePathFor(lockPath string) string {
	return strings.TrimSuffix(lockPath, lockSuffix) + stateSuffix
}

func lockFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), lockSuffix) {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	return paths
}

// isHeld reports whether a running app holds the lock. It asks for a shared lock, so that two
// commands looking at once do not take each other for the app.
func isHeld(lockPath string) bool {
	f, err := os.Open(lockPath)
	if err != nil {
		return false
	}
	defer f.Close()
	return errors.Is(filelock.Shared(f), filelock.ErrHeld)
}

// removeLeftovers removes the files of apps that no longer run. It holds each lock meanwhile, so an app that
// has just made its lock file finds out once it gets the lock itself.
func removeLeftovers(dir string) {
	for _, lockPath := range lockFiles(dir) {
		f, err := os.OpenFile(lockPath, os.O_RDWR, 0)
		if err != nil {
			continue
		}
		if filelock.Exclusive(f, false) != nil {
			_ = f.Close()
			continue
		}
		_ = os.Remove(statePathFor(lockPath))
		err = os.Remove(lockPath)
		_ = f.Close()
		if err != nil {
			// Windows removes a file only once nobody has it open, which spares one an app has just made.
			_ = os.Remove(lockPath)
		}
	}
}
