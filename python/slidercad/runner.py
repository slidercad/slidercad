# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Standalone script runner and export helpers for build123d models.

Provides a shared ``__main__`` entrypoint helper so model scripts stay concise
and side-effect-free on import while still allowing quick standalone execution
and STL/STEP/3MF exports into the library's ``exports/`` folder.
"""

from __future__ import annotations

import argparse
import copy
import inspect
import sys
import types
from collections.abc import Callable, Iterable, Sequence
from dataclasses import is_dataclass
from pathlib import Path
from typing import Any, Literal, cast

from ._shapes import _apply_location, _bake_compound_locations, _compose_location, _shape_location, fields_as_dict
from ._typing import safe_get_type_hints, safe_signature
from .class_presets import load_preset
from .layouts import (
    ASSEMBLED,
    LayoutSpec,
    collect_items,
    discover_layouts,
    find_layout,
    first_layout_note,
    layout_filename_stem,
    run_layout,
)
from .libraries import _find_current_library_root, caller_frame
from .params import _read_presets_doc

ExportFormat = Literal["stl", "step", "3mf"]
EXPORT_FORMATS: tuple[ExportFormat, ...] = ("stl", "step", "3mf")

DEFAULT_REFERENCE_COLOR: tuple[float, float, float, float] = (0.55, 0.58, 0.64, 0.25)

_reference_capture_hook: Callable[..., None] | None = None


def _set_reference_capture(hook: Callable[..., None] | None) -> Callable[..., None] | None:
    """Install or restore a worker capture hook for show_reference(); returns previous hook."""
    global _reference_capture_hook
    prev = _reference_capture_hook
    _reference_capture_hook = hook
    return prev


def _normalize_export_formats(export: ExportFormat | Iterable[ExportFormat] | None) -> list[ExportFormat]:
    """Validate and deduplicate ``export`` into an ordered list of canonical format strings."""
    if export is None:
        return []
    if isinstance(export, str):
        raw_items: Iterable[Any] = (export,)
    elif isinstance(export, (bytes, bytearray)) or not isinstance(export, Iterable):
        raise TypeError(
            f"export must be a format string or iterable of format strings ({', '.join(EXPORT_FORMATS)}), "
            f"got {type(export).__name__}"
        )
    else:
        raw_items = export

    formats: list[ExportFormat] = []
    seen: set[str] = set()
    for item in raw_items:
        if not isinstance(item, str):
            raise TypeError(f"export format must be a string ({', '.join(EXPORT_FORMATS)}), got {type(item).__name__}")
        fmt = item.strip().lower()
        if fmt not in EXPORT_FORMATS:
            raise ValueError(f"Unknown export format {item!r}; valid formats: {', '.join(EXPORT_FORMATS)}")
        if fmt not in seen:
            seen.add(fmt)
            formats.append(cast(ExportFormat, fmt))
    return formats


def get_exports_dir(
    output_dir: str | Path | None = None,
    *,
    caller_file: str | Path | None = None,
) -> Path:
    """Resolve the output directory for standalone exports.

    Defaults to ``<library_root>/exports`` (walking up from the caller's script
    to ``library.json``, ``components/``, ``utils/``, or ``.git``; falling back
    to the current working directory). Relative paths are resolved relative to
    that library root so files never scatter across subdirectories.
    """
    if output_dir is not None:
        path = Path(output_dir)
        if path.is_absolute():
            return path
    else:
        path = None

    if caller_file is None:
        caller = caller_frame()
        caller_file = caller.f_code.co_filename if caller is not None else ""

    root = _find_current_library_root(caller_file) or Path.cwd()
    if path is None:
        return root / "exports"
    return root / path


def show_in_viewer(*args: Any, **kwargs: Any) -> None:
    """Display generated geometry in ocp_viewer (or ocp_vscode fallback)."""
    try:
        from ocp_viewer import set_defaults, show  # type: ignore[import-not-found]

        set_defaults(orbit_control=True)
    except ImportError:
        try:
            from ocp_vscode import set_defaults, show  # type: ignore[import-not-found]

            set_defaults(orbit_control=True)
        except ImportError:
            return
    show(*args, **kwargs)


def _flatten_viewer_items(*objs: Any) -> tuple[list[Any], list[str] | None, list[Any]]:
    """Flatten nested lists/tuples/dicts/NamedTuples/Compounds into (items, dict_names_or_none, item_colors)."""
    items: list[Any] = []
    labels: list[str] = []
    item_colors: list[Any] = []
    has_dict = False

    def _walk(val: Any, inherited_label: str = "", inherited_color: Any = None, parent_loc: Any = None) -> None:
        nonlocal has_dict
        if val is None:
            return
        val = fields_as_dict(val)
        if isinstance(val, dict):
            has_dict = True
            for k, v in val.items():
                _walk(v, str(k), inherited_color, parent_loc)
            return
        if isinstance(val, (list, tuple)):
            for sub in val:
                _walk(sub, inherited_label, inherited_color, parent_loc)
            return
        val_color = getattr(val, "color", None)
        eff_color = val_color if val_color is not None else inherited_color
        children = getattr(val, "children", None)
        if isinstance(children, (list, tuple)) and len(children) > 0:
            # Children are placed relative to their Compound, which keeps its own move to itself.
            loc = _compose_location(parent_loc, _shape_location(val))
            for child in children:
                _walk(child, inherited_label, eff_color, loc)
            return
        items.append(_apply_location(val, parent_loc))
        labels.append(inherited_label or getattr(val, "label", "") or "")
        item_colors.append(eff_color)

    for obj in objs:
        _walk(obj)
    return items, (labels if has_dict else None), item_colors


def show_reference(*objs: Any, names: Any = None, colors: Any = None, **kwargs: Any) -> None:
    """Display context/reference geometry in translucent grey (or capture it inside SliderCAD)."""
    if _reference_capture_hook is not None:
        _reference_capture_hook(*objs, names=names, colors=colors, **kwargs)
        return
    flat, auto_names, item_colors = _flatten_viewer_items(*objs)
    if not flat:
        return
    if names is None and auto_names is not None:
        names = auto_names
    if colors is None:
        colors = [c if c is not None else DEFAULT_REFERENCE_COLOR for c in item_colors]
    show_in_viewer(*flat, names=names, colors=colors, **kwargs)


def _export_shape(part: Any, name: str) -> Any:
    """The one shape to write to a file: several parts go into a Compound, each under its own name."""
    if not isinstance(part, (dict, list, tuple)):
        return part
    items = collect_items(part, name)
    if not items:
        raise ValueError("No geometry to export.")
    if len(items) == 1:
        return items[0][1]

    from build123d import Compound  # type: ignore[import-not-found]

    children = []
    for label, shape in items:
        # A shape has one parent, so the same one twice, or one already in a Compound, has to be copied.
        child = copy.copy(shape)
        child.label = label
        children.append(child)
    return Compound(children=children)


def run_model(
    part: Any,
    stem: str,
    *,
    preview: Any = None,
    export: ExportFormat | Iterable[ExportFormat] | None = None,
    output_dir: str | Path | None = None,
    show: bool = True,
    caller_file: str | Path | None = None,
) -> list[Path]:
    """Export requested formats to ``<library_root>/exports/`` and preview in viewer."""
    formats = _normalize_export_formats(export)

    if caller_file is None:
        caller = caller_frame()
        caller_file = caller.f_code.co_filename if caller is not None else ""

    exported: list[Path] = []

    if formats:
        exports_path = get_exports_dir(output_dir, caller_file=caller_file)
        exports_path.mkdir(parents=True, exist_ok=True)
        to_export = _export_shape(part, stem)

        for fmt in formats:
            if fmt == "stl":
                from build123d import export_stl  # type: ignore[import-not-found]

                stl_file = exports_path / f"{stem}.stl"
                export_stl(to_export, str(stl_file))
                exported.append(stl_file)
                print(f"Exported STL:  {stl_file}")
            elif fmt == "step":
                from build123d import export_step  # type: ignore[import-not-found]

                step_file = exports_path / f"{stem}.step"
                export_step(to_export, str(step_file))
                exported.append(step_file)
                print(f"Exported STEP: {step_file}")
            elif fmt == "3mf":
                from build123d import Mesher  # type: ignore[import-not-found]

                threemf_file = exports_path / f"{stem}.3mf"
                mesher = Mesher()
                mesher.add_shape(_bake_compound_locations(to_export))
                mesher.write(str(threemf_file))
                exported.append(threemf_file)
                print(f"Exported 3MF:  {threemf_file}")

    if show:
        if preview is not None:
            if _reference_capture_hook is not None:
                show_in_viewer(part)
                show_reference(preview)
            else:
                preview_objs, preview_names, preview_colors = _flatten_viewer_items(preview)
                if not preview_objs:
                    show_in_viewer(part)
                else:
                    all_colors = [
                        getattr(part, "color", None),
                        *(c if c is not None else DEFAULT_REFERENCE_COLOR for c in preview_colors),
                    ]
                    if preview_names is not None:
                        part_label = getattr(part, "label", None) or stem
                        show_in_viewer(
                            part,
                            *preview_objs,
                            names=[part_label, *preview_names],
                            colors=all_colors,
                        )
                    else:
                        show_in_viewer(part, *preview_objs, colors=all_colors)
        else:
            show_in_viewer(part)

    return exported


def _params_class(create_fn: Callable[..., Any], module_name: Any) -> type | None:
    """The dataclass of the model's own module that ``create``'s first positional parameter is annotated with."""
    positional = (inspect.Parameter.POSITIONAL_ONLY, inspect.Parameter.POSITIONAL_OR_KEYWORD)
    first = next(iter(safe_signature(create_fn).parameters.values()), None)
    if first is None or first.kind not in positional:
        return None
    annotation = safe_get_type_hints(create_fn).get(first.name)
    if isinstance(annotation, type) and is_dataclass(annotation) and annotation.__module__ == module_name:
        return annotation
    return None


def _print_presets(caller_file: Path) -> None:
    """Print available presets (including ``base``) for ``--list-presets``."""
    doc = _read_presets_doc(caller_file)
    preferred = str(doc.get("preferred") or "base")
    base_entry = doc.get("base")
    base_label = base_entry.get("label") if isinstance(base_entry, dict) else None
    base_suffix = f" - {base_label}" if isinstance(base_label, str) and base_label.strip() else ""
    base_pref = " (preferred)" if preferred == "base" else ""
    print(f"base{base_suffix}{base_pref}")

    presets = doc.get("presets")
    if isinstance(presets, dict):
        for key, entry in presets.items():
            label = entry.get("label") if isinstance(entry, dict) else None
            suffix = f" - {label}" if isinstance(label, str) and label.strip() else ""
            pref = " (preferred)" if preferred == key else ""
            print(f"{key}{suffix}{pref}")


def _print_layouts(layouts: Sequence[LayoutSpec]) -> None:
    """Print the export layouts, after the assembled parts, for ``--list-layouts``."""
    if not layouts:
        print("No export layouts (the model has no function marked @export_layout).")
        return
    print(f"{ASSEMBLED} - Assembled")
    for layout in layouts:
        placed = "" if layout.arrange else " (no auto-arrange)"
        about = f": {layout.description}" if layout.description else ""
        print(f"{layout.key} - {layout.label}{placed}{about}")


def main(argv: Sequence[str] | None = None, *, module: types.ModuleType | None = None) -> list[Path]:
    """Standard ``if __name__ == "__main__":`` CLI runner for parametric SliderCAD models."""
    if module is not None:
        ns = vars(module)
        caller_file_raw = getattr(module, "__file__", None)
    else:
        caller = caller_frame()
        ns = caller.f_globals if caller is not None else {}
        caller_file_raw = ns.get("__file__")

    if not caller_file_raw:
        raise RuntimeError("slidercad.main() requires a module with __file__")

    caller_file = Path(caller_file_raw)
    stem = caller_file.stem

    if ns.get("__role__") == "spec":
        raise ValueError(f"{caller_file.name} is a spec (values only) and has no geometry to build.")

    create_fn = ns.get("create")
    if create_fn is None:
        raise AttributeError(f"{caller_file.name} defines no create() entrypoint.")
    if not callable(create_fn):
        raise TypeError(f"{caller_file.name}: create is not callable.")

    params_cls = _params_class(create_fn, ns.get("__name__"))
    export_filename_fn = ns.get("export_filename")
    reference_fn = ns.get("reference")
    # One it only imported belongs to a component and takes that component's params.
    if getattr(reference_fn, "__module__", None) != ns.get("__name__"):
        reference_fn = None

    parser = argparse.ArgumentParser(prog=caller_file.name)
    parser.add_argument(
        "-p",
        "--preset",
        default=None,
        help="Preset key from presets.json, or 'base' for class defaults.",
    )
    parser.add_argument(
        "--list-presets",
        action="store_true",
        help="List available presets and exit.",
    )
    parser.add_argument(
        "-e",
        "--export",
        action="append",
        default=[],
        metavar="FMT",
        help=f"Export format(s): {', '.join(EXPORT_FORMATS)} (repeat or comma-separate).",
    )
    parser.add_argument(
        "--layout",
        default=None,
        metavar="KEY",
        help=f"Export layout to show and export, or {ASSEMBLED!r} (default: the first one with --export).",
    )
    parser.add_argument(
        "--list-layouts",
        action="store_true",
        help="List the model's export layouts and exit.",
    )
    parser.add_argument(
        "-o",
        "--out",
        "--output-dir",
        dest="output_dir",
        default=None,
        help="Export output directory (defaults to <library_root>/exports).",
    )
    parser.add_argument(
        "--no-show",
        action="store_true",
        help="Skip displaying geometry in ocp_viewer / ocp_vscode.",
    )
    parser.add_argument(
        "--no-preview",
        action="store_true",
        help="Skip the reference() context geometry even when showing.",
    )

    args = parser.parse_args(list(argv) if argv is not None else None)

    raw_formats = [piece for raw in args.export for piece in raw.split(",")]
    try:
        formats = _normalize_export_formats(raw_formats)
    except ValueError as exc:
        parser.error(str(exc))

    if args.list_presets:
        if params_cls is None:
            print("No presets (model defines no Params dataclass).")
            return []
        _print_presets(caller_file)
        return []

    try:
        layouts = discover_layouts(ns, has_params=params_cls is not None)
        layout = find_layout(layouts, args.layout or ASSEMBLED)
    except ValueError as exc:
        parser.error(str(exc))
    if args.list_layouts:
        _print_layouts(layouts)
        return []
    if args.layout is None and formats and layouts:
        layout = layouts[0]
        print(first_layout_note(layout), file=sys.stderr)

    if params_cls is not None:
        if args.preset is not None:
            try:
                params = load_preset(params_cls, args.preset)
            except ValueError as exc:
                parser.error(str(exc))
        else:
            params = params_cls()
        part = create_fn(params)
    else:
        if args.preset is not None:
            parser.error(f"{caller_file.name} has no Params dataclass and does not support --preset")
        params = None
        part = create_fn()

    if part is None:
        print(f"{caller_file.name}: create() returned None (no geometry).")
        return []

    if callable(export_filename_fn):
        out_stem = export_filename_fn(params) if params_cls is not None else export_filename_fn()
    elif args.preset and args.preset.strip() != "base":
        out_stem = f"{stem}_{args.preset.strip()}"
    else:
        out_stem = stem
    out_stem = layout_filename_stem(out_stem, layouts, layout)

    if layout is not None:
        part = run_layout(layout, part, params, stem)

    preview = None
    # Reference geometry is what the parts go on, which is where they are only when assembled.
    if layout is None and not args.no_show and not args.no_preview and callable(reference_fn):
        preview = reference_fn(params) if params_cls is not None else reference_fn()

    return run_model(
        part,
        out_stem,
        preview=preview,
        export=formats,
        output_dir=args.output_dir,
        show=not args.no_show,
        caller_file=caller_file,
    )
