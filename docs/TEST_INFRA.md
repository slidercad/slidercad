# SliderCAD — Opaque-Box E2E Test Infrastructure

## 0. When to run it

**CI runs the full suite on every pull request it can affect and on every push
to `main`, and green CI on `main` is the release gate.** Contributors do **not**
run the full `./tests/e2e/...` suite locally; locally, run only affected tests
by name (`-run`) or compile-check (`-c`), while still **keeping `tests/e2e/`
current**: a change that alters behaviour the suite asserts updates the affected
tests in the same commit. The failure mode this avoids is a release gate that
nobody can tell apart from accumulated drift.

> **Platform note:** the suite compiles and runs on Windows, Linux and macOS.
> Process-group teardown lives behind `tests/e2e/procgroup_unix_test.go` and
> `procgroup_windows_test.go`; the handful of assertions that walk the process
> table (worker reaping, SIGKILL recovery) skip on Windows, where the server
> scopes children with a Job Object instead.

The `cad-e2e` job in `.github/workflows/ci.yml` installs
`internal/setup/cad-requirements.txt` into a fresh uv venv and runs the whole
suite on Ubuntu with `E2E_REQUIRE_CAD=1` and `E2E_REQUIRE_LIBRARY=1`, once per
end of the range (`uv pip install --resolution highest` and
`--resolution lowest-direct`). It also runs the CLI tests marked `cad`, which
need real `build123d`; the Python job runs the rest. It checks and serves the
`frontend-dist` artifact the `frontend` job built, and builds the server without
cgo, so it needs neither Node nor GTK. `cad-requirements.txt` is the one place
the supported build123d and ocp_tessellate range is written: the installer and
the "newer than tested" warning read it too, so a version the range allows has
passed this job.

## 1. Purpose & Design Principles

The E2E suite in `tests/e2e/` provides **strictly opaque-box, release-gating
verification** for SliderCAD across Features **F1–F18** and **Tiers 1–4**:

- **Build-Tag Isolation**: Every Go file in `tests/e2e/` carries
  `//go:build e2e`. Standard unit/race runs (`go test -race ./...`) compile zero
  E2E files and experience zero side effects or slowdowns.
- **Zero `internal/*` Imports**: `tests/e2e/` belongs to `package e2e_test` and
  uses only the Go standard library. It interacts with the system solely
  through:
    1. Compiled binaries (`go build -tags server` and `go build .`)
    2. HTTP + SSE requests against the running server process
    3. Direct subprocess execution of `python -m slidercad_worker`
       (`SLIDERCAD_WORKER_TOKEN` + `READY <port>\n` + HTTP IPC)
    4. CLI runs of `npm` and `go`, and filesystem inspections on isolated
       temporary workspaces. The suite does **not** re-run `npm run check`,
       `npm test` or `pytest`: those are CI's frontend and worker jobs, and
       running them here only made the gate slow and vague about what broke.
- **Host Isolation**: `startServer` creates a per-test `t.TempDir()` containing
  isolated `home/`, `xdg_config/`, `xdg_data/`, `xdg_cache/`, `appdata/`,
  `localappdata/` and `exports/`, overriding `HOME`, `XDG_CONFIG_HOME`,
  `XDG_DATA_HOME`, `XDG_CACHE_HOME`, `APPDATA`, and `LOCALAPPDATA`. Host user
  config (`~/.config/slidercad`) is never mutated, and no test writes into a
  real model library checkout — the reference-library tests copy it into a
  `t.TempDir()` first.
- **Parallel by Default**: host isolation lets every test call `t.Parallel()`
  (four at a time on a CI runner), and setup the tests share (the frontend and
  server builds) runs once behind a `sync.Once`. A test that times something
  leaves `t.Parallel()` out and says why: Go runs it alone, before the parallel
  tests start.
- **Process-Group Teardown**: `startServer` and `startWorker` both run their
  program through `startProcess`, which puts it in a process group of its own
  and registers a `t.Cleanup` that terminates it, waits for it to exit, and
  kills whatever is left of the tree, so no Python worker is orphaned. The POSIX
  implementation uses `Setpgid` plus signals to `-pgid`; the Windows one uses
  `CREATE_NEW_PROCESS_GROUP` plus `taskkill /T /F`.
- **Honest CAD Capability Gating (`E2E_REQUIRE_CAD=1`)**:
    - `hasRealCAD(pythonPath)` executes
      `python -c "import build123d, ocp_tessellate"` with a clean `PYTHONPATH`
      (no mocks).
    - **Control-plane tests** (IPC auth, AST discovery, PEP 604 typing, UTF-8
      BOM, config/presets, watcher/SSE, cancel/respawn, security middleware)
      always use `tests/e2e/fixtures/mock_cad/` on `PYTHONPATH`, also where real
      `build123d` is installed, so they are quick and behave the same
      everywhere.
    - **Real-CAD geometry tests** (`T1-F4-03`, `T1-F4-04`, `T1-F7-03`..`05`,
      `T1-F18-07`, `T4-01/RealCAD`, `T4-02/RealCAD`) call `requireRealCAD(t)`:
      they **never** load `mock_cad`, `t.Skip` when CAD libs are absent in
      non-strict mode, and **`t.Fatalf`** when `E2E_REQUIRE_CAD=1` is set so no
      release gate can silently skip.

