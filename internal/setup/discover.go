package setup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/config"
)

type rawCandidate struct {
	path   string
	source string
	detail string
}

var versionedPythonRe = regexp.MustCompile(`^python3\.(\d+)$`)

// isWindowsStoreStub returns true for Windows Store App Execution Alias python*.exe stubs.
func isWindowsStoreStub(p string) bool {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"))
	return strings.Contains(norm, "/microsoft/windowsapps/")
}

func collectCandidatePaths(ctx context.Context, libraryRoots []string, explicitPython string) []rawCandidate {
	var out []rawCandidate
	seenPath := map[string]struct{}{}

	add := func(p, source, detail string) {
		p = ExpandPath(p)
		if p == "" {
			return
		}
		if source != "configured" && isWindowsStoreStub(p) {
			return
		}
		if !filepath.IsAbs(p) {
			resolved, err := exec.LookPath(p)
			if err != nil {
				if source == "configured" {
					out = append(out, rawCandidate{path: p, source: source, detail: detail})
				}
				return
			}
			p = resolved
			if source != "configured" && isWindowsStoreStub(p) {
				return
			}
		} else {
			st, err := os.Stat(p)
			if err != nil || st.IsDir() {
				if source == "configured" {
					out = append(out, rawCandidate{path: p, source: source, detail: detail})
				}
				return
			}
		}
		key := filepath.Clean(p)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if _, dup := seenPath[key]; dup {
			return
		}
		seenPath[key] = struct{}{}
		out = append(out, rawCandidate{path: p, source: source, detail: detail})
	}

	studioPy := config.StudioVenvPython()

	// 1. Explicitly configured interpreter (preserve studio_venv label if it points to SliderCAD's managed venv)
	if strings.TrimSpace(explicitPython) != "" {
		source := "configured"
		if studioPy != "" {
			a := filepath.Clean(ExpandPath(explicitPython))
			b := filepath.Clean(studioPy)
			if runtime.GOOS == "windows" {
				if strings.EqualFold(a, b) {
					source = "studio_venv"
				}
			} else if a == b {
				source = "studio_venv"
			}
		}
		add(explicitPython, source, "")
	}

	// 2. Shared SliderCAD-managed virtual environment
	if studioPy != "" {
		add(studioPy, "studio_venv", "")
	}

	// 3. Existing virtual environments inside configured libraries
	for _, root := range libraryRoots {
		cleanRoot := ExpandPath(root)
		if cleanRoot == "" {
			continue
		}
		if venvPy := config.FindDirVenvPython(cleanRoot); venvPy != "" {
			add(venvPy, "library_venv", filepath.Base(cleanRoot))
		}
	}

	// 4. PATH lookups (default python3/python plus any versioned python3.X binaries)
	pathNames := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		pathNames = []string{"python", "python3"}
	}
	for _, name := range pathNames {
		if p, err := exec.LookPath(name); err == nil {
			add(p, "path", "")
		}
	}
	if runtime.GOOS != "windows" {
		for _, p := range findVersionedPythons(filepath.SplitList(os.Getenv("PATH"))) {
			add(p, "path", "")
		}
	}

	// 5. Conda, pyenv, and standard OS install locations
	home, _ := os.UserHomeDir()
	if condaPrefix := strings.TrimSpace(os.Getenv("CONDA_PREFIX")); condaPrefix != "" {
		if runtime.GOOS == "windows" {
			add(filepath.Join(condaPrefix, "python.exe"), "conda", "")
		} else {
			add(filepath.Join(condaPrefix, "bin", "python"), "conda", "")
		}
	}

	if runtime.GOOS == "windows" {
		for _, p := range discoverPyLauncherPaths(ctx) {
			add(p, "system", "")
		}
		if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
			matches, _ := filepath.Glob(filepath.Join(localAppData, "Programs", "Python", "Python3*", "python.exe"))
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			for _, m := range matches {
				add(m, "system", "")
			}
		}
		if home != "" {
			for _, dir := range []string{"miniconda3", "anaconda3", "miniforge3", "mambaforge"} {
				add(filepath.Join(home, dir, "python.exe"), "conda", "")
			}
		}
	} else {
		if home != "" {
			add(filepath.Join(home, ".pyenv", "shims", "python3"), "pyenv", "")
			pyenvMatches, _ := filepath.Glob(filepath.Join(home, ".pyenv", "versions", "*", "bin", "python3"))
			sort.Sort(sort.Reverse(sort.StringSlice(pyenvMatches)))
			for _, m := range pyenvMatches {
				add(m, "pyenv", "")
			}
			for _, dir := range []string{"miniconda3", "anaconda3", "miniforge3", "mambaforge"} {
				add(filepath.Join(home, dir, "bin", "python"), "conda", "")
			}
		}
		sysDirs := []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"}
		for _, dir := range sysDirs {
			add(filepath.Join(dir, "python3"), "system", "")
		}
		for _, p := range findVersionedPythons(sysDirs) {
			add(p, "system", "")
		}
	}

	return out
}

// findVersionedPythons scans directories for python3.<minor> binaries
// and returns them ordered by pythonMinorPriority (3.14 > 3.13 > 3.12 > 3.11 > 3.15+).
func findVersionedPythons(dirs []string) []string {
	type entry struct {
		path  string
		minor int
		prio  int
	}
	var found []entry
	seen := map[string]struct{}{}

	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			m := versionedPythonRe.FindStringSubmatch(e.Name())
			if len(m) != 2 {
				continue
			}
			minor, err := strconv.Atoi(m[1])
			if err != nil || minor < MinPythonMinor {
				continue
			}
			full := filepath.Join(dir, e.Name())
			if _, dup := seen[full]; dup {
				continue
			}
			seen[full] = struct{}{}
			found = append(found, entry{
				path:  full,
				minor: minor,
				prio:  pythonMinorPriority(3, minor),
			})
		}
	}

	sort.SliceStable(found, func(i, j int) bool {
		if found[i].prio != found[j].prio {
			return found[i].prio > found[j].prio
		}
		return found[i].minor > found[j].minor
	})
	out := make([]string, 0, len(found))
	for _, f := range found {
		out = append(out, f.path)
	}
	return out
}

func parsePyLauncherOutput(out string) []string {
	var paths []string
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		// py.exe -0p lines look like: " -V:3.12 *        C:\Python312\python.exe"
		if idx := strings.Index(line, "\t"); idx >= 0 {
			line = strings.TrimSpace(line[idx:])
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		// Path may contain spaces; look for token starting with drive letter or UNC
		exePath := ""
		for i, f := range fields {
			if len(f) >= 3 && f[1] == ':' && (f[2] == '\\' || f[2] == '/') {
				exePath = strings.Join(fields[i:], " ")
				break
			}
		}
		if exePath == "" {
			last := fields[len(fields)-1]
			if strings.HasSuffix(strings.ToLower(last), ".exe") {
				exePath = last
			}
		}
		if exePath != "" {
			paths = append(paths, strings.Trim(exePath, `"`))
		}
	}
	return paths
}

func discoverPyLauncherPaths(ctx context.Context) []string {
	pyExe, err := exec.LookPath("py.exe")
	if err != nil || pyExe == "" {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, pyExe, "-0p")
	configureCmd(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parsePyLauncherOutput(string(out))
}
