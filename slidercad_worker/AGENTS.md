# Python Worker & CLI Instructions (`slidercad_worker/`, `slidercad_cli/`)

> **Scope:** Applies to `slidercad_worker/` and `slidercad_cli/`. Read alongside
> the root [`AGENTS.md`](../AGENTS.md).

## Language & Tooling

- Target Python 3.11+ (`from __future__ import annotations`, PEP 604 `X | Y`
  types), Ruff formatting and lint (`ruff.toml`, version pinned in
  `requirements-dev.txt`), and explicit type annotations.
- Keep `slidercad_worker` stdlib-only outside optional
  `build123d`/`ocp_tessellate` imports and the bundled `slidercad` SDK, which it
  shares logic with (`slidercad._library_imports`, `slidercad._manifest`) so the
  app and standalone runs follow one rule.

## Entry Points & Bundled SDK Isolation

- Both `slidercad_worker/__main__.py` and `slidercad_cli/__init__.py` call
  `slidercad_worker/bootstrap.py` before importing other modules so the bundled
  `slidercad` SDK (`python/slidercad`) always wins over any copy installed in
  the environment. The CLI does so in `__init__.py` because the processes that
  `try_builds.py` spawns never run `main()`.
- `slidercad_worker` runs as `python -m slidercad_worker` from a directory
  holding only the package and the bundled SDK, because `-m` puts the working
  directory on `sys.path`; package names (`slidercad_worker`, `slidercad_cli`)
  are unique because user model libraries share that `sys.path`.

## Reuse Between Builds

- `reuse.py` answers calls to imported components' (`__role__ = "component"`)
  `create` functions with copies of what they returned before, and `purity.py`
  computes everything a call depends on (`depends_on`) without trusting whole
  packages. `imported_code.py` walks only the library modules a model imports
  and disables reuse when any names operation history (`Select`, `ShapeHistory`,
  `_history`). A wrong shape is far worse than a slow one: whatever the code
  does not recognise as harmless must count as unsafe. A cache miss returns the
  original shape untouched, and a model never runs twice on error. Test a new
  rule against a fresh build of the same values. Trust a function or class by
  what it is, never by its name or `__module__`, which `functools.wraps` copies.
- Nothing kept is ever all there is to go by. `WorkerState.export` builds from
  scratch and compares that with what the app was shown (`view_outdated`),
  `render(from_scratch=True)` is **Rebuild**, and each render checks the files
  of all loaded code (`_notice_changed_source`) without waiting for the watcher.
  `test_reuse_walk.py` edits models at random and compares both ways of
  building.
- `meshes.py` keeps meshes by what a shape is written out as, never by a
  parameter, a name or the shape object, and does not retain strong references
  to discarded reference or layout shapes.
- Every cache of geometry has a limit in bytes, with its keys, and in entries.
  Every cache is emptied when a library or a file changes, and when a preset
  does unless it is keyed by the geometry itself, as meshes are. Add one only
  with both, and with a test.

## `slidercad_cli` Invariants

- Commands build from scratch (`WorkerState(reuse=False)`), except `benchmark`.

- `slidercad_cli/` (`python -m slidercad_cli`) is part of the SliderCAD
  application (PolyForm Noncommercial, embedded in `embed.go`, documented in
  `docs/CLI.md`).
- Drive `WorkerState` in-process rather than duplicating discovery, preset
  resolution, build, or export logic.
- `internal/presets` owns the user's preset files, and
  `slidercad_cli/presets.py` repeats only what reading them takes. Both run the
  cases in `internal/presets/testdata/listing.json`: a change to how presets are
  found, merged or ordered starts with a case there. Never write a preset file
  from Python: `preset_store.py` has `internal/presets` do it.
- What the user has saved must never fail a library's `check`, or change what it
  says about the library.
- Keep `slidercad_cli` stdlib-safe to import without `build123d` or `numpy`
  installed (lazy-import `numpy` inside `preview` functions rather than at
  module import time).

## Testing

- Keep `slidercad_worker/tests/` and `slidercad_cli/tests/` runnable via
  `pytest` without `build123d` installed (skip CAD-backed tests cleanly when
  `build123d` is absent).

- Before committing, run `python tools/check.py --fix` from the repository root:
  it formats and lints the changed files and runs the pytest suites they can
  affect, in parallel. See the root [`AGENTS.md`](../AGENTS.md#validation-gate).
