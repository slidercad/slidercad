// Package updates checks GitHub for a newer SliderCAD release and owns the
// update-cache.json file that keeps those checks rare.
package updates

import (
	"strconv"
	"strings"
)

// Version is a parsed Semantic Versioning 2.0.0 version. Build metadata is
// dropped because it never affects precedence.
type Version struct {
	Major, Minor, Patch int
	Pre                 []string
}

// String renders the version without a leading "v".
func (v Version) String() string {
	s := strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor) + "." + strconv.Itoa(v.Patch)
	if len(v.Pre) > 0 {
		s += "-" + strings.Join(v.Pre, ".")
	}
	return s
}

// ParseSemver parses "major.minor.patch[-prerelease][+build]" with an optional
// leading "v". Anything else, such as "dev" or "dev-1a2b3c4", is not a version.
func ParseSemver(raw string) (Version, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		// Build metadata never affects precedence, but it must still be well formed.
		for _, id := range strings.Split(s[i+1:], ".") {
			if !validBuildIdentifier(id) {
				return Version{}, false
			}
		}
		s = s[:i]
	}
	core, pre, hasPre := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return Version{}, false
	}
	var nums [3]int
	for i, p := range parts {
		n, ok := parseNumericIdentifier(p)
		if !ok {
			return Version{}, false
		}
		nums[i] = n
	}
	v := Version{Major: nums[0], Minor: nums[1], Patch: nums[2]}
	if hasPre {
		for _, id := range strings.Split(pre, ".") {
			if !validPrereleaseIdentifier(id) {
				return Version{}, false
			}
			v.Pre = append(v.Pre, id)
		}
	}
	return v, true
}

// CompareSemver returns -1, 0 or 1 as a is lower than, equal to or higher than
// b by SemVer precedence: a prerelease sorts before its release.
func CompareSemver(a, b Version) int {
	for _, d := range [3]int{a.Major - b.Major, a.Minor - b.Minor, a.Patch - b.Patch} {
		if d != 0 {
			return sign(d)
		}
	}
	switch {
	case len(a.Pre) == 0 && len(b.Pre) == 0:
		return 0
	case len(a.Pre) == 0:
		return 1
	case len(b.Pre) == 0:
		return -1
	}
	for i := 0; i < len(a.Pre) && i < len(b.Pre); i++ {
		if c := comparePrereleaseIdentifier(a.Pre[i], b.Pre[i]); c != 0 {
			return c
		}
	}
	return sign(len(a.Pre) - len(b.Pre))
}

func comparePrereleaseIdentifier(a, b string) int {
	aNum, bNum := allDigits(a), allDigits(b)
	switch {
	case aNum && bNum:
		// Numeric identifiers have no leading zeros, so a longer one is larger;
		// comparing as strings avoids overflow for any length.
		if len(a) != len(b) {
			return sign(len(a) - len(b))
		}
		return strings.Compare(a, b)
	case aNum:
		return -1
	case bNum:
		return 1
	}
	return strings.Compare(a, b)
}

// parseNumericIdentifier accepts digits with no leading zero, short enough to
// never overflow.
func parseNumericIdentifier(s string) (int, bool) {
	if s == "" || len(s) > 9 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, true
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// validBuildIdentifier accepts a non-empty run of [0-9A-Za-z-].
func validBuildIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-') {
			return false
		}
	}
	return true
}

func validPrereleaseIdentifier(s string) bool {
	// A numeric identifier must not have a leading zero.
	return validBuildIdentifier(s) && (!allDigits(s) || len(s) == 1 || s[0] != '0')
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}
