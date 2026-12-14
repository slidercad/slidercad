# Workspace Instructions: slidercad (SliderCAD)

> **Scope:** Applies to the `slidercad` repository.

> **Pre-Release Policy (`0.y.z` Alpha — Active Until `1.0.0`):** SliderCAD is in
> pre-release (`0.y.z`). Favor the cleanest, most ideal architecture and project
> structure—even when that introduces breaking changes across internal APIs,
> worker IPC, or frontend state. Aggressively remove dead or redundant code, and
> do **not** add backwards-compatibility shims, fallback parsers, or deprecated
> aliases. On-disk contracts (`config.json`, `presets.json`) carry **no version
> envelope**. Readers take the keys they know and ignore the rest, so additive
> changes cost nothing; an incompatible change is simply allowed to break during
> the alpha, in keeping with everything else in `0.y.z`. Atomic `tmp` + `rename`
> writes and corrupt-file backup preservation are unaffected and still required
> — they protect user data regardless of format.

> **Writing `build123d` code:** Before creating or editing any model, component,
> or `build123d` script, read
> [`skills/slidercad-modeling/SKILL.md`](skills/slidercad-modeling/SKILL.md).

---

## Architecture & Invariants

- **Web-Portable Core & Build Tags**:
    - Keep `internal/server` completely free of Wails imports (standard Go
      `net/http` JSON REST API + SSE). `internal/desktop` is the only package
      permitted to import Wails.
    - Desktop-only Wails v3 bindings (`wailsDialogs`, `wailsWindow`, window
      chrome) live in `internal/desktop/app_wails.go` (`//go:build !server`),
      with Windows-specific hooks in `internal/desktop/window_windows.go`
      (`//go:build windows && !server`) and a stub in
      `internal/desktop/window_other.go`.
    - Windows frameless titlebar dragging uses WebView2 native
      `NonClientRegionSupport` (`app-region: drag`) exclusively—keep Wails' JS
      `--wails-draggable: drag` scoped to non-Windows (`.titlebar-wails-drag`)
      and preserve the `internal/desktop/window_windows.go` `WndProcInterceptor`
      guard dropping synthetic `WM_NCLBUTTONDOWN` (`lParam == 0`) on
      non-foreground windows so inactive hover never triggers Windows taskbar
      flashes.
    - Headless HTTP/SSE server wiring lives in `internal/desktop/app_server.go`
      (`//go:build server`).
    - The repository root holds exactly two Go files, `main.go` and `embed.go`,
      and both remain build-tag agnostic. `internal/desktop` exposes
      `NewDialogs`, `New(Options)` and `AttachWindow` identically under both
      tags, so `main.go` never names a Wails type. `//go:embed` cannot reach a
      parent directory, so `frontend/dist` and `build/appicon.png` are embedded
      at the root and handed to `internal/desktop` through `Options`; the icon
      stays in `build/` because the packaging tasks generate the platform icons
      from it. Both default desktop and `-tags server` builds must always
      compile and pass `go vet`.
- **Agent Skills**: `skills/` holds only skills distributed with the app.
  `slidercad-modeling` is shipped to end users and is the only copy of the
  model-authoring guidance. Keep it self-contained (no paths outside its folder,
  no assumed library layout) and in step with `docs/MODEL_CONTRACT.md`. Any
  skill for developing SliderCAD itself is not shipped and belongs in
  `.agents/skills/`.
