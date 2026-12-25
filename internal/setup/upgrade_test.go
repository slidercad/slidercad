package setup

import (
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParseUpgradePreview(t *testing.T) {
	tests := []struct {
		name        string
		output      string
		wantUpdates bool
		wantLines   []string
	}{
		{
			name: "changes with noise",
			output: "Using Python 3.14.10 environment at: C:\venv\nResolved 53 packages in 1.48s\n" +
				"Would download 1 package\nWould uninstall 1 package\nWould install 1 package\n" +
				" - build123d==0.13.0\n + build123d==0.14.0\r\n",
			wantUpdates: true,
			wantLines:   []string{"- build123d==0.13.0", "+ build123d==0.14.0"},
		},
		{
			name:      "no changes",
			output:    "Using Python 3.14.10 environment at: C:\venv\nResolved 53 packages in 2ms\nWould make no changes\n",
			wantLines: []string{},
		},
		{
			name:      "empty",
			wantLines: []string{},
		},
		{
			name:        "new dependency",
			output:      " + cadquery-ocp==7.9.0\n - cadquery-ocp==7.8.1\n",
			wantUpdates: true,
			wantLines:   []string{"+ cadquery-ocp==7.9.0", "- cadquery-ocp==7.8.1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseUpgradePreview(tt.output)
			if got.HasUpdates != tt.wantUpdates || !reflect.DeepEqual(got.SummaryLines, tt.wantLines) {
				t.Fatalf("got %+v, want updates=%v lines=%v", got, tt.wantUpdates, tt.wantLines)
			}
		})
	}
}

func TestCADInstallPlan(t *testing.T) {
	const py = "venv/python"
	reqA := "/libs/a/requirements.txt"
	reqB := "/libs/b/requirements.txt"

	t.Run("plain install is unchanged", func(t *testing.T) {
		args, dir := cadInstallPlan(py, "/work", false, []string{reqA})
		want := append([]string{"pip", "install", "--python", py}, cadPackages...)
		if !slices.Equal(args, want) || dir != "/work" {
			t.Fatalf("got %v in %q, want %v in /work", args, dir, want)
		}
	})

	t.Run("upgrade upgrades only the CAD packages and resolves library pins", func(t *testing.T) {
		args, dir := cadInstallPlan(py, "/work", true, []string{reqA, reqB})
		for _, want := range [][]string{
			{"-P", "build123d", "-P", "ocp_tessellate"},
			{"-r", reqA},
			{"-r", reqB},
		} {
			if !containsRun(args, want) {
				t.Fatalf("args %v lack %v", args, want)
			}
		}
		if slices.Contains(args, "--upgrade") || slices.Contains(args, "-U") {
			t.Fatalf("upgrade must not move unrelated packages: %v", args)
		}
		if dir != "/work" {
			t.Fatalf("several requirements files run from the default dir, got %q", dir)
		}
	})

	t.Run("a single requirements file runs from its own folder", func(t *testing.T) {
		if _, dir := cadInstallPlan(py, "/work", true, []string{reqA}); dir != filepath.Dir(reqA) {
			t.Fatalf("dir = %q", dir)
		}
	})
}

func TestIsLockedFileError(t *testing.T) {
	if !IsLockedFileError(errors.New("install packages with uv: exit status 2: failed to remove file: Access is denied. (os error 5)")) {
		t.Fatal("access denied should count as locked")
	}
	if IsLockedFileError(errors.New("No solution found when resolving dependencies")) || IsLockedFileError(nil) {
		t.Fatal("other errors are not lock errors")
	}
}

func containsRun(s, run []string) bool {
	for i := 0; i+len(run) <= len(s); i++ {
		if slices.Equal(s[i:i+len(run)], run) {
			return true
		}
	}
	return false
}

func TestCADRequirementsFile(t *testing.T) {
	if len(cadPackages) != 2 || !strings.HasPrefix(cadPackages[0], "build123d") || !strings.HasPrefix(cadPackages[1], "ocp_tessellate") {
		t.Fatalf("cad-requirements.txt should list build123d and ocp_tessellate, got %v", cadPackages)
	}
	if !strings.HasPrefix(cadPackages[0], "build123d>="+minBuild123d.String()+",<"+build123dTestedBelow.String()) {
		t.Fatalf("read %s up to %s from %q", minBuild123d, build123dTestedBelow, cadPackages[0])
	}
}

func TestIsBuild123dTested(t *testing.T) {
	below := build123dTestedBelow
	newest := minorVersion{below.major, below.minor - 1}
	for version, want := range map[string]bool{
		"0.12.0":               true,
		newest.String() + ".9": true,
		below.String() + ".0":  false,
		"1.0.0":                false,
		"":                     true,
		"unparsed":             true,
	} {
		if got := isBuild123dTested(version); got != want {
			t.Errorf("isBuild123dTested(%q) = %v, want %v", version, got, want)
		}
	}
	if want := newest.String(); Build123dTestedUpTo != want {
		t.Errorf("Build123dTestedUpTo = %q, want %q", Build123dTestedUpTo, want)
	}
}
