package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/proctree"
)

const (
	MinBuild123dMajor   = 0
	MinBuild123dMinor   = 12
	MinBuild123dVersion = "0.12"

	// MinPythonMinor is the oldest Python 3 SliderCAD runs models on: the floor of the slidercad
	// package it puts on every interpreter's path.
	MinPythonMinor = 11
)

// PythonCandidate describes a discovered Python interpreter and its CAD readiness.
type PythonCandidate struct {
	Path               string `json:"path"`
	Source             string `json:"source"` // configured, studio_venv, library_venv, path, conda, pyenv, system
	SourceDetail       string `json:"source_detail,omitempty"`
	Version            string `json:"version"`
	VersionOK          bool   `json:"version_ok"`
	HasBuild123d       bool   `json:"has_build123d"`
	Build123dVersion   string `json:"build123d_version,omitempty"`
	Build123dVersionOK bool   `json:"build123d_version_ok"`
	// Build123dTested is false when the installed build123d is newer than SliderCAD has been tested with.
	Build123dTested  bool   `json:"build123d_tested"`
	HasOCPTessellate bool   `json:"has_ocp_tessellate"`
	SysPrefix        string `json:"-"`
	Error            string `json:"error,omitempty"`
}

// ProbeResult summarizes Python, uv, and shared SliderCAD venv readiness across libraries.
type ProbeResult struct {
	Candidates           []PythonCandidate `json:"candidates"`
	Recommended          *PythonCandidate  `json:"recommended,omitempty"`
	HasUV                bool              `json:"has_uv"`
	ManagedPythonVersion string            `json:"managed_python_version"`
	OS                   string            `json:"os"`
	StudioVenvDir        string            `json:"studio_venv_dir"`
	RequirementsFiles    []string          `json:"requirements_files"`
	// Build123dTestedUpTo is the newest build123d minor SliderCAD has been tested with.
	Build123dTestedUpTo string `json:"build123d_tested_up_to"`
}

const probeSnippet = `import importlib.metadata, importlib.util, json, sys
def _ver(pkg):
    try:
        return importlib.metadata.version(pkg)
    except Exception:
        return ""
print(json.dumps({
    "executable": sys.executable,
    "sys_prefix": sys.prefix,
    "version": "%d.%d.%d" % sys.version_info[:3],
    "has_build123d": importlib.util.find_spec("build123d") is not None,
    "build123d_version": _ver("build123d"),
    "has_ocp_tessellate": importlib.util.find_spec("ocp_tessellate") is not None,
}))`

type probeJSON struct {
	Executable       string `json:"executable"`
	SysPrefix        string `json:"sys_prefix"`
	Version          string `json:"version"`
	HasBuild123d     bool   `json:"has_build123d"`
	Build123dVersion string `json:"build123d_version"`
	HasOCPTessellate bool   `json:"has_ocp_tessellate"`
}

// Probe inspects library roots and discovers candidate Python interpreters plus uv availability.
func Probe(ctx context.Context, libraryRoots []string, explicitPython string) ProbeResult {
	studioVenv, _ := config.StudioVenvDir()
	res := ProbeResult{
		Candidates:           []PythonCandidate{},
		ManagedPythonVersion: ManagedPythonVersion,
		OS:                   runtime.GOOS,
		StudioVenvDir:        studioVenv,
		RequirementsFiles:    FindRequirementsFiles(libraryRoots),
		Build123dTestedUpTo:  Build123dTestedUpTo,
	}

	_, res.HasUV = FindUV()

	raw := collectCandidatePaths(ctx, libraryRoots, explicitPython)
	if len(raw) == 0 {
		return res
	}

	probed := make([]PythonCandidate, len(raw))
	var wg sync.WaitGroup
	for i, rc := range raw {
		wg.Add(1)
		go func(idx int, c rawCandidate) {
			defer wg.Done()
			probed[idx] = ProbeExecutable(ctx, c.path, c.source, c.detail)
		}(i, rc)
	}
	wg.Wait()

	// Deduplicate by (sys_prefix, version) for valid candidates so /usr/bin/python3
	// and /usr/bin/python3.12 collapse to one entry while venv symlinks remain distinct.
	seenEnv := map[string]struct{}{}
	candidates := make([]PythonCandidate, 0, len(probed))
	for _, c := range probed {
		if c.Error != "" && c.Source != "configured" {
			continue
		}
		if c.Error == "" {
			envKey := strings.ToLower(filepath.Clean(c.SysPrefix)) + "|" + c.Version
			if _, dup := seenEnv[envKey]; dup {
				continue
			}
			seenEnv[envKey] = struct{}{}
		}
		candidates = append(candidates, c)
	}

	rankCandidates(candidates)
	res.Candidates = candidates
	res.Recommended = pickRecommended(candidates)
	return res
}

