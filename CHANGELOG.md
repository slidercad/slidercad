# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

While SliderCAD is in pre-release (`0.y.z`), on-disk formats and the model contract may change without a compatibility path. See the pre-release policy in `AGENTS.md`.

## [Unreleased]

### Added

- **Share variables with a library or override them locally.** Preview which presets, verification records and Python defaults a shared edit will change before applying it. A local value can be promoted to the library.
- **Link Base and library presets to variables.** Library saves keep shared links and use the library’s numbers. Links to personal values stay in your settings unless you add those variables to the library.
- **Library variables reload automatically** when the library’s root `variables.json` changes, including when an editor replaces or removes it.
- **Share named numeric values across models with user variables.** Create global variables (such as a printer clearance or fastener fit) in the **Manage Variables** dialog from the title bar or in the dockable **Variables** pane, then link any numeric parameter by typing `=var_name` or using the link menu beside the field. Changing a variable updates every open linked field and rebuilds the model, renaming updates its saved links, and deleting keeps each link that still resolves or replaces it with its last value. `variables.json` is watched live for external edits, and `slidercad-cli` resolves linked presets automatically.
- **A library can have variables of its own**, in a `variables.json` at its root, and its `presets.json` can link fields to them, those of Base included. `load_preset()` and `group(preset=...)` use them in scripts too, and a model takes the links of the components it embeds.
- **See where the time of a build went.** Click the build time in the status bar for how long the parts, the reference geometry, the meshes, worker overhead, transfer, decoding and the 3D view took, and how much was reused from the build before. What the model printed is there too, folded away, and with the error when a build fails.
- **See what a model prints while it still builds.** Click **Building…** in the status bar. What a build that hangs has printed can be read before you cancel it, and stays there afterwards.
- **Compare your values with a preset** before you save them. **Compare with preset…**, in the preset menu (`…`), lists what differs from the selected preset or from Base, old and new.
- **Search the parameters** with the magnifier above them, or `Ctrl+F` / `⌘F`, to show only those whose name, or whose group's name, has your words in it. `Escape` shows them all again.
- **Close a model** with the ✕ beside its name in the status bar, which also frees the memory it used. Values you have not saved are there when you open it again.
- **`slidercad-cli benchmark`** times how long a model takes to open and to build again after edits (`--vary reach=30,35,40`), stage by stage, with what was reused and how much memory it takes.
- **`slidercad-cli check --print`** warns about walls too thin to print, overhangs that nothing supports and bridges that are too long, and `slidercad-cli measure` lists how bad each is and where.

### Changed

- **Edits are much faster in models made of several parts.** SliderCAD builds, meshes, sends and draws only the parts and imported components an edit changes, and keeps the rest. Across 11 distinct edits per model, median worker time fell from 2.43 to 0.12 seconds for T-slot joining plate thickness and from 2.51 to 0.39 seconds for T-slot hook reach. These times include reference geometry and meshing but exclude drawing the 3D view. Models need no changes for this. SliderCAD builds from scratch whatever it cannot be sure about, such as a component that reads a file, or a model that uses `Select`.
- **Exports are always built from scratch**, so a file never depends on what was kept to make edits faster. If the 3D view turns out to have shown something else for the same values, SliderCAD says so and draws it again.
- **Search is behind a magnifier** in the Explorer too, instead of a field that is always there, along with the filter for types and tags. `Ctrl+F` / `⌘F` searches the Explorer or the parameters, whichever you used last.
- **Parts show before slow reference geometry**, which follows when it is ready. Until then, the reference geometry of the values before stays on screen.

### Fixed

- **Old geometry no longer stays when a file that a model reads is replaced**, such as a STEP file, a font or a table in its library. It builds again, as after an edit of its code.
- **Rebuild builds everything again.** It could answer with the build it already had.
- **An export right after saving a file has the change**, also when SliderCAD had not noticed it yet.
- **Values that a file takes from `presets.json` as it is imported** change with that file.
- **Rotating and moving the 3D view is smoother on Linux with a high-refresh screen.** The window was held to 30 frames a second on a 240 Hz screen, and now reaches 120.

## [0.18.0] - 2026-12-31

### Added

- **A Terminal pane, for the odd job without leaving SliderCAD.** It runs your own shell (`$SHELL` on Linux and macOS, PowerShell on Windows) in the open model's library, with `slidercad-cli` on its `PATH`. It stays collapsed, and nothing starts, until you open it from the dock or its dock shortcut (`Ctrl+5` / `⌘5` by default). Desktop app only.
- **Source control for libraries kept in git.** The new **Source Control** pane shows the branch, the changed files grouped by model, and the latest commits with those not pushed yet marked. Click a file to see what changed in it. You can commit the files you choose, and **Fetch**, **Pull** (only when no merge is needed), **Push** or **Sync**, with your own git and the sign-in it already has. It warns when a model you are about to commit does not build, or when slider values are unsaved. SliderCAD contacts the remote only when you press one of these buttons, and when git refuses something it shows git's message. Read-only libraries allow Fetch and Pull. Desktop app only.
- **See the state of git at a glance.** The status bar shows the open model's branch, how many files are uncommitted, and how many commits there are to push or pull. The Explorer marks modified (**M**) and new (**U**) models. Desktop app only.
- **See which AI agent program runs.** Point at an agent in the AI Agent pane for its version and where it is installed. A session that ends with an error names both, and **Save Diagnostics…** lists the agents found.
- **Codex is found inside the ChatGPT and Codex apps on macOS** when the `codex` command is not installed by itself.
- **Hide one section of a column.** Panes stacked in a column each have a **Hide Section** button in their header, which leaves the rest of the column open.
- **Callouts: notes on a parameter or group that show without hovering.** A model can give `param()`, `param_list()` and `group()` a `callout=`, such as the hardware a part needs or a size that prints badly, as a note, a warning or a critical warning. It can also be a function that changes or hides the note as the values change. `slidercad-cli show` prints callouts, and `check` reports the ones that fail.
- **Do the math in a number field.** Type `42 * 3 - 0.5` or `(120 - 6) / 2` and press `Enter`. Fields in `mm` also take inches and fractions, such as `3/4 in`, `1.5"` or `2 1/2 in`, and convert them to exact `mm`. The result is not rounded to the slider's step. If SliderCAD cannot read what you typed, it says why below the field, and `Escape` brings the old value back.

### Changed

- **A parameter's minimum and maximum no longer stop you.** A value you type past them is kept instead of being cut to the limit. The slider widens to fit it, and a warning below it names the limit. The model may not work as expected there, and `slidercad-cli check` warns about it too.
- **The status bar runs along the whole bottom of the window**, below the dock and the panes, and the top and bottom bars are slightly slimmer. The details of an error or warning stay in the 3D view, and the **Reference** controls are now a small overlay there.
- **The dock shows where each pane is**: on screen, behind another tab, or collapsed. Panes that share a section as tabs stay framed and move together in the dock, with a handle above them to drag the whole group, dock shortcuts (`Ctrl+1`–`Ctrl+6` / `⌘1`–`⌘6`) follow the icons' order in the dock, icons light up when pointed at or focused (**Settings** too), and their tooltips say whether a click hides or shows the pane.
- **Panes stay where they are while you drag one**, which is dimmed meanwhile, and move only when you let go. A whole section lights up when the pane would become a tab there, and a bar where it would go above, below, in a column of its own or between two tabs. Dropping a pane on the title of another now puts it above that one, and the middle, which makes it a tab, is larger. The label at the pointer says which.
- **New built-in layouts.** **Default** has the Explorer at the left, and at the right the parameters above the AI Agent and README. **Left Sidebar** has everything but the AI Agent in one column, and **AI Focus** (desktop app only) adds the AI Agent at the right. The AI Agent pane also starts narrower.
- **The AI Agent pane has its agent and library at the top before you start it too**, with one **Start** button below them.
- **Tools and Info in the 3D view start collapsed**, and SliderCAD remembers which of them you leave open. Clicking the word **Info** now opens it too, not only the arrow. Both panels, the shape filter and the viewer's menus and tooltips take the colors of the **Dark**, **Gray** and **Light** themes.

### Fixed

- **The AI Agent pane no longer stays blank on macOS** while the agent in it runs and answers.
- **The AI Agent and Terminal panes say when they lose their connection**, and reconnect, rather than staying on "Starting…". What goes wrong with an agent or a terminal is also in SliderCAD's log, without anything you type or it prints.
- **The mouse cursor no longer gets stuck as a resize arrow on Linux** after passing near the edge of the window. The window can still be resized from every edge and corner, and dragging a pane, divider or dialog now always ends when SliderCAD loses the pointer.
- **Ending a terminal or AI Agent session, or quitting SliderCAD, also ends background jobs that ignore being hung up on.**
- **A library kept in a folder of a git repository is recognised as part of it.** Manage Libraries shows its remote and branch, and leaves updating it to git. One that SliderCAD can update itself still updates as before.

## [0.17.0] - 2026-12-29

### Added

- **Move models, helpers and folders in the Explorer.** Drag one onto a folder, into an expanded folder, or to the library root—or right-click it and choose **Move**. Drag-and-drop moves directly when no other files' imports are affected, and opens the preview dialog when imports will change or warnings/conflicts appear. Presets, READMEs and your own presets go along, and an open model stays open.
- **Rename folders and helpers from the Explorer**, as models already could be. Press `F2` on a focused row to rename it, or `Delete` to delete it.
- **Copy models and helpers from the Explorer.** Right-click a model or helper and choose **Copy** to duplicate its folder (with presets and README) or file under a new name, updating `MODEL_NAME` automatically.
- **SliderCAD shows what a rename or move changes before it does it**: where the files go, and each import it will update, line by line. It warns about files in read-only libraries, which it leaves alone. If an import cannot be updated safely, nothing is changed and SliderCAD says which file is in the way.
- **Delete a model or helper from the Explorer.** It goes to the Trash or Recycle Bin, after SliderCAD has shown which files go and what imports from them. Desktop app only.
- **See the helpers in your libraries.** Turn on **Show helpers** in the Explorer's filters, or search for `is:helper`. Clicking one opens it in your editor.
- **Open in Slicer, in one click.** The new **Slicer** button beside **Export…** writes a temporary export to SliderCAD's pruned cache folder and opens it directly in your slicer, without touching your export folder or showing a Save dialog. It takes the Export Layout on screen, or the first one when you are looking at the assembled parts. The Export dialog has **Open in Slicer** too, for the parts, format and quality chosen there. Desktop app only.
- **Each model remembers its export format and mesh quality.** The quality in **Settings → General** is now only the starting point for models you have not changed it for.
- **An opacity slider for each reference part**, in the Reference menu of a model that has several.

### Changed

