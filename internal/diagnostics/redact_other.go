//go:build !windows

package diagnostics

// shortPath is Windows' 8.3 form of a path; other systems have none.
func shortPath(string) string { return "" }
