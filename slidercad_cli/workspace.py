"""Library resolution, config loading, and target discovery for slidercad_cli."""

from __future__ import annotations

import contextlib
import json
import os
import sys
from collections.abc import Iterator, Mapping, Sequence
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, NamedTuple, TextIO

from slidercad._manifest import read_manifest
from slidercad._variables import VARIABLES_FILE, library_values
from slidercad.layouts import LayoutSpec
from slidercad.libraries import _slidercad_config_path
from slidercad.presets import LinkProblem, Model, Resolver, Variables, base_links, resolve_component_preset

from slidercad_worker import discovery, library_isolation, schema
from slidercad_worker import errors as worker_errors
from slidercad_worker.state import WorkerState

from . import picks as preset_picks
from . import presets, variables


class SetupError(Exception):
    """Configuration, invocation, or environment error mapped to CLI exit code 2."""


@contextlib.contextmanager
def model_output_to_stderr() -> Iterator[TextIO]:
    """Send what model code prints to stderr while it runs, so stdout holds only the command's own output.

    Yields the real stdout, for what the command itself has to say meanwhile.
    """
    stdout = sys.stdout
    with contextlib.redirect_stdout(sys.stderr):
        yield stdout


def _unique_library_id(base_slug: str, used_ids: set[str]) -> str:
    candidate = base_slug
    suffix = 2
    while candidate in used_ids:
        candidate = f"{base_slug}-{suffix}"
        suffix += 1
    used_ids.add(candidate)
    return candidate


def _normalize_library_entry(raw: Mapping[str, Any]) -> dict[str, Any] | None:
    raw_path = str(raw.get("path") or "").strip()
    if not raw_path:
        return None
    try:
        resolved = Path(raw_path).expanduser().resolve()
    except OSError:
        resolved = Path(raw_path).expanduser()
    lib_id = str(raw.get("id") or "").strip() or library_isolation.slugify_library_id(
        str(raw.get("name") or "").strip() or resolved.name
    )
    lib_name = str(raw.get("name") or "").strip() or resolved.name or lib_id
    return {
        "id": lib_id,
        "name": lib_name,
        "path": str(resolved),
        "read_only": bool(raw.get("read_only", False)),
    }


def _config_file(config_path: Path | None) -> Path:
    if config_path is not None:
        return config_path
    env_cfg = os.environ.get("SLIDERCAD_CONFIG_PATH", "").strip()
    return Path(env_cfg).expanduser() if env_cfg else _slidercad_config_path()


def _read_config(config_path: Path | None) -> dict[str, Any]:
    """SliderCAD's config.json, or {} when there is none that can be read."""
    try:
        config = json.loads(_config_file(config_path).read_text(encoding="utf-8-sig"))
    except (OSError, ValueError):
        return {}
    return config if isinstance(config, dict) else {}


def configured_export_dir() -> Path | None:
    """The export folder set in SliderCAD, read as the app reads it, or None when there is none."""
    raw = _read_config(None).get("export_dir")
    value = raw.strip() if isinstance(raw, str) else ""
    if not value:
        return None
    # Only the user's own `~`, as the app expands it: `~name` is a folder of that name.
    if value == "~" or value.startswith(("~/", "~\\")):
        return Path.home() / value[2:]
    return Path(value)


def load_configured_libraries(config_path: Path | None = None) -> list[dict[str, Any]]:
    """Read SliderCAD's configured libraries matching Go's `librarySpecs(cfg)`."""
    if config_path is None:
        env_libs = os.environ.get("SLIDERCAD_LIBRARIES_JSON", "").strip()
        if env_libs:
            try:
                parsed = json.loads(env_libs)
            except ValueError as exc:
                raise SetupError(f"Invalid SLIDERCAD_LIBRARIES_JSON: {exc}") from exc
            if not isinstance(parsed, list):
                raise SetupError("SLIDERCAD_LIBRARIES_JSON must be a JSON array")
            out: list[dict[str, Any]] = []
            for item in parsed:
                if isinstance(item, Mapping):
                    norm = _normalize_library_entry(item)
                    if norm is not None:
                        out.append(norm)
            return out

    out = []
    for item in _read_config(config_path).get("libraries") or []:
        if isinstance(item, Mapping):
            norm = _normalize_library_entry(item)
            if norm is not None:
                out.append(norm)
    return out


# Library roots this run took to be a file's own folder because nothing better was known. A
# CLI run builds one workspace, so build_workspace resets this and import_error_message reads it.
_guessed_roots: set[Path] = set()