- **Model & Library Contract**:
    - Treat `docs/MODEL_CONTRACT.md` as the single source of truth for 3-tier
      progressive discovery (`parametric` / `script` / `error`), canonical
      `<library_id>/<rel_local_id>` model IDs, `<Model>Params` runtime
      introspection (no comment scraping), the `presets.json` shape, safe AST
      `update-defaults`, and export quality presets.
    - `python/` holds the Apache-2.0, zero-dependency, stdlib-only `slidercad`
      Python package (`param`, `param_list`, `group`, `load_preset`, `main`,
      `register_libraries`, `run_model`, `show_in_viewer`, `show_reference`,
      `get_exports_dir`). It is embedded in the Go binary (`embed.go`), injected
      into the worker, installed into SliderCAD's managed venv, and published to
      PyPI via `.github/workflows/pypi-publish.yml`. `__version__` in
      `python/slidercad/__init__.py` is the package's only version:
      `pyproject.toml` and the app both read it.
    - `slidercad_cli/` holds the headless CLI (`python -m slidercad_cli`) for
      validating and inspecting model libraries (`docs/CLI.md`). It is part of
      the SliderCAD application (PolyForm Noncommercial, embedded in `embed.go`)
      and drives `WorkerState` in-process rather than duplicating discovery,
      preset resolution, or build logic; both `slidercad_worker` and
      `slidercad_cli` share `slidercad_worker/bootstrap.py` so the bundled
      `slidercad` SDK always wins over any copy installed in the environment.
    - **The demo library is a mirror, not a fork.** `examples/demo_project`
      ships the same Gridfinity bin and components as `slidercad-models`, byte
      for byte, so a user who adds the reference library next finds what the
      demo taught them. Never edit a mirrored file here: change it in
      `slidercad-models`, validate it there, then run
      `python tools/sync_demo_library.py`. `tools/sync_demo_library.py --check`
      reports drift when that checkout is present, and
      `slidercad_worker/tests/test_demo_library_parity.py` checks what can be
      checked from this repository alone. The mirrored set is listed in both.
      `examples/demo_project/AGENTS.md` is this repository's own file and is not
      mirrored.
    - Models use `insert(...)`, not `add(...)`: `build123d` deprecated the
      latter in 0.13. `insert` has existed since 0.12, which is the floor in
      `internal/setup/install.go`.
    - **Progressive contract & DX philosophy**:
        - **Plain Python first, progressive power tools:** Keep the entry floor
          at vanilla `build123d` (Tier 1 scripts, Tier 2 typed `create_<stem>`
          functions with zero imports, flat Tier 3 `@dataclass` + optional
          `param()`). Geometry inside `create_<stem>` must stay ordinary
          `build123d`.
        - **SDK complexity budget:** Treat reusable-library features
          (`__role__`, `spec`, `group(...)` keywords, preset layering) as opt-in
          power tools. Before adding a new declarative keyword, special role
          rule, or metaprogramming hook to `slidercad` or
          `docs/MODEL_CONTRACT.md`, confirm the UI genuinely requires it and
          ordinary Python inside `create_<stem>` cannot express it.
        - **Two-track onboarding & docs:** Keep "writing a model" (minimal,
          low-ceremony first) clearly separated from "building reusable
          libraries" (components, specs, `bind`, `library.json`, preset
          layering) so newcomers never meet library-author complexity before
          their first slider.
        - **State Python-vs-app sharp edges plainly:** Whenever SDK behavior
          differs from naive Python expectations (for example, `group(bind=...)`
          runs on construction and `dataclasses.replace()`, not attribute
          assignment; `register_libraries(__file__)` resolves cross-library
          namespaces at runtime rather than for static type checkers/IDEs),
          document it explicitly in the contract and guides.
- **Security & Persistence Invariants** (see `docs/SECURITY.md`):
    - Preserve loopback `Host`, `Origin`/`Sec-Fetch-Site`, `Content-Type`, 2 MiB
      body-size, and strict CSP middleware (`internal/server/security.go`).
    - Preserve per-launch 256-bit `SLIDERCAD_WORKER_TOKEN` bearer auth on worker
      IPC and process-group / Job Object teardown.
    - Desktop helper actions (`open-editor`, `reveal-file`, `open-slicer`) must
      execute directly without a shell and validate symlink-resolved paths
      against configured library/export roots.
    - Use atomic file writes (`tmp` + `rename`) and preserve corrupt-file
      backups rather than silently overwriting user configs or presets.
      `internal/fsutil` is the single implementation (`WriteFileAtomic`,
      `WriteFileAtomicIfChanged`, `RenameWithRetry`); call it rather than adding
      another copy.

