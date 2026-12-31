//go:build !production && !server

package desktop

import (
	"os"
	"strings"
)

// isDevMode reports whether `wails3 dev` started this build, by the Vite dev server address it sets.
func isDevMode() bool {
	return strings.TrimSpace(os.Getenv("FRONTEND_DEVSERVER_URL")) != ""
}