# Packages that models import and no library holds, so that a missing one is not blamed on the library root.
_EXTERNAL_PACKAGES = frozenset(
    {
        "OCP",
        "PIL",
        "bd_warehouse",
        "build123d",
        "cadquery",
        "ezdxf",
        "matplotlib",
        "numpy",
        "ocp_tessellate",
        "scipy",
        "shapely",
        "slidercad",
        "svgpathtools",
        "trianglesolver",
        "trimesh",
    }
)


def _is_never_in_a_library(module: str) -> bool:
    """Whether `module` belongs to Python itself or to a package known to be installed separately."""
    top = module.partition(".")[0]
    return top in sys.stdlib_module_names or top in sys.builtin_module_names or top in _EXTERNAL_PACKAGES


def import_error_message(exc: BaseException, lib_root: Path) -> str:
    """One line for a model that failed to import, naming --library when its root was a guess.

    A guessed root is the file's own folder, so `from components...` style imports of folders
    beside it fail; the worker's own hint cannot know the root was guessed.
    """
    message = f"{type(exc).__name__}: {exc}"
    if (
        isinstance(exc, ModuleNotFoundError)
        and lib_root in _guessed_roots
        and not _is_never_in_a_library(exc.name or "")
    ):
        message += (
            f" (no library SliderCAD knows holds this file and no library.json was found above it, so"
            f" {lib_root.name or lib_root} was taken as the library root; pass --library DIR to name the"
            f" library folder)"
        )
    return message


def find_ad_hoc_library_root(target: Path) -> Path:
    """Root for a target outside every configured library: nearest ancestor with library.json, else target/parent."""
    start = target if target.is_dir() else target.parent
    for candidate in (start, *start.parents):
        if (candidate / "library.json").is_file():
            return candidate
    return start


def _entry_for_dir(root: Path, used_ids: set[str]) -> dict[str, Any]:
    manifest, _ = read_manifest(root)
    base_slug = library_isolation.slugify_library_id(manifest["id"] or root.name)
    lib_id = _unique_library_id(base_slug, used_ids)
    return {
        "id": lib_id,
        "name": root.name or lib_id,
        "path": str(root),
        "read_only": False,
    }


def build_workspace(
    targets: Sequence[str | Path],
    extra_libraries: Sequence[str | Path] = (),
    *,
    config_path: Path | None = None,
) -> tuple[WorkerState, list[Path]]:
    """Build a configured `WorkerState` and resolved target paths for CLI commands."""
    _guessed_roots.clear()
    resolved_extras: list[Path] = []
    for raw_lib in extra_libraries:
        p = Path(raw_lib).expanduser()
        if not p.exists() or not p.is_dir():
            raise SetupError(f"Library folder not found: {raw_lib}")
        resolved_extras.append(p.resolve())

    resolved_targets: list[Path] = []
    for raw_target in targets:
        p = Path(raw_target).expanduser()
        if not p.exists():
            raise SetupError(f"Path not found: {raw_target}")
        resolved_targets.append(p.resolve())

    libraries: list[dict[str, Any]] = []
    seen_roots: set[Path] = set()
    used_ids: set[str] = set()

    for entry in load_configured_libraries(config_path):
        root = Path(entry["path"])
        if root in seen_roots:
            continue
        seen_roots.add(root)
        lib_id = _unique_library_id(entry["id"], used_ids)
        libraries.append({**entry, "id": lib_id})
    in_app = {str(lib["id"]): lib for lib in libraries}

    for extra_root in resolved_extras:
        if extra_root in seen_roots:
            continue
        seen_roots.add(extra_root)
        libraries.append(_entry_for_dir(extra_root, used_ids))

    known_roots = [Path(lib["path"]) for lib in libraries]
    for target in resolved_targets:
        if library_isolation.path_is_within(target, known_roots):
            continue
        ad_hoc_root = find_ad_hoc_library_root(target)
        names_a_model = target.is_file() or own_model_file(target).is_file()
        if names_a_model and not (ad_hoc_root / "library.json").is_file():
            _guessed_roots.add(ad_hoc_root)
        if ad_hoc_root not in seen_roots:
            seen_roots.add(ad_hoc_root)
            known_roots.append(ad_hoc_root)
            libraries.append(_entry_for_dir(ad_hoc_root, used_ids))

    # Every command builds from scratch: what it says must not depend on what it built before.
    state = WorkerState(libraries, reuse=False)
    cfg_file = _config_file(config_path)
    saves_to_library = _read_config(config_path).get("preset_save_scope") == "library"
    for lib in state.libraries:
        configured = in_app.get(lib["id"])
        # Only a library in SliderCAD has user presets: their file is named after its ID there.
        lib["user_presets_root"] = cfg_file.parent / "presets" if configured else None
        lib["user_variables_file"] = cfg_file.parent / VARIABLES_FILE
        # Where the app's own save window would put a new preset.
        to_user = configured is not None and (configured["read_only"] or not saves_to_library)
        lib["new_presets"] = "user" if to_user else "library"
    return state, resolved_targets


