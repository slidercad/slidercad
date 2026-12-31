# Contributing to SliderCAD

Thanks for your interest in contributing to **SliderCAD**! This guide covers
local development, code style, commit conventions, versioning, and pull request
expectations.

## Contributing during the alpha

SliderCAD is a solo-maintained project in early alpha, and its direction is
still settling. That shapes what helps most:

- **Bug reports and feature ideas are very welcome.** Open an
  [issue](https://github.com/slidercad/slidercad/issues). For bugs, include the
  SliderCAD version and your operating system.
- **Open an issue before starting a pull request**, unless it's a small, obvious
  fix (a typo, a broken link, a one-line bug). Pull requests for changes that
  weren't discussed first may be closed, however good they are, simply because
  they don't fit where the project is going.
- **Security problems** go through private reporting, never a public issue. See
  [`SECURITY.md`](SECURITY.md).

---

## 1. Local Development Setup

### Prerequisites

- **Go** `1.26+` (see [`go.mod`](../go.mod))
- **Node.js** `22+` and `npm`
- **Python** `3.11+` (`pytest` for worker unit tests; `build123d` +
  `ocp_tessellate` for live 3D rendering and strict E2E geometry tests)
- **Wails v3** (`wails3`) for desktop dev/packaging
    - **Linux**: `libgtk-4-dev`, `libwebkitgtk-6.0-dev`, `pkg-config`

### Common Commands

```bash
# Install frontend dependencies
npm --prefix frontend ci

# Run desktop dev mode (Vite + Wails v3 hot reload)
wails3 dev

# Build frontend & run headless server mode
npm --prefix frontend run build
go run -tags server .
```

While Vite is running (`wails3 dev` or `npm --prefix frontend run dev`), open
<http://127.0.0.1:9245/theme-preview.html> to compare every theme on the real
components, with measured contrast ratios. It is a dev-only page and is not
included in the production build.

---

## 2. Repository Architecture

```text
slidercad/
├── main.go                  # Entrypoint (build-tag agnostic)
├── embed.go                 # Embedded frontend/dist, app icon, slidercad_worker, python/ slidercad SDK, demo library, slidercad-modeling skill
├── cmd/slidercad-cli/       # Launcher that runs slidercad_cli with SliderCAD's Python
├── internal/
│   ├── agent/               # The user's AI agent and shell, for the AI Agent and Terminal panes (desktop only)
│   ├── config/              # Atomic config.json persistence
│   ├── desktop/             # Platform shells; the only package importing Wails
│   │   ├── app_wails.go     #   Wails v3 desktop bindings (//go:build !server)
│   │   ├── app_server.go    #   Headless HTTP/SSE server mode (//go:build server)
│   │   ├── window_*.go      #   Frameless window chrome & Windows WndProc guard
│   │   └── icon_*.go        #   Linux .desktop entry & icon provisioning
│   ├── diagnostics/         # Log and crash files, and what Save Diagnostics… gathers
│   ├── filelock/            # Locks files between processes
│   ├── fsutil/              # Shared filesystem helpers (atomic writes, link detection)
│   ├── git/                 # The user's own git, for the Source Control pane (desktop only)
│   ├── libraries/           # Installs, tracks & updates model libraries downloaded from GitHub
│   ├── openmodel/           # Tells slidercad-cli which model is open in the desktop app
│   ├── presets/             # presets.json storage & sparse diffs
│   ├── proctree/            # Stops a process with everything it started, on every system
│   ├── readme/              # Library & model README.md files as HTML that is safe to show
│   ├── remote/              # Outbound network access: GitHub API client & archive downloads
│   ├── server/              # Web-portable Go net/http REST API + SSE (zero Wails imports)
│   ├── setup/               # Python/uv detection, provisioning, starter downloads
│   ├── shellpath/           # The PATH the user has in a terminal, to find git and AI agents
│   ├── skills/              # Bundled modeling-skill install & packaging
│   ├── testutil/            # Set-up shared by the tests of several packages
│   ├── updates/             # Checks GitHub for a newer SliderCAD release
│   ├── watcher/             # Recursive fsnotify hot-reload watcher
│   └── worker/              # Persistent Python worker supervisor & bearer-token IPC
├── python/
│   ├── pyproject.toml       # Apache-2.0 zero-dependency slidercad Python package (PyPI + bundled)
│   ├── slidercad/           # param, param_list, group, load_preset, main, register_libraries, run_model
│   └── tests/               # Stdlib-only package unit tests
├── slidercad_worker/        # Persistent Python worker: AST discovery, render, export & update-defaults
│   └── tests/               # Pytest unit suite (runs without build123d)
├── slidercad_cli/           # Headless CLI for models, presets & exports (see docs/CLI.md)
├── frontend/                # Svelte 5 + TypeScript + Tailwind v4 + daisyUI v5 SPA
├── tests/e2e/               # Opaque-box E2E suite (//go:build e2e; see docs/TEST_INFRA.md)
└── docs/                    # Contract, contributing, security, and testing docs
```

**Key architectural rules:**

- Keep `internal/server` free of Wails imports; `internal/desktop` is the only
  package that may import Wails. Both default desktop and `-tags server` builds
  must compile and pass `go vet`.
- Keep `python/slidercad/` zero-dependency, stdlib-only, and Apache-2.0
  licensed.
- Preserve all security invariants documented in
  [`docs/SECURITY.md`](SECURITY.md) (loopback/Origin/CSP middleware,
  bearer-token worker IPC, shell-free desktop actions with symlink-resolved path
  checks, atomic file writes).

---

## 3. Code Style & Conventions

Shared whitespace/encoding defaults are defined in
[`.editorconfig`](../.editorconfig).

### Principles

These apply to every change, whoever or whatever writes it.

- **Write for the next developer.** Prefer the plain, conventional solution;
  name things for what they mean; keep functions and components short; comment
  why, not what; remove dead code. A change should make sense without the
  conversation that produced it.
- **Say it once.** Reuse an existing component, helper or token before writing a
  new one. Anything that would otherwise be repeated becomes a reusable
  component, function or token, and duplicates you come across get consolidated
  rather than copied again.
- **Style through two tiers of tokens.** This covers all UI styling (fonts,
  sizes, spacing, colours, borders, radii, shadows, opacity), because users will
  eventually be able to restyle SliderCAD. _Scale tokens_ are Tailwind's and
  daisyUI's CSS variables (`--text-xs`, `--color-primary`, `--radius-field`)
  plus our extra steps under `@theme` in `frontend/src/styles.css`. _Role
  tokens_ name what a value is for (`--menu-list-bg`,
  `--form-field-help-font-size`) and default to a scale token. Classes we author
  read role tokens only, so a theme can change one role without moving
  everything that shares its scale step:

    ```css
    :root {
    	--form-field-help-font-size: 12px; /* help text only */
    }
    ```

### Formatting

Formatting is owned by tools; run them rather than formatting by hand.

- **Prettier** formats JS, TS, Svelte, CSS, HTML, JSON, YAML and Markdown across
  the repository with the settings in
  [`prettier.config.mjs`](../prettier.config.mjs): tabs, 120 columns, Markdown
  wrapped at 80. Run `npm --prefix frontend run format`.
- **Ruff** formats and lints Python with the settings in
  [`ruff.toml`](../ruff.toml). Install the pinned version with
  `python -m pip install -r requirements-dev.txt`, then run
  `ruff format . && ruff check --fix .`.
- **gofmt** formats Go.
- The demo library's mirrored files are formatted in `slidercad-models`, then
  synced with `python tools/sync_demo_library.py`.

### Go

- Format all Go files with `gofmt`.
- Keep `go vet ./...`, `go vet -tags server ./...`, and
  `go test -race -count=1 ./...` completely clean.
- Wrap errors with `%w` and contextual messages; avoid adding third-party
  dependencies when the standard library suffices.
- Isolate OS-specific code using build-constrained files (`*_linux.go`,
  `*_unix.go`, `*_windows.go`, `*_other.go`).
- Isolate filesystem/environment state in tests with `t.TempDir()` and
  overridden env vars—never touch the developer's `~/.config/slidercad`.

### Frontend (Svelte 5 + TypeScript + Tailwind v4 + daisyUI v5)

- Use **Svelte 5 runes** (`$state`, `$derived`, `$effect`, `$props`); avoid
  legacy Svelte 4 `$:` or `export let` patterns.
- Maintain strict TypeScript (`strict: true`); avoid `any` escapes; place shared
  API/domain types in `frontend/src/lib/types.ts`.
- Keep pure logic and API clients in `frontend/src/lib/*.ts` with co-located
  `*.test.ts` Vitest tests; keep `.svelte` components focused on UI.
- Use daisyUI v5 semantic theme tokens (`bg-base-100`, `text-base-content`,
  `btn-primary`, etc.) so all three themes work consistently. Scope
  `three-cad-viewer` overrides under `#cad-viewer-root` in
  `frontend/src/styles.css`.
- Keep `CadViewport` permanently mounted and lazy-loaded (no inline `<script>`
  in `index.html`) to preserve WebGL state, bundle budgets, and CSP compliance.
- Build forms and toolbars from the shared components in
  `frontend/src/components/` (`FormField`, `PathInput`, `IconButton`,
  `MenuItem`, ...) rather than repeating their markup; see `AGENTS.md` for the
  list.
- Render badges with `Badge` (soft by default; pass `tone`, `variant` or `size`
  only to differ on purpose), attention dots with `NoticeDot`, and, at the end
  of a list row, a count or label with `RowBadge` and a status icon with
  `RowIcon`. Their sizes and colours are tokens in `frontend/src/styles.css`.
- Render every remove or delete button in a list with `RowActionButton`: ✕
  (`kind="remove"`) when nothing is lost, trash (`kind="delete"`) when content
  is lost.

### Python Worker (`slidercad_worker/`)

- Start with [`slidercad_worker/README.md`](../slidercad_worker/README.md): what
  each module owns, and where to look for a given problem.
- Target Python `3.11+` (`from __future__ import annotations`, PEP 604 `X | Y`
  unions), Ruff formatting and lint, and explicit type annotations.
- Keep the `slidercad_worker` package stdlib-only outside optional
  `build123d`/`ocp_tessellate` imports.
- Ensure `slidercad_worker/tests/` passes with plain `pytest` (no `build123d`
  dependency).

---

## 4. Commit Message Format

This repository follows
[**Conventional Commits v1.0.0**](https://www.conventionalcommits.org/):

```text
<type>(<scope>): <imperative lowercase subject>

[optional body explaining why]

[optional footer(s)]
```

- Keep the subject line ≤ 72 characters, imperative mood ("add", "fix",
  "harden", not "added"), lowercase, and without a trailing period.
- **Allowed types**: `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `style`,
  `chore`, `build`, `ci`.
- **Canonical scopes**: `frontend`, `ui`, `viewport`, `server`, `worker`,
  `presets`, `storage`, `watcher`, `setup`, `e2e`, `packaging`, `ci`, `docs`,
  `deps`.
- **Do not mark breaking changes while SliderCAD is in pre-release (`0.y.z`)**:
  no `!` after the type/scope, and no `BREAKING CHANGE:` footer. Breaking
  internal APIs, worker IPC, and frontend state is the expected mode before
  `1.0.0` (see the pre-release policy in [`AGENTS.md`](../AGENTS.md)), so the
  marker adds nothing. Explain the change in the commit body instead. Once
  `1.0.0` is tagged, indicate breaking changes with `!` after the type/scope
  (e.g., `feat(storage)!: ...`) and/or a `BREAKING CHANGE:` footer.

---

## 5. Branching & Pull Requests

`main` is always releasable: any commit on it could become the next release, so
it never holds a half-finished feature that a user can reach. That one rule
decides where work goes.

- **All feature work goes through a PR**, whatever its size, and so does any
  group of fixes or features done together.
- **A quick, standalone fix** — one small bug or docs edit — can go straight to
  `main`, with the maintainer's approval. If it grows, it becomes a PR.
- Work lives on a branch until it is done. Name it `<type>/<short-kebab-slug>`
  (e.g., `feat/preset-tags`, `fix/watcher-shutdown`), and run `git rebase main`
  on it regularly so it doesn't drift.
- Keep each PR focused on a single feature, a cohesive refactor, or a batch of
  small related changes.
- **One piece of work is one branch and one PR**, opened from `main`. Don't
  stack PRs (one PR based on another's branch): because PRs are squash-merged,
  the branch above loses its base and must be rebased with `git rebase --onto`
  after every merge. If work is too big to review in one PR, split it into parts
  that each start from `main`, and merge each part before starting the next.
- Use a **Conventional Commit** title for the PR. PRs are squash-merged, so the
  title becomes the commit message on `main`.
- Add a line under `## [Unreleased]` in [`CHANGELOG.md`](../CHANGELOG.md) for
  every change a user would notice, in the same PR (see
  [`RELEASING.md`](RELEASING.md#day-to-day)). Don't change any version numbers;
  that only happens when a release is cut.
- Fill out the PR template (`.github/pull_request_template.md`) with what
  changed, why, and how you verified it.
- Ensure CI passes before requesting review. `main` accepts a PR only once the
  **CI passed** check is green. A PR runs the jobs its change can affect
  (`python tools/check.py --ci-jobs` decides, so a docs-only PR skips the Go and
  e2e jobs) and leaves macOS to `main`, whose own run does everything.

---

## 6. Validation Checklist

Before committing, run one command from the repository root:

```bash
python tools/check.py          # checks for what changed since origin/main
python tools/check.py --fix    # run the formatters first
python tools/check.py --full   # every check, whatever changed
```

It compares your branch and working tree (untracked files included) with
`origin/main`, picks the checks those paths need and runs them in parallel,
printing one line per passing group and the full output of anything that failed.
It needs the tools in `requirements-dev.txt` (including `pytest-xdist`), Node
with `npm --prefix frontend ci` done, and Go.

| Group          | Runs when these change                                        | Commands                                                                                                      |
| -------------- | ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| format         | any file                                                      | Prettier on changed files, `ruff format --check` and `ruff check` on changed Python, `gofmt -l` on changed Go |
| frontend       | `frontend/`, the preset rule cases under `python/tests/`      | `npm --prefix frontend run check`, `npm --prefix frontend test`                                               |
| frontend build | bundle inputs (`package.json`, `vite.config.*`, `index.html`) | `npm --prefix frontend run build`, first and alone; also when Go is checked and `frontend/dist` is missing    |
| python         | `python/`, `slidercad_worker/`, `slidercad_cli/`, `tools/`    | `pytest -q -n auto` over the suites the change can affect                                                     |
| go             | Go files, `go.mod`, and files the Go build embeds             | `go vet ./...`, `go vet -tags server ./...`, `go test ./...`; plus `go vet -tags e2e ./tests/e2e/...` for e2e |
| api types      | Go files, `go.mod`, `apiTypes.gen.ts`                         | `go run ./tools/apitypes --check`; `--fix` writes the file first                                              |
| demo mirror    | `examples/demo_library/`                                      | `python tools/sync_demo_library.py --check`                                                                   |

The page's API types, `frontend/src/lib/apiTypes.gen.ts`, are written from the
Go structs by `tools/apitypes`, never by hand. To add one, put `//ts:export`
above the struct (`//ts:export Name` to call it something else in TypeScript)
and run `go run ./tools/apitypes`; everything it refers to comes with it.

`go test` runs without `-race` and `-count=1`, so packages you did not touch
come from Go's cache. CI runs the full set on Linux and Windows, on macOS too
once merged, with the race detector, plus the binary builds:

```bash
go build -o bin/slidercad . && go build -tags server -o bin/slidercad-server .
```

CI runs the opaque-box E2E suite on every PR it can affect. Run it whole locally
only when you have a reason, though changes that alter behaviour the suite
asserts must update the affected E2E tests in the same commit; see
[`docs/TEST_INFRA.md`](TEST_INFRA.md):

```bash
go test -tags e2e -v -count=1 ./tests/e2e/...
```

### UI tests

`frontend/ui-tests/` drives the whole app in a browser with Playwright. Each run
builds the frontend and the server first, and each test gets its own server,
settings, copy of the demo library and browser profile, deleted afterwards. It
needs Go, Google Chrome and a Python with `build123d` (`E2E_PYTHON_PATH`, the
repository's `.venv`, or the one SliderCAD set up).

```bash
cd frontend
npm run test:ui                  # every UI test
npm run test:ui -- explorer      # the files whose name matches
npm run test:ui -- scratch/mine  # a throwaway check, in the ignored scratch/ folder
```

Start from the `app` fixture in `ui-tests/app.ts`, which finds the panes and the
Explorer's rows by name, and add to it rather than working around it. Find
everything else by role, name or label (`getByRole`, `getByTitle`), so the
accessible name is tested too. Never click at a place on the screen: a
`position` is only for testing the edges of an element already found by name.
Wait with `expect`, not with a fixed delay. When a test fails, its folder in
`ui-tests/results/` has a screenshot and the page's contents by role and name.

The **UI Tests** workflow runs them all on `main` and on each pull request that
can affect the app. It is separate from **CI passed** until it has run clean for
a while, so a failure shows red but does not block a merge or a release: look at
it anyway, with the screenshots in its `ui-test-results` artifact. Before
opening a pull request that changes how the UI behaves, run the files it
affects. Judge styling and layout by eye instead.

### Staging states for manual testing

Some screens appear only in states that are slow to reach by hand: a library
update needs a new upstream commit, an app update needs a release.
`tools/qa_state.py` fakes them in SliderCAD's settings files, and each command
has a partner that undoes it:

| Command                                             | What SliderCAD then shows                                                                          |
| --------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| `library-behind <id>` / `library-current <id>`      | Manage Libraries offers **Update** and **Changes** for it                                          |
| `library-modified <id>` / `library-unmodified <id>` | It offers **Restore**                                                                              |
| `app-update` / `app-current`                        | Settings offers a newer SliderCAD (a version-stamped build only; a plain `go build` reports `dev`) |

`<id>` is a downloaded library's `id` in `config.json`. Quit SliderCAD before
running it, since the app writes its settings back on save. Add a command here
rather than a one-off script, with a test in `tools/test_qa_state.py`, so it
keeps up with the settings format.

For a first-run state such as the Setup Wizard, start from an empty profile
instead. On Linux, `XDG_CONFIG_HOME=/tmp/slidercad-qa ./bin/slidercad` gives the
app a throwaway settings folder; pass the tool
`--config-dir /tmp/slidercad-qa/slidercad` to stage states there.

---

## 7. Semantic Versioning & Releases

SliderCAD follows [**Semantic Versioning 2.0.0**](https://semver.org/). While in
pre-release (`0.y.z`), a minor release (`0.2.0`) brings new features and may
break things; a patch release (`0.2.1`) only fixes bugs. The `python/` PyPI
package is published with every app release, under the same version.

On-disk files (`config.json`, `presets.json`) carry no version number. Readers
take the keys they know and ignore the rest; an incompatible change is allowed
to break during the `0.y.z` alpha.

How a version is chosen, when releases happen, and every step of cutting one are
in [**`RELEASING.md`**](RELEASING.md).

---

## 8. Security & Licensing

- Please report security vulnerabilities privately as described in
  [`docs/SECURITY.md`](SECURITY.md).
- SliderCAD is **source-available, not open source**: the app is under
  [PolyForm Noncommercial 1.0.0](../LICENSE), while `docs/`, `examples/` and
  `python/` stay Apache 2.0. See the License section of
  [`README.md`](../README.md).
- By contributing, you agree that your contribution is licensed under the same
  terms as the part of the repository it touches, and that the maintainer may
  relicense and sell it — including under a commercial license — without further
  permission or compensation. This is what keeps commercial licensing possible;
  there is no CLA to sign.
- Only contribute work you have the right to contribute. Do not paste code from
  a source whose license you have not checked.
