---
name: slidercad-modeling
description: "Write, edit, or fix build123d Python CAD code: SliderCAD parametric models, reusable components, presets.json, and standalone build123d scripts. Use whenever a task involves build123d, SliderCAD, @dataclass model parameters, or parametric 3D-printable parts, including a question about the model or preset the user has open (\"what model am I looking at\", \"make this thicker\"): `slidercad-cli show --current` answers that in one command. Covers the SliderCAD model contract, modeling idioms, design for FDM printing, checking and previewing the result, and a build123d API reference."
---

# SliderCAD Modeling

For a model, component, or spec that SliderCAD should open, read
[`references/model_contract.md`](references/model_contract.md) first. For
components, specs and shared patterns, read
[`references/components.md`](references/components.md). If the folder you are
working in has its own `AGENTS.md`, its rules take priority.

## Which model the user means

When a request does not say which model it is about ("make the walls thicker",
"save this as a preset", "it's broken"), first run
`slidercad-cli show --current`, again for each such request. It prints the model
open in SliderCAD: its file, the selected preset, the values changed but not
saved, any error on screen with the line of code that raised it, and then
everything `show` prints. Do not run it when the request names a model. If it
says that SliderCAD is not running or that no model is open, ask which model
they mean; do not search the libraries or SliderCAD's own files for it. If the
question was only what is open, answer from that output.

Then look for what they ask among the parameters it lists. **If a parameter
already does it, the code does not need to change.** Name the parameter and the
value you suggest, and ask whether to put it in a preset or make it the model's
new default. Do not change defaults or code before they answer. A request that
says which it wants, such as "update this preset" or "change the default", is
the answer.

## The user's presets

`slidercad-cli show` lists a model's presets and prints the path of both files
they come from:

- `Presets file:` is `presets.json` beside the model: the library's presets,
  which everyone who has the library gets.
- `User presets:` is one file per model in SliderCAD's own folder, which may not
  exist yet: the user's own presets and their changes to library presets.
  SliderCAD saves here unless told not to.

Rules:

- **Add a preset** to the file that `New presets:` names, unless the user says
  where. It follows their choice in SliderCAD, and never names a read-only
  library.
- **"Update this preset"** changes the preset's entry, never the model's code. A
  preset marked `user preset` or `with user changes` is updated in the user
  presets file, and so is `base`, whose own values are the model's code. Any
  other goes where new ones go. If that is the user presets file, add their
  changes to it there and leave the library's entry alone.
- **To save what is on screen**, write the `Changed values:` of
  `show --current`. A component or spec group with a preset's key (`tab=heavy`)
  goes in `component_presets`, and everything else in `params`, nested by group.
  A value in double quotes (`label="hello, world"`) is text written as a JSON
  string.
- **Edit the user presets file like `presets.json`**, creating it and its folder
  if there is none. It takes one more key, `model`, with the model's ID. Keep
  every other key it has.

    ```json
    {
    	"model": "my-models/cable_tray",
    	"base": { "params": { "wall": 2.4 } },
    	"presets": {
    		"my_desk": { "label": "My Desk", "params": { "width": 80 } },
    		"wide": { "params": { "height": 30 } }
    	}
    }
    ```

    `my_desk` is the user's own preset. `wide` is also a key in the library's
    `presets.json`, so here it holds only the values the user changed, with no
    label. `base` does the same for the model's defaults.

