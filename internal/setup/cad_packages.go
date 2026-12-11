package setup

import (
	_ "embed"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

//go:embed cad-requirements.txt
var cadRequirementsFile string

// cadPackages are the requirement specifiers in cad-requirements.txt, in file order.
var cadPackages = parseRequirements(cadRequirementsFile)

// build123dTestedBelow is the first build123d version (major, minor) that SliderCAD has not been
// tested with: the exclusive upper bound on the build123d line of cad-requirements.txt.
var build123dTestedBelow = mustBuild123dUpperBound(cadPackages)

// Build123dTestedUpTo is the newest build123d minor SliderCAD has been tested with, such as "0.14".
var Build123dTestedUpTo = fmt.Sprintf("%d.%d", build123dTestedBelow[0], build123dTestedBelow[1]-1)

var upperBoundRe = regexp.MustCompile(`<\s*(\d+)\.(\d+)`)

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

func mustBuild123dUpperBound(reqs []string) [2]int {
	for _, req := range reqs {
		if !strings.HasPrefix(req, "build123d") {
			continue
		}
		if m := upperBoundRe.FindStringSubmatch(req); m != nil {
			maj, _ := strconv.Atoi(m[1])
			min, _ := strconv.Atoi(m[2])
			if min > 0 {
				return [2]int{maj, min}
			}
		}
	}
	panic("cad-requirements.txt needs a build123d line with an upper bound such as <0.15")
}

// isBuild123dTested reports whether version is below the tested cap. An unreadable version is
// reported as tested, because a warning about a version we cannot read would only confuse.
func isBuild123dTested(version string) bool {
	m := build123dVerPrefixRe.FindStringSubmatch(version)
	if len(m) != 3 {
		return true
	}
	maj, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	return maj < build123dTestedBelow[0] || (maj == build123dTestedBelow[0] && min < build123dTestedBelow[1])
}
