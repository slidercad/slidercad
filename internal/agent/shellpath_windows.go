//go:build windows

package agent

import "context"

// loginShellPath returns "": on Windows an app has the same PATH however it is opened.
func loginShellPath(context.Context) string { return "" }