- **A field linked to a variable** (`width = =box_width`) takes its number from
  there. To give a preset a number of its own, put it in `params` and remove the
  field's link from the same entry. To save a field that `show --current` lists
  under `Linked fields:` as it is, leave it out if the preset links it already,
  and else put the variable's name in `links`. In `presets.json`, link only to
  the [library's own variables](references/components.md#library-variables).
  Never change a variable to change one model: others use it too.
- **Never give a new preset a key the other file has.** It would become a change
  to that preset.
- **When you change a preset's values, remove the `status` of its
  `verification`** and keep the `note`: it was about the old values. Tell the
  user.

SliderCAD shows the change as soon as you save the file. Check it with
`slidercad-cli check <model> --preset <key>`.

## Before you write a model

1. **Decide what should be adjustable.** If the request does not say which
   values the user will want to change later, propose a short parameter list
   before modelling: a name, default, unit and sensible range for each, and call
   out anything that has to fit something else (a screw, a shelf, a phone, a
   printer's tolerance). Ask the user to confirm or adjust it. Many users do not
   know to ask for parameters, so this is the most useful question you can ask.
   Skip it when the request already lists them or the user tells you to go
   ahead.
2. **Put new files in the user's own library.** `slidercad-cli list libraries`
   shows the libraries. One marked read-only, such as the official SliderCAD
   Models library that SliderCAD downloads, is for reading only: never create or
   edit files in it, even if it is the folder you were opened in, unless the
   user asks you to change that library itself. Otherwise use the library the
   user names, or their own library (setup names it "My Models"). If there is
   none, ask where the model should go.
3. **Reuse before you build.** `slidercad-cli list` shows the models,
   components, specs and helpers of every library, and `slidercad-cli show <ID>`
   the parameters and presets of one and the line that imports it, or what a
   helper defines. If one covers part of the job, use it: `group(...)` takes a
   preset and overrides, so a different size is not a reason to write another.
   If one almost fits, add an option whose default leaves existing models
   unchanged, or ask when it is not the user's to change.
   [Share](references/components.md#is-it-worth-sharing) new work only when it
   earns it.

    Choose the one that fits with the fewest overrides. When several fit equally
    well, prefer what this library already uses, then the user's own libraries,
    then a published library it already requires, then SliderCAD Models (not the
    demo library's copy of it), then any other. For a spec, prefer an entry the
    user measured or verified over a nominal one. Avoid a preset marked
    `unusable`, but read nothing into `unverified`: most good parts were never
    marked. Import the part, never copy it. Say which you chose, and ask first
    if the choice changes the fit.

    Import only from this library and those under `requires` in its
    `library.json`. Any other library may be there only to browse, and everyone
    who uses the model would need it too, so name it and ask the user before the
    first import. If they agree, add it to `requires` (see
    [`model_contract.md`](references/model_contract.md)). If not, build the part
    here. This holds even where an older `AGENTS.md` calls other libraries
    "examples only"; importing is fine, editing them is not.

4. **Plan the print.** For any part that will be printed and is not trivial,
   read [`references/printing.md`](references/printing.md) before designing:
   which way up it prints, walls, holes, fits and screws.
5. **Write few presets, each worth picking by name**, since the user has to
   print each one to verify it. Besides the base:
    - **Two to four at most** that show what the model can do, each a different
      use, shape or feature.
    - **One per product it fits**, when the part is made to fit particular
      products (Prusa, Bambu Lab and Elegoo spool holders). These may be nearly
      identical and do not count toward the limit. Cover the products the user
      names, using real dimensions, never guesses.
    - **A quick test-fit piece** for a fit-critical part. It does not count
      either.

    A preset that only changes a size, or only picks another spec or component
    preset, is not one: the sliders and pickers do that. Put further ideas in
    your reply, and do not add presets when changing an existing model unless
    asked. See [Presets](references/model_contract.md#presets).

## Idioms

- Prefer the Builder API (`BuildPart`, `BuildSketch`, `BuildLine`) unless
  algebra syntax is asked for or the surrounding file already uses it.
- Select topology with `sort_by`, `filter_by` and `group_by`, never hardcoded
  face or edge indices.
- Put geometry into a builder with `insert(...)`, not `add(...)`, which
  `build123d` 0.13 deprecated.
- Apply fillets and chamfers last.
- Default to `0.2` mm clearance between mating FDM parts, as a parameter.
  [`printing.md`](references/printing.md#fits) has the other fits.
- Return parts ready to print: turned for strength and as few supports as
  possible, with the lowest face flat on `Z = 0`. Apply the same transform to
  `reference` so the reference geometry still lines up.
- When the finished object is not how its parts go on the machine, return it
  assembled and add an
  [export layout](references/model_contract.md#export-layouts-export_layout) for
  each machine. If it changes the finished object, it is a parameter; if it only
  prepares that object for a machine, it is an export layout. Most models need
  none.
- Make every value a control offers build: clamp derived sizes in the geometry,
  and keep `min` and `max` to what works. Add
  [dynamic limits](references/model_contract.md#dynamic-limits-and-compatible-presets)
  only where a static range cannot say it.
- Show what the part fits against as
  [reference geometry](references/model_contract.md#reference-geometry-reference)
  in `reference`, never in what `create` returns. Leave it uncolored where it
  surrounds the part, and make it solid gray where it sits in a pocket.
- Leave single-part models uncolored. When coloring the parts of an assembly to
  tell them apart, use mid-tones, which show edges in every theme.

## Reference examples

Before writing anything beyond a trivial part, look for the reference library,
whose `library.json` has `"id": "slidercad_models"`: among the libraries
SliderCAD lists, or beside the one you are working in. Read the "Models" table
in its `README.md`, open the one or two closest models, and follow their
structure, parameter style and components. For the shape of each kind of file:

- **Model:** `gridfinity_bin/gridfinity_bin.py`, built from components in
  stages.
- **Component:** `components/gridfinity_base/gridfinity_base.py`, which links a
  spec.
- **Spec:** `specs/magnet_disc/magnet_disc.py` with its `presets.json`.
- **Screws:** `specs/machine_screw/`, `specs/nut/` and `specs/heat_set_insert/`
  for sizes, `helpers/fasteners.py` for hole cutters and printed threads.

SliderCAD's demo library holds the first three. Import from a library only
through its namespace (`from slidercad_models.components.pull_tab import ...`),
never bare `components/`, and do not change its files unless asked.

If you do not find it, read it at https://github.com/slidercad/models if you
can, and tell the user once that it would help match conventions, and that they
can add it in SliderCAD under Settings → Run Setup Wizard… ("Download SliderCAD
starter models"). Do not download it or edit `config.json` yourself. If they
decline, or are offline, carry on and do not ask again.

## Check your work

`slidercad-cli`, installed with SliderCAD, runs the app's own pipeline without
opening the app. Use it on every model, component and spec you write or change.
`<model>` is the ID that `list` prints, or the file's path.

While you work:

1. **After each edit**, `slidercad-cli check <model> --preset base --preview`. A
   failure names the file, line and code that raised it. A pass prints the size,
   volume, number of parts and build time: compare them with the request. It
   also draws the part and names the PNG, from the same build.
2. **Look at it**: open that PNG. `slidercad-cli preview <model>` draws it with
   more options, such as where to cut. `check` proves that it builds; only the
   picture shows that it is the right part.
    - `iso`, `front`, `right`, `top`: is this what was asked for, the right way
      up? Do the sizes in the labels match the numbers asked for?
    - `below`: what touches the bed, and what hangs over it?
    - `section`: are walls and floors as thick as meant? Cut through each hole,
      pocket or snap with `--section x|y|z[=mm]`, such as `--section z=3`.
      Repeat it for several cuts in one picture; dashed red lines in the other
      views show where they are.
    - The grey line in the side views is the print bed (`Z = 0`).

    For a small feature, zoom in with `--focus X,Y,Z --radius MM`
    (`--focus=-5,0,2` when X is negative), and draw fewer, larger views with
    `--views front,section`. The `bounds:` line helps to find coordinates.
    `--json` prints the same facts as JSON. Reference geometry should show
    without hiding the part (`--no-reference` leaves it out).

3. **Measure what has to fit** with `slidercad-cli measure <model>`; never judge
   a distance from the PNG. It gives the exact gap or overlap between parts, and
   between each part and the reference geometry, and how much of each part lies
   on the bed. `--holes` lists the diameter, depth and position of every hole
   and pin, `PRINTING` every thin wall, overhang and long bridge (with
   `--layout <key>` in a model with export layouts), and `--current` measures
   what is on the user's screen.
4. **Try values** with `--with <path>=<value>` (repeatable) on `check`,
   `preview`, `measure`, `show` or `export`. Nothing is saved, so write no
   throwaway scripts for this. `show` with it also lists the limits, hidden
   fields, Auto choices and unfit spec presets that result.

    `check`, `preview`, `measure` and `export` take `--current` in place of
    `<model>`, as `show` does, to build exactly what the user has on screen:
    their preset, unsaved values and export layout, with any `--with` on top.
    Use it to reproduce what they see or to export it. It checks only those
    values, so it does not replace step 5.

Once it is what you meant to build:

5. **`slidercad-cli check <model> --print`**, with no `--preset`, until there is
   no `FAIL`. It builds the defaults and every preset, runs every export layout
   on each, and checks `presets.json`, export names, reference geometry and
   limit functions. `--print` also judges whether the parts print well. Look at
   each layout too, with `preview <model> --layout <key>`. Read each `warn`:
    - _separate solids that do not join_: pieces do not touch. Overlap them. A
      model that means to print several pieces returns them in a `dict` by name,
      or as labelled `Compound(children=[...])` when they must stay together.
    - _loose faces, wires or shells outside its solids_: return only the
      finished solid, not the sketches or paths it was made from.
    - _above / below the bed_: move the part so its lowest point is at `Z = 0`.
      In a model with export layouts, only the arranged ones are checked for
      this and the next.
    - _touches the bed with no flat area_: turn the part, or cut a flat on it,
      so that it has something to stand on.
    - _has a wall … mm thick_: under 0.9 a wall prints badly or not at all. Make
      it thicker, and give its parameter a `min`.
    - _has an overhang_: a face hangs over air, held at one side or not at all.
      Turn the part, or put a 45° chamfer or a gusset under the face.
    - _has a bridge … mm long_: a flat face, or the roof of a sideways hole,
      spans more than 10. Bring its supports closer, or make the hole a
      teardrop.
    - These three are advice, for the way up the part is laid out. Look at each
      place in a preview; leave a fin or slope that is meant, and say so, and
      tell the user when a part needs supports. No warning is no proof that it
      prints: still look at `below`.
    - _below / above its set min / max_, _min above its max_, _compatible= rules
      out_: the preset holds a value past a set limit or on an unsuitable spec
      preset. Fix the preset or the limit.
    - _Base links it to_: the code and the library's `variables.json` have
      different numbers. Write the variable's in the code, unless the code is
      the one that is right.
    - `user presets:` lines are about what the user saved. If you renamed or
      removed a parameter that one sets, carry its value over in their file.
6. **`slidercad-cli check <model> --sliders`**, when the model is otherwise
   done. It moves every control to its ends and builds. That can take minutes,
   so run it in the background or with a long timeout. `--only <path>`
   (repeatable) tries one parameter or group again after a fix.
    - _Still building after 30 s_: usually geometry the CAD kernel cannot solve
      at that value, so fix it as below. Give `--timeout <seconds>` only when
      the presets are slow too.
    - _Fails to build, is refused, splits a part or leaves the bed_: fix the
      geometry or clamp first. Where a value makes no sense beside others, give
      `min` or `max` a function, hide the field with `when`, or filter spec
      presets with `compatible`. Do not just narrow the range to silence it:
      that takes away values that work at other settings.
    - _Changes nothing_: hide it with `when` where it cannot act, or fix the
      geometry that ignores it.

To check a whole library, add `--quiet`: it shows only what needs attention.

For slow print-in-place models, run `measure` on one or two representative
presets, not on every one.

**Debugging slow or hanging builds:** temporary `print(...)` calls inside
`create` or `reference` show up live in SliderCAD's build details (click
**Building…** or the build time in the status bar) and stay there if a build
fails or is cancelled, up to 16,000 characters per stage. Remove temporary
`print` calls when done: a component that prints is never reused between edits.

If the shell cannot find `slidercad-cli` (agent shells often start with a
shorter `PATH` than the user's terminal), run it by its full path:

| System  | `slidercad-cli`                                            |
| :------ | :--------------------------------------------------------- |
| Windows | `%LOCALAPPDATA%\Programs\SliderCAD\slidercad-cli.exe`      |
| macOS   | `/Applications/SliderCAD.app/Contents/MacOS/slidercad-cli` |
| Linux   | `/usr/local/bin/slidercad-cli`                             |

A machine-wide Windows install puts it in
`C:\Program Files\SliderCAD\SliderCAD\`. If it is not there either, ask the user
to copy the path from SliderCAD's Settings → Python.

**Without SliderCAD**, run the model itself, which works when it ends with
[`main()`](references/model_contract.md#file-skeleton) from `slidercad` and that
package is installed (`pip install slidercad`): `<python> <file> --no-show`,
then with `--preset <key>` for each preset. This only proves that each builds,
so check the geometry, the presets file and import side effects by reading the
code, and tell the user the model was checked without SliderCAD.

## Before you hand it back

- The size and features match the request.
- It lies on the bed, printable as returned or in its export layout, and you
  have looked at its underside and a section.
- Every preset builds, and both ends of every slider.
- Each fit has its clearance as a parameter.
- Names, descriptions and preset text in the app say what the model does now.
- You say what you did not verify. Never claim a test print, and never set a
  preset's `verification` status yourself: it records a real test the user
  reported.

## Exporting files

`slidercad-cli export <model> [--preset <key>] --format stl|step|3mf` writes to
the export folder the user set in SliderCAD. Pass `--out <dir>` only when they
ask for another folder; if you think one is needed, ask first. To export what is
on screen, unsaved values included, use `--current` in place of `<model>`. A
model with export layouts is exported in its first one, or with `--current` in
the one on screen; `--layout <key>` picks another, and `--layout assembled` the
assembled parts. `--part <name>` (repeatable) exports only some parts, and
`--separate` writes one file for each. Without SliderCAD, export to `exports/`
at the root of the library. Tell the user the full path of each file you wrote.

## When SliderCAD itself is at fault

Sometimes the app is wrong and the model is right: a preset that will not save,
or a slider that shows the wrong value. Rule out the model first with
`slidercad-cli check`. If the fault is in SliderCAD:

- **Tell the user, and offer to draft a bug report** for
  https://github.com/slidercad/slidercad/issues. Give the steps, what they
  expected, what happened, any error text, their operating system and what
  `slidercad-cli --version` prints. Leave out names, home folder paths and
  anything else private. Do not post it unless they ask you to.
- **Do not patch the installed app** or the `slidercad` package in its managed
  Python, and do not edit `config.json` to get around the bug. The app may never
  use the change, and an update can undo it.
- **A workaround in the user's own models or presets is fine** if you say what
  it is for and they agree.

If the user asks you to change SliderCAD's source code in their own checkout,
follow that repository's instructions instead.

## Keep the words brief and current

Users read a model's words in the app, where long ones go unread and stale ones
mislead. Keep them short, and after every change to a model fix whatever it made
untrue, checking against the code and not from memory:

- **Docstrings:** one or two sentences on what the file, class or function is
  for. No feature lists. The app shows a file's first docstring line under the
  model's name, and a group class's docstring as its section's help.
- **Field descriptions:** one short sentence on what changing the value does, or
  how to measure it. Do not repeat the label, unit, default or range, or quote
  other parameters' values.
- **Callouts** (`callout=`): only for critical maker facts that must be seen
  without hovering, such as needed hardware, a fragile size or a print warning.
  When a short fact is enough, put it in the option or preset name first. See
  [Parameters](references/model_contract.md#parameters).
- **Preset labels and descriptions:** what the preset builds now.
- **`README.md`:** give a new model or component one, and offer one when you
  edit one without, following the
  [template](references/model_contract.md#readme-template).
- **The library's root `README.md`:** one line per model, updated when you add,
  rename or remove one.

## API and Python

Read [`references/api.md`](references/api.md) for signatures and common traps.
It was checked against build123d `0.14.0`. For more detail, search these
converted build123d docs for the name you need instead of reading them whole.
Their code indentation was lost, and the installed library wins if they
disagree.

| File in `references/`                                                   | Covers                                    |
| :---------------------------------------------------------------------- | :---------------------------------------- |
| [`api_builders_and_common.md`](references/api_builders_and_common.md)   | Builders, selectors, enums, locations     |
| [`api_objects_1d_2d_3d.md`](references/api_objects_1d_2d_3d.md)         | 1D, 2D and 3D objects                     |
| [`api_topological_objects.md`](references/api_topological_objects.md)   | Shape classes, geometry types, operations |
| [`api_import_export_joints.md`](references/api_import_export_joints.md) | Import, export, joints                    |
| [`cheatsheet_and_faq.md`](references/cheatsheet_and_faq.md)             | Best practices, design tips, FAQ          |

For anything still unclear, ask the installed library rather than guessing.
`slidercad-cli doc <symbol>` prints the signature, overloads and docstring of
any public `build123d` or `slidercad` name, from the Python that SliderCAD uses:

```bash
slidercad-cli doc Box
slidercad-cli doc Part.split
slidercad-cli doc param
```

A misspelt name gets suggestions, and `slidercad-cli doc build123d --json` lists
what `build123d` exports. Do not install packages into SliderCAD's managed
environment unless the user asks.

Without SliderCAD, run `<python> -c "help('build123d.Box')"`. `<python>` is the
one in the library's `.venv` or `venv`, else `python3` (`python` on Windows).