// probeTimeout bounds one interpreter probe. It is generous because the first
// launch of an interpreter on Windows can take several seconds while Defender
// scans it. A variable so tests can shorten it.
var probeTimeout = 15 * time.Second

// ProbeExecutable runs a fast metadata probe against a single Python executable.
func ProbeExecutable(ctx context.Context, pythonPath, source, sourceDetail string) PythonCandidate {
	cleanPath := config.ExpandPath(pythonPath)
	cand := PythonCandidate{
		Path:         cleanPath,
		Source:       source,
		SourceDetail: sourceDetail,
	}
	if cleanPath == "" {
		cand.Error = "empty python path"
		return cand
	}

	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, cleanPath, "-c", probeSnippet)
	proctree.HideConsole(cmd)
	// Stop waiting for output shortly after a timeout kill, even if a child
	// process the interpreter started still holds stdout open.
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		// A killed process exits 1 on Windows, so without this check a slow
		// start would be reported as a bare "exit status 1".
		if ctx.Err() == nil && errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
			cand.Error = fmt.Sprintf("Python did not respond within %s", probeTimeout)
			return cand
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		cand.Error = msg
		return cand
	}

	var parsed probeJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &parsed); err != nil {
		cand.Error = "invalid probe response: " + err.Error()
		return cand
	}

	if parsed.Executable != "" && !filepath.IsAbs(cleanPath) {
		cand.Path = parsed.Executable
	}
	cand.Version = parsed.Version
	cand.VersionOK = pythonVersionOK(parsed.Version)
	cand.HasBuild123d = parsed.HasBuild123d
	cand.Build123dVersion = parsed.Build123dVersion
	cand.Build123dVersionOK = cand.Build123dSupported()
	cand.Build123dTested = isBuild123dTested(cand.Build123dVersion)
	cand.HasOCPTessellate = parsed.HasOCPTessellate
	cand.SysPrefix = parsed.SysPrefix
	return cand
}

var build123dVerPrefixRe = regexp.MustCompile(`^\s*v?(\d+)\.(\d+)`)

func isBuild123dVersionOK(version string) bool {
	m := build123dVerPrefixRe.FindStringSubmatch(version)
	if len(m) != 3 {
		return false
	}
	maj, err1 := strconv.Atoi(m[1])
	min, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return false
	}
	return maj > MinBuild123dMajor || (maj == MinBuild123dMajor && min >= MinBuild123dMinor)
}

// Build123dSupported reports whether build123d is installed and meets the minimum version floor.
func (c PythonCandidate) Build123dSupported() bool {
	if !c.HasBuild123d {
		return false
	}
	if strings.TrimSpace(c.Build123dVersion) == "" {
		return true
	}
	return isBuild123dVersionOK(c.Build123dVersion)
}

// pythonVersionOK reports whether a Python version such as "3.14.2" meets MinPythonMinor.
func pythonVersionOK(version string) bool {
	major, minor, ok := parseMajorMinor(version)
	return ok && (major > 3 || major == 3 && minor >= MinPythonMinor)
}

func parseMajorMinor(version string) (int, int, bool) {
	parts := strings.Split(strings.TrimSpace(version), ".")
	if len(parts) < 2 {
		return 0, 0, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return maj, min, true
}

// CanRender reports whether a candidate can actually serve a render: a supported Python
// with build123d (>= 0.12) and ocp_tessellate. The worker tessellates only through
// ocp_tessellate, so an interpreter without it cannot produce viewport geometry.
func (c PythonCandidate) CanRender() bool {
	return c.Error == "" && c.VersionOK && c.Build123dSupported() && c.HasOCPTessellate
}