def _variables(state: WorkerState, library_id: str, *, with_user: bool) -> Variables:
    """What links stand for, as seen from `library_id`: with the user's variables, or only what libraries ship."""
    libraries = state.libraries.by_id

    def library(key: str) -> Mapping[str, variables.Number]:
        return library_values(Path(libraries[key]["root"])) if key in libraries else {}

    shipped = variables.ByLibrary(library)
    if not with_user:
        return Variables(library_id, effective=shipped, library=shipped)

    def effective(key: str) -> Mapping[str, variables.Number]:
        if key not in libraries:
            return {}
        # Only a library in SliderCAD has variables of the user's: they are kept under its ID there.
        own_id = key if libraries[key]["user_presets_root"] is not None else None
        return {**shipped[key], **variables.user_values(libraries[key]["user_variables_file"], own_id)}

    return Variables(library_id, effective=variables.ByLibrary(effective), library=shipped)


def user_presets_file(state: WorkerState, meta: Mapping[str, Any]) -> Path | None:
    """The file of the user's own presets for a model, or None when its library is not in SliderCAD."""
    root = state.libraries.by_id[meta["library_id"]]["user_presets_root"]
    return presets.user_file(root, str(meta["id"])) if root is not None else None


class ModelPresets(NamedTuple):
    listing: list[dict[str, Any]]  # as presets.listing gives it
    opens_on: str
    tags: list[str]  # the model's own
    user_verifications: dict[str, dict[str, str]]  # what the user says of a preset with changes of theirs, by key


def model_presets(state: WorkerState, meta: Mapping[str, Any], *, with_user: bool = True) -> ModelPresets:
    """A model's presets, with the user's or as the library ships them. Raises ValueError for an unusable file."""
    library = presets.load(Path(str(meta["presets_path"])))
    user_path = user_presets_file(state, meta) if with_user else None
    user = presets.load(user_path) if user_path is not None else {}
    listing = presets.listing(library, user, is_spec=meta.get("role") == "spec")
    return ModelPresets(
        listing,
        presets.opening_key(listing, presets.preferred_key(library, user)),
        presets.normalize_tags(
            [*presets.normalize_tags(library.get("tags")), *presets.normalize_tags(user.get("tags"))]
        ),
        presets.verifications(user),
    )


def _iter_helper_files(target_dir: Path, lib_root: Path) -> list[Path]:
    """Find `__role__ = "helper"` Python files under `target_dir`, matching discovery's skip rules."""
    return [
        p
        for p in discovery.iter_model_files(target_dir, library_root=lib_root)
        if discovery.read_declared_role(p) == discovery.HELPER_ROLE
    ]


def find_owning_library(state: WorkerState, path: Path) -> dict[str, Any] | None:
    best: dict[str, Any] | None = None
    best_depth = -1
    for lib in state.libraries:
        root = Path(lib["root"])
        if library_isolation.path_is_within(path, [root]) and len(root.parts) > best_depth:
            best = lib
            best_depth = len(root.parts)
    return best


def _non_model_entry(
    kind: str,
    path: Path,
    lib_root: Path,
    lib_id: str,
) -> dict[str, Any]:
    rel = path.relative_to(lib_root).as_posix() if library_isolation.path_is_within(path, [lib_root]) else path.name
    return {
        "kind": kind,
        "path": path,
        "rel_path": rel,
        "library_id": lib_id,
        "lib_root": lib_root,
    }


