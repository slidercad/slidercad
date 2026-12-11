# slidercad_worker

SliderCAD's Python worker: one long-lived Python process that discovers models,
runs them with build123d, and sends meshes and exports back to the Go app. Go
starts it with `python -m slidercad_worker --port 0` from a private folder
holding this package and the bundled `slidercad` SDK, waits for `READY <port>`
on stdout, then talks to it over loopback HTTP with a per-launch bearer token.

The package uses the standard library only; build123d and ocp_tessellate are
imported in the background once it is up (`cad_warmup`). Its name is
deliberately unique: user model libraries share the worker's `sys.path`, so a
generic name like `worker` would shadow a library's own module of that name.

## How a request flows

```
Go ──HTTP──▶ http_api ──▶ WorkerState (state.py) ──▶ the module that owns the job
```

`http_api` checks the caller and validates the body, then calls one
`WorkerState` method. `WorkerState` holds the shared state (libraries,
discovered models, imported modules, caches) and a lock, because every model
runs in this one interpreter; it hands the actual work to the modules below.

## Modules

| Module               | What it owns                                                                                                                                                    |
| -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `__main__`           | Command line, startup, the `READY` handshake.                                                                                                                   |
| `http_api`           | Loopback HTTP server: host and token checks, body limits, routing.                                                                                              |
| `state`              | `WorkerState` (one method per route, the lock, render supersession) and `RenderCache`.                                                                          |
| `errors`             | `HttpError`, an exception carrying an HTTP status back to Go.                                                                                                   |
| `cad_warmup`         | Importing build123d / OCP in the background, and what was found.                                                                                                |
| `library_isolation`  | `Libraries`: the configured libraries, their `library.json`, and keeping each library's imports apart (`sys.path`, module snapshots, cross-library namespaces). |
| `discovery`          | Finding models by parsing source, never importing it; the per-file parse cache.                                                                                 |
| `model_loader`       | Importing a model file and calling its entrypoint; capturing `show()` from plain scripts.                                                                       |
| `import_diagnostics` | Rewriting `ImportError`s into messages that say what to fix.                                                                                                    |
| `schema`             | Turning a Params dataclass (or a function signature) into the UI's parameter schema.                                                                            |
| `coercion`           | Turning the UI's JSON values back into the types a model declares.                                                                                              |
| `presets`            | Where a model's `presets.json` lives; reading a component preset. Go owns presets otherwise.                                                                    |
| `base_preset`        | The `@base_preset` label for a model's own defaults: reading it, and planning edits to it.                                                                      |
| `update_defaults`    | "Save as defaults": rewriting default literals in a model's source.                                                                                             |
| `rename`             | Renaming a model's display name, file or folder.                                                                                                                |
| `source_edit`        | Shared machinery for source edits: `SourceFile`, `apply_spans`, literal formatting, atomic writes.                                                              |
| `tessellate`         | Turning build results into the mesh payload the viewer draws.                                                                                                   |
| `export`             | Writing STL / STEP / 3MF, quality presets, export file names.                                                                                                   |

## Where to look when…

| Symptom                                                             | Start in                                                                          |
| ------------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| A model is missing from the Explorer, or listed with the wrong tier | `discovery` (`iter_model_files`, `inspect_script_ast`)                            |
| An Explorer row flickers while a file is being edited               | `discovery.read_model_file` (last-good-parse fallback)                            |
| `ModuleNotFoundError` / `ImportError` from a model                  | `import_diagnostics`, then `library_isolation`                                    |
| One library picks up another library's `utils` or `components`      | `library_isolation.Libraries.activate`                                            |
| `import other_library.x` fails across libraries                     | `library_isolation.Libraries.resolve_namespaces` and the library's `library.json` |
| A slider has the wrong range, type or label                         | `schema`                                                                          |
| A value from the UI reaches the model as the wrong type             | `coercion`                                                                        |
| A plain script shows nothing, or the wrong shape                    | `model_loader.extract_script_geometry`                                            |
| A render is slow to update, or appears stale                        | `state.WorkerState.render` (supersession, `RenderCache`)                          |
| Mesh looks wrong, or colours and names are off                      | `tessellate`                                                                      |
| Export fails, or the file name is wrong                             | `export` (`filename_stem` for names)                                              |
| "Save as defaults" refuses a field, or writes the wrong thing       | `update_defaults` (one `_plan_*` function per kind of field)                      |
| The Base preset's name or description won't save                    | `base_preset`                                                                     |
| Rename refused or left files behind                                 | `rename.apply`                                                                    |
| An edit to a model file broke its formatting or encoding            | `source_edit.SourceFile` / `apply_spans`                                          |
| The worker never reports ready, or Go cannot reach it               | `__main__`, `http_api`, then `internal/worker` on the Go side                     |

## Conventions

- Modules call each other through the module (`from . import tessellate`, then
  `tessellate.tessellate_result(...)`), so a test patches one stable place. A
  name used by another module has no leading underscore.
- `http_api`, `__main__` and the tests import `WorkerState` by name instead,
  because their local variable is called `state`.
- Nothing here writes to stdout except the `READY` line: Go reads stdout for it,
  and logs go to stderr.

## Tests

`slidercad_worker/tests/` runs with `pytest` and does not need build123d; the
one test that needs real CAD skips without it. From the repository root:

```bash
pytest -v python/tests slidercad_worker/tests tools
```

Go embeds `slidercad_worker/*.py` (see `embed.go`), so this README and the tests
are not shipped.
