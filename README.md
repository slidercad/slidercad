<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="build/assets/brand/slidercad-wordmark-full-caps-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="build/assets/brand/slidercad-wordmark-full-caps-light.svg" />
    <img alt="SliderCAD" src="build/assets/brand/slidercad-wordmark-full-caps-light.svg" width="320" />
  </picture>
</p>

**Your [`build123d`](https://github.com/gumyr/build123d) models, on sliders.**

SliderCAD is a local-first desktop app for _driving_ parametric `build123d`
models: browse a library, dial in the exact millimeters, and export `.3mf`,
`.stl` or `.step` straight into your slicer — then save the parameter set, with
a note saying whether the part actually printed.

It is not an editor. Keep writing models in VS Code, Cursor or your coding agent
of choice — SliderCAD watches the files and re-renders on save. It ships an
agent skill ([`slidercad-modeling`](#ai-agent-skill)) so your agent writes real,
dimensioned geometry that SliderCAD can open, and the model standard is
permanently Apache-2.0, so nothing you author is locked to this app.

> **Status: Alpha**
> [![Latest release](https://img.shields.io/github/v/release/slidercad/slidercad?include_prereleases&label=latest)](https://github.com/slidercad/slidercad/releases)
> — Active pre-release development; on-disk formats and the model contract may
> still evolve before `1.0.0`. See
> [`docs/MODEL_CONTRACT.md`](docs/MODEL_CONTRACT.md) for the model & library
> contract, [`CHANGELOG.md`](CHANGELOG.md) for release notes, and
> [slidercad.com](https://slidercad.com) for the project page.

---

## Download & Install (Alpha)

Grab the installer for your platform from the
[**latest release**](https://github.com/slidercad/slidercad/releases/latest).
You do **not** need Python, Go or Node — the first-launch wizard provisions an
isolated Python environment for you.

| Platform    | Download                                               | Notes                                                                                                  |
| :---------- | :----------------------------------------------------- | :----------------------------------------------------------------------------------------------------- |
| **Windows** | `SliderCAD-<ver>-windows-amd64-setup.exe`              | Installs per-user, no admin needed. `...-windows-amd64-portable.zip` is also published.                |
| **macOS**   | `SliderCAD-<ver>-macos-universal.dmg`                  | Runs on Apple Silicon and Intel. Open it and drag SliderCAD onto the Applications folder.              |
| **Linux**   | `SliderCAD-<ver>-linux-amd64.deb` / `.rpm` / `.tar.gz` | `sudo apt install ./SliderCAD-*-linux-amd64.deb`, or `sudo dnf install ./SliderCAD-*-linux-amd64.rpm`. |

Verify your download against `SHA256SUMS.txt` from the same release if you want
to.

### Alpha builds are unsigned

Windows builds are not code-signed, and macOS builds are not notarized by Apple,
so the OS will warn you on first launch. This is expected.

- **Windows:** SmartScreen shows "Windows protected your PC" → **More info** →
  **Run anyway**.
- **macOS:** open the app once (Gatekeeper will block it), then go to **System
  Settings → Privacy & Security → Open Anyway** (on macOS 14 and earlier,
  right-click the app → **Open** also works). If Gatekeeper still blocks it, run
  `xattr -cr /Applications/SliderCAD.app`.
- **Linux:** nothing to bypass. For the `.tar.gz`, `chmod +x` the binary first.

### Updating on macOS

1. Quit SliderCAD (**SliderCAD → Quit**, or ⌘Q), not just its window.
2. Open the new `.dmg` and drag SliderCAD onto the Applications folder,
   replacing the old copy. Always install from the `.dmg`: an app run straight
   from Downloads or from the disk image is run from a temporary location, and
   macOS may refuse to open it.
3. Open it. Gatekeeper treats each new version as a new app, so you may need
   **Open Anyway** again.

If it bounces in the Dock and never opens, an old copy is probably still
running: quit SliderCAD in Activity Monitor (or run `pkill -x slidercad` in
Terminal), then run `xattr -cr /Applications/SliderCAD.app` and open it again.

### The `slidercad-cli` command

SliderCAD comes with `slidercad-cli`, a terminal command that checks, exports
and previews models, which coding agents use to check their work (see
[`docs/CLI.md`](docs/CLI.md)). The Windows installer and the Linux `.deb` and
`.rpm` put it on your `PATH`. On macOS, open **Settings → Python** and click
**Install `slidercad-cli` Command**, which links it into `/usr/local/bin` (macOS
asks for your password). Updating the app updates the command; there is no need
to install it again.

Prefer to build it yourself? See [Quick Start](#quick-start) below.

---

## Features

- **Multi-Library Explorer & Progressive Discovery**: Register multiple
  `build123d` model libraries (with optional **read-only** protection for
  downloaded libraries) in a nested Explorer tree with collision-free canonical
  IDs (`<library>/<rel>`). Automatically supports three tiers:
    1. **Full Parametric (`<Model>Params` `@dataclass`)**: Structured parameter
       forms with collapsible groups, section header `enabled: bool` toggles,
       `show=`/`hide=` field scoping, conditional `when` visibility,
       `Literal`/`Enum` dropdowns, `Optional[T]` `Auto` fields, list parameters
       (`param_list`), reusable components and shared `__role__ = "spec"`
       parameter specifications, and safe AST source default updates.
    2. **Function Parametric**: Auto-generated controls from the typed signature
       of `create_<file name>`.
    3. **Arbitrary `build123d` Scripts**: Zero-boilerplate preview capturing
       `show()`/`show_object()` or top-level shapes—plus inline diagnostics for
       files with syntax errors.
- **Persistent Supervised Python Worker**: Keeps `build123d`/`OCP` warm in
  memory for responsive live edits, with per-launch bearer-token IPC, live build
  timer, Cancel Build support, crash auto-recovery, and clean process-group
  teardown.
- **Interactive 3D CAD Viewport**: Lazy-loaded, permanently mounted
  `three-cad-viewer` across 3 resizable layouts (`Single Column`,
  `Side by Side`, `Right Parameters`) preserving camera pose, clipping planes,
  ortho/perspective mode, grid/axes, transparency, black edges, and part-tree
  visibility across parameter edits, presets, layout switches, and hot reloads,
  with optional `preview_<stem>` / `show_reference(...)` context geometry
  excluded from exports.
- **Presets & Verification Notes**: Stores sparse-diff presets in `presets.json`
  (or `<stem>.presets.json` in shared folders) plus user-local overrides, with
  verification status badges (`unverified`, `unusable`, `usable`, `verified`)
  and notes.
- **Hot Reload**: Recursive `fsnotify` watcher warm-reloads the running worker
  on `.py` edits (including shared components, specs, helpers, and
  `library.json`), refreshes schemas/presets while preserving unsaved tweaks,
  and re-renders in place over SSE.
- **Maker Workflow & Exports**: Export `.stl`, `.step`, and `.3mf` with
  `draft`/`standard`/`fine`/`custom` tessellation quality presets and optional
  `export_filename(params)` naming; quick desktop actions (**Open in Editor**,
  **Reveal in Folder**, **Open in Slicer**); built-in offline demo project;
  **New Model** scaffolding; first-launch Python/`uv` onboarding wizard; and 6
  curated daisyUI themes.
- **Desktop & Web-Portable Server Modes**: Run as a native Wails v3 desktop app
  (Linux, macOS, Windows) or compile a headless HTTP/SSE server (`-tags server`,
  with included `Dockerfile.server`) serving browser downloads—backed by strict
  loopback/Origin/CSP security middleware.

---

## Quick Start

Built with **Wails v3 (Go) + Svelte 5 + TypeScript + Tailwind CSS v4 + daisyUI
v5 + `three-cad-viewer`**, backed by a **persistent supervised Python worker**.

### Prerequisites

- **Go** `1.26+` and **Wails v3** (`wails3`) for desktop builds (Linux requires
  `libgtk-4-dev` and `libwebkitgtk-6.0-dev`)
- **Node.js** `22+` (for the Svelte 5 frontend)
- **Python** `3.10+` with `build123d >= 0.12` and `ocp_tessellate` (the
  first-launch onboarding wizard can detect existing venvs or provision an
  environment via `uv`)

### Development Mode

```bash
wails3 dev
```

### Build & Run

```bash
# Build frontend assets (embedded into Go binaries via embed.go)
npm --prefix frontend ci
npm --prefix frontend run build

# Native desktop binary
go build -o bin/slidercad .
./bin/slidercad

# Headless HTTP/SSE server binary (optional)
go build -tags server -o bin/slidercad-server .
./bin/slidercad-server
```

### Validation & Testing

```bash
# The checks your change needs, in parallel (--full for all of them)
python tools/check.py

# Opaque-box E2E suite (optional; set E2E_REQUIRE_CAD=1 for strict CAD geometry gates)
go test -tags e2e -v -count=1 ./tests/e2e/...
```

See [`docs/CONTRIBUTING.md`](docs/CONTRIBUTING.md#6-validation-checklist) for
what it runs.

### First Launch

1. Launch **SliderCAD**—the onboarding wizard helps you create **My Models**,
   download the official **SliderCAD Models** library (marked read-only), or
   open your own `build123d` repository / the built-in offline **Demo Project**,
   and configure a Python interpreter (or provision one via `uv`).
2. Browse libraries and models from the left Explorer sidebar, or create a new
   parametric model with **New Model**.
3. Adjust parameters in real time, save and verify presets, or export `.STL`,
   `.STEP`, and `.3MF`.

---

## AI Agent Skill

[`skills/slidercad-modeling`](skills/slidercad-modeling/) teaches an AI coding
agent to write SliderCAD models: the model contract, component composition,
`presets.json`, and a `build123d` API reference.

**Let SliderCAD install it.** The skill ships inside the app, so you do not need
this repository. The setup wizard's **AI Agent** step detects the coding agents
you have and installs it for them; you can re-run it any time from **Settings →
AI Agents**, which also tells you when a SliderCAD update ships a newer skill.
The same panel can install the skill into a custom folder you pick and track it
for future updates (removing a custom folder from the list never deletes files
on disk).

**Keeping an agent's skills folder as a symlink?** SliderCAD never writes
through a directory link, so if `~/.claude/skills` (or any other target folder)
is a symlink or Windows junction — pointing into a dotfiles repository, say —
the panel flags and skips it (and installs refuse with
`refusing to write through symlink: <path>`). This is deliberate: following the
link would put the files somewhere other than the path the panel showed you. Use
**Add folder…** under **Custom folders** and pick the real folder the link
points at; every agent linked to it then sees the skill, and SliderCAD tracks
that folder for future updates.

Running the headless server build (`-tags server`)? Installing into your home
folder is disabled there — use **Download `.zip`** and copy the folder in
yourself.

### Connecting Your Agent

Once the skill is installed, the same few things matter in every agent:

1. **Open the folder your new models go in** (usually **My Models**), so the
   agent can read and write it and finds the `AGENTS.md` SliderCAD put there.
2. **Use its agent or coding mode**, the one that can read and edit files on
   your computer. A plain chat can't see your folder or the skill.
3. **Choose a capable model**, not a fast or budget one, when creating a new
   model.
4. **Check it worked:** ask _"Which SliderCAD skill do you have?"_ It should
   name `slidercad-modeling`.

**Settings → AI Agents** shows the folder and has a **Copy Starter Prompt**
button for a first request.

### Manual Install Locations

Copy the whole `slidercad-modeling` folder into your agent's global skills
folder:

| Agent           | Folder                                           |
| :-------------- | :----------------------------------------------- |
| Claude Code     | `~/.claude/skills/slidercad-modeling/`           |
| Antigravity     | `~/.gemini/config/skills/slidercad-modeling/`    |
| Codex / ChatGPT | `~/.codex/skills/slidercad-modeling/`            |
| Cursor          | `~/.cursor/skills/slidercad-modeling/`           |
| GitHub Copilot  | `~/.copilot/skills/slidercad-modeling/`          |
| Windsurf        | `~/.codeium/windsurf/skills/slidercad-modeling/` |
| Shared          | `~/.agents/skills/slidercad-modeling/`           |

Cursor, Codex, GitHub Copilot, Windsurf and Gemini CLI also read
`~/.agents/skills/`, so installing both there and into one of those agents
leaves two copies. Claude Code and Antigravity use their own folders. On
Windows, `~` is `%USERPROFILE%`.

### Using the ChatGPT app

Only the ChatGPT desktop app's **Codex** view loads the skill. Chat and Work can
open your folder, but they don't load skills from it, so they write models
without SliderCAD's guidance.

1. In SliderCAD's **Settings → AI Agents**, install the skill for **Codex /
   ChatGPT**.
2. In ChatGPT, create a project and add your library folder (for example
   `my-models`) under **Source folders**.
3. Switch to **Codex** from the top-left menu, then start a chat with **+ → Work
   in a project** and pick that project.

### Recommended AI Workspace

SliderCAD groups the libraries it downloads and scaffolds under a single
workspace folder (`<Documents>/slidercad/` on most systems). Opening your coding
agent at that folder rather than at one library lets it read `slidercad-models/`
and `demo/` as worked examples while it writes in `my-models/`. Each subfolder
is an independent library — import across libraries only via their library
namespace (e.g. `from slidercad_models.components.pull_tab import ...`), never
bare `components/`, as the `AGENTS.md` SliderCAD writes there explains.

---

## Bugs & Feedback

Found a bug or have an idea?
[Open an issue](https://github.com/slidercad/slidercad/issues). For bugs,
include your SliderCAD version and operating system. Security problems should be
reported privately instead; see the
[Security Policy](docs/SECURITY.md#reporting-a-vulnerability).

---

## Documentation

- [**Key Concepts**](docs/KEY_CONCEPTS.md) — Plain-language overview of
  libraries, models vs. components vs. specs, presets, verification notes, and
  context previews.
- [**Model & Library Contract**](docs/MODEL_CONTRACT.md) — Discovery rules,
  `<Model>Params` metadata helpers (`slidercad` Python package), `presets.json`
  schema, safe `update-defaults`, and export formats.
- [**Contributing Guide**](docs/CONTRIBUTING.md) — How to report bugs and
  propose changes, development workflow, code conventions, and pull request
  checklist.
- [**Releasing**](docs/RELEASING.md) — What version numbers mean, when releases
  happen, and how one is cut.
- [**E2E Test Infrastructure**](docs/TEST_INFRA.md) — Opaque-box E2E test suite
  architecture and strict CAD release gates.
- [**Security Policy**](docs/SECURITY.md) — Trust & threat model, HTTP/IPC
  hardening, server-mode caveats, and vulnerability reporting.

---

## License

SliderCAD is **source-available**, not open source. The model standard is
permanently open.

| What                                                     | License                                 | What it means                                                                                           |
| :------------------------------------------------------- | :-------------------------------------- | :------------------------------------------------------------------------------------------------------ |
| **The app** (Go server, Svelte frontend, Python worker)  | [PolyForm Noncommercial 1.0.0](LICENSE) | Read it, change it, share it, use it freely for anything noncommercial. Commercial use needs a license. |
| **The model standard** (`docs/`, `examples/`, `python/`) | [Apache 2.0](docs/LICENSE)              | Permanently open. Build compatible tools, no permission needed.                                         |
| **Your models and exports**                              | **Yours**                               | `.py`, `.stl`, `.step`, `.3mf`, and the parts you print. No claim, no restrictions.                     |

**Solo makers can use SliderCAD commercially for free** below USD $5,000/yr of
gross CAD and 3D-printing revenue — a day job doesn't count toward it. The
details, and how to get a commercial license above that, are in
[`LICENSE-EXCEPTIONS.md`](LICENSE-EXCEPTIONS.md).

Third-party components are listed in
[`THIRD_PARTY_NOTICES.txt`](THIRD_PARTY_NOTICES.txt).
