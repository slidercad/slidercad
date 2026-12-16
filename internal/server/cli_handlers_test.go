package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// fakeCLIEnv places an app binary, and with withLauncher a launcher beside it, in a temp folder.
func fakeCLIEnv(t *testing.T, goos string, withLauncher bool) (cliEnv, string) {
	t.Helper()
	// status resolves symlinks, so the fixture must too: macOS's temp folder sits behind
	// /var -> /private/var, and Windows runners hand out 8.3 short names (RUNNER~1).
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "slidercad")
	launcher := filepath.Join(dir, cliCommand)
	if goos == "windows" {
		launcher += ".exe"
	}
	mustWrite(t, app)
	if withLauncher {
		mustWrite(t, launcher)
	}
	return cliEnv{
		goos:     goos,
		exe:      func() (string, error) { return app, nil },
		lookPath: func(string) (string, error) { return "", errors.New("not found") },
		link:     filepath.Join(dir, "usr-local-bin", cliCommand),
		install: func(context.Context, string, string) error {
			t.Fatal("install called")
			return nil
		},
	}, launcher
}

func mustWrite(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestCLIStatusFindsTheLauncherBesideTheApp(t *testing.T) {
	env, launcher := fakeCLIEnv(t, "linux", true)
	if st := env.status(); st.Path != launcher || st.OnPath || st.CanInstall {
		t.Fatalf("status = %+v, want the launcher, not on PATH", st)
	}

	env.lookPath = func(string) (string, error) { return launcher, nil }
	if st := env.status(); !st.OnPath {
		t.Fatalf("status = %+v, want on PATH", st)
	}

	other := filepath.Join(t.TempDir(), cliCommand)
	mustWrite(t, other)
	env.lookPath = func(string) (string, error) { return other, nil }
	if st := env.status(); st.OnPath {
		t.Fatal("a different slidercad-cli on PATH counted as this one")
	}
}

func TestCLIStatusWithoutALauncher(t *testing.T) {
	env, _ := fakeCLIEnv(t, "windows", false)
	if st := env.status(); st.Path != "" || st.OnPath || st.CanInstall || st.Command != cliCommand {
		t.Fatalf("status = %+v, want an empty path for a build without the launcher", st)
	}
}

func TestCLIStatusOnMacOSFollowsTheLink(t *testing.T) {
	env, launcher := fakeCLIEnv(t, "darwin", true)
	if st := env.status(); st.OnPath || !st.CanInstall {
		t.Fatalf("status = %+v, want installable", st)
	}
	if err := os.MkdirAll(filepath.Dir(env.link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(launcher, env.link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if st := env.status(); !st.OnPath || st.CanInstall {
		t.Fatalf("status = %+v, want installed", st)
	}
}

func postCLIInstall(t *testing.T, srv *Server) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newAPIRequest(http.MethodPost, "/api/cli/install", nil))
	return rec
}

func TestCLIInstallLinksTheLauncher(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	env, launcher := fakeCLIEnv(t, "darwin", true)
	var gotTarget, gotLink string
	env.install = func(_ context.Context, target, link string) error {
		gotTarget, gotLink = target, link
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			return err
		}
		return os.Link(target, link) // a hard link is the same file, as the symlink would be
	}
	srv.cli = env

	rec := postCLIInstall(t, srv)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if gotTarget != launcher || gotLink != env.link {
		t.Fatalf("install(%q, %q), want (%q, %q)", gotTarget, gotLink, launcher, env.link)
	}
	var st cliStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Path != launcher || !st.OnPath || st.CanInstall {
		t.Fatalf("response = %+v, want the launcher reported as installed", st)
	}
}

func TestCLIInstallRefusals(t *testing.T) {
	t.Run("server mode", func(t *testing.T) {
		srv := newTestServer(t, nil)
		srv.cli, _ = fakeCLIEnv(t, "darwin", true)
		if rec := postCLIInstall(t, srv); rec.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400", rec.Code)
		}
	})
	t.Run("not macOS", func(t *testing.T) {
		srv := newTestServer(t, &stubDialogs{})
		srv.cli, _ = fakeCLIEnv(t, "linux", true)
		if rec := postCLIInstall(t, srv); rec.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400", rec.Code)
		}
	})
	t.Run("translocated app", func(t *testing.T) {
		srv := newTestServer(t, &stubDialogs{})
		env, _ := fakeCLIEnv(t, "darwin", true)
		app := filepath.Join(t.TempDir(), "AppTranslocation", "X", "slidercad")
		mustWrite(t, app)
		mustWrite(t, filepath.Join(filepath.Dir(app), cliCommand))
		env.exe = func() (string, error) { return app, nil }
		srv.cli = env
		rec := postCLIInstall(t, srv)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status %d, want 409: %s", rec.Code, rec.Body)
		}
	})
	t.Run("canceled", func(t *testing.T) {
		srv := newTestServer(t, &stubDialogs{})
		env, _ := fakeCLIEnv(t, "darwin", true)
		env.install = func(context.Context, string, string) error { return errCLIInstallCanceled }
		srv.cli = env
		if rec := postCLIInstall(t, srv); rec.Code != http.StatusConflict {
			t.Fatalf("status %d, want 409", rec.Code)
		}
	})
}