def resolve_targets(state: WorkerState, targets: Sequence[Path]) -> list[dict[str, Any]]:
    """Expand CLI target paths into ordered model/helper entries (each with `kind`, `path`, `meta?`)."""
    models_by_path: dict[Path, dict[str, Any]] = {}
    ordered_models: list[dict[str, Any]] = []
    for meta in state.models.values():
        resolved = Path(meta["path"]).resolve()
        models_by_path.setdefault(resolved, meta)
        ordered_models.append(meta)

    entries: list[dict[str, Any]] = []
    seen_paths: set[Path] = set()

    for target in targets:
        if target.is_dir():
            lib = find_owning_library(state, target)
            lib_root = Path(lib["root"]) if lib is not None else target
            lib_id = str(lib["id"]) if lib is not None else ""
            for meta in ordered_models:
                p = Path(meta["path"]).resolve()
                if p not in seen_paths and library_isolation.path_is_within(p, [target]):
                    seen_paths.add(p)
                    entries.append({"kind": "model", "path": p, "meta": meta, "lib_root": lib_root})
            for helper_path in _iter_helper_files(target, lib_root):
                resolved_helper = helper_path.resolve()
                if resolved_helper not in seen_paths and resolved_helper not in models_by_path:
                    seen_paths.add(resolved_helper)
                    entries.append(_non_model_entry("helper", resolved_helper, lib_root, lib_id))
            continue

        if target in seen_paths:
            continue
        seen_paths.add(target)
        lib = find_owning_library(state, target)
        lib_root = Path(lib["root"]) if lib is not None else target.parent
        lib_id = str(lib["id"]) if lib is not None else ""
        meta = models_by_path.get(target)
        if meta is not None:
            entries.append({"kind": "model", "path": target, "meta": meta, "lib_root": lib_root})
        elif target.suffix == ".py" and discovery.read_declared_role(target) == discovery.HELPER_ROLE:
            entries.append(_non_model_entry("helper", target, lib_root, lib_id))
        else:
            entries.append(_non_model_entry("unknown", target, lib_root, lib_id))

    return entries


def collect_component_bundles(
    state: WorkerState,
    fields: Sequence[Mapping[str, Any]],
    components: dict[str, dict[str, Any]] | None = None,
    *,
    with_user: bool = True,
) -> dict[str, dict[str, Any]]:
    """Build the `components` bundle mapping expected by `slidercad.presets` for every linked group."""
    bundles = components if components is not None else {}
    for _, node in schema.iter_component_links(fields):
        comp_id = str(node["component_id"])
        if comp_id in bundles:
            continue
        # Reserve slot first to break any recursive self-reference.
        bundle: dict[str, Any] = {"defaults": {}, "fields": [], "presets": [], "role": ""}
        bundles[comp_id] = bundle
        comp_schema = state.get_schema(comp_id)
        comp_meta = comp_schema.get("model") or {}
        try:
            listing = model_presets(state, comp_meta, with_user=with_user).listing
        except ValueError as exc:
            raise ValueError(f"{comp_id}: {exc}") from exc
        bundle["library_id"] = str(comp_meta.get("library_id") or "")
        bundle["defaults"] = comp_schema.get("defaults") or {}
        bundle["fields"] = comp_schema.get("fields") or []
        bundle["role"] = str(comp_meta.get("role") or "")
        # Of Base, only the links of the library are in every model that builds the component in.
        links = base_links(listing)
        bundle["presets"] = [{"key": presets.BASE, "source": "base", "links": links}] if links else []
        bundle["presets"] += [preset for preset in listing if preset["key"] != presets.BASE]
        collect_component_bundles(state, bundle["fields"], bundles, with_user=with_user)
    return bundles


def named_presets(bundle: Mapping[str, Any]) -> list[str]:
    """The keys of the presets in a component's bundle, without Base."""
    return [str(preset["key"]) for preset in bundle["presets"] if preset["key"] != presets.BASE]


def spec_candidates(
    fields: Sequence[Mapping[str, Any]], bundles: Mapping[str, Mapping[str, Any]]
) -> dict[str, dict[str, dict[str, Any]]]:
    """Every preset of each spec group that filters them or has an Auto, as the app offers them."""
    return {
        group_path: {
            key: resolve_component_preset(node["component_id"], key, bundles)
            for key in named_presets(bundles[node["component_id"]])
        }
        for group_path, node in schema.iter_component_links(fields)
        if node.get("component_role") == "spec" and {"compatible", "preset"} & set(node.get("dynamic") or ())
    }


def display_path(py_path: Path, lib_root: Path | None = None) -> str:
    """Format a file path cleanly relative to cwd or its library root when possible."""
    resolved = py_path.resolve()
    try:
        return resolved.relative_to(Path.cwd().resolve()).as_posix()
    except ValueError:
        pass
    if lib_root is not None:
        try:
            return resolved.relative_to(lib_root.resolve()).as_posix()
        except ValueError:
            pass
    return resolved.as_posix()