- **The Explorer distinguishes modified library presets from user presets.** A library preset with user modifications shows a pen icon, while user presets keep the person icon.
- **Revert Preset and Update Preset show before/after parameter values.** Confirming a preset revert or update now lists each changed parameter and component preset before saving or reverting.
- **Renaming a model's file updates the imports of it** in every library that is not read-only.
- **Your own presets for a deleted model are kept for 90 days.** Restore it from the Trash and they are back. Until then, no other model with the same file name takes them over.
- **Exports are `.3mf` unless you choose otherwise**, in place of `.stl`. A `.3mf` keeps the parts separate and named, and its size in mm. If you picked a format in an earlier version, that one stays.
- **A simpler Export dialog.** Compact single-line dropdowns and a plain parts checklist take the place of the stacked cards.
- **The Export Layout switcher in the 3D view is slimmer and lets the model show through**, and marks the layout on screen more clearly.
- **The eye in the status bar shows and hides reference geometry at once.** **Reference** beside it opens the options.

### Fixed

- **SliderCAD no longer takes more and more memory as you work.** Every change to a slider left some of the last model behind, which could add up to a gigabyte in a long session. It is now freed as you go.
- **Export works again right after an export failed or a program did not open**, without rebuilding the model first.

## [0.16.0] - 2026-12-28

**Upgrading from 0.15.** Model files change in this release. Your settings, libraries and presets carry over, but a model, component or spec of your own needs a few names changed before its sliders come back. SliderCAD shows what to write above the parameters of each file, `slidercad-cli check <folder>` lists it for a whole library, and your AI agent can do it for you once its skill is up to date. In each file:

- **Rename `create_<file name>` to `create`, and `preview_<file name>` to `reference`.** They are called the same in every file now, so renaming a file no longer changes its code.
- **Annotate `create`'s first argument with the file's `@dataclass`**, as in `def create(params: HookParams):`. That is how SliderCAD finds the class, which can have any name. Give every other argument a default.
- **Import a component's `create` under a name of its own**: `from components.pull_tab import PullTabParams, create as create_pull_tab`. If the component has an `__init__.py`, it must import `create` too. `slidercad-cli show <component>` prints the line to use.
- **Give a spec exactly one `@dataclass` whose name ends in `Params`.** Rename the classes of its groups, such as `ScrewHeadParams` to `ScrewHead`.
- **Correct a misspelt `__role__`.** Anything but `"model"`, `"component"`, `"spec"` and `"helper"` is now an error on the file, where it used to be taken for a model.

Update downloaded libraries, such as SliderCAD Models, under **Manage Libraries**. A demo library you added earlier is a copy that needs the same changes; or add a new one.

### Added

- **SliderCAD says why it cannot use a `create` function**, with the line to write instead: when its `params` has no annotation, an argument has no default, or the class is from another file. It also points out misspelt names, such as `crate` or `refernce`, and an imported `create` that would replace the model's own.
- **`slidercad-cli show` prints the `import` line of a component or spec**, ready to paste into a model.
- **Export layouts, for models whose parts are not made the way they are put together.** `create` returns the parts assembled, and a function marked `@export_layout("3D print")` returns them as one machine wants them: turned, in copies, or only some of them. They are then set on the bed in a row, or left where the function puts them with `arrange=False`, as for a CNC setup. A model without layouts works as before. See the model contract.
- **An Export Layout switcher in the 3D view** shows such a model assembled or as any of its layouts. A layout that fails shows its error only there, and the assembled parts keep working.
- **The Export dialog asks which Export Layout to export.** It starts on the one you are looking at, or on the first when you are looking at the assembled parts, and says so. Assembled is there to pick too, as for a `.step` of the whole assembly.
- **Export only some parts, or one file per part.** The Export dialog lists the parts of any model that has several, with or without layouts. One file per part goes in a folder you pick, where SliderCAD asks before it replaces any files, or downloads as a `.zip` when SliderCAD runs as a server.
- **`slidercad-cli export` takes `--layout`, `--part` and `--separate`**: which layout to export, only the parts named, and one file for each part. It exports a model's first layout unless told otherwise. `preview` and `measure` take `--layout` too, `show` lists a model's layouts, and `check` runs every layout of every preset, also with `--sliders`.
- **Running a model's file takes `--layout` and `--list-layouts`.**
- **`create` can return a `NamedTuple` of parts**, which are named after its fields.

### Changed

- **Every model and component is built by a function called `create`**, and shows its reference geometry with one called `reference`, in place of names made from the file name. See _Upgrading from 0.15_ above.
- **Renaming a model's file leaves the code in it alone.**

### Fixed

- **A model added while SliderCAD starts shows up in the Explorer.** One that an AI agent, a sync tool or an editor saved in the first moments, or just as a library was being added, could stay hidden until another file changed.
- **Models with type hints imported only under `TYPE_CHECKING` open on Python 3.14** without `from __future__ import annotations`, and `slidercad-cli doc` shows the signature of such functions.
- **A `Compound` that is moved or rotated as a whole is now where the model puts it.** `Pos(100, 0, 1) * Compound(children=[a, b])` was drawn, measured and checked as if it had not moved, and so was its export when it was in a dict or list. The same goes for reference geometry and for `show_reference` in your own scripts.
- **Exporting a model that returns a `Compound` in a dict or list no longer takes the `Compound` apart**, which could leave the next export of the same model without its parts.
- **Running a model's file with `--export` works when `create` returns a dict or list of parts.** With `build123d` 0.12, a 3MF exported that way also has a moved `Compound` where the model puts it.

## [0.15.0] - 2026-12-27

**Upgrading from 0.14.** Your settings, libraries, presets and pane layout carry over, and the starter and demo libraries you already have still work. Check these:

- **Models of your own that set values inside a component.** A mistake in `group(params=...)`, such as a misspelt field or a preset name for a spec, used to be ignored. Such a model now shows an error instead of opening, and the message says what to write instead.
- **Scripts that run `slidercad-cli export` without `--out`.** The files now go to the export folder set in SliderCAD, not the library's `exports` folder.
- **The `slidercad-modeling` skill.** If an AI agent writes your models, update its skill, so that it uses this release's commands. The AI Agent pane offers it when it is out of date. For an agent outside SliderCAD, use **Settings → AI Agents**.

### Added

- **Your AI agent sees the error you are looking at.** `slidercad-cli show --current` now says what failed in the open model, whether loading it, building it or its reference geometry, and at which line of your code, so you can just ask your agent to fix it.
- **`slidercad-cli check --sliders` tries every slider, switch and choice** of a model at its ends and reports the values that fail to build, that the model refuses, that break a part into pieces or lift it off the print bed, and the controls that do nothing. `--only` tries just the parameters or groups you name. A build that takes longer than 30 seconds, or `--timeout`, is stopped and reported.
- **`slidercad-cli check`, `export` and `preview` say where a model failed**: the file, line, function and source line of each step through your libraries, instead of only the error message. `check` says an error that several presets share once.
- **`slidercad-cli check`, `export` and `preview` take a model's ID**, as `list` prints it, as well as a file. `export` and `preview` also take a model's folder.
- **`slidercad-cli check`, `preview` and `export` take `--current`**, as `show` does, to check, draw or export the model open in SliderCAD with the preset and unsaved values on screen, so your AI agent works on exactly what you see.
- **`slidercad-cli check` and `export` take `--with PATH=VALUE`**, as `show` does, to build and check, or export, values that no preset holds.
- **`slidercad-cli doc` looks up `build123d` and `slidercad` names** in the versions you have installed: `slidercad-cli doc Box` or `doc Part.split` prints the signature and documentation, and suggests the closest names when one is misspelt. Your AI agent uses it instead of guessing at arguments. Update your agent's skill to get this.
- **`slidercad-cli show` says what uses a component, spec or helper**, in every library, so you and your AI agent know what a change to it could break.
- **`slidercad-cli show` says more about the components and specs a model uses**: whether each is optional, off by default or only there under a condition, which values the model sets for it, and which presets there are to pick from. It also shows what each preset changes, on one line.
- **`slidercad-cli preview` zooms in and cuts more than once.** `--focus 10,0,5 --radius 8` fills each view with that spot, `--views front,section` draws only the views you name, larger, and `--section` can be repeated for several cuts in one picture.
- **`slidercad-cli preview` shows the print bed and where a section cuts**: a thin line at `Z = 0` in the side views, and a dashed line on the views that see the cut from its edge.
- **`slidercad-cli preview --json`** prints what it drew and what it found as JSON.
- **`slidercad-cli check --preview` draws what it has just built**, so checking a model and looking at it takes one run instead of two.
- **`slidercad-cli check` warns about preset values you cannot set in the app**: a value past its slider's limits, a minimum above its maximum, and a spec preset that the model says does not fit.
- **`slidercad-cli check` warns about two more things that do not print well**: loose faces, wires or shells left beside a part's solids, and a part that touches the print bed only at a point or along an edge.
- **`slidercad-cli check --quiet` shows only the files with warnings or errors**, for checking a whole library.
- **`slidercad-cli measure` measures a model exactly**: the size, volume, center of mass and bed contact of each part, the gap or overlap between parts and with reference geometry, and with `--holes` the diameter and depth of every hole and pin. `--current` measures the model open in SliderCAD, with the values on screen. The skill has your AI agent use it instead of guessing from pictures.
- **Your AI agent checks its work better, and designs for printing.** The skill now has it look at each model from six sides and cut through it, try your values without saving them, try every slider before handing a model back, and follow numbers for walls, overhangs, fits, screws and magnets on an FDM printer. Update your agent's skill to get this.
- **Make and delete folders in the Explorer.** Right-click a library or folder for **New Folder…**, and a folder for **Delete…**. A folder with something in it goes to the Trash or Recycle Bin, after showing you its models, its other files and what imports from it; in server mode only empty folders can be deleted.
- **The Explorer shows empty folders**, so you can make them first and sort your models into them.
- **SliderCAD keeps a log of each run**, and the reason when it crashes, so there is something to attach to a bug report. The logs stay on your computer, in SliderCAD's own folder, and only the last five runs are kept.
- **Save Diagnostics…** under the new **Settings → Help** tab puts your settings, Python versions, recent logs and any crash into one text file to attach to a bug report, with your home folder shown as `~`. You can read it first, and nothing is sent anywhere. SliderCAD also offers it when it closed unexpectedly last time, when the Python worker fails and when setting up Python fails. Help opens the log folder and the bug report form too.
- **Ctrl+Enter (Cmd+Enter on macOS) saves or sends from a dialog's multi-line text box**: a preset's description, its verification notes and a request to your AI agent.
- **`load_preset` takes changes on top of the preset** in your scripts: `load_preset(HookParams, "large", reach=40, lug={"clearance": 0.3})`. A nested group takes a dict of only the fields to change, an instance, or `None` to switch it off, and a misspelled field is an error.

### Changed

- **`bind=` follows assignments in your scripts.** `params.profile = other` or `params.lug = LugParams()` now updates the bound fields, which used to need `dataclasses.replace()`. A group can also bind to another group that is itself bound, whichever comes first.
- **`slidercad-cli check` says what it built**: the size, volume, parts, where they are and the build time. It warns when a model does not lie on the print bed, and about solids that do not join only when they are one part, not for every model with several parts. It also goes on after a preset that fails, so you see every broken one at once.
- **`slidercad-cli check` builds the reference geometry of every preset**, not only Base.
- **`slidercad-cli check --preset` and `--with` build what you ask for even when another preset has a mistake in it**, which they still report.
- **`slidercad-cli export` puts files in the export folder set in SliderCAD** when you give no `--out`, instead of the library's `exports` folder.
- **`slidercad-cli preview` shows more of the part.** It draws six labelled views in place of four, adding one from underneath and a section that shows walls and the inside; `--section x`, `--section z=12.5` and the like choose where it cuts. The image is now wider than tall, `--size` is its width, and large reference geometry no longer shrinks the part to a corner. It also prints what `check` does about the geometry: size, volume, parts, build time and warnings, where the part and its reference geometry are, and `--with width=40` draws the model with a value changed.
- **`slidercad-cli preview` draws several times faster.**

