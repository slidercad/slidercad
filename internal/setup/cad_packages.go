package setup

import (
	_ "embed"
	"regexp"
	"strings"
)

//go:embed cad-requirements.txt
var cadRequirementsFile string

// cadPackages are the requirement specifiers in cad-requirements.txt, in file order.
var cadPackages = parseRequirements(cadRequirementsFile)

// The build123d versions SliderCAD works with, from the build123d line of cad-requirements.txt:
// minBuild123d is the oldest, and build123dTestedBelow the first it has not been tested with.
var minBuild123d, build123dTestedBelow = mustBuild123dRange(cadPackages)

// Build123dTestedUpTo is the newest build123d minor SliderCAD has been tested with, such as "0.14".
var Build123dTestedUpTo = minorVersion{build123dTestedBelow.major, build123dTestedBelow.minor - 1}.String()

var build123dRangeRe = regexp.MustCompile(`^build123d\s*>=\s*([\d.]+)\s*,\s*<\s*([\d.]+)`)

func parseRequirements(content string) []string {
	var reqs []string
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			reqs = append(reqs, line)
		}
	}
	return reqs
}

func mustBuild123dRange(reqs []string) (oldest, below minorVersion) {
	for _, req := range reqs {
		m := build123dRangeRe.FindStringSubmatch(req)
		if m == nil {
			continue
		}
		oldest, oldestOK := parseMinorVersion(m[1])
		below, belowOK := parseMinorVersion(m[2])
		if oldestOK && belowOK && below.minor > 0 {
			return oldest, below
		}
	}
	panic("cad-requirements.txt needs a build123d line with a range such as >=0.12,<0.15")
}

// isBuild123dTested reports whether version is below the tested cap. An unreadable version is
// reported as tested, because a warning about a version we cannot read would only confuse.
func isBuild123dTested(version string) bool {
	v, ok := parseMinorVersion(version)
	return !ok || v.before(build123dTestedBelow)
}
