---
name: slidercad-modeling
description: "Write, edit, or fix build123d Python CAD code: SliderCAD parametric models, reusable components, presets.json, and standalone build123d scripts. Use whenever a task involves build123d, SliderCAD, @dataclass model parameters, or parametric 3D-printable parts, including a question about the model or preset the user has open (\"what model am I looking at\", \"make this thicker\"): `slidercad-cli show --current` answers that in one command. Covers the SliderCAD model contract, modeling idioms, self-checks, and a build123d API reference."
---

# SliderCAD Modeling

For a model, component, or spec that SliderCAD should open, read
[`references/model_contract.md`](references/model_contract.md) first. For
components, specs and shared patterns, read
[`references/components.md`](references/components.md). If the folder you are
working in has its own `AGENTS.md`, its rules take priority.

## Which model the user means

When a request does not say which model it is about ("make the walls thicker",
"save this as a preset", "what am I looking at"), first run
`slidercad-cli show --current`. It prints the model that is open in SliderCAD:
its file, the preset the user has selected, and the values they have changed but
not saved, then everything `show` prints. Run it again for each such request, as
the user may have opened something else since. Do not run it when the request
names a model. If it says that SliderCAD is not running or that no model is
open, ask which model they mean. Do not search the libraries or SliderCAD's own
files for it. If the question was only what is open, answer from that output.

Then look for what they ask among the parameters it lists. **If a parameter
already does it, the code does not need to change.** Name the parameter and the
value you suggest, and ask whether to put it in a preset or make it the model's
new default. Do not change defaults or code before they answer. A request that
says which it wants, such as "update this preset" or "change the default", is
the answer.

## The user's presets

A model has presets in two places. `slidercad-cli show` lists them together and
prints the path of each file:

| Line in `show`  | File                                                                          | Holds                                                                                                            |
| :-------------- | :---------------------------------------------------------------------------- | :--------------------------------------------------------------------------------------------------------------- |
| `Presets file:` | `presets.json` beside the model                                               | The library's presets, which everyone who has the library gets.                                                  |
| `User presets:` | One file per model in SliderCAD's own folder, outside the library. May be new | The user's own presets, and their changes to a library preset. This is where SliderCAD saves unless told not to. |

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
- **Edit the user presets file like `presets.json`**, creating it and its folder
  if there is none. It takes one more key, `model`, with the model's ID:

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
    `presets.json`, so here it is the user's changes to that preset: only the
    values that differ from it, with no label. `base` works the same way for the
    model's defaults. Keep every other key the file has.

- **Never give a new preset a key the other file has.** It would become a change
  to that preset.
- **When you change a preset's values, remove the `status` of its
  `verification`** and keep the `note`: it was about the old values. Tell the
  user.

SliderCAD shows the change as soon as you save the file. Check it with
`slidercad-cli check <file> --preset <key>`.

## Before you write a model

