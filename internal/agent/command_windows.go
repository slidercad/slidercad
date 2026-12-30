//go:build windows

package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/slidercad/slidercad/internal/proctree"
)

// command runs an agent or a shell. npm installs an agent as a .cmd file, which only the command interpreter can run.
func command(path string, args []string) *exec.Cmd {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cmd", ".bat":
	default:
		return exec.Command(path, args...)
	}
	interpreter := commandInterpreter()
	cmd := exec.Command(interpreter)
	// With /s it drops the outermost quotes and takes the rest as it is, so a path may have spaces.
	line := strings.Join(append([]string{`"` + path + `"`}, args...), " ")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + interpreter + `" /d /s /c "` + line + `"`}
	return cmd
}

// quietCommand runs an agent without a terminal or a console window, for proctree.Attach.
func quietCommand(ctx context.Context, path string, args []string) *exec.Cmd {
	inTerminal := command(path, args)
	cmd := exec.CommandContext(ctx, inTerminal.Path)
	cmd.Args = inTerminal.Args
	proctree.Configure(cmd)
	if inTerminal.SysProcAttr != nil {
		cmd.SysProcAttr.CmdLine = inTerminal.SysProcAttr.CmdLine
	}
	return cmd
}

// commandInterpreter returns the path of cmd.exe.
func commandInterpreter() string {
	if interpreter := os.Getenv("ComSpec"); interpreter != "" {
		return interpreter
	}
	return `C:\Windows\System32\cmd.exe`
}
