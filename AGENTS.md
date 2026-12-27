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

## Area Instructions

- Before editing `frontend/`, read [`frontend/AGENTS.md`](frontend/AGENTS.md).
- Before editing `internal/`, `cmd/`, `main.go`, or `embed.go`, read
  [`internal/AGENTS.md`](internal/AGENTS.md).
- Before editing `slidercad_worker/` or `slidercad_cli/`, read
  [`slidercad_worker/AGENTS.md`](slidercad_worker/AGENTS.md).

---

## Architecture & Invariants

- **Web-Portable Core & Build Tags**: Keep `internal/server` free of Wails
  imports and both desktop and `-tags server` builds compiling cleanly; see
  [`internal/AGENTS.md`](internal/AGENTS.md) for the exact file and build-tag
  rules.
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
    - `slidercad_cli/` holds the headless CLI (`python -m slidercad_cli`,
      [`docs/CLI.md`](docs/CLI.md)) as part of the SliderCAD application
      (PolyForm Noncommercial, embedded in `embed.go`), driving `WorkerState`
      in-process; see
      [`slidercad_worker/AGENTS.md`](slidercad_worker/AGENTS.md).
    - **The demo library is a mirror, not a fork.** `examples/demo_library`
      ships the same Gridfinity bin and components as `slidercad-models`, byte
      for byte, so a user who adds the reference library next finds what the
      demo taught them. Never edit a mirrored file here: change it in
      `slidercad-models`, validate it there, commit and push it, then run
      `python tools/sync_demo_library.py`, which also pins that commit in
      `tools/slidercad-models.lock`. CI tests against the pinned commit, never
      the library's moving `main`, so a change here that needs a library change
      moves the pin in the same PR. `tools/sync_demo_library.py --check` reports
      drift when that checkout is present, the daily `demo-mirror.yml` reports
      drift from the library's `main`, and
      `slidercad_worker/tests/test_demo_library_parity.py` checks what can be
      checked from this repository alone. The mirrored set is listed in both.
      `examples/demo_library/AGENTS.md` is this repository's own file and is not
      mirrored.
    - Models use `insert(...)`, not `add(...)`: `build123d` deprecated the
      latter in 0.13. `insert` has existed since 0.12, which is the floor in
      `internal/setup/cad-requirements.txt`.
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
          runs on construction and when a field of the declaring instance is
          assigned, not when a field inside a sibling group is changed in place;
          `register_libraries(__file__)` resolves cross-library namespaces at
          runtime rather than for static type checkers/IDEs), document it
          explicitly in the contract and guides.
- **Security & Persistence Invariants** (see
  [`docs/SECURITY.md`](docs/SECURITY.md)):
    - Preserve loopback `Host`, `Origin`/`Sec-Fetch-Site`, `Content-Type`, 2 MiB
      body-size, and strict CSP middleware (`internal/server/security.go`).
    - Preserve per-launch 256-bit `SLIDERCAD_WORKER_TOKEN` bearer auth on worker
      IPC and process-group / Job Object teardown.
    - Desktop helper actions (`open-editor`, `reveal-file`, `open-slicer`) must
      execute directly without a shell and validate symlink-resolved paths
      against configured library/export roots.
    - Use atomic file writes (`tmp` + `rename` via `internal/fsutil`) and
      preserve corrupt-file backups rather than silently overwriting user
      configs or presets.
