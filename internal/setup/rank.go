package setup

import "sort"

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

func sourcePriority(source string) int {
	switch source {
	case "configured":
		return 0
	case "studio_venv":
		return 1
	case "library_venv":
		return 2
	case "path":
		return 3
	case "conda":
		return 4
	case "pyenv":
		return 5
	default:
		return 6
	}
}

func candidateScore(c PythonCandidate) int {
	if c.Error != "" {
		return -1000
	}
	score := 0
	if c.VersionOK {
		score += 100
		if maj, min, ok := parseMajorMinor(c.Version); ok {
			score += pythonMinorPriority(maj, min) / 2
		}
	}
	if c.VersionOK && c.Build123dSupported() {
		score += 500
		if c.HasOCPTessellate {
			score += 300
		}
	} else if c.VersionOK && c.HasBuild123d {
		score += 100
	}
	score -= sourcePriority(c.Source) * 5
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

func pickRecommended(candidates []PythonCandidate) *PythonCandidate {
	for i := range candidates {
		c := candidates[i]
		if c.CanRender() {
			cp := c
			return &cp
		}
	}
	for i := range candidates {
		c := candidates[i]
		if c.Error == "" && c.VersionOK && c.Build123dSupported() {
			cp := c
			return &cp
		}
	}
	for i := range candidates {
		c := candidates[i]
		if c.Error == "" && c.VersionOK {
			cp := c
			return &cp
		}
	}
	return nil
}