---

## Code Conventions & Style

These three principles come first and apply to every language in the repo.

- **Write for the human who maintains it next.** Every change will be read,
  reviewed and refactored by a human developer. Choose the plain, conventional
  solution a developer would expect over a clever one; name things for what they
  mean; keep functions and components small enough to read in one go; comment
  why, not what; leave no dead code. If a reviewer would need the chat that
  produced a change to understand it, the code, its comments or its commit
  message are missing something.
- **Say it once.** Before writing markup, logic or a style, search for an
  existing component, helper or token that already does it, and use it. When
  something would appear a second time, make it reusable instead of copying it:
  a Svelte component for repeated markup, a `src/lib/*.ts` function for repeated
  logic, a CSS custom property for a repeated value, a Go or Python helper for
  repeated code. A duplicate found while working counts too: consolidate it in
  the same change when it is small, otherwise record it as a follow-up.
- **Style through two tiers of tokens.** This covers all UI styling: fonts, font
  sizes and weights, spacing, colours, borders, radii, shadows and opacity.
  SliderCAD will let users restyle the app, and tokens are how.
    1. **Scale tokens** are the palette: Tailwind's and daisyUI's CSS variables
       (`--text-xs`, `--spacing`, `--color-primary`, `--radius-field`) plus the
       extra steps declared under `@theme` in `frontend/src/styles.css`
       (`--text-2xs`). Never type a raw value where a scale step exists.
    2. **Role tokens** say what a value is for (`--menu-list-bg`,
       `--form-field-help-font-size`, `--hint-opacity`) and default to a scale
       token, or to a broader role
       (`--form-field-help-font-size: var(--hint-font-size)`). They live in the
       `:root` block in `@layer base` of `styles.css`, grouped by component,
       named `--<block>-<property>`.

    Every class we author reads role tokens, never scale tokens or raw values,
    so overriding one role (help text size, menu background) changes that role
    and nothing else. Markup may use scale utilities (`text-xs`, `gap-2`,
    `bg-base-200`) for one-off layout, but as soon as a style plays a role in
    more than one place it becomes a component, a role class (`.hint`,
    `.path-text`) or a component prop backed by role tokens.

- **Formatting** — tools own it, so never hand-format or fight them. Prettier
  formats JS, TS, Svelte, CSS, HTML, JSON, YAML and Markdown
  (`prettier.config.mjs`: tabs, 120 columns, Markdown wrapped at 80,
  `CHANGELOG.md` unwrapped, `SKILL.md` frontmatter untouched); Ruff formats and
  lints Python (`ruff.toml`: 4 spaces, 120 columns, version pinned in
  `requirements-dev.txt`); `gofmt` formats Go. Run
  `npm --prefix frontend run format` and `ruff format . && ruff check --fix .`
  after editing. The demo library's mirrored files are excluded: format them in
  `slidercad-models` and sync.
- **Go (`internal/`, `*.go`)**:
    - Format with `gofmt`; keep `go vet` (desktop + `-tags server`) and
      `go test -race` clean.
    - Wrap errors with `fmt.Errorf("...: %w", err)` and prefer the Go standard
      library over new dependencies.
    - Isolate platform-specific code in `*_linux.go`, `*_unix.go`,
      `*_windows.go`, `*_other.go`.
    - Unit tests must isolate filesystem/env state via `t.TempDir()` and never
      mutate host `~/.config/slidercad`.