### Fixed

- **The app shows the right settings when a linked value comes from a section that is switched off.** The value is then `None`, as it is for the model, so a `when` condition on it gives the same answer in the app as in `slidercad-cli`.
- **A model that calls `print()` no longer breaks `slidercad-cli` output**: what it prints goes to stderr, so `--json` stays valid JSON and `export` lists only the files it wrote.
- **A mistake in `group(params=...)` is now an error instead of being ignored.** A preset key for a spec inside the group (`params={"screw": "no8"}`), a field name the class lacks, or a single value where a nested group takes a dict used to build the default part without a word. The message says how to choose the spec's preset: `bind=` a spec field of your own, or name a component preset that picks it.
- **Update Source File no longer copies a spec's values into the model** when you picked another preset for a spec inside a component, such as a latch's screw. The picker went on naming the old preset. That spec is now listed as skipped, with what to do instead, and your other changes are still written. `group(params=...)` no longer takes a dict of a spec's values either, only `None` to switch an optional one off.
- **Update Source File leaves linked values alone.** For a component with a `bind=` field it could write the bound value into `params=` as well, which SliderCAD then refused to load, or list values you had not changed.
- **Update Source File keeps a section's preset and values when you switch it off**, so it comes back the same when you switch it on. A value that `params=` sets on one of the model's own groups is now listed as skipped, instead of being written where it had no effect.
- **`slidercad-cli show` names the right preset under `USES`** for a spec whose preset is chosen by the component around it, or that is bound to another of the model's fields, and says what it is bound to. The answers for `--preset` and `--with` also name the right one when two presets hold the same values.
- **An optional section that starts switched off opens with the model's own values.** `preset=` and `params=` on a `group(..., enabled=False)` were ignored when you switched the section on or a preset did, and you got the component's defaults.
- **The demo library's Gridfinity bin no longer shows two settings that did nothing**: Grid X and Grid Y under **Base Feet**. The bin's own Grid X and Grid Y set its size, as before.
- **`slidercad-cli preview` keeps a picture for each `--section` and `--no-reference`** when you give no `--out`, instead of writing over the last one.
- **`slidercad-cli preview` draws the outline of splines as curves.** They were straight lines from end to end.
- **`slidercad-cli preview` shows reference geometry that is only lines**, such as a path or an axis. It was left out of the picture.
- **`slidercad-cli` no longer suggests `--library` when a missing import is not from a library**, such as `numpy` or a module of Python itself.
- **`slidercad-cli show --current` puts quotes around changed text that is empty or holds spaces, commas or quotes**, so you and your AI agent can tell where each value ends.

## [0.14.3] - 2026-12-25

### Changed

- **Your AI agent exports to the export folder set in SliderCAD**, and asks before it puts a file anywhere else. Update your agent's skill to get this.
- **The AI Agent pane has fewer buttons.** A power button ends the session, in place of the stop icon. **New Session** is in the menu at the agent's name while the agent runs, and in the pane once it has ended.
- **Edit Model…** and **New Model…** are gone from the AI Agent pane. Type what you want to the agent, which knows the model you have open.
- **The AI Agent pane has a menu for the agent and one for the library**, in place of one for both. The agent's lists every agent found, so **Other Agents…** is gone.
- **The AI Agent pane confirms that it updated your agent's SliderCAD skill**, and says when your agent starts to use it.

### Fixed

- **An AI agent that has ended no longer looks as if it still runs.** Some, such as Antigravity, leave their prompt on screen. Ending a session now clears it, and offers to resume it or start a new one. After an error, what the agent printed stays, faded, for you to read and copy.

## [0.14.2] - 2026-12-25

### Changed

- **Your AI agent tells you when SliderCAD itself is at fault**, and offers to draft a bug report, instead of patching the installed app. Update your agent's skill to get this.

### Fixed

- `slidercad-cli` asks you to open SliderCAD once, instead of failing with an `ImportError`, when it runs while SliderCAD is starting for the first time.
- **`register_libraries` no longer fails when a `library.json` has a number or `true` as its `requires`**, or, before Python 3.14, when a library folder cannot be searched. It skips them.
- **`slidercad-cli show --current` says what is wrong when a component's preset file cannot be read**, instead of crashing.
- **`slidercad-cli show --current --with`** exits with a usage error for a setting the model does not take, and says so when SliderCAD has not loaded the model's values yet instead of applying the setting to Base.
- **`slidercad-cli show` lists all of your changes to a preset**: a component's preset is no longer hidden by values changed inside it, or an optional section you only turned on.
- **`slidercad-cli check` names each value of the wrong type in a preset file**, such as a number as a label. The app does not read such a file at all, but `check` passed it. `show` says so too, instead of crashing on some of them.
- **`slidercad-cli check` reports every spec preset that fails**, not only the first, and names a `base` entry in your own presets that the app ignores.
- **`slidercad-cli check --strict --json` marks a file that fails on a warning as not `ok`.**
- **The app and `slidercad-cli` read a hand-edited preset file alike**: a byte-order mark no longer stops the app from reading it, blank names and tags in your own entry leave the library's in place, and the CLI shows verification as the app does.
- **A pane can no longer end up in two places** when the window gets wider while you drag tabs that a narrow window had put together.
- **Your AI agent starts only when you open its pane yourself**, or ask it something. It also started when the pane merely came into view, as when you collapsed the tab in front of it, restored your panes, picked a layout or made the window wider. The pane then offers your agents to start.
- **The layout menu marks the right layout** when two differ only in what is collapsed, as **Single Column** and **Left Stack and Wide Right** do.
- Saved layouts that share a name in a hand-edited `config.json` are listed once instead of breaking the layout menu.
- **Dragging panes and dividers ends when it should:** when you switch to another window mid-drag, or the window changes size while you drag a pane, and only for the mouse button or finger that started it. A right-click on a divider no longer starts a resize, and letting go after **Escape** no longer counts as a click.
- Shortcuts wait until you have let go of a pane. **Ctrl+0** while dragging one could group the collapsed panes as they were only shown for the moment.
- In a window too narrow for its panes, you can still reorder tabs and drop panes wherever that needs no more room.
- A pane that gets narrower slides to its new size instead of jumping, and the name that follows a dragged pane is no longer cut off at the window's right and bottom edges.
- **A request to your AI agent no longer risks answering a question the agent is asking.** SliderCAD presses Enter once the agent shows the request, and could take other text for it: the word "pasted", an earlier request that came back into view, or the start of a new session. When it is not sure, the request waits for you to press **Send**.
- **Continue goes on with your agent's last session in the library that session was in**, also when a request for another library is waiting.
- **New Model… in the AI Agent pane is off in a read-only library**, as Edit Model… is.
- **Ctrl+Shift+S, Ctrl+Shift+E and Ctrl+Shift+F no longer open SliderCAD's own dialogs and search** while you type to your AI agent, and **Ctrl+Shift+C** with nothing selected no longer empties the clipboard.
- **You can select text in the AI Agent pane after an agent crashed or had to be killed**, and SliderCAD's shortcuts work while some is selected.
- **A link in the AI Agent pane whose text is not its address shows the address** in a tooltip.
- **Programs your AI agent leaves running end when it exits** on Linux and macOS too, as they did on Windows and when you pressed Stop.
- **Stop works on an AI agent that no longer reads what you type.** After a long paste to one, it did nothing.
- **The open model reloads when you save it together with another file.** It could keep showing the old version until the next save.
- SliderCAD notices a README, or your own presets, whose folder was moved in or out, and changes in a library folder that was deleted and made again, as the demo library can be.
- **Renaming a folder in a library no longer mixes up the files in its subfolders** on Linux. SliderCAD went on calling them by the old name, and kept following a folder that was moved out of the library.
- Ending `slidercad-cli` early, as an AI agent does when a command takes too long, also ends the Python it runs on Linux and macOS.
- The last lines an AI agent prints before it exits are no longer lost when it printed a lot at once.
- **Enter in the GitHub repository field of Manage Libraries starts the download**, instead of saving and closing the dialog.
- **The title bar's and the AI Agent pane's menus close with Escape**, and leave the keyboard focus on their button after you pick something.
- **Closing a right-click menu puts the keyboard focus back where it was**, and **Tab** now closes it.
- **Panes can be resized from the keyboard:** move to the line beside one with **Tab**, then use the arrow keys, or **Enter** for its usual size.
- **The keyboard focus is no longer lost when the pane it is in is hidden**, by a shortcut, a layout or another tab. It moves to the pane's icon.
- **Manage Layouts keeps the keyboard focus** while you rename or delete a layout, also when that fails.
- The AI Agent pane's menu no longer has an empty section when all of your libraries are read-only.
- **A click outside a dialog does the same on Linux and macOS as on Windows:** in Manage Layouts and Manage Presets it first leaves the row being changed.
- **The AI Agent pane's list of agents shows which one has the keyboard focus.**

## [0.14.1] - 2026-12-23

### Fixed

- **Saving a preset keeps every setting of an optional section that has a preset picker inside it**, such as case magnets with a magnet size. Only the picked size was saved, and the rest of the section went back to its defaults. Presets saved that way need those settings entered and saved once more.

## [0.14.0] - 2026-12-23

**Upgrading from 0.13.** Your settings, libraries, presets and pane layout carry over. Two things to know:

- **Sections you had collapsed are open again** after the update. Collapse them once more and they stay that way.
- **Update your AI agent's skill**, so that it knows about the open model and your own presets. The AI Agent pane offers it when it is out of date. For an agent outside SliderCAD, use **Settings → AI Agents**.

### Added

- **Your AI agent, inside SliderCAD.** The new AI Agent pane runs the coding agent you already use, such as Claude Code, Codex, Gemini CLI or GitHub Copilot, in a terminal beside your model, with your own account. Open it with the robot icon in the dock or **Ctrl+4** (**⌘4** on macOS), and pick your agent once. It works in the library of the model you have open, or any other you pick from the menu at its name, and keeps working while the pane is collapsed. Desktop app only.
- **Ask for a new model, or a change to the open one, without writing the prompt.** Say what you want and press **Ask**. SliderCAD adds the rest: where the model is, the preset and slider values you are looking at, and how to go about it. You see all of it first, and can copy it for an agent somewhere else.
- **Your agent knows which model you have open.** Say "make the walls thicker" without naming the model: the new `slidercad-cli show --current` tells it the model, preset and values on screen. It works for agents outside SliderCAD too, while the desktop app is running.
- **The AI Agent pane says when your agent's skill is out of date**, and **Update** brings it up to date without a trip to Settings. If your agent needs a new session to notice, the pane offers one.
- **Your agent can find and change your own presets**, and SliderCAD shows the change at once. `slidercad-cli` now includes the presets you saved for yourself, and your changes to a library's, in `show`, `check`, `preview` and `export`. Before, it saw only the library's.
- **`slidercad-cli check` warns when a preset you saved has gone stale**, because a parameter it sets was renamed or removed, or no longer has that choice. Such a value used to be dropped without a word. A preset of your own never fails the check of its library.
- **Left Stack and Wide Right**, a new layout in the title bar of the desktop app, has the AI agent at the right and the other panes at the left.
- **Collapse every section at once** to give the 3D view the whole window, with **Collapse All Panes** in the layout menu or **Ctrl+0** (**⌘0** on macOS) in the desktop app. The same again opens the ones you had.
- **Create a library in Manage Libraries.** The new-folder button asks only for a name, and makes the library in SliderCAD's own folder in your Documents when you save.

