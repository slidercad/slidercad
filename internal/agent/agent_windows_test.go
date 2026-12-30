//go:build windows

package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func processRuns(pid int) bool {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)
	event, _ := windows.WaitForSingleObject(handle, 0)
	return event == uint32(windows.WAIT_TIMEOUT)
}

func TestCommandFileInAFolderWithSpaces(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "with spaces")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "claude.cmd")
	if err := os.WriteFile(path, []byte("@echo got %1 %2\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	s, err := startSession("Test", command(path, []string{"resume", "--last"}), size{Cols: 90, Rows: 30}, func(chunk []byte) { output.Write(chunk) })
	if err != nil {
		t.Fatal(err)
	}
	<-s.done
	if !strings.Contains(output.String(), "got resume --last") {
		t.Errorf("output %q", output.String())
	}
}