- **Frontend (`frontend/src/` — Svelte 5, TypeScript, Tailwind v4, daisyUI
  v5)**:
    - Use Svelte 5 runes (`$state`, `$derived`, `$effect`, `$props`); do not use
      legacy Svelte 4 `$:` or `export let`.
    - Maintain strict TypeScript (`strict: true`, avoid `any`); centralize
      shared API/domain types in `src/lib/types.ts`.
    - Keep pure logic and API clients in `src/lib/*.ts` with co-located Vitest
      suites (`*.test.ts`); keep `.svelte` components focused on presentation
      and interaction.
    - Use daisyUI v5 semantic tokens (`bg-base-100`, `text-base-content`,
      `btn-primary`, etc.) so all 6 curated themes render properly. Scope
      `three-cad-viewer` CSS overrides under `#cad-viewer-root` in
      `src/styles.css`.
    - **Styling ladder** — reach for these in order, and drop to the next rung
      only when the one above genuinely cannot express it:
        1. a daisyUI component class (`btn`, `input`, `badge`, `menu`,
           `collapse`);
        2. a project token already declared in `src/styles.css`
           (`--nav-pane-gutter`, `--nav-tree-indent`, `--nav-tree-guide-color`,
           ...);
        3. a Tailwind utility;
        4. a new rule in `src/styles.css`. Never hardcode a colour, and never
           hardcode a length that two separate nodes have to agree on — if two
           places must line up, they must read the same token, not the same
           number.
    - **Promote one-offs to tokens** — the two-tier rule above, applied to the
      frontend. Before committing a bespoke value, ask whether anything else in
      the app ought to match it. Gutters, indent steps, guide lines and row
      rhythm belong to a pane rather than to one component, so they become
      `--<block>-<property>` custom properties under `@layer base`, with the
      class that consumes them under `@layer components` (that layer order is
      what lets a one-off Tailwind utility still override a single node).
      User-customisable theming, spacing included, is a planned feature: a magic
      number in markup is a value a future theme cannot move.
    - **BEM for authored classes** — classes we write in `src/styles.css` follow
      `block__element--modifier` (`.nav-pane__header`, `.nav-tree__row`,
      `.nav-tree__row--library`). daisyUI and Tailwind class names stay as they
      are; BEM governs what we author, not what we consume.
    - **Icons** — import icons as components from Iconify through
      `unplugin-icons` (`import LucideX from '~icons/lucide/x'`), at Lucide's
      default size and stroke, sized with Tailwind classes. Use Lucide first;
      take another Iconify set only when Lucide has nothing that fits, and add
      that set's license to `THIRD_PARTY_NOTICES.txt` (Octicons supply the git
      branch library icon, Tabler the cloud and cloud download icons). Never
      hand-write an `<svg>` for a standard icon: only drawings of SliderCAD's
      own (the brand logo, `LayoutModeIcon`, the window controls, the resize
      grip) are inline. Icons are compiled into the bundle, never fetched at
      runtime.
    - **Shared UI components** — reach for these before writing markup:
      `FormField` (label, help, control), `PathInput` (monospace path or file
      name with an optional suffix or joined button), `ExportFolderField`,
      `IconButton` (icon-only buttons; `iconButtonClass()` where it must be a
      `<div>`), `ToolbarButton` (small outlined text button in a list header),
      `MenuItem` inside a `.menu-list` panel, `Badge`, `NoticeDot`, `RowBadge`,
      `RowIcon`, `RowActionButton`, `RowNotice` (a message under a list row with
      its buttons at the right), and the text role classes `.hint` (secondary
      text; `.hint--error`, `.hint--warning` for messages), `.path-text` (file
      paths), and `.quiet-action` for a secondary button that should not compete
      with the main one. Each takes props for intended variations and reads
      `--<component>-*` tokens in `src/styles.css`; extend one rather than
      restyling a copy.
    - **Badges, notice dots and counts** — use `Badge`, `NoticeDot`, `RowBadge`
      and `RowIcon`, never a hand-styled `<span>`. `Badge` defaults to the house
      style (daisyUI soft, `badge-xs`, no colour); pass `tone`, `variant`
      (`solid`, `outline`, `ghost`, `dash`) or `size="compact"` only when a
      badge is meant to differ, so every departure is visible in review. At the
      end of a list row, data (a count, a short label) goes in a `RowBadge` and
      status (read-only, a problem) is a bare `RowIcon`, muted or in the
      problem's colour. Their sizes and colours are tokens in `src/styles.css`
      (`--notice-dot-*`, `--row-badge-*`, `--row-icon-*`, `--badge-compact-*`).
      A state shown on more than one screen (Update available, Modified) takes
      its word and colour from `STATUS_BADGES` in `src/lib/statusBadges.ts`, so
      it reads the same everywhere.
    - **Row actions** — a button that takes something out of a list is always
      `RowActionButton`, never an inline button. Use `kind="remove"` (✕) when
      nothing is lost (a library or skills folder stays on disk) and
      `kind="delete"` (trash) when content is lost (a preset, a list item's
      values); confirm a delete that cannot be undone. Both rest quiet and turn
      to the error color on hover. It defaults to daisyUI's `btn-xs` size, the
      buttons it sits beside; pass `size` as a token when its neighbours differ.
      Close buttons use the same ✕ glyph, `XIcon`.
    - Keep `CadViewport` permanently mounted and lazy-loaded (`three-cad-viewer`
      in its own chunk, no inline `<script>` in `index.html`) so WebGL state and
      CSP guarantees are preserved.