class Failure(NamedTuple):
    """An exception from a model's code, as the commands report it."""

    message: str
    lines: list[str]  # `at <file>:<line> in <function>: <code>`, innermost first
    trace: list[dict[str, Any]]  # the same, as `errors.library_frames` gives it


def failure(state: WorkerState, exc: BaseException, lib_root: Path, message: str = "") -> Failure:
    """What went wrong (`message`, else as a build error reads) and where in the libraries it was raised."""
    if isinstance(exc, worker_errors.LayoutError):
        exc = exc.original
    trace = worker_errors.library_frames(exc, library_roots(state))
    return Failure(message or _format_build_error(exc), trace_lines(trace, lib_root), trace)


def library_roots(state: WorkerState) -> list[Path]:
    return [Path(lib["root"]) for lib in state.libraries]


def trace_lines(trace: Sequence[Mapping[str, Any]], lib_root: Path) -> list[str]:
    """Where an error was raised, as `Failure.lines` has it. Files in `lib_root` are named from there."""
    lines = []
    for index, frame in enumerate(trace):
        where = f"{'from' if index else 'at'} {display_path(Path(frame['file']), lib_root)}:{frame['line']}"
        if frame["function"]:
            where += f" in {frame['function']}"
        lines.append(f"{where}: {frame['code']}")
    return lines


def resolve_failure(state: WorkerState, exc: Exception, lib_root: Path) -> Failure:
    """`failure` for a model whose presets could not be resolved.

    A refusal of SliderCAD's own, such as an unknown preset, reads as it is. Anything raised by the
    model's code, as when it fails to import, is named for its type.
    """
    found = failure(state, exc, lib_root, import_error_message(exc, lib_root))
    if not found.trace and isinstance(exc, (ValueError, TypeError, worker_errors.HttpError)):
        return found._replace(message=str(exc))
    return found


def case_label(key: str, note: str = "", layout: LayoutSpec | None = None) -> str:
    """What messages about one build start with: its preset, what `--with` changed, and its export layout."""
    return f"[{key}{note}{f' / {layout.key}' if layout else ''}] "


def print_failure(found: Failure, label: str = "") -> None:
    print(f"error: {label}{found.message}", file=sys.stderr)
    for line in found.lines:
        print(f"  {line}", file=sys.stderr)


def _format_build_error(exc: BaseException) -> str:
    """Format a build or export exception, leading with any plain-words OCCT summary."""
    try:
        sentence = worker_errors.describe_build_error(exc)
        if isinstance(sentence, str) and sentence.strip():
            return f"{sentence.strip()} ({type(exc).__name__}: {exc})"
    except Exception:
        pass
    return f"{type(exc).__name__}: {exc}"


def own_model_file(folder: Path) -> Path:
    """The file that a model's own folder stands for."""
    return folder / f"{folder.name}.py"


def resolve_single_model(state: WorkerState, target: Path) -> tuple[dict[str, Any], Path]:
    """Resolve a model's file or folder into `(meta, lib_root)`, raising SetupError otherwise."""
    if target.is_dir():
        if not own_model_file(target).is_file():
            raise SetupError(f"Expected a model, got a folder of them: {target}")
        target = own_model_file(target)
    entries = resolve_targets(state, [target])
    if not entries:
        raise SetupError(f"Model file not found: {target}")
    entry = entries[0]
    if entry.get("kind") != "model" or "meta" not in entry:
        if entry.get("kind") == "helper":
            raise SetupError(f"Helper modules cannot be built or exported: {target}")
        raise SetupError(f"Not a SliderCAD model file: {target}")
    return entry["meta"], entry["lib_root"]


class Engine(NamedTuple):
    """`slidercad.presets` set up for one model: everything that its presets are resolved from."""

    resolver: Resolver
    model: Model
    base_links: Mapping[str, str]  # those of the library

    @property
    def fields(self) -> Sequence[Mapping[str, Any]]:
        return self.model.fields

    @property
    def components(self) -> Mapping[str, Mapping[str, Any]]:
        return self.resolver.components

    def case(self, preset: Mapping[str, Any]) -> Case:
        """The values that `preset`, one of `presets.listing`, gives the model."""
        given = self.resolver.resolve(self.model, preset)
        return Case(
            preset["key"],
            preset["key"],
            preset,
            self,
            given.values,
            picks=preset_picks.all_picks(self.fields, self.components, preset),
            links={**given.links, **given.hidden_links},
            overridden=dict(given.overridden),
            problems=given.problems,
        )


