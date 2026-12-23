//go:build windows

package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// command runs an agent. npm installs one as a .cmd file, which only the command interpreter can run.
func command(path string, args []string) *exec.Cmd {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cmd", ".bat":
	default:
		return exec.Command(path, args...)
	}
	interpreter := os.Getenv("ComSpec")
	if interpreter == "" {
		interpreter = `C:\Windows\System32\cmd.exe`
	}
	cmd := exec.Command(interpreter)
	// With /s it drops the outermost quotes and takes the rest as it is, so a path may have spaces.
	line := strings.Join(append([]string{`"` + path + `"`}, args...), " ")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + interpreter + `" /d /s /c "` + line + `"`}
	return cmd
}