- **Python Worker (`slidercad_worker/`)**:
    - Target Python 3.10+ (`from __future__ import annotations`, PEP 604 `X | Y`
      types), Ruff formatting and lint, explicit type annotations.
    - Keep the `slidercad_worker` package stdlib-only outside optional
      `build123d`/`ocp_tessellate` imports and the bundled `slidercad` SDK,
      which it shares logic with (`slidercad._library_imports`) so the app and
      standalone runs follow one rule. Its own modules are imported only after
      `__main__` puts the bundled SDK first on `sys.path`. It runs as
      `python -m slidercad_worker`, from a directory holding only the package
      and the bundled SDK, because `-m` puts the working directory on
      `sys.path`; the package name is unique because user model libraries share
      that `sys.path`.
    - Keep `slidercad_worker/tests/` runnable via `pytest` without `build123d`
      installed.

---

## Git, Commits, Versioning & Pull Requests

- **Commit Format (Conventional Commits v1.0.0)**:
    - `<type>(<scope>): <imperative lowercase subject>` (≤ 72 chars, no trailing
      period).
    - **Do not mark breaking changes** while the project is in pre-release
      (`0.y.z`): no `!` after the type/scope, no `BREAKING CHANGE:` footer, and
      no call-out in prose. Everything in `0.y.z` is expected to break, so the
      marker carries no information. Describe what changed in the body instead.
      Resume marking them once `1.0.0` is tagged.
    - **No AI attribution**: add no AI attribution to commits or pull requests:
      no `Assisted-by:` or `Co-authored-by:` trailer naming an AI tool, and no
      generated-by footer in PR descriptions.
    - **Types**: `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `style`,
      `chore`, `build`, `ci`.
    - **Canonical scopes**: `frontend`, `ui`, `viewport`, `server`, `worker`,
      `presets`, `storage`, `watcher`, `setup`, `e2e`, `packaging`, `ci`,
      `docs`, `deps`.
    - Keep commits atomic and cleanly scoped; never commit `bin/` outputs,
      `.venv/`, or local scratch files.
- **Commit & Push Policy**:
    - Local commits do not require prior approval once validation passes.
    - Never push to a remote without presenting a summary and receiving explicit
      user approval (asking to push counts as approval).
- **Changelog & Versioning** (the full process is in
  [`docs/RELEASING.md`](docs/RELEASING.md), the single source for it):
    - Every change a user would notice adds a line under `## [Unreleased]` in
      `CHANGELOG.md` in the **same commit** (Keep a Changelog 1.1.0 headings).
      Internal refactors and test-only changes don't need one.
    - The app's version is the release tag and is written nowhere else:
      `release.yml` stamps it into the packaging files with
      `tools/stamp_version.py`, so those files and `frontend/package.json` stay
      at `0.0.0` in git. The Python package's `__version__` changes only in a
      `chore: release` commit, following `docs/RELEASING.md`; its minor follows
      the app minor that ships the change (app `0.7.0` ships `slidercad`
      `0.7.0`).
    - Never move or delete a pushed tag.