### Changed

- **Dragging a section shows the layout you will get.** The other sections, tabs and dock icons slide aside as you move, and the new place lights up. Let go to keep it, or press Escape to put everything back.
- **One dock, always at the left of the window.** It has an icon for every section, lit while the section is open, also behind another's tab. Click one to bring its section to the front, again to collapse that section alone, and once more to open it where it was. Drop a section on the dock to collapse it, or drag the icons into the order you like. **Settings** is now at its bottom. Before, icons came and went on either side as sections were collapsed.
- **Section titles stand out.** Each section's title or tabs are on a dark strip that matches the dock and the title bar, a step darker than the libraries and parameter groups inside it, so you can see where one section ends and the next begins.
- Lines in the 3D view's toolbar and panels are softer, and small buttons such as **Edit Model…** have an outline you can see in every theme.
- **One button collapses a whole column**, in its top section's header. Click the dock icon of any section that was in it to bring the whole column back. Lower sections have no button; collapse those from the dock, or with a double-click on the header as before.

### Fixed

- `slidercad-cli show` lists the defaults the model sets. For a value the model changes in a shared group, it gave the group's own default instead.

## [0.13.0] - 2026-12-22

**Upgrading from 0.12.** Your settings, libraries and presets carry over. Only the panes start over:

- **Your pane layout resets once**, to **Left and Right**, the new name of Right Parameters. Arrange the panes as you like and SliderCAD remembers them from then on.
- **Side by Side is no longer in the layout menu.** For the same view, pick **Left and Right**, drag the Parameters and then the README to the left, and save it as a layout of your own.

### Added

- **Arrange the panes your way.** Drag the Explorer, Parameters or README by its title or tab, or a whole section by the rest of its header. Drop it beside another pane, above or below one, or onto one to share its place as tabs. The place it would take lights up, and Escape cancels. Your arrangement and its sizes are remembered.
- **Collapse a pane to an icon** at the side of the window, with the button at the right of its header or a double-click on the header. Click the icon to bring it back, along with any tabs that were beside it. Icons can be dragged to a new place too. In the desktop app, **Ctrl+1**, **Ctrl+2** and **Ctrl+3** (**⌘** on macOS) show or collapse the Explorer, Parameters and README.
- **Save your own layouts.** **Save Current Layout…** in the title bar's layout menu keeps where each pane is, its size and which are collapsed, under a name you choose. **Manage Layouts…** renames and deletes them.
- **Left Stack and Right**, a new layout in the title bar, keeps the README on screen under the Explorer, with the parameters on the right.
- **Collapse All for the parameters.** A button in the Parameters header closes every section, and opens them again. A group that is switched off stays closed.

### Changed

- **The title bar's layouts are now starting points.** Picking one, even the one in use, puts every pane back in its place at its usual size.
- **The README moves like any other pane.** Dragging its tab replaces the button that moved it between a tab and a pane of its own.
- **The Explorer's Collapse All button is in its header**, as it is for the parameters, and no longer in the right-click menu of libraries and folders.
- **The Cards style shows what belongs together.** Each pane is now one card, with its title and tools at the top and its sections inside. The dots between panes are gone: drag the gap between two cards to resize them. Outlines are clearer in the dark theme.
- The Explorer starts wider, at 280 pixels instead of 210.

### Fixed

- The outline of the 3D view's toolbar has the color of the theme's other outlines.

## [0.12.0] - 2026-12-21

**Upgrading from 0.11.** Your settings, libraries and presets carry over. Check these:

- **Presets that pick a component's preset and something inside it**, such as a Gridfinity base preset and a different magnet. 0.11 ignored the inner choice when it opened the preset. It now applies, so such a preset can open with a different part than before, or with an older choice you had since replaced. Check the part inside, and save the preset again if it is wrong.
- **Presets that change a spec's own values.** If a model's `presets.json` sets values inside a spec, they are now ignored and `slidercad-cli check` reports an error. Add a preset to the spec for that size, and pick it in the model's preset.
- **Python 3.10.** If you pointed SliderCAD at a Python of your own, it must be 3.11 or newer. Choose another in **Settings → Python**, or let SliderCAD set one up.
- **The `slidercad-modeling` skill.** If an AI agent writes your models, update the skill in **Settings → AI Agents** so it knows about this release's features.

### Added