---

## 2. Suite Layout

```text
tests/e2e/
├── harness_test.go            # TestMain, binary builder, Python, CAD and library lookup, temporary libraries
├── harness_processes_test.go  # The server and worker processes in their isolated environment, and the HTTP and SSE clients
├── harness_checks_test.go     # Reading JSON answers, schemas, geometry and exported files
├── procgroup_*_test.go        # Process groups on POSIX and Windows
├── tier1_worker_test.go       # T1-F1-* .. T1-F7-*  (Worker IPC, source updates, typing/BOM, perf, discovery, slidercad package, modelID/export)
├── tier1_server_test.go       # T1-F8-* .. T1-F10-*, T1-F12-* .. T1-F14-* (Config/Presets, watcher, supervision, setup, security, -tags server, demo scaffold)
├── tier1_artifacts_test.go    # T1-F11-*, T1-F15-* .. T1-F18-* (reference library discovery, frontend build/CSS/chunks/CSP, SPA asset serving, export quality, licensing layout & the `slidercad-cli` launcher)
├── tier2_boundaries_test.go   # T2-01 .. T2-28 (boundary, malformed JSON, >128KB pipe, SIGKILL, idle cancel, Origin/415/413, proto guards)
├── tier3_interactions_test.go # T3-01 .. T3-07 (pairwise cross-feature workflows)
├── tier4_scenarios_test.go    # T4-01 .. T4-02 (demo_library, reference-library workflow)
└── fixtures/
    ├── mock_cad/              # Pure-Python build123d / ocp_tessellate / OCP stubs (control-plane IPC only)
    │   ├── OCP/
    │   ├── build123d/
    │   └── ocp_tessellate/
    └── models/                # Synthetic opaque-box CAD test models
        ├── arbitrary_script.py
        ├── curved_export.py
        ├── dynamic_limits.py
        ├── infinite_loop.py
        ├── runtime_error.py
        ├── shared/{alpha.py,beta.py}
        ├── specs/hinge_screw/
        ├── stdlib_dataclass.py
        ├── stdout_flood.py
        ├── sub/widget.py
        ├── syntax_error.py
        └── typing_bom.py      # Starts with UTF-8 BOM (\xef\xbb\xbf)
```

---

## 3. Environment Variables & Resolution Order

| Variable              | Default       | Purpose                                                                                        |
| --------------------- | ------------- | ---------------------------------------------------------------------------------------------- |
| `E2E_PYTHON_PATH`     | Auto-resolved | Explicit Python 3.11+ interpreter path for worker/pytest tests                                 |
| `E2E_LIBRARY_DIR`     | Auto-resolved | Checkout of the curated `slidercad/models` library used by the reference-library tests         |
| `E2E_REQUIRE_LIBRARY` | `0`           | When `"1"`, a missing reference-library checkout fails loudly instead of skipping              |
| `E2E_REQUIRE_CAD`     | `0`           | When `"1"`, missing `build123d`/`ocp_tessellate` fails loudly (`t.Fatalf`) instead of skipping |

Python resolution order in `resolvePython(t)`:

1. `E2E_PYTHON_PATH`
2. `<repo>/.venv/bin/python`
3. SliderCAD's own managed venv (`~/.local/share/slidercad/venv/bin/python`, or
   the macOS `~/Library/Caches/slidercad/venv/bin/python` equivalent)
4. `python3.14`, `python3.13`, `python3.12`, `python3.11`, `python3`, `python`
   in `PATH`.

Reference-library resolution order in `referenceLibraryDir(t)`:

1. `E2E_LIBRARY_DIR`
2. A sibling `../slidercad-models` checkout beside this repo.

It `t.Skip`s when neither is present, and `t.Fatalf`s under
`E2E_REQUIRE_LIBRARY=1`. Tests built on it assert **properties** of whatever the
library contains — every model parses, enough are parametric, at least one
declares `__role__ = "component"`, no `presets.json` carries a version envelope
— and never a fixed roster of model names. The earlier versions of these tests
pinned a roster inside a personal sandbox repo by absolute path, so they only
ever passed on one machine and broke the moment those models graduated to
`slidercad/models`.

---

## 4. Runner Commands

- **Compile E2E suite (no execution)**:
    ```bash
    go test -tags e2e -c ./tests/e2e/... && rm -f e2e.test
    ```
- **Targeted E2E (local)**:
    ```bash
    go test -tags e2e -v -count=1 -run TestName ./tests/e2e/...
    ```
- **Full / strict E2E (CI or manual debugging, not routine local runs)**:
    ```bash
    go test -tags e2e -v -count=1 ./tests/e2e/...
    E2E_REQUIRE_CAD=1 E2E_PYTHON_PATH=/path/to/cad-venv/bin/python go test -tags e2e -v -count=1 ./tests/e2e/...
    ```
- **Verify unit/race isolation**:
    ```bash
    go test -race ./...
    ```