1. **Decide what should be adjustable.** If the request does not say which
   values the user will want to change later, propose a short parameter list
   before modelling: a name, default, unit and sensible range for each, and call
   out anything that has to fit something else (a screw, a shelf, a phone, a
   printer's tolerance). Ask the user to confirm or adjust it. Many users do not
   know to ask for parameters, so this is the most useful question you can ask.
   Skip it when the request already lists them or the user tells you to go
   ahead.
2. **Put new files in the user's own library.** SliderCAD's `config.json`
   (locations in the table below) lists the libraries. One with
   `"read_only": true`, such as the official SliderCAD Models library that
   SliderCAD downloads, is for reading only: never create or edit files in it,
   even if it is the folder you were opened in, unless the user asks you to
   change that library itself. Otherwise use the library the user names, or
   their own library (setup names it "My Models"). If there is none, ask where
   the model should go.
3. **Reuse before you build.** Run `slidercad-cli list` to see the models,
   components, specs and helpers in every library the user has, then
   `slidercad-cli show <ID>` for the parameters and presets of one, or the
   functions a helper defines. If one covers part of the job, use it:
   `group(...)` takes a preset and overrides, so a different size is not a
   reason to write another. If one almost fits, add an option to it whose
   default leaves existing models unchanged, or ask when it is not the user's to
   change. Share new work when it earns it: a part that several models embed is
   a component, the measured size of a real object that several models fit is a
   spec, and code that is hard to get right, such as printed threads, is a
   helper. Leave a few simple lines where they are, even if two models repeat
   them. See [`components.md`](references/components.md#is-it-worth-sharing).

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
    here. Older `AGENTS.md` files that SliderCAD wrote call other libraries
    "examples only" or say "Never import components/ or utils/ from another
    library". Follow this rule instead: importing is fine, editing them is not.

4. **Write few presets, each worth picking by name.** The user has to print each
   one to verify it, and two they have printed are worth more than ten nobody
   has. Besides the base, write:
    - **Two to four that show what the model can do**, each a different use,
      shape or feature. This is a limit, not a target.
    - **One per product it fits**, when the part is made to fit particular
      products, such as a spool holder for Prusa, Bambu Lab and Elegoo printers.
      These may be nearly identical and do not count toward the limit. Cover the
      products the user names, using real dimensions, never guesses.
    - **A quick test-fit piece** for a fit-critical part. It does not count
      either.

    Do not add a preset that only changes a size, or only picks another spec or
    component preset: the sliders and pickers already do that. Suggest further
    ideas in your reply instead of writing them, and do not add presets when
    changing an existing model, unless the user asks. See
    [Presets](references/model_contract.md#presets).

## Dynamic limits

Use a static `min`, `max` and `when` by default. Use a function
(`max=lambda p: ...`, `when=lambda p: ...`, or `compatible=lambda s, p: ...` on
a spec group) only where a control would otherwise silently do nothing. `p` is
the params of the model or component that declares the field, and the function
runs only in SliderCAD, on every change, so keep it cheap and pure: one call
into a helper the geometry also uses. The helper may come later in the file, as
the function runs only when called. If it must try other values (the widest
setting that still changes the part), have the layout code take them as
arguments rather than read them from `p`. SliderCAD never rewrites values, so
the geometry must still clamp. Not supported inside list items. For an optional
spec, `preset=<function>` means Auto: the picker offers `Auto (<preset>)`, the
value stays `None`, and your code resolves it with the same function
(`params.screw or load_preset(...)`). Details in
[`model_contract.md`](references/model_contract.md#dynamic-limits-and-compatible-presets).

## Which Python to use

`slidercad-cli` (see [Check your work](#check-your-work)) finds its own Python.
You need one yourself only to inspect the installed `build123d` (see
[API](#api)) or to check a model when SliderCAD is not installed. Use the one
SliderCAD uses: `python_path` in its `config.json` if that is not empty,
otherwise its managed Python.

| System  | `config.json`                                         | Managed Python                                               |
| :------ | :---------------------------------------------------- | :----------------------------------------------------------- |
| Windows | `%APPDATA%\slidercad\config.json`                     | `%LOCALAPPDATA%\slidercad\venv\Scripts\python.exe`           |
| macOS   | `~/Library/Application Support/slidercad/config.json` | `~/Library/Caches/slidercad/venv/bin/python`                 |
| Linux   | `${XDG_CONFIG_HOME:-~/.config}/slidercad/config.json` | `${XDG_DATA_HOME:-~/.local/share}/slidercad/venv/bin/python` |

If SliderCAD is not installed, use the project's own Python (a `.venv` or `venv`
in the library), else `python3` (`python` on Windows). Do not install packages
into the managed environment unless the user asks.

## Idioms

- Prefer the Builder API (`BuildPart`, `BuildSketch`, `BuildLine`) unless
  algebra syntax is asked for or the surrounding file already uses it.
- Select topology with `sort_by`, `filter_by` and `group_by`. Never use
  hardcoded face or edge indices.
- Put geometry into a builder with `insert(...)`, not `add(...)`: they are the
  same function, and `add` is a deprecated alias from `build123d` 0.13 that
  warns. `insert` has existed since 0.12.
- Apply fillets and chamfers last.
- Default to `0.2` mm clearance between mating FDM parts.
- Return parts ready to print: turned for strength and as few supports as
  possible, with the lowest face flat on `Z = 0`. Apply the same transform to
  `preview_<stem>` so the reference geometry still lines up.
- Show what the part fits against as
  [reference geometry](references/model_contract.md#reference-geometry-preview_stem)
  in `preview_<stem>`, never in what `create_<stem>` returns. Leave it uncolored
  where it surrounds the part, and make it solid gray where it sits in a pocket.
- Leave single-part models uncolored so SliderCAD applies its default palette.
  When coloring multi-part assemblies to distinguish parts, stick to readable
  mid-tones and avoid dark or near-black colors that hide edges and detail
  across themes.

## Reference examples

Before writing anything beyond a trivial part, look for the reference library.
Its `library.json` has `"id": "slidercad_models"`. Take the first that applies:

1. A library listed in SliderCAD's `config.json` whose folder holds that
   `library.json`.
2. A sibling of the library you are working in that holds it.

If you find it, read the "Models" table in its `README.md`, open the one or two
closest models, and follow their structure, parameter style and components. For
the shape of each kind of file, read one example of it:

- **Model:** `gridfinity_bin/gridfinity_bin.py`, a model built from components
  in stages.
- **Component:** `components/gridfinity_base/gridfinity_base.py`, which links a
  spec.
- **Spec:** `specs/magnet_disc/magnet_disc.py` with its `presets.json`.

SliderCAD's demo library, if the user added it, holds the same three files.
Import its components only through the library namespace (e.g.
`from slidercad_models.components.pull_tab import ...`). Never import bare
`components/` across libraries, and never modify it unless asked.

If you do not find it and can read web pages, browse the same library at
https://github.com/slidercad/models. Either way, tell the user once that it
exists and would help match conventions, and that they can add it in SliderCAD
under Settings → Run Setup Wizard… ("Download SliderCAD starter models"). Do not
download it or edit `config.json` yourself. If they decline, or are offline,
carry on without it and do not ask again.

## Check your work

SliderCAD installs a command, `slidercad-cli`, that runs the app's own pipeline
without opening the app. Check every model, component and spec you write or
change with it before handing it back:

1. **`slidercad-cli check <file>`**, until it reports no `FAIL`. It confirms
   that importing the file has no side effects, that the parameters and
   `presets.json` are valid, that the defaults, every preset and
   `preview_<stem>` build valid, non-empty geometry, that `export_filename`
   returns a lowercase `snake_case` stem, and that every function given to
   `min`, `max`, `when`, `compatible` or `preset` runs on each preset. Read the
   warnings too: more than one solid usually means pieces that do not touch,
   unless the model deliberately returns several printable parts (reference
   geometry belongs in `preview_<stem>`). Lines that start with `user presets:`
   are about what the user saved for the model. They are only warnings, as they
   are not the library's fault, but if you renamed or removed a parameter that
   one of them sets, carry its value over in the user presets file. Pass a
   folder to check everything in it. If the model has such functions, see what
   they answer with
   `slidercad-cli show <file> --preset <key> --with <path>=<value>`: the limits,
   what is hidden, the Auto choice, and the spec presets that do not fit and
   why.
2. **`slidercad-cli preview <file>`**, adding `--preset <key>` for a preset, the
   library's or the user's. It draws iso, front, top and right views into one
   PNG and prints the image's path and the printable bounding box. Open the
   image and compare it, and the box, with what the user asked for. Reference
   geometry should show without hiding the part. `check` proves the model
   builds; only the picture shows it is the right part.

- **Iterate fast on slow or multi-part models:** `--preset <key>` checks one
  preset (`base` is the defaults), and `--no-build` checks everything but the
  geometry. Run the full `check` once before handing back.
- **Keep clearance checks targeted:** when verifying print-in-place gaps, check
  a minimal 2-part fixture or 2–3 representative joints (widest, narrowest,
  tightest curve) instead of running OCCT `distance_to` or boolean intersections
  across every pair of every full preset.
- `check --json` prints the results as one JSON document.
- A preset's `verification` status records a real test the user reported. A
  passing check is not one, so never set it yourself.

If the shell cannot find `slidercad-cli` (agent shells often start with a
shorter `PATH` than the user's terminal), run it by its full path:

| System  | `slidercad-cli`                                            |
| :------ | :--------------------------------------------------------- |
| Windows | `%LOCALAPPDATA%\Programs\SliderCAD\slidercad-cli.exe`      |
| macOS   | `/Applications/SliderCAD.app/Contents/MacOS/slidercad-cli` |
| Linux   | `/usr/local/bin/slidercad-cli`                             |

A machine-wide Windows install puts it in
`C:\Program Files\SliderCAD\SliderCAD\` instead. If it is not there either, ask
the user to copy the path from SliderCAD's Settings → Python. If it prints _Open
SliderCAD once to finish setup._, ask the user to do that. If it notes that the
file's own folder was taken as the library root, run it again with
`--library <library folder>`.

**Without SliderCAD**, run the model itself, which works when it ends with
`main()` from `slidercad` (see
[`model_contract.md`](references/model_contract.md#file-skeleton)) and the
`slidercad` package is installed (`pip install slidercad`):

```bash
<python> <file> --no-show
<python> <file> --no-show --preset <key>
```

Run it for the defaults and for each preset. It only proves that each builds,
not that the geometry is valid, the presets file is right or importing is free
of side effects, so check those by reading the code, and tell the user the model
was checked without SliderCAD.

## Exporting files

When the user wants an STL, STEP or 3MF file, write it to their export folder:
`export_dir` in SliderCAD's `config.json` (locations in the table under
[Which Python to use](#which-python-to-use)). Pass it every time, because
`slidercad-cli` otherwise writes to an `exports/` folder inside the library:

`slidercad-cli export <file> --preset <key> --out "<export_dir>"`

Use another folder only when the user asks for it. If you think a file needs to
go somewhere else, ask first. If SliderCAD is not installed, use `exports/` at
the root of the library. Tell the user the full path of each file you wrote.

## When SliderCAD itself is at fault

Sometimes the app is wrong and the model is right: a preset that will not save,
or a slider that shows the wrong value. Rule out the model first with
`slidercad-cli check <file>`. If the fault is in SliderCAD:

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

This is about the installed app. If the user asks you to change SliderCAD's
source code in their own checkout, follow that repository's instructions.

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
- **Preset labels and descriptions:** what the preset builds now, including
  after a change to the defaults under it.
- **`README.md`:** what only prose can explain (see below).
- **The library's root `README.md`:** one line per model, updated when you add,
  rename or remove one.

### README template

Give a new model or component a README beside it, and offer one when you edit
one without. A component's says what it adds to a model and when to use it. A
spec needs one only when users have to measure something or choose between
similar entries; otherwise its docstring and field descriptions are enough. Aim
for about 200 words for a simple part, and far fewer for most components and
specs. A large generator with several uses can take more. Keep the title,
opening and Features, and drop every other section that has nothing to add:

```markdown
# Model Name

What it is and what it is for, in one or two sentences.

## Uses

- **Use**: which setting or group gets you there. Only for distinct uses.

## Features

- Three to six things it can do, not a list of parameters.

## Measuring and Fit

What to measure, where it goes, and what to test print first.

## Assembly

1. How the pieces go together or mount.

## Parameters

### Parameter or Group Label

Only what a tooltip cannot explain, such as settings that affect each other.

## Printing

Only what is not obvious: material, supports, parts that can fuse.

## Notes

Untested dimensions and known limits.
```

Leave out presets, defaults, sizes, parameter tables and export commands: the
app and `presets.json` already have them, and copies go stale. Name parameters
by the label the app shows: under `## Parameters`, a `###` heading with that
label links the parameter to its section, so keep other headings out of there.
When several parameters share a label, use the path (`### cutout.width`). Call a
size or fit tested only where a preset's `verification` says so.

## API

Read [`references/api.md`](references/api.md) for signatures and common traps.
It was checked against build123d `0.14.0`.

For more detail, search these converted build123d docs for the name you need
instead of reading them whole. Their code indentation was lost, and the
installed library wins if they disagree.

| File in `references/`                                                   | Covers                                    |
| :---------------------------------------------------------------------- | :---------------------------------------- |
| [`api_builders_and_common.md`](references/api_builders_and_common.md)   | Builders, selectors, enums, locations     |
| [`api_objects_1d_2d_3d.md`](references/api_objects_1d_2d_3d.md)         | 1D, 2D and 3D objects                     |
| [`api_topological_objects.md`](references/api_topological_objects.md)   | Shape classes, geometry types, operations |
| [`api_import_export_joints.md`](references/api_import_export_joints.md) | Import, export, joints                    |
| [`cheatsheet_and_faq.md`](references/cheatsheet_and_faq.md)             | Best practices, design tips, FAQ          |

For anything still unclear, inspect the installed library rather than guessing.
Replace `<python>` with the interpreter chosen above:

```bash
<python> -c "import inspect, build123d as b; print(inspect.signature(b.Box.__init__)); print(b.Box.__doc__)"
```

Primitives are classes, so inspect `__init__`. Operations such as `extrude` are
functions, so inspect them directly.
