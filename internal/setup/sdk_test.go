package setup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestBuildSDKWheelCreatesValidPEP427Archive(t *testing.T) {
	sdkFS := os.DirFS(filepath.Join("..", "..", "python"))
	ver, err := SDKVersion(sdkFS)
	if err != nil {
		t.Fatalf("SDKVersion: %v", err)
	}
	if ver == "" {
		t.Fatal("expected non-empty SDK version")
	}

	outDir := t.TempDir()
	wheelPath, gotVer, err := BuildSDKWheel(sdkFS, outDir)
	if err != nil {
		t.Fatalf("BuildSDKWheel: %v", err)
	}
	if gotVer != ver {
		t.Fatalf("got version %q, want %q", gotVer, ver)
	}
	wantName := "slidercad-" + ver + "-py3-none-any.whl"
	if filepath.Base(wheelPath) != wantName {
		t.Fatalf("wheel filename = %q, want %q", filepath.Base(wheelPath), wantName)
	}

	zr, err := zip.OpenReader(wheelPath)
	if err != nil {
		t.Fatalf("open wheel zip: %v", err)
	}
	defer zr.Close()

	entries := make(map[string][]byte)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %s: %v", f.Name, err)
		}
		entries[f.Name] = data
	}

	distInfo := "slidercad-" + ver + ".dist-info"
	for _, want := range []string{
		"slidercad/__init__.py",
		"slidercad/params.py",
		"slidercad/libraries.py",
		"slidercad/runner.py",
		"slidercad/py.typed",
		distInfo + "/METADATA",
		distInfo + "/WHEEL",
		distInfo + "/RECORD",
	} {
		if _, ok := entries[want]; !ok {
			t.Fatalf("wheel missing expected entry %q", want)
		}
	}

	if !strings.Contains(string(entries[distInfo+"/METADATA"]), "Version: "+ver+"\n") {
		t.Fatalf("METADATA missing version %q:\n%s", ver, string(entries[distInfo+"/METADATA"]))
	}

	// Verify RECORD hashes match every non-RECORD entry
	recordLines := strings.Split(strings.TrimSpace(string(entries[distInfo+"/RECORD"])), "\n")
	if len(recordLines) != len(entries) {
		t.Fatalf("RECORD has %d lines, wheel has %d entries", len(recordLines), len(entries))
	}
	for _, line := range recordLines {
		parts := strings.Split(line, ",")
		if len(parts) != 3 {
			t.Fatalf("malformed RECORD line: %q", line)
		}
		name, digestCol, sizeCol := parts[0], parts[1], parts[2]
		if name == distInfo+"/RECORD" {
			if digestCol != "" || sizeCol != "" {
				t.Fatalf("RECORD self-entry must have empty hash and size: %q", line)
			}
			continue
		}
		data, ok := entries[name]
		if !ok {
			t.Fatalf("RECORD references missing entry %q", name)
		}
		sum := sha256.Sum256(data)
		wantDigest := "sha256=" + base64.RawURLEncoding.EncodeToString(sum[:])
		if digestCol != wantDigest {
			t.Fatalf("RECORD hash mismatch for %s: got %q, want %q", name, digestCol, wantDigest)
		}
		if sizeCol != strconv.Itoa(len(data)) {
			t.Fatalf("RECORD size mismatch for %s: got %q, want %d", name, sizeCol, len(data))
		}
	}
}

func TestRunStreamingCmdAllowsNilEmit(t *testing.T) {
	var bin string
	var args []string
	if runtime.GOOS == "windows" {
		bin = "cmd"
		args = []string{"/c", "echo hello-from-streaming-cmd"}
	} else {
		bin = "sh"
		args = []string{"-c", "echo hello-from-streaming-cmd"}
	}
	if err := runStreamingCmd(context.Background(), t.TempDir(), bin, args, "installing_packages", nil); err != nil {
		t.Fatalf("runStreamingCmd with nil emit failed: %v", err)
	}
}