- **Branching & Pull Requests** (see
  [`docs/CONTRIBUTING.md`](docs/CONTRIBUTING.md#5-branching--pull-requests)):
    - `main` must stay releasable: never leave a half-finished, user-reachable
      feature on it.
    - Small, self-contained changes may be committed directly to `main`. Work
      that spans several sessions, or breaks the app partway through, goes on a
      `<type>/<short-slug>` branch, rebased on `main` and squash-merged with a
      Conventional Commit PR title.
    - One piece of work is one branch and one PR, opened from `main`. Never
      stack PRs (a PR based on another PR's branch) unless the user asks for a
      stack: squash merges leave the branch above needing a `rebase --onto` and
      a force-push after every merge. Work too big for one PR is split into
      parts that each start from `main`, each merged before the next begins.
    - A fix for an older release lands on `main` first and is cherry-picked onto
      a `release/0.Y` branch, created from the tag only when needed.

---

## Validation Gate

Run relevant checks from the `slidercad` root before finishing changes (matching
`.github/workflows/ci.yml`):

```bash
# Formatting (Prettier across the repository, Ruff for Python, gofmt for Go)
npm --prefix frontend run format:check && ruff format --check . && ruff check . && test -z "$(gofmt -l .)"

# Frontend (check + unit tests + production bundle)
npm --prefix frontend run check && npm --prefix frontend run test && npm --prefix frontend run build

# Python worker, CLI & slidercad package (unit tests + demo library mirror)
pytest -v python/tests slidercad_worker/tests slidercad_cli/tests tools
python tools/sync_demo_library.py --check

# Go (vet both build tags + race-enabled unit tests)
go vet ./... && go vet -tags server ./... && go test -race -count=1 ./...
```

- When modifying `main.go`, `embed.go`, `internal/desktop/`, or packaging:
  verify both binaries build
  (`go build -o bin/slidercad . && go build -tags server -o bin/slidercad-server .`).
- **The opaque-box E2E suite is a release gate, not a per-change gate.** Run it
  **before pushing a release** (`go test -tags e2e -v -count=1 ./tests/e2e/...`;
  set `E2E_REQUIRE_CAD=1` for strict release gating—see `docs/TEST_INFRA.md`).
  Routine changes to worker IPC, the HTTP/SSE server, storage schemas, the
  watcher or security middleware do **not** have to run it, but they must still
  **keep it up to date**: when a change alters behaviour the suite asserts,
  update the affected tests in the same commit rather than leaving them to fail
  at release time. It compiles and runs on Windows, Linux and macOS; the few
  assertions that walk the process table skip on Windows. Keep it free of checks
  that only restate what a file says, and free of re-runs of `npm run check`,
  `npm test` or `pytest`, which are CI's jobs.

---

## Key Reference Docs

- [`docs/MODEL_CONTRACT.md`](docs/MODEL_CONTRACT.md) — Library discovery,
  `@dataclass` schema contract, `presets.json`, `update-defaults`, exports
- [`docs/SECURITY.md`](docs/SECURITY.md) — Threat model, HTTP/IPC hardening,
  server-mode caveats
- [`docs/TEST_INFRA.md`](docs/TEST_INFRA.md) — Opaque-box E2E suite architecture
  and runner commands
- [`docs/CONTRIBUTING.md`](docs/CONTRIBUTING.md) — Contributor workflow, style
  guide, and PR expectations
- [`docs/RELEASING.md`](docs/RELEASING.md) — Version numbers, when to release,
  and every step of cutting one
