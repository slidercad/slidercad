# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

While SliderCAD is in pre-release (`0.y.z`), on-disk formats and the model contract may change
without a compatibility path. See the pre-release policy in `AGENTS.md`.

## [Unreleased]

Initial public alpha. Nothing has been released or tagged before this entry, so everything below is
new rather than changed.

### Added

**Model discovery and the library contract**

- Register multiple `build123d` libraries, browsed in a nested Explorer tree with collision-free
  canonical `<library_id>/<rel_local_id>` model IDs.
- Three tiers of progressive discovery, with no configuration required:
  - **Full parametric** — a `<Model>Params` `@dataclass` yields a structured form with collapsible
    groups, section `enabled: bool` toggles, conditional `when` visibility, `Literal`/`Enum`
    dropdowns, `Optional[T]` *Auto* fields, list parameters (`param_list`), and `@default_preset`.
  - **Function parametric** — controls generated from the typed signature of a `create_*`,
    `create`, `build` or `generate` function.
  - **Arbitrary scripts** — zero-boilerplate preview capturing `show()` / `show_object()` or
    top-level shapes, with inline diagnostics for files that fail to parse.
- `docs/MODEL_CONTRACT.md` as the published contract, with `utils/params.py` (`param`, `param_list`,
  `group`, `@default_preset`) as a stdlib-only, Apache 2.0 helper that models may use or ignore.
- A model declares what it is in source: `__role__ = "component"` marks a model as embeddable.
  Directory names carry no meaning, so reclassifying a model is an edit rather than a file move.
- Safe AST `update-defaults`, writing edited values back into literal defaults in the source file,
  including `group()` toggles, presets and nested params.
- **New Model** scaffolding, model rename, and a right-click Explorer context menu.

**Components and presets**

- Reusable components linked with `group(CompParams, enabled=..., preset=..., params={...})`,
  resolved from the component's own `presets.json`, with an inline component preset picker and
  sparse `component_presets` overrides.
- Presets stored as sparse diffs in `presets.json` (or `<stem>.presets.json` for shared folders),
  plus user-local presets kept outside the library so a working tree stays clean.
- Print-verification status per preset (`unverified`, `unusable`, `usable`, `verified`) with notes,
  and smart default preset naming derived from `export_filename(params)`.

**Viewport and editing loop**

- Lazy-loaded, permanently mounted `three-cad-viewer` across three resizable layouts, preserving
  camera pose, clipping planes, ortho/perspective mode, grid and axes, transparency, black edges and
  part-tree visibility across parameter edits, preset changes, layout switches and hot reloads.
- Viewport status bar with dimensions, build timing, a live build timer, **Cancel Build**, and an
  expandable drawer for errors and Python tracebacks.
- Recursive `fsnotify` hot reload over SSE: editing a `.py` file, including shared components and
  `utils/`, refreshes schemas and presets while preserving unsaved tweaks and re-renders in place.

**Python environment and worker**

- First-launch onboarding wizard that detects existing interpreters or provisions an environment
  with a SHA-256 verified `uv` bootstrap and a managed Python 3.14 venv carrying `build123d` and
  `ocp_tessellate`. No system Python setup required.
- Persistent supervised worker keeping `build123d` / `OCP` warm in memory, with crash auto-recovery
  and clean process-group / Windows Job Object teardown.

**Exports and maker workflow**

- Export `.stl`, `.step` and `.3mf` with `draft` / `standard` / `fine` / `custom` tessellation
  quality, and optional `export_filename(params)` naming.
- Desktop actions **Open in Editor**, **Reveal in Folder** and **Open in Slicer**, each executed
  without a shell and validated against configured library and export roots.
- Built-in offline demo library, so the app is usable with no network access once Python is
  provisioned. It mirrors the reference library's Gridfinity bin and the three components it
  embeds byte for byte, rather than shipping a simplified stand-in, so adding `slidercad-models`
  later changes nothing a user has already learned.
- Six curated daisyUI themes (`slider`, `dark`, `light`, `dracula`, `night`, `emerald`).

**AI coding-agent support**

- A `slidercad-modeling` skill shipped in the binary, covering the model contract, component
  composition, modeling idioms, self-checks and a `build123d` API reference.
- Opt-in install from the onboarding wizard or Settings into global agent skill folders (Claude
  Code, Antigravity, Codex, Cursor, GitHub Copilot, Windsurf, and the shared `~/.agents/skills/`),
  written atomically with a manifest, never overwriting an edited copy without a backup. Headless
  server builds offer only a `.zip` download.
- `AGENTS.md` and `utils/params.py` scaffolding offered when a library is added or created, plus a
  workspace-level `AGENTS.md` explaining that each subfolder is an independent library.

**Desktop, server and security**

- Native Wails v3 desktop app for Linux, macOS and Windows, or a headless HTTP/SSE server build
  (`-tags server`, with `Dockerfile.server`) from the same codebase.
- Loopback `Host` / `Origin` / `Sec-Fetch-Site` / `Content-Type` checks, strict CSP with no inline
  scripts, a 2 MiB request limit, and per-launch 256-bit bearer-token worker IPC.
- Atomic `tmp` + `rename` writes for `config.json` and `presets.json`, preserving a backup of a
  corrupt file rather than overwriting it.
- In-app version display with copy-to-clipboard, for bug reports.
- Tag-triggered release workflow producing a macOS universal `.dmg`, a Windows NSIS installer and
  portable `.zip`, Linux `.deb` / `.rpm` / `.tar.gz`, and `SHA256SUMS.txt`.

### Changed

Only relevant if you built from source before this release; there is no prior published version.

- Canonical model IDs are now purely the path relative to the library root. A model under `models/`
  keeps that segment, so `<lib>/can_lid` became `<lib>/models/can_lid`.
- `ModelInfo.kind` became `parametric?: boolean`. A file that currently fails to parse keeps its
  previous value and reports `parse_error` separately, so a row no longer changes identity while
  being edited. A file that has never parsed reports no `parametric` value at all.
- The Explorer renders the real directory tree. The synthetic `Models` and `Components` groups are
  gone, every model row carries a role icon, and the library row is always shown as a sticky
  zero-indent header, so adding a second library no longer re-indents everything.

### Removed

- The `schema_version` envelope on `config.json` and `presets.json`. Readers take the keys they know
  and ignore the rest; a file that still carries the key loads normally.
- `__category__` and the `category` field, along with the Folder/Category browse switch and the
  Explorer role filter. A single category could not express that a model belongs to more than one
  domain; tags are planned instead.
- The special meaning of a `components/` directory. Declare `__role__ = "component"` instead.

[Unreleased]: https://github.com/slidercad/slidercad/commits/main
