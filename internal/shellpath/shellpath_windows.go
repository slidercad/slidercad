//go:build windows

// Package shellpath finds the PATH the user has in a terminal.
package shellpath

import "context"

// LoginPATH returns "": on Windows an app has the same PATH however it is opened.
func LoginPATH(context.Context) string { return "" }
