package setup

import (
	"cmp"
	"slices"
)

// pythonPriority ranks supported Python versions by build123d/OCP compatibility
// (managed target 3.14 > 3.13 > 3.12 > 3.11 > newer untargeted minors).
func pythonPriority(v minorVersion) int {
	switch v {
	case minorVersion{3, 14}:
		return 100
	case minorVersion{3, 13}:
		return 95
	case minorVersion{3, 12}:
		return 90
	case minorVersion{3, 11}:
		return 85
	}
	if v.major == 3 {
		return 40
	}
	return 10
}

// sourceOrder has every PythonCandidate.Source, the most preferred first.
var sourceOrder = []string{"configured", "studio_venv", "library_venv", "path", "conda", "pyenv", "system"}

func sourcePriority(source string) int {
	return slices.Index(sourceOrder, source)
}

func candidateScore(c PythonCandidate) int {
	if c.Error != "" {
		return -1000
	}
	score := -5 * sourcePriority(c.Source)
	if !c.VersionOK {
		return score
	}
	score += 100
	if v, ok := parseMinorVersion(c.Version); ok {
		score += pythonPriority(v) / 2
	}
	switch {
	case c.Build123dSupported() && c.HasOCPTessellate:
		score += 800
	case c.Build123dSupported():
		score += 500
	case c.HasBuild123d:
		score += 100
	}
	return score
}

func rankCandidates(candidates []PythonCandidate) {
	slices.SortStableFunc(candidates, func(a, b PythonCandidate) int {
		return cmp.Or(
			cmp.Compare(candidateScore(b), candidateScore(a)),
			cmp.Compare(sourcePriority(a.Source), sourcePriority(b.Source)),
		)
	})
}

// pickRecommended returns the first candidate that can render, or failing that the first one that is
// closest to it: with a supported build123d, then with a supported Python.
func pickRecommended(candidates []PythonCandidate) *PythonCandidate {
	usable := func(c PythonCandidate) bool { return c.Error == "" && c.VersionOK }
	for _, accept := range []func(PythonCandidate) bool{
		PythonCandidate.CanRender,
		func(c PythonCandidate) bool { return usable(c) && c.Build123dSupported() },
		usable,
	} {
		if i := slices.IndexFunc(candidates, accept); i >= 0 {
			picked := candidates[i]
			return &picked
		}
	}
	return nil
}
