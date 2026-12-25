package setup

import (
	"fmt"
	"regexp"
	"strconv"
)

// minorVersion is the major and minor number of a version, which is all that compatibility depends on.
type minorVersion struct{ major, minor int }

func (v minorVersion) String() string {
	return fmt.Sprintf("%d.%d", v.major, v.minor)
}

func (v minorVersion) before(other minorVersion) bool {
	return v.major < other.major || v.major == other.major && v.minor < other.minor
}

var minorVersionRe = regexp.MustCompile(`^\s*v?(\d+)\.(\d+)`)

// parseMinorVersion reads the start of a version such as "3.14.2" or "0.13.0rc1".
func parseMinorVersion(version string) (v minorVersion, ok bool) {
	m := minorVersionRe.FindStringSubmatch(version)
	if m == nil {
		return minorVersion{}, false
	}
	major, majorErr := strconv.Atoi(m[1])
	minor, minorErr := strconv.Atoi(m[2])
	return minorVersion{major, minor}, majorErr == nil && minorErr == nil
}