- **Privacy Invariants** (the promises in
  [`docs/SECURITY.md`](docs/SECURITY.md#privacy); keep the two in step):
    - Never capture the screen or another window, monitor input outside the
      app's own window, or read the clipboard except in a paste the user makes
      into one of SliderCAD's fields.
    - Send nothing anywhere but the endpoints listed under _Outbound Update
      Checks_: no telemetry, crash reporting, or analytics. A new destination
      changes that list and needs Luke's approval.
    - Diagnostics are local: logs and crash details go to SliderCAD's own
      folders as plain text, size-capped and rotated, and leave the computer
      only when the user shares them. They hold SliderCAD's own state (versions,
      OS, settings, errors, tracebacks, worker output), never model source or
      another program's data, and anything built for sharing shows the home
      folder as `~`.
    - When checking the UI, capture only SliderCAD's own window (by its window
      handle, or a test browser's page), never a region of the screen.

---

## Core Principles & Formatting

These three principles apply to every language in the repo:

- **Write for the human who maintains it next.** Choose the plain, conventional
  solution over a clever one; name things for what they mean; keep functions and
  components small enough to read in one go; comment why, not what; leave no
  dead code.
- **Say it once.** Before writing markup, logic, or a style, search for an
  existing component, helper, or token that already does it, and reuse or
  extract it rather than duplicating it.
- **Style through two tiers of tokens.** UI styling uses scale tokens (palette)
  and role tokens (`--<block>-<property>`), never raw values; see
  [`frontend/AGENTS.md`](frontend/AGENTS.md).
- **Formatting** — tools own it (`prettier.config.mjs`, `ruff.toml` with Ruff
  pinned in `requirements-dev.txt`, `gofmt`). `python tools/check.py --fix`
  formats what you changed. Format mirrored demo files in `slidercad-models` and
  sync.

---

## Git, Commits, Versioning & Pull Requests

- **Commit Format (Conventional Commits v1.0.0)**:
    - `<type>(<scope>): <imperative lowercase subject>` (≤ 72 chars, no trailing
      period).
    - **Do not mark breaking changes** while in pre-release (`0.y.z`): no `!`,
      no `BREAKING CHANGE:` footer, and no call-out in prose.
    - **No AI attribution** in commits or PRs (`Assisted-by:`,
      `Co-authored-by:`, or generated-by footers).
    - **Types**: `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `style`,
      `chore`, `build`, `ci`.
    - **Canonical scopes**: `frontend`, `ui`, `viewport`, `server`, `worker`,
      `presets`, `storage`, `watcher`, `setup`, `e2e`, `packaging`, `ci`,
      `docs`, `deps`.
    - Keep commits atomic and cleanly scoped; never commit `bin/` outputs,
      `.venv/`, or local scratch files.
- **Commit & Push Policy**:
    - Local commits do not require prior approval once validation passes.
    - Pushing a `<type>/<short-slug>` branch and opening or updating its pull
      request are pre-approved once validation passes. Report what was pushed.
    - Everything else needs explicit user approval, after presenting a summary
      (asking for it counts as approval): pushing to `main`, merging a pull
      request, pushing or moving tags, publishing releases, force-pushing, and
      deleting remote branches.
- **Changelog & Versioning** (see [`docs/RELEASING.md`](docs/RELEASING.md)):
    - Every change a user would notice adds a line under `## [Unreleased]` in
      `CHANGELOG.md` in the **same commit**. Internal refactors and test-only
      changes don't need one.
    - The app's version is the release tag; packaging files and
      `frontend/package.json` stay at `0.0.0` in git. The release commit sets
      the Python package's `__version__` to the same version. Never move or
      delete the tag of a published release. Publishing a release also puts the
      Python package on PyPI for good.
- **Branching & Pull Requests** (see
  [`docs/CONTRIBUTING.md`](docs/CONTRIBUTING.md#5-branching--pull-requests)):
    - `main` must stay releasable. All feature work, and any group of fixes or
      features, goes on a `<type>/<short-slug>` branch and through a
      squash-merged PR (no stacked PRs unless asked).
    - Only a quick, standalone fix may be pushed straight to `main`, and only
      with explicit approval for that push. If a fix grows, or a second change
      joins it, move it to a branch and open a PR.

---

## Validation Gate

- **While working**, run only the tests for what you are changing (one Go
  package, one Vitest file, one pytest file).
- **Once before committing**, run `python tools/check.py` from the `slidercad`
  root (`--fix` runs the formatters first). It checks what differs from
  `origin/main`, runs the relevant checks in parallel and prints output only for
  failures. Run nothing else unless it fails. `--full` runs every check, for a
  change to shared tooling or before a release. CI runs every job a pull request
  can affect (macOS only once merged), and everything on `main`. The commands it
  runs are listed in
  [`docs/CONTRIBUTING.md`](docs/CONTRIBUTING.md#6-validation-checklist).
- When modifying `main.go`, `embed.go`, `internal/desktop/`, or packaging:
  verify both binaries build
  (`go build -o bin/slidercad . && go build -tags server -o bin/slidercad-server .`).
- **CI owns the full opaque-box E2E suite.** Do **not** run the full
  `./tests/e2e/...` suite locally; CI's `cad-e2e` job runs it on every PR it can
  affect and every push to `main`, with `E2E_REQUIRE_CAD=1`. Locally, run only
  affected E2E tests by name (`go test -tags e2e -run TestName ./tests/e2e/...`)
  or compile-check with `go test -tags e2e -c ./tests/e2e/...`. Still keep
  `tests/e2e/` up to date in the same commit whenever a change alters behaviour
  the suite asserts, and keep it free of checks that only restate what a file
  says or re-run `npm run check`, `npm test`, or `pytest`.
- **Do not watch CI after pushing** unless explicitly asked.
- **Run the UI tests sparingly**, for behaviour and not for styling; see
  [`frontend/AGENTS.md`](frontend/AGENTS.md#verification). When a check does
  need a browser, use `frontend/ui-tests/`, never a hand-made script. Find
  elements by role, name or label; never click or look up anything by its
  position on the screen. See
  [`docs/CONTRIBUTING.md`](docs/CONTRIBUTING.md#ui-tests).
- **Do not chase problems your change did not cause.** If a problem turns out to
  predate your change, finish the task, report it, and ask before investigating
  further. If a UI check fails twice for reasons in the test itself, fix the
  test setup before running it again.

---

## Key Reference Docs

- [`docs/MODEL_CONTRACT.md`](docs/MODEL_CONTRACT.md) — Library discovery,
  `@dataclass` schema contract, `presets.json`, `update-defaults`, exports
- [`docs/CLI.md`](docs/CLI.md) — Headless `slidercad_cli` commands and JSON
  output schema
- [`docs/SECURITY.md`](docs/SECURITY.md) — Threat model, HTTP/IPC hardening,
  server-mode caveats
- [`docs/TEST_INFRA.md`](docs/TEST_INFRA.md) — Opaque-box E2E suite architecture
  and runner commands
- [`docs/CONTRIBUTING.md`](docs/CONTRIBUTING.md) — Contributor workflow, style
  guide, and PR expectations
- [`docs/RELEASING.md`](docs/RELEASING.md) — Version numbers, when to release,
  and every step of cutting one