- **Limits and visibility that follow other values**: a model can make a parameter's `min` or `max`, or whether it is shown, depend on other parameters. The slider offers the current limit and a note appears if the value is past it. Values are never changed for you.
- **Spec pickers separate presets that do not fit**: a model can mark the presets of a spec that do not suit its current settings. Fitting presets appear first, and incompatible presets tuck behind a **Show N incompatible** toggle at the bottom of the picker with their reasons underneath; a selected preset that stops fitting stays visible with a warning. An optional spec can also offer an **Auto** choice that picks the preset for you and changes as your other settings change.
- **Groups and optional fields inside specs**: a spec can declare optional plain fields (`param(None)`) and nested variant groups (such as a screw size's socket and flat heads) in the same file, keeping only `<Stem>Params` as the spec. Presets must fill every required field inside any present group (checked on load and save), and spec views show **Not set** for unset optional fields instead of **Auto**.
- **`slidercad-cli show --preset` and `--with`** print what a model works out for a set of values: its limits, what is hidden, the Auto choice, and the spec presets that do not fit, with reasons.

### Changed

- **Removed the "Save only changed parameters" option** from the Create and Update Preset dialogs. Model, component, and user-layer presets now always store sparse diffs; standalone spec presets always store every field.
- **Python 3.11 or newer is now required**, for the `slidercad` package and for an existing Python environment SliderCAD uses: Python 3.10 has reached its end of life. The environment SliderCAD sets up for you is unaffected.

### Fixed

- **A spec or component picked inside a component** is no longer lost when the preset also picks that component's preset: a Gridfinity base preset with a different magnet reopened with the wrong magnet. Picking a component's preset now also shows the picks inside it as that preset has them.
- **Component and spec presets saved in a user customization** stay selected after saving and are kept on later saves instead of reverting to the library preset's pick.
- **Dangling spec presets in a user customization** are now flagged on the preset instead of silently falling back to the model's defaults.
- **Nullable component groups in user customizations** preserve their preset link when re-enabled against a preset that disabled them, and omit spurious `component_presets` entries when disabled.
- **Spec fields can no longer be overridden from a model's `presets.json`**: validation reports an error and resolution ignores `params` targeting a spec group. `base` update/revert routes are also rejected for specs.
- **Disabled-by-default specs (`group(Spec, preset="...", enabled=False)`)** keep their declared preset and populate its defaults across the schema, `load_preset`, and `update-defaults`.
- **Empty and stale-only user customizations** are dropped on save and hidden on read instead of masking the library preset's verification. User customizations over a library spec preset now store only changed fields rather than a full snapshot.
- **Preset save and modal reliability**: saves wait until a model finishes loading and ignore late responses after switching models; dialogs close cleanly when their target disappears instead of blocking shortcuts; **Create Preset** closes once saved even if pinning as preferred fails; **Move to Library Preset** warns about user-only component/spec presets; and external preset changes refresh the Explorer, component preset selections, and a deleted active preset.
- **README navigation and refetching**: **View README** on the open model now returns from a borrowed component README, scroll restoration waits until the README finishes rendering after visiting a model without one, and linked README headings stop refetching on unrelated model-list updates.
- **`slidercad-cli list` and `show`**: `show` picks the inner library when libraries nest and stops reporting a library root `README.md` for flat models; `list --in` skips root-only skipped folders (`tests/`, `exports/`); `list --markdown` skips importing components and specs, groups multi-library output per library, shows errors for broken models, and omits empty catalog tables.
- **Switching libraries** now unloads the previous library's nested folders that have no `__init__.py` (such as `specs/pin/`), which another library's model could otherwise import by mistake.
- **Linux mouse-forwarding build tags** now exclude `!cgo`, `gtk3`, and `purego` builds cleanly.
- **Library changes saved while SliderCAD is starting** are no longer undone by startup, and no file edit is missed while it starts: startup used to restart the file watcher, sometimes on the libraries it had read before the save.
- **A render right after the Python worker crashes** starts a new worker instead of sometimes failing with "connection refused".
- **Server mode quits at once** when a browser tab is still open on it, instead of waiting 30 seconds and ending with an error.

## [0.11.0] - 2026-12-19

**Upgrading from 0.10.** Your settings, libraries and presets carry over, and the starter and demo libraries you already have still work. Check these:

- **Models of your own that link a spec.** If one uses `group(Spec, ...)` with `show=`, `hide=`, `params=` or `bind=`, it now shows an error instead of opening. Remove those, then add a preset to the spec for the size you need, or give the model a parameter of its own.
- **Reference opacity.** The opacity you had set for reference geometry is no longer used, because each model now chooses its own.
- **The `slidercad-modeling` skill.** If an AI agent writes your models, update the skill in **Settings → AI Agents**. The old one runs `slidercad-cli info`, which is gone.

### Added

- **Back and Forward.** Buttons in the title bar, `Alt+Left` and `Alt+Right` (`⌘[` and `⌘]` on macOS) and a mouse's back and forward buttons return you to the model, preset, tab and scroll position you came from, with your unsaved changes.
- **Right-click a folder in the Explorer** to create a model in it, show it in your file manager, copy its path, or open or close everything in it. With an editor command set in Settings, **Open in Editor** opens a folder or a whole library there.
- **Step through presets from the keyboard.** `Alt+Down` and `Alt+Up` (`⌥↓` and `⌥↑` on macOS) pick the next or previous preset, so you can compare a few without opening the list. Undo brings back any changes you had made.
- **Read a component's README without leaving your model.** A book icon beside a component or spec opens its README, and a link from one README to another model opens that model's README. Your model stays open with its settings.
- **Parameters link to the README.** When a model's README explains a parameter, a book icon beside it opens the README at that section and underlines its heading. To add one to your own model, put a `###` heading with the parameter's name under `## Parameters`. `slidercad-cli check` warns about a heading that matches none.
- **Read the README beside the parameters.** A button at the top of a model's **README** tab moves it into a pane of its own between the parameters and the 3D view, so you can read about a setting while you change it. Another button moves it back to a tab. SliderCAD remembers your choice, and shows the tab while the window is too narrow for both.
- **Choose your own colors.** Settings → Appearance sets the primary, secondary and accent colors of each theme, with a button to go back to the theme's own. SliderCAD shades text in those colors so it stays readable.
- **An Appearance tab in Settings**, with the theme and a section style: full-width sections, or rounded cards. Cards turn the pane headers and toolbars into cards too and hide the lines between panes, where a few dots show what you can drag to resize; what you scroll fades out below each header, and a slim scrollbar fades in while you point at the pane.

### Changed

- **`slidercad-cli info` is now `list` and `show`.** `list` gives everything in your libraries under a heading for what it is: models, components, specs, helpers and scripts. `show` gives one of them in full: its parameters, presets and what it uses, or the functions a helper defines. Update the `slidercad-modeling` skill in Settings → AI Agents, which uses them.
- **New Model is now Create New**, since it makes components and specs too. Its dialog is wider, and you can resize it. The choice of a simple script is gone, as a script has no sliders; SliderCAD still opens the ones you have.
- **New models start simpler**: one class with a width, depth and height, without a group or a custom export file name to work around.
- **Ask AI Agent is gone from a library's right-click menu.** An empty library still offers a first request to copy, and the [AI agent guide](docs/AI_AGENTS.md#5-ask-for-a-part) has one for any library.
- **Copy Path in a model's right-click menu** copies the full path, where Copy Relative Path gave one that only made sense inside its library. Folders and libraries have it too.
- **Collapse All and Expand All in a right-click menu** apply to the library or folder you clicked. The button above the list still does the whole Explorer.
- **Rest the pointer on a parameter's name to see its description**, or tap it. The info icons are gone, since nearly every parameter had one and they hid the icons that mean something. A group's description is on its name too. Screen readers read a description along with its control.
- **Parameter groups are full-width sections.** They leave more room for sliders and show more parameters at once, and a group's name stays in view while you scroll through it.
- **A spec is a field like any other.** A linked spec, such as the magnet a bin is made for, was a group of its own with a header and a list of values. It is now a name and a list to pick from, among the other parameters. Point at its **Spec** link to see the values.
- **A spec's values are edited only in the spec.** `group(Spec, ...)` could change them in the model, with `show=` and `hide=` as sliders or with `params=` and `bind=` out of sight, which left a preset that no longer described the real part. Those are now errors: add a preset to the spec, or give the model a parameter of its own.
- **The lines between panes and sections are easier to see**, most of all in the Dark theme. The outline of the 3D view's toolbar follows the theme. Menus and dropdown lists have a clearer border and a shadow too, and the buttons beside number fields match the field.
- **Panes can be as wide as you like.** The Explorer and parameters no longer stop at a fixed width, only where the 3D view would get too small to use, and they shrink together when the window narrows. Double-click the line between two panes to reset its size.
- **Models choose how see-through their reference geometry is.** One opacity for every model could not suit both an extrusion around the part and a magnet inside a pocket. Reference geometry with no colour of its own is still standard gray at 25%; a model that colours it now gets that colour's own opacity, and solid if the colour gives none. The **Reference** menu's **Opacity** now applies to the open model only, until you close SliderCAD, and **Reset** goes back to what the model chose. An opacity you set in an earlier version is no longer used.
- **The Magnetic Label shows its magnets solid**, so you can see them in their pockets. Update the starter library to get it.
- **`slidercad-cli preview` draws reference geometry as the app does**, in its own colour and opacity, or standard gray.
- **The `slidercad-modeling` skill says how to build reference geometry**: in `preview_<stem>`, never in the part itself, see-through where it surrounds the part and solid where it sits in a pocket. Update the skill from SliderCAD's banner so your agents learn it.

### Fixed

- **`slidercad-cli` writes UTF-8 when its output is piped on Windows**, so AI agents no longer get `°` and `×` garbled.
- **`slidercad-cli check --no-build` no longer fails a good model** whose component comes from another library. It could report that a spec had no presets when the model names its own export files.
- **Exporting the Gridfinity label holder, stacking lip or pull tab on its own** no longer includes the piece of bin or lid it is shown against, and its size no longer counts it. Update the starter library to get this fix.
- **SliderCAD now says when it could not read your settings.** If `config.json` was damaged, it started with default settings and gave no reason, so your libraries seemed to have vanished. A message now explains what happened and where your old settings are kept.
- **The whole app no longer slides up under its title bar** when you follow a link to a heading in a README while the Explorer's list is taller than the window.
- **A model's whole row in the Explorer takes clicks and right-clicks.** The top and bottom edges lit up but did nothing.
- **Screen readers now say what the arrow beside a model opens**, as in "4 presets of Gridfinity Bin". They read only the number.
- **The 3D view's toolbar fits after you resize the window with nothing drawn**, such as while a spec is open. It kept its old width, which cut off the help button at its right end.

## [0.10.0] - 2026-12-18

**Upgrading from 0.9.** Your settings, libraries and presets carry over, but check these:

- **Library presets you have customized.** Your changes now sit over the library's preset instead of replacing it. 0.9 did not store a value you had set to the model's own default, so where the library's preset sets something else, the library's value now shows. Open each preset marked with a person-and-pencil icon in the Explorer, correct anything that looks wrong, and save it with **Update User Preset**. A customized preset also goes by the library's name for it, even if you had given yours another.
- **Where new presets are saved.** If you had chosen **Project**, the choice goes back to **User** once. Pick **Library** the next time you create a preset.
- **The starter library's `magnet` component is gone.** This only matters if a model of yours imports `slidercad_models.components.magnet`. Draw the magnet with a `Cylinder` instead; the `magnet_disc` spec has not changed.

### Added

- **READMEs in the app.** A model's `README.md`, kept in its own folder, shows in a **README** tab beside its parameters, and a library's own README opens from **View README** in the Explorer's right-click menu, which also offers it for models. Where there is no README yet, the tab and the dialog say where to put one. Links to other models open them, links to files show them in your file manager, and web links open in your browser: hover a link to see where it goes, and right-click to copy it. Images in the library show inline. **Edit README** opens the file in your editor, and the view updates when you save.
- **Undo and redo for parameters.** **Ctrl+Z** undoes a slider change, a typed value, a preset or component preset switch, or a reset, and **Ctrl+Shift+Z** (or **Ctrl+Y**) redoes it; on a Mac, use **⌘**. Dragging a slider or nudging one value several times in quick succession is one step. The preset bar has matching buttons. While you are typing in a box, those keys undo the typing instead. History lasts until you open another model or its source changes which parameters it has.
- **Ask AI Agent.** Right-click one of your libraries, or open an empty one, to get a first request for your AI agent: it names the library, leaves room to describe the part, and asks the agent to agree the adjustable dimensions with you before modelling. You can edit it in place before copying it.
- **A right-click menu for presets in the Explorer**: rename, edit tags, set verification and delete, each in its own dialog, plus set as preferred, open or show the presets file, and export with that preset. **Manage Presets…** is in the menu for presets and models.
- **The Explorer marks each model's preferred preset** with a pin: the one the model opens with, its base preset unless you or the library chose another.
- **Click the open model to show or hide its presets** in the Explorer, as with a folder.
- **Revert to Library Preset.** When you have customized a library's preset, **Revert to Library Preset…** removes your customizations and brings back the library's values. It is in the preset's right-click menu in the Explorer and in **Manage Presets**, which also says how many values you changed. The Explorer marks a preset you have customized with a person-and-pencil icon, and your personal presets with a person; the preset picker shows **Library** and **User** together on a preset you have customized.
- **Move to Library Preset.** A personal preset can become one of the library's presets, keeping its name, values, tags, verification and preferred pin. It is in the preset's right-click menu in the Explorer and in **Manage Presets**, for libraries you can edit.
- **A guide to using SliderCAD with an AI agent** ([`docs/AI_AGENTS.md`](docs/AI_AGENTS.md)): which folder to open, choosing a mode and model, checking the skill loaded, and how to ask for a part, with examples. **Settings → AI Agents** and the setup wizard link to it.

### Changed

- **Backing up a changed skill is optional.** In **Settings → AI Agents** and the setup wizard, ticking a skill folder marked **Modified** is enough to replace it. A note under it says its local changes will be replaced, beside a box to back it up first if you want a copy.
- **Save updates the preset you are on; Create makes a new one.** The save button in the preset bar (**Ctrl+S**) now updates the selected preset, keeping its name, and is greyed out until you change something. A new button beside it (**Ctrl+Shift+S**) opens **Create Preset**, which refuses a name already in use. Updating your own preset happens at once. Updating a library's preset asks first: **Update Library Preset** changes the library's own preset, and **Update User Preset** saves your personal customizations over it. Where the library cannot take the update, in a read-only library or on the base preset, whose values are the model's code, **Library** stays in view, greyed out, saying why. The same dialog offers **Create New Preset…** instead.
- **Project presets are now library presets.** Presets in a library's `presets.json` are called **Library** presets throughout the app, matching the libraries you see in the Explorer, so the choice when saving reads as changing the library or keeping your own customizations. If you had set new presets to save to the project, that choice resets to **User** once.
- **Your customizations to a library preset sit over it.** A user preset you save on a library preset now holds only the values you changed, so a later fix to that preset in the library still reaches you, except in what you changed. It shares the library preset's name, keeps its own verification, and moves or goes with it when the library preset is renamed or deleted. Changes you saved before this release are read the same way, so a library preset's values you had not saved now come from the library preset rather than the model's code. The base preset takes your changes the same way.
- **New models read naturally.** A model made with **New Model** names itself as people would write it, so a model called `cable_clip` is described as "Cable Clip" under its name in the Explorer and labels its part "Cable Clip" in the viewer.
- **The `slidercad-modeling` skill keeps a model's words short and current.** Agents now write brief READMEs from a template, keep docstrings and parameter descriptions to a sentence or two, and correct them, along with preset labels, in the same change as the model. They also look for a component, spec or helper to reuse before writing their own, create new shared ones only where that pays off, ask before making your library depend on another one, and lay parts out ready to print on `Z = 0`. A new model gets two to four presets that each show something different, plus one for each product it is made to fit, rather than one for every size. Update the skill from SliderCAD's banner so your agents learn it.
- **The demo library explains itself in plain language.** The Gridfinity bin's README is down to what you need to size and print one, and its tooltips and preset descriptions say what each setting does or how to measure it.
- **Inline code stands out a little more** in messages and READMEs, on a slightly stronger background.
- **Simpler update checks.** SliderCAD now checks GitHub for SliderCAD and library updates when it starts (at most once an hour) and when you press **Check for Updates**, and no longer when Settings or Manage Libraries opens. The option in **Settings → General → Updates** is now **Check for updates on startup**, and the result shows under the button in colour, with the time of the last check: green when up to date, amber when a newer release is out, red when the check fails.
- **The export folder is always a real folder.** **Settings → General** and the setup wizard now show the folder your exports go to instead of a greyed-out placeholder, and clearing the field puts the default folder back. Server mode no longer shows the field, since there exports download through the browser. Fields no longer say "(optional)", and the editor and slicer commands give their examples in the help text.

### Fixed

- **Show edges** in the **Reference** menu is now highlighted when it is on, like the other switches.

## [0.9.0] - 2026-12-16

### Added

- **Command line: `slidercad-cli`.** A new command, installed with the app, runs SliderCAD's own pipeline from a terminal, so you and your coding agents can check work without opening the app: `check` validates model discovery, side-effect-free imports, schemas, presets and geometry; `export` writes STL, STEP and 3MF files; `preview` renders a 2×2 PNG contact sheet; and `info` lists libraries, presets, component links and a catalog in Markdown. It uses the Python SliderCAD already set up, so nothing else needs installing. The Windows installer adds it to your `PATH`, the Linux `.deb` and `.rpm` install it to `/usr/local/bin`, and on macOS **Settings → Python → Install `slidercad-cli` Command** links it there. **Settings → Python** also shows its full path with a copy button. From a source checkout, `python -m slidercad_cli` runs the same commands.

### Changed

- **Streamlined Save Preset dialog.** Saving from an existing preset now defaults to **New Preset** alongside an **Update Project Preset** / **Update User Preset** tab, restores the overwrite warning when updating a project preset (and notes when verification resets), promotes Description and subtle inline Tags onto the main form, moves **Update source file…** into **Advanced**, uses concise **Save** / **Update** / **Overwrite** button labels, and places `FormField` help text beneath controls across dialogs and settings.
- **More specific geometry error summaries.** Plain-words error summaries now identify loft, sweep, offset/shell, revolve, extrude, draft, and boolean failures from the traceback alongside fillets and chamfers.
- **The `slidercad-modeling` skill checks models with `slidercad-cli`.** Agents now run `slidercad-cli check` until a model is clean and compare `slidercad-cli preview`'s image with what you asked for, in place of the checker script the skill used to carry. Update the skill from SliderCAD's banner so your agents learn the command. The skill also starts with 2–4 presets, keeps clearance checks to a few representative joints, names one example file for each kind of file, and suggests readable mid-tone part colours.
- **Descriptive `base` preset metadata.** The `slidercad-modeling` skill and docs now recommend setting `base.label` and `base.description` in `presets.json`, and `slidercad-cli check` warns when a model (other than a spec) has presets but no descriptive `base.label`.

## [0.8.0] - 2026-12-14

### Added

- **Plain-words geometry errors.** A failed fillet or chamfer, an empty boolean result, an invalid shape or any other OCCT `StdFail_NotDone` now leads the error panel (and the export dialog) with one readable sentence; the raw message and Python traceback stay below it.
- **Warning when a read-only library changes.** Read-only libraries are replaced when they update, but an AI assistant can still write files into one. SliderCAD now notices a file added or changed there and shows one notice per library each session: **Move** takes new models (with their presets and with their imports of the library's own modules rewritten to its namespace) to your first writable library, **Leave it** dismisses the notice, and **Unlock library** turns off read-only after asking.

### Changed

- **Themes: Dark, Gray and Light.** SliderCAD's own dark theme, previously called Slider, is now Dark, and two new themes join it: Gray, a dim gray, and Light. daisyUI's stock Dark, Light, Dracula, Night and Emerald themes are removed, and a saved choice of one of them falls back to Dark. Warning, error, info and success text (hints, soft alerts and badges, notes and status icons) is legible on every theme.
- **Presets no longer wait for a running build.** Picking, saving, renaming, deleting or starring a preset, and listing a model's presets, now answer from the model's last-known schema instead of queueing behind a build in the worker. The schema is refreshed whenever you open a model, and dropped when a library or model file changes.

### Fixed

- Renaming the canonical Base preset in a read-only library is now refused on the server just like project preset writes.
- `when=` validation now accepts `Enum` and `StrEnum` members (and serializes them cleanly for the UI), multi-member optional unions such as `int | float | None`, and sibling `TYPE_CHECKING`-only annotations.
- The viewport notice for an unresolved `slidercad` import now covers both newer libraries and older libraries referencing removed names instead of always telling users to update SliderCAD.
- Explorer search no longer matches every model with presets when searching generic words such as `base`, `model`, `script`, or `parameters`.

## [0.7.0] - 2026-12-13

**Upgrading from 0.6.** Update models that used the old `slidercad` aliases or decorators: replace `desc=` with `description=` in `param()`, `param_list()`, and `group()`, move any `@base_preset` label or description into `presets.json`'s `"base"` block, and update `run_model(..., stl=True, step=True, show_part=...)` to `export=("stl", "step")` and `show=...` (or switch to `from slidercad import main; main()`). Invalid `when=` paths, choices, or types now fail on model load instead of silently hiding fields. Standalone scripts using the new APIs need `slidercad` 0.7.0 or later (`pip install -U slidercad`).

### Added

- **Validate `when=` rules on load.** `param()`, `param_list()`, and `group()` check `when=` container shape and key syntax at definition time, and loading a model validates that every `when=` path exists, is not a self-reference, and matches the target's `Literal`/`Enum` choices, nullability, and scalar type instead of silently hiding fields.
- **Model and preset tags.** Models and presets (including Base) can declare `tags` in `presets.json` (plus personal model tags stored locally for read-only libraries). Edit model tags from **Manage Presets** or **Edit Tags…** in the Explorer context menu, and edit preset tags in **Save Preset** or **Manage Presets** with suggestions from existing tags. The Explorer keeps an always-visible search and **Filter** bar with a **Collapse all** button, a collapsible Filter drawer for type (`Models`, `Components`, `Specs`) and multi-tag `AND` filtering with search-scoped faceted counts, alphabetical or count sorting, a resizable tag area, and **Untagged**, and always-on collapsible presets under their parent model alongside `tag:` / `is:preset` search filters.
- **Updated Explorer icons.** Presets in the Explorer now use the sliders icon, and Specs use a table icon to distinguish value catalogs from presets.
- **`slidercad.main()` CLI runner.** Parametric models can now use `from slidercad import main; main()` in `if __name__ == "__main__":` to support `--preset <key>`, `--list-presets`, `--export stl|step|3mf`, `--out <dir>`, `--no-show`, and `--no-preview` without editing the file.

### Changed

- **One name per concept in `slidercad` (`desc=` → `description=`, `@base_preset` retired).** `param()`, `param_list()`, and `group()` now take `description=` instead of `desc=`. Base preset display metadata (`label`, `description`, `tags`, `verification`) now lives in `presets.json`'s `"base"` block rather than a `@base_preset` decorator in Python, and Base is editable inline in **Manage Presets** and displayed, searched, and grouped like any other preset in the Explorer.
- **`run_model(export=..., show=...)`.** Replaced `stl=`, `step=`, `threemf=`, and `show_part=` with `export=` (`"stl"`, `"step"`, `"3mf"`, or an iterable of them) and `show=True`. Migration: `run_model(part, stem, stl=True, step=True)` → `run_model(part, stem, export=("stl", "step"))`, `show_part=False` → `show=False`.
- Streamlined the preset modals: the Verification status dialog now focuses on verification status (all four statuses in a single row) and notes; **Save Preset** defaults to updating the active writable modified preset (or saving a fresh new preset without colliding names) with optional details tucked under **More options**; and **Manage Presets** places an inline wrapping chip tag bar for model tags in the dialog header, adds a dedicated per-preset **Tag** button for the same inline chip editing on each preset row, and keeps **Edit** focused on name and description.

### Removed

- Removed `@base_preset`, the `desc=` keyword alias, and the legacy `default_preset` import error shim from the `slidercad` Python package.

### Fixed

- Resized dialogs now grow automatically when dynamic content (such as skill update banners) appears instead of clipping behind a scrollbar.
- Unsaved library rows in **Manage Libraries** keep their trailing icons aligned with saved rows.

## [0.6.0] - 2026-12-12

**Upgrading from 0.5.** Most libraries need no changes. A model now stops loading if a `group(Comp, preset="...")` in it names a preset the component doesn't have; 0.5 quietly used the component's base values instead. The error lists the presets the component has, so fix the name. A model that uses the new `bind=` or `load_preset` needs `slidercad` 0.6.0 or later to run outside SliderCAD (`pip install -U slidercad`).

### Added

- **Share a value with a nested part.** `group(..., bind=...)` keeps a field of a nested group equal to one the parent already has, so a model and a component it embeds pick a spec once. For example, `lug: LugParams = group(LugParams, bind={"profile": "profile"})` gives the lug the model's profile and hides the lug's own profile picker. It works the same when the model runs as a script, and saved presets don't store the bound values. A binding that can't work, such as a missing source or a different type, stops the model loading and names the binding.
- **Run any preset from a script.** `load_preset(MyParams, "<key>")` returns the values a preset gives, built the same way SliderCAD builds them when you pick it, so a model's `if __name__ == "__main__":` block can build any of its presets.
- When a model fails because its library needs a newer `slidercad` than this SliderCAD has, the viewport says so and links the latest release, instead of showing only the Python error.

### Changed

- Presets appear in the order `presets.json` lists them instead of alphabetically, so a library can put M3 before M10. A spec without a preferred preset opens on its first one. Saving or renaming a preset keeps the file's order, and a new preset goes at the end.
- The app and scripts now work out a preset's values with the same code, so a preset gives the same values in both. Two things behave differently as a result: a `group(Comp, preset="...")` naming a preset the component doesn't have stops the model loading, listing the presets it has, instead of quietly using the component's base values; and the presets a component preset picks for its own nested groups now apply too, where before those groups kept their base values.
- A model that still imports `default_preset`, written for SliderCAD 0.4, now fails with a message saying it was renamed `base_preset` in 0.5.0 and how to fix the library, instead of Python's bare `cannot import name`. Running the model outside SliderCAD with `slidercad` 0.6.0 gives the same message.
- Keyboard focus rings are thinner (1px instead of daisyUI's 2px), and buttons use the same soft blue ring as text fields instead of a white one.
- Messages under a list row (a library update, a missing requirement, a Python package update) keep their buttons together at the bottom right, so the text uses the full width of the row. In **Manage Libraries**, **View changes** is now **Changes**, with an external-link icon, to the left of **Update**. **Open Release Page** in Settings has the same icon.

### Removed

- New models, the `slidercad-modeling` skill and the demo library no longer start with `EXPORT_STL` and `EXPORT_STEP` flags, which SliderCAD never read. To export when running a model as a script, pass `stl=True`, `step=True` or `threemf=True` to `run_model(...)` in its `if __name__ == "__main__":` block. Models that still have the flags keep working.

### Fixed

- Running a model as a plain script no longer fails to import a library it needs when that library is on your computer twice, such as the copy SliderCAD downloaded and a git checkout next to your own library. `register_libraries(__file__)` now uses the copy registered in SliderCAD, as the app does.

## [0.5.0] - 2026-12-11

**Upgrading from 0.4.** This release changes how model files are written, so a library made for 0.4 needs a few edits before it loads. The reference library and the demo already have them: update the reference library from **Manage Libraries**. For your own libraries:

- **Rename the base preset.** In every `presets.json`, the `"default"` block becomes `"base"`; `@default_preset` becomes `@base_preset`; a `component_presets` value of `"default"` becomes `"base"`. A model still using the old names fails to load with `cannot import name 'default_preset'`.
- **Use the exact names.** A model or component needs a function named `create_<file name>` and a class named `<FileName>Params`. A file that relied on another name now opens as a plain script, and its Parameters pane names the rename.
- **Make specs value-only.** A spec's fields have no default, every preset in its `presets.json` sets every field and one is marked `preferred`, and it holds no geometry: move any `create_`/`preview_` code into a component that takes the spec as a group. Every `group(Spec)` must name the preset it was designed around with `preset="<key>"`.
- **Running models outside SliderCAD** needs `slidercad` 0.5.0 or later from PyPI (`pip install -U slidercad`).

Presets you pinned as preferred are kept; a "reset to base" pin is forgotten. SliderCAD's own Python environment is not upgraded automatically: **Settings → Python** offers the build123d update once it has been tested.

### Added

- **CAD package updates** in the Python Environment panel (Setup Wizard and Settings). SliderCAD's own Python environment never moved past the first install; now the panel checks for newer build123d and ocp_tessellate whenever it looks at the environment, marks the package rows **Update available** with the new version, and one **Update** button moves both. `requirements.txt` pins in your libraries are respected and other packages are left alone. The 3D viewport restarts while it updates, there is no one-click rollback, and if another program is using the environment SliderCAD asks you to close it and try again.
- When a model file nearly follows the naming rules, its parameter panel now says so with a banner that names the fix, such as "Rename `build` to `create_my_bracket` to enable sliders". It covers a `build`, `generate` or `create` function, a `<Name>Params` class with no matching function, and a Params class with a typo or plural in its name or under another name that the `create_` function's argument is annotated with. The file stays in the Explorer as a plain script.

### Changed

- A downloaded library's cloud icon and the **Download** buttons now use the same cloud, a classic three-lobed one.

- SliderCAD now installs and offers only versions of build123d (0.12 up to 0.14) and ocp_tessellate (3.0 up to 3.7) that it has been tested with, instead of anything newer in the same major version. When a selected Python interpreter has a newer build123d, the panel warns that it is newer than SliderCAD has been tested with.

- Model discovery no longer guesses. A model or component is parametric only through a function named exactly `create_<file name>` and a class named `<FileName>Params` (any capitalisation, so `TSlotProfileParams` and `USBCMountParams` work). `build`, `generate`, `create`, the last `create_*` function and the last `*Params` class are no longer picked up. Renaming a model's file in SliderCAD now renames its `create_`, `preview_` and Params names to match.

- A spec is now a catalog of values and nothing else. **Library authors:** give a spec's fields no default (`param(unit="mm")`, with no first argument); put every value in its `presets.json`, each preset setting every field, and mark one `preferred` (move the old base values into a preset, since a spec has no Base preset, and drop `@base_preset`); and remove `build123d`, `create_<stem>` and `preview_<stem>` from it, moving the geometry into a component that takes the spec as a group. Every `group(Spec)` must now name the preset the model was designed around, `group(Spec, preset="<key>")`, and a preset whose `component_presets` names a spec preset that does not exist is marked with the problem (the model still opens, the link falls back to the group's own `preset=`, and re-saving the preset fixes it). A spec opens on its preferred preset (else its first), and SliderCAD no longer offers to render, export or update the source of one. A new spec starts with fields without defaults and a complete preferred preset. The reference library's `magnet_disc` and `equipment_rack` specs follow this, with their geometry moved into new `magnet` and `rack_rails` components.

- The preset made of a model's own field values is now called **Base** everywhere, and "default" means only a field's default value. **Library authors:** rename the `"default"` block in `presets.json` to `"base"`, `@default_preset` to `@base_preset` (and `__default_preset__` to `__base_preset__`), and any `component_presets` value of `"default"` to `"base"`. The preset a model opens with is now called **Preferred** in the app (**Set as preferred**, **Preferred preset reset to base.**), and a "reset to base" you pinned before this change is forgotten, so those models open on their library's preferred preset again.

- The end of an Explorer row is tidier: a library's model count and a model's **Script** label share one badge style, and status shows as a bare icon beside them. A library or model with a problem is marked with the same warning or error icon the rest of the app uses, in its colour, instead of a solid `!`.

- A model that fails to load, parse or build now shows its error in one place, the 3D viewport, titled **Model failed to load**, **Model failed to parse** or **Model failed to build**, with the message, a copy button and the Python traceback in the panel above the status bar. The Parameters pane no longer repeats it and just says there are no parameters.

### Fixed

- A library downloaded from GitHub no longer shows **Update available** straight away when SliderCAD had checked that library before: the update check could still hold the older latest commit and offer it as an update.

## [0.4.0] - 2026-12-11

### Added

- **Manage Libraries** now updates downloaded libraries in place. **Check for updates** (the refresh button in its header) asks GitHub for the latest commit of each library downloaded from it, and a library with an update offers **Update** (installing exactly the version the check found) and **View changes**. A downloaded library whose files were edited or deleted offers **Restore**, which puts back the version SliderCAD installed. Beside each **Update** and **Restore** button, SliderCAD warns that files you changed or added are discarded, so you can copy anything you want to keep first; git checkouts are never replaced, a library's virtual environment and dot-folders carry over, and a folder another program has open (an editor, terminal or AI agent) is left untouched with a message to close it. The Setup Wizard's starter library is tracked from the moment it downloads. A library SliderCAD did not download itself (one from an earlier version, or imported) is checked like any other: if its files are the latest version SliderCAD starts tracking it, and otherwise it offers **Update** with the same warning, its badge saying on hover why. A cloud icon beside the padlock (in the Explorer and in Manage Libraries) marks a library downloaded from GitHub, and a branch icon marks a git checkout, each naming its source on hover. A dot on the Explorer's cloud icon and on the Manage Libraries button, and **Update Library…** in the Explorer's library menu, point to available updates.
- A library whose `library.json` requires another library SliderCAD does not have now says so under its name in the Explorer and in **Manage Libraries**, with a dot on the Manage Libraries button. When a copy is already in SliderCAD's library folder, **Import** adds that copy; otherwise **Download…** fetches the library from GitHub after a confirmation warning that a library is code that runs on your computer. Either way the library is added read-only without restarting. **Manage Libraries** can also download a library from any GitHub repository (the cloud button in its header opens the address box above the list), and offers **Download SliderCAD Models** when the starter library is not in the list. Its header actions (check for updates, download from GitHub, add a folder) are now icon buttons.
- **Settings → General → Updates** now says when a newer SliderCAD release is out. SliderCAD checks GitHub when it starts and when Settings opens (at most every six hours, never downloading anything), puts a dot on the Settings gear for a release you have not seen yet, and links to its release page. Automatic checks can be turned off there, and are off by default in server mode.

### Changed

- Icons throughout the app now come from the current Lucide icon set, drawn at one consistent stroke weight.
- The export folder setting moved from **Manage Libraries** to **Settings → General** (it is still in the Setup Wizard), since it is where exports go rather than part of a library.

### Fixed

- The Setup Wizard's starter download now extracts beside the chosen folder and moves into place only when it succeeds, so a cancelled or failed download no longer leaves a half-filled folder, and it refuses relative paths, symlinked folders and folders inside a read-only library.
- The Python check now waits up to 15 seconds for each interpreter instead of 5, so a slow first start on Windows (while antivirus scans Python) is no longer reported as broken, and an interpreter that does not answer in time says so instead of showing "exit status 1".
- A dialog you resized now grows to fit content that appears in it, such as a form or a warning, instead of scrolling, as far as the window allows.
- Downloads now refuse URLs that carry credentials or a non-default port, and no longer follow a redirect to your own machine. Library sources such as `https://gitea/models` or `git@gitserver:models.git` are no longer mistaken for GitHub repositories.

## [0.3.1] - 2026-12-09

### Fixed

- **Settings → AI Agents** now shows agents that read `~/.agents/skills/` as inheriting the shared copy's state even when the shared folder is ticked for an update or replacement, instead of reporting them as missing the skill.
- Setup default-folder discovery (`freeDir` and `defaultDemoTargetDir`) now stops immediately on non-missing path errors instead of looping if the workspace path is a regular file or unreadable.
- Standalone `register_libraries()` calls inside an imported library's modules no longer leak that library onto `sys.path` or drop the consumer library's import isolation when dependencies are wired with `aliases=` or `SLIDERCAD_LIB_*`.
- **Settings → AI Agents** now recognises agent skill folders symlinked to another built-in folder (such as `~/.claude/skills` → `~/.agents/skills`) or to a target where the skill is not installed yet.
- **Settings → AI Agents**, **Setup Wizard**, and **Manage Libraries** polish: **Add folder…** no longer reuses backup consent or wipes ticked rows, **Settings** waits for the Python check before clearing the skill update dot, the wizard keeps Step 3 selections across Back/Continue and honours backup consent, and the read-only padlock opacity now highlights locked libraries.
- Resetting a model's default preset back to **Base** now overrides a library-pinned default preset instead of falling back to the library pin.
- `POST /api/setup/create-library` now refuses paths inside a configured read-only library.
- Updated the `slidercad-modeling` skill's check script to use `slidercad.register_libraries()` and `library.json`/`.git` root detection instead of the removed `components/`/`utils/` heuristic.

## [0.3.0] - 2026-12-09

### Added

- Read-only libraries. SliderCAD does not change files in one: no new models, renames, saving defaults to source or library presets, while presets saved to your own settings still work. Setup marks the official SliderCAD Models library read-only when it downloads it, and a folder you add starts read-only when its `library.json` declares a `"source"`; toggle either with the padlock in Manage Libraries, for example if you maintain that library. A padlock marks read-only libraries in the Explorer.
- **Settings → AI Agents** has one button that installs or updates whatever is ticked, and every out-of-date copy of the modeling skill starts ticked, so updating is one click. Copies you changed by hand are still left for you to select. Opening the tab clears the update dot, replacing the **Dismiss notice** button.
- **Settings → AI Agents** shows each agent's real state. Its badge reports the copy the agent actually loads (**Not installed**, **Up to date**, **Update available** or **Modified**), and beside it is where that copy lives: the agent's own folder, the folder a symlink points to, or the shared skills folder, so agents sharing one copy are visibly the same copy. A line at the top sums it up, checkboxes appear only where SliderCAD can install or update, an agent that reads an installed shared folder is no longer offered a second copy, and paths under your home folder are shortened to `~`.
- Setup and **Settings → AI Agents** explain how to use the skill from the ChatGPT app, in an info icon beside Codex: only its Codex view loads skills, and the icon lists the steps to open your library there. The README has the same steps, and the `AGENTS.md` SliderCAD writes tells an agent in ChatGPT's Chat or Work mode to point you to Codex.
- First-time setup offers to create **My Models**, an empty library of your own, and puts it first so New Model and AI assistants use it. Its `AGENTS.md` tells agents to put new work there and never in a read-only library.

### Changed

- Remove and delete buttons look the same everywhere: ✕ takes something off a list without deleting it (a library, a skills folder), a trash can deletes it (a preset, a list item), and both stay quiet until you point at them. The preset trash can is no longer red all the time.
- Gridfinity base magnet pockets, in the demo library and SliderCAD Models, are sized from the Magnet Disc spec: pick your magnet, or save your own measured size there once for every base, and the base adds its own clearance and recess. This replaces the pocket diameter and depth fields; every preset keeps the pocket size it had.
- The Codex skill target is labelled **Codex / ChatGPT**, since the ChatGPT desktop app's Codex view is where many people meet it.
- Explain when something should be a spec rather than a helper, a constant or plain parameters, in `docs/KEY_CONCEPTS.md` and the shipped `slidercad-modeling` skill, and stop giving fastener tables as an example of a spec.
- No folder name changes how a library is read. A library added as its `models/` folder no longer also imports from the folder above it when that folder has `components/` or `utils/`; add the folder above instead. Standalone `register_libraries()` finds the library by its SliderCAD registration, then its `library.json`, then its git repository, and never by folders named `components/` or `utils/`.
- The official library now downloads into `slidercad-models/` instead of `models/`, so its folder is not mistaken for the place for your own models.
- The `slidercad-modeling` skill asks which values should be adjustable when a request does not say, keeps new files out of read-only libraries, and points to the official library on GitHub when it is not installed.
- New Model creates `<name>/<name>.py` at the library root for every role, instead of under `models/`. Names that SliderCAD skips at a library root, such as `tests`, `exports` or `build`, are refused.

### Removed

- Downloading the official library into a folder that already has files, which mixed it into your own work. It now always gets a folder of its own.
- The macOS `.app.zip` download. Use the `.dmg`, which opens with SliderCAD next to an Applications folder to drag it into.

### Fixed

- Renaming or deleting one of your own presets no longer rewrites the library's `presets.json`. It could move the library's default preset onto your copy, or clear it.
- A component, spec or helper imported from another library can now import the other files of its own library. Previously its plain imports were looked up in the importing library, so they failed, or, when that library had a folder of the same name, silently loaded the wrong file and built with its values. The same applies to standalone runs through `register_libraries()`.

## [0.2.0] - 2026-12-08

### Added

- Support `__role__ = "spec"` for shared parameter specifications (both data-only `@dataclass` specs and renderable reference specs), ranked after components in the Explorer with `is:spec` filtering, picker-only default when linked in parent models, and a Spec role option in New Model scaffolding.
- Add `show=` and `hide=` field scoping on `group(...)` so models embedding shared components or specs only display relevant sliders while preserving full defaults and preset layering.
- Add optional `preview_<stem>(params)` context-geometry hook (plus `show_reference(...)` for Tier 1 scripts and `run_model(..., preview=...)`) with a viewport Reference display menu (visibility, live opacity slider, and optional reference edges), printable-only status-bar bounding boxes, and structural exclusion from STL/STEP/3MF exports.
- Add end-user `docs/KEY_CONCEPTS.md` guide covering libraries, roles (models, components, specs, helpers), field scoping, presets, verification notes, and context previews.
- Generalize preset verification labels from print-specific wording to "Verification Status" and "Verification Notes" so they apply naturally to models, components, and specs alike.

### Changed

- Refactor the Python worker from a monolithic `worker.py` into the `slidercad_worker` package with dedicated modules for discovery, introspection, rendering, source editing, and HTTP transport.
- Move the shipped `slidercad-modeling` agent skill into `skills/slidercad-modeling/`.

### Fixed

- Preserve hidden `pinned_params` when switching presets on models with `show=`/`hide=` scoped groups.
- Never kill the worker process just because it is busy — wait for the current build to finish or be cancelled.
- Make model rename and in-place name edits safe for user files by validating the target path.
- Sanitize viewer tree node names so `three-cad-viewer` CSS selectors work with special characters.
- Add a space before length units and standardize U casing in preset names (e.g. `10mm` → `10 mm`, `2u` → `2U`).
- Recreate a managed venv whose Python interpreter has been removed instead of leaving the environment broken.
- Keep parameter state tied to its source model and defaults when switching between models.
- Restore pointer cursor on dialog close button.

## [0.1.0] - 2026-12-06

Initial public alpha. Nothing has been released or tagged before this entry, so everything below is new rather than changed.

### Added

**Model discovery and the library contract**

- Register multiple `build123d` libraries, browsed in a nested Explorer tree with collision-free canonical `<library_id>/<rel_local_id>` model IDs.
- Three tiers of progressive discovery, with no configuration required:
    - **Full parametric** — a `<Model>Params` `@dataclass` yields a structured form with collapsible groups, section `enabled: bool` toggles, conditional `when` visibility, `Literal`/`Enum` dropdowns, `Optional[T]` _Auto_ fields, list parameters (`param_list`), and `@default_preset`.
    - **Function parametric** — controls generated from the typed signature of a `create_*`, `create`, `build` or `generate` function.
    - **Arbitrary scripts** — zero-boilerplate preview capturing `show()` / `show_object()` or top-level shapes, with inline diagnostics for files that fail to parse.
- `docs/MODEL_CONTRACT.md` as the published contract, paired with the Apache-2.0, zero-dependency `slidercad` Python package (published on PyPI and embedded in the app, exporting `param`, `param_list`, `group`, `@default_preset`, `register_libraries`, `run_model`, `show_in_viewer`, and `get_exports_dir`) that models may use or ignore.
- A model declares what it is in source: `__role__ = "component"` marks a model as embeddable, and `__role__ = "helper"` opts support modules out of discovery. Directory names carry no meaning, so reclassifying a model is an edit rather than a file move.
- Namespaced cross-library imports (`from <namespace>.components... import ...`), optional root `library.json` (`id`, `source`, `requires`, and consumer-scoped `as` aliases), standalone `register_libraries()` support, plus moved-module import hints and stale `__pycache__` namespace diagnostics.
- Safe AST `update-defaults`, writing edited values back into literal defaults in the source file, including `group()` toggles, presets and nested params.
- **New Model** scaffolding, model rename, and a right-click Explorer context menu.

**Components and presets**

- Reusable components linked with `group(CompParams, enabled=..., preset=..., params={...})`, resolved from the component's own `presets.json`, with an inline component preset picker, sparse `component_presets` overrides, and cross-library component badges with click-to-reveal in the Explorer.
- Presets stored as sparse diffs in `presets.json` (or `<stem>.presets.json` for shared folders), pinned starting presets (`preferred`), and move-resilient user-local presets keyed to the model file so a library working tree stays clean.
- Print-verification status per preset (`unverified`, `unusable`, `usable`, `verified`) with notes, and smart default preset naming derived from `export_filename(params)`.

**Viewport and editing loop**

- Lazy-loaded, permanently mounted `three-cad-viewer` across three resizable layouts, preserving camera pose, clipping planes, ortho/perspective mode, grid and axes, transparency, black edges and part-tree visibility across parameter edits, preset changes, layout switches and hot reloads.
- Viewport status bar with dimensions, build timing, a live build timer, **Cancel Build**, and an expandable drawer for errors and Python tracebacks.
- Recursive `fsnotify` hot reload over SSE: editing a `.py` file (including shared components and helpers) or `library.json` refreshes schemas and presets while preserving unsaved tweaks and re-renders in place.

**Python environment and worker**

- First-launch onboarding wizard that detects existing interpreters (gating readiness on `build123d >= 0.12` and `ocp_tessellate`) or provisions an environment with a SHA-256 verified `uv` bootstrap and a managed Python 3.14 venv carrying `build123d`, `ocp_tessellate`, and the embedded `slidercad` package. No system Python setup required.
- Persistent supervised worker keeping `build123d` / `OCP` warm in memory, with crash auto-recovery and clean process-group / Windows Job Object teardown.

**Exports and maker workflow**

- Export `.stl`, `.step` and `.3mf` with `draft` / `standard` / `fine` / `custom` tessellation quality, and optional `export_filename(params)` naming.
- Exports default to `<Documents>/slidercad/exports`, outside every model library, with a configurable export folder.
- Desktop actions **Open in Editor**, **Reveal in Folder** and **Open in Slicer**, each executed without a shell and validated against configured library and export roots.
- Built-in offline demo library, so the app is usable with no network access once Python is provisioned. It mirrors the reference library's Gridfinity bin and the three components it embeds byte for byte, rather than shipping a simplified stand-in, so adding `slidercad-models` later changes nothing a user has already learned.
- Six curated daisyUI themes (`slider`, `dark`, `light`, `dracula`, `night`, `emerald`).

**AI coding-agent support**

- A `slidercad-modeling` skill shipped in the binary, covering the model contract, component composition, modeling idioms, self-checks and a `build123d` API reference.
- Opt-in install from the onboarding wizard or Settings into global agent skill folders (Claude Code, Antigravity, Codex, Cursor, GitHub Copilot, Windsurf, and the shared `~/.agents/skills/`), or custom folders chosen via native dialog and tracked for future updates, written atomically with a manifest, never overwriting an edited copy without a backup. Headless server builds offer only a `.zip` download.
- `AGENTS.md` scaffolding offered when a library is added or created, plus a workspace-level `AGENTS.md` explaining that each subfolder is an independent library.

**Desktop, server and security**

- Native Wails v3 desktop app for Linux, macOS and Windows, or a headless HTTP/SSE server build (`-tags server`, with `Dockerfile.server`) from the same codebase.
- Loopback `Host` / `Origin` / `Sec-Fetch-Site` / `Content-Type` checks, strict CSP with no inline scripts, a 2 MiB request limit, and per-launch 256-bit bearer-token worker IPC.
- Atomic `tmp` + `rename` writes for `config.json` and `presets.json`, preserving a backup of a corrupt file rather than overwriting it.
- In-app version display with copy-to-clipboard, for bug reports.
- Tag-triggered release workflow producing a macOS universal `.dmg`, a Windows NSIS installer and portable `.zip`, Linux `.deb` / `.rpm` / `.tar.gz`, and `SHA256SUMS.txt`.

[Unreleased]: https://github.com/slidercad/slidercad/compare/v0.18.0...HEAD
[0.18.0]: https://github.com/slidercad/slidercad/compare/v0.17.0...v0.18.0
[0.17.0]: https://github.com/slidercad/slidercad/compare/v0.16.0...v0.17.0
[0.16.0]: https://github.com/slidercad/slidercad/compare/v0.15.0...v0.16.0
[0.15.0]: https://github.com/slidercad/slidercad/compare/v0.14.3...v0.15.0
[0.14.3]: https://github.com/slidercad/slidercad/compare/v0.14.2...v0.14.3
[0.14.2]: https://github.com/slidercad/slidercad/compare/v0.14.1...v0.14.2
[0.14.1]: https://github.com/slidercad/slidercad/compare/v0.14.0...v0.14.1
[0.14.0]: https://github.com/slidercad/slidercad/compare/v0.13.0...v0.14.0
[0.13.0]: https://github.com/slidercad/slidercad/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/slidercad/slidercad/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/slidercad/slidercad/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/slidercad/slidercad/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/slidercad/slidercad/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/slidercad/slidercad/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/slidercad/slidercad/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/slidercad/slidercad/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/slidercad/slidercad/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/slidercad/slidercad/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/slidercad/slidercad/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/slidercad/slidercad/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/slidercad/slidercad/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/slidercad/slidercad/releases/tag/v0.1.0
