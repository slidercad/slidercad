# Go Instructions (`internal/`, `cmd/`, `main.go`, `embed.go`)

> **Scope:** Applies to Go packages under `internal/` and `cmd/`, root
> `main.go`, and `embed.go`. Read alongside the root
> [`AGENTS.md`](../AGENTS.md).

## Web-Portable Core & Build Tags

- Keep `internal/server` completely free of Wails imports (standard Go
  `net/http` JSON REST API + SSE). `internal/desktop` is the only package
  permitted to import Wails.
- Desktop-only Wails v3 bindings (`wailsDialogs`, `wailsWindow`, window chrome)
  live in `internal/desktop/app_wails.go` (`//go:build !server`), with
  Windows-specific hooks in `internal/desktop/window_windows.go`
  (`//go:build windows && !server`) and a stub in
  `internal/desktop/window_other.go`.
- Windows frameless titlebar dragging uses WebView2 native
  `NonClientRegionSupport` (`app-region: drag`) exclusively — keep Wails' JS
  `--wails-draggable: drag` scoped to non-Windows (`.titlebar-wails-drag`) and
  preserve the `internal/desktop/window_windows.go` `WndProcInterceptor` guard
  dropping synthetic `WM_NCLBUTTONDOWN` (`lParam == 0`) on non-foreground
  windows so inactive hover never triggers Windows taskbar flashes.
- `internal/agent` runs programs as the user, so only `app_wails.go` may use it:
  over a Wails stream, never an HTTP route, and never in a `-tags server` build.
  The page names an agent and a library by ID and never sends a command or path.
  The Terminal pane's shell follows the same rules, and SliderCAD chooses it.
- `internal/git` runs the user's git for the Source Control routes, which every
  handler guards with `requireDesktop`. The page names a library by ID and files
  by library-relative path. Never run git for a remote unprompted.
- `internal/openmodel` is how `slidercad-cli` learns which model is open: a file
  in the app's own folder, never an HTTP route the CLI calls. Only
  `cmd/slidercad-cli` reads it, as only Go can check the lock that says the app
  is still running.
- Headless HTTP/SSE server wiring lives in `internal/desktop/app_server.go`
  (`//go:build server`).
- The repository root holds exactly two Go files, `main.go` and `embed.go`, and
  both remain build-tag agnostic. `internal/desktop` exposes `NewDialogs`,
  `New(Options)`, and `AttachWindow` identically under both tags, so `main.go`
  never names a Wails type. `//go:embed` cannot reach a parent directory, so
  `frontend/dist` and `build/appicon.png` are embedded at the root and handed to
  `internal/desktop` through `Options`; the icon stays in `build/` because the
  packaging tasks generate the platform icons from it.
- `tools/apitypes` is a development tool and is not shipped. The only other
  `main` package is the `slidercad-cli` launcher in `cmd/slidercad-cli/`: a
  console program with no Wails import and no build tags, shipped beside the
  app. It only resolves the interpreter through `internal/config`, finds the
  running app's open model, and runs `python -m slidercad_cli` from
  `config.CLIDir()`, which the app fills on startup; every check lives in
  Python. Python calls it back (`--internal-preset-store`) to write presets
  through `internal/presets`.

## Conventions & Safety

- Every JSON answer, event payload and request body the page uses is a named
  struct marked `//ts:export` (`//ts:export Name` to rename it);
  `go run ./tools/apitypes` writes the page's types from them. Send a list as
  `[]`, never `null`, unless its field is `omitempty`.
- Format with `gofmt`; keep `go vet ./...`, `go vet -tags server ./...`, and
  `go test -race -count=1 ./...` clean.
- Wrap errors with `fmt.Errorf("...: %w", err)` and prefer the Go standard
  library over new dependencies.
- Isolate platform-specific code in `*_linux.go`, `*_unix.go`, `*_windows.go`,
  and `*_other.go`.
- Unit tests must isolate filesystem/env state via `t.TempDir()` and never
  mutate host `~/.config/slidercad`.
- Use `internal/fsutil` (`WriteFileAtomic`, `WriteFileAtomicIfChanged`,
  `RenameWithRetry`) for atomic file writes rather than adding another copy, and
  preserve corrupt-file backups rather than silently overwriting user configs or
  presets.
- When modifying `main.go`, `embed.go`, `internal/desktop/`, or packaging,
  verify both binaries build:
  `go build -o bin/slidercad . && go build -tags server -o bin/slidercad-server .`.