@dataclass(eq=False)
class Case:
    """One preset of a model, with every value it gives. `evaluate.apply_settings` changes these."""

    key: str
    label: str  # what messages call it: the key, and anything that `--with` changed
    preset: Mapping[str, Any]
    engine: Engine
    params: dict[str, Any]
    picks: dict[str, str] = field(default_factory=dict)  # the preset each component or spec group is on, by its path
    links: dict[str, str] = field(default_factory=dict)  # the variable of each linked field, by path
    overridden: dict[str, str] = field(default_factory=dict)  # those of a library that the user's own replace
    problems: list[LinkProblem] = field(default_factory=list)

    @property
    def origin(self) -> str:
        return presets.origin(self.preset, has_overrides=bool(self.overridden))

    def library_value(self, path: str) -> Any:
        """What the library's own variable would give the field at `path`, which is one of `overridden`."""
        shipped = self.engine.resolver.variables
        library_id, name = variables.split_link(self.overridden[path], shipped.library_id)
        return shipped.library[library_id][name]

    def variable_overrides(self) -> list[dict[str, Any]]:
        """Each linked field where the user's variable gives another value than the library's, for `--json`."""
        return [
            {
                "path": path,
                "variable": link,
                "value": value_at(self.params, path),
                "library_value": self.library_value(path),
            }
            for path, link in sorted(self.overridden.items())
        ]


def value_at(values: Any, path: str) -> Any:
    """The value at a dotted `path`, or None when there is none."""
    for name in path.split("."):
        values = values.get(name) if isinstance(values, Mapping) else None
    return values


def set_value(values: dict[str, Any], path: str, value: Any) -> None:
    """Put `value` at a dotted `path`, in groups that are all there."""
    *groups, name = path.split(".")
    for group in groups:
        values = values[group]
    values[name] = value


def nested(path: str, value: Any) -> dict[str, Any]:
    """`params` that set only `path`."""
    for name in reversed(path.split(".")):
        value = {name: value}
    return value


def require_geometry(meta: Mapping[str, Any]) -> None:
    """Raise ValueError for a file that cannot be read, or a spec, which builds nothing."""
    if meta.get("parse_error"):
        raise ValueError(str(meta["parse_error"]))
    if meta.get("role") == "spec":
        raise ValueError("A spec holds values only and has no 3D geometry.")


def engine(
    state: WorkerState,
    meta: Mapping[str, Any],
    listing: Sequence[Mapping[str, Any]],
    *,
    with_user: bool = True,
) -> Engine:
    """The engine for a model with the presets `listing`, as the app has it, or as its library ships it.

    Raises ValueError when a file that it takes cannot be used, and whatever a component's code raises.
    """
    schema_payload = state.get_schema(str(meta["id"]))
    fields = schema_payload.get("fields") or []
    components = collect_component_bundles(state, fields, with_user=with_user)
    resolver = Resolver(components, _variables(state, str(meta["library_id"]), with_user=with_user))
    links = base_links(listing)
    return Engine(resolver, resolver.model(schema_payload.get("defaults") or {}, fields, links), links)


def resolve_model_cases(
    state: WorkerState, meta: Mapping[str, Any], *, preset_key: str | None = None, all_presets: bool = False
) -> list[Case]:
    """The values of a preset of the model (Base without a key), or of all of them, as the app opens them."""
    require_geometry(meta)
    if meta.get("parametric") is False:
        if preset_key is not None and preset_key != presets.BASE:
            raise ValueError("Plain scripts do not have presets.")
        resolver = Resolver({})
        return [Engine(resolver, resolver.model({}, ()), {}).case({"key": presets.BASE, "source": "base"})]

    listing = chosen = model_presets(state, meta).listing
    if not all_presets:
        wanted = preset_key or presets.BASE
        chosen = [preset for preset in listing if preset["key"] == wanted]
        if not chosen:
            raise ValueError(f"Unknown preset {wanted!r} (available: {', '.join(p['key'] for p in listing)})")

    of_model = engine(state, meta, listing)
    cases = [of_model.case(preset) for preset in chosen]
    for case in cases:
        if case.problems:
            raise ValueError("; ".join(case.problems))
    return cases


def model_tier(meta: Mapping[str, Any]) -> str:
    """Return 'tier3', 'tier2', 'tier1', or 'unknown' from discovery metadata."""
    parametric = meta.get("parametric")
    if parametric is False:
        return "tier1"
    if parametric is True:
        if meta.get("params_class"):
            return "tier3"
        if meta.get("entrypoint"):
            return "tier2"
    return "unknown"
