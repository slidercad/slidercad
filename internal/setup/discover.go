package setup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/proctree"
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

// candidateList collects the interpreters to probe, each path once.
type candidateList struct {
	found []rawCandidate
	seen  map[string]bool
}

// add appends an interpreter that exists. One the user configured is kept even when it is missing or a
// Store stub, so that its probe can say what is wrong with it.
func (l *candidateList) add(path, source, detail string) {
	path = config.ExpandPath(path)
	if path == "" {
		return
	}
	configured := source == "configured"
	resolved, ok := resolveInterpreter(path)
	if !ok {
		if configured {
			l.found = append(l.found, rawCandidate{path: path, source: source, detail: detail})
		}
		return
	}
	if !configured && isWindowsStoreStub(resolved) {
		return
	}
	key := fsutil.PathKey(resolved)
	if l.seen[key] {
		return
	}
	l.seen[key] = true
	l.found = append(l.found, rawCandidate{path: resolved, source: source, detail: detail})
}

func (l *candidateList) addAll(paths []string, source string) {
	for _, path := range paths {
		l.add(path, source, "")
	}
}

// resolveInterpreter looks a bare command up on PATH and checks that an absolute path is a file.
func resolveInterpreter(path string) (string, bool) {
	if !filepath.IsAbs(path) {
		resolved, err := exec.LookPath(path)
		return resolved, err == nil
	}
	st, err := os.Stat(path)
	return path, err == nil && !st.IsDir()
}

// collectCandidatePaths lists the interpreters on this computer. When two sources name the same path the
// first one labels it, so the order below matters.
func collectCandidatePaths(ctx context.Context, libraryRoots []string, explicitPython string) []rawCandidate {
	list := &candidateList{seen: map[string]bool{}}

	studioPython := config.StudioVenvPython()
	if config.SamePath(explicitPython, studioPython) {
		list.add(explicitPython, "studio_venv", "")
	} else {
		list.add(explicitPython, "configured", "")
	}
	list.add(studioPython, "studio_venv", "")

	for _, root := range libraryRoots {
		list.add(config.FindDirVenvPython(root), "library_venv", filepath.Base(config.ExpandPath(root)))
	}

	list.addAll(pathPythons(), "path")
	if condaPrefix := strings.TrimSpace(os.Getenv("CONDA_PREFIX")); condaPrefix != "" {
		list.add(condaPython(condaPrefix), "conda", "")
	}

	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		list.addWindowsLocations(ctx, home)
	} else {
		list.addUnixLocations(home)
	}
	return list.found
}

func (l *candidateList) addWindowsLocations(ctx context.Context, home string) {
	l.addAll(discoverPyLauncherPaths(ctx), "system")
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		l.addAll(globDescending(localAppData, "Programs", "Python", "Python3*", "python.exe"), "system")
	}
	l.addAll(homeCondaPythons(home), "conda")
}

func (l *candidateList) addUnixLocations(home string) {
	if home != "" {
		l.add(filepath.Join(home, ".pyenv", "shims", "python3"), "pyenv", "")
		l.addAll(globDescending(home, ".pyenv", "versions", "*", "bin", "python3"), "pyenv")
	}
	l.addAll(homeCondaPythons(home), "conda")
	systemDirs := []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"}
	for _, dir := range systemDirs {
		l.add(filepath.Join(dir, "python3"), "system", "")
	}
	l.addAll(findVersionedPythons(systemDirs), "system")
}

// pathPythons returns the interpreters on PATH: the default ones, then any python3.<minor>.
func pathPythons() []string {
	names := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		names = []string{"python", "python3"}
	}
	var found []string
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			found = append(found, path)
		}
	}
	if runtime.GOOS != "windows" {
		found = append(found, findVersionedPythons(filepath.SplitList(os.Getenv("PATH")))...)
	}
	return found
}

// condaPython is the interpreter of the conda installation or environment at prefix.
func condaPython(prefix string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(prefix, "python.exe")
	}
	return filepath.Join(prefix, "bin", "python")
}

func homeCondaPythons(home string) []string {
	if home == "" {
		return nil
	}
	var paths []string
	for _, dir := range []string{"miniconda3", "anaconda3", "miniforge3", "mambaforge"} {
		paths = append(paths, condaPython(filepath.Join(home, dir)))
	}
	return paths
}

// globDescending returns the paths matching a pattern in reverse order, which puts newer versions first.
func globDescending(pattern ...string) []string {
	matches, _ := filepath.Glob(filepath.Join(pattern...))
	slices.Sort(matches)
	slices.Reverse(matches)
	return matches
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
	proctree.HideConsole(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parsePyLauncherOutput(string(out))
}
