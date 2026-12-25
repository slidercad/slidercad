package setup

import (
	"slices"
	"sort"
)

// pythonMinorPriority ranks Python versions by build123d/OCP compatibility
// (managed target 3.14 > 3.13 > 3.12 > 3.11 > newer untargeted minors).
func pythonMinorPriority(major, minor int) int {
	if major < 3 {
		return -200
	}
	if major > 3 {
		return 10
	}
	switch {
	case minor == 14:
		return 100
	case minor == 13:
		return 95
	case minor == 12:
		return 90
	case minor == 11:
		return 85
	case minor >= 15:
		return 40
	default:
		return -100
	}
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
	if maj, min, ok := parseMajorMinor(c.Version); ok {
		score += pythonMinorPriority(maj, min) / 2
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
	sort.SliceStable(candidates, func(i, j int) bool {
		si := candidateScore(candidates[i])
		sj := candidateScore(candidates[j])
		if si != sj {
			return si > sj
		}
		return sourcePriority(candidates[i].Source) < sourcePriority(candidates[j].Source)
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
