"""Write a build result to STL, STEP or 3MF."""

from __future__ import annotations

import copy
import io
import math
import re
import zipfile
from collections.abc import Sequence
from pathlib import Path
from typing import Any

from slidercad._shapes import _apply_location, _shape_location, unique_name
from slidercad.layouts import LayoutSpec, layout_filename_stem

from . import coercion, errors, tessellate

ALLOWED_EXPORT_FORMATS = {"stl", "step", "stp", "3mf"}
_EXPORT_EXTENSIONS = tuple(f".{fmt}" for fmt in ("step", "stp", "stl", "3mf"))
_VALID_STEM_RE = re.compile(r"^[a-z0-9](?:[a-z0-9._-]*[a-z0-9])?$")
EXPORT_QUALITY_PRESETS: dict[str, tuple[float, float]] = {
    "draft": (0.02, 0.3),
    "standard": (0.001, 0.1),
    "fine": (0.0005, 0.05),
}


def validate_filename_stem(raw: Any) -> str | None:
    """Return an error sentence if `raw` is not a lowercase snake_case export stem, else None."""
    if not isinstance(raw, str) or not raw.strip():
        return "export_filename() must return a non-empty string"
    if raw != raw.strip():
        return f"export_filename() returned leading/trailing whitespace: {raw!r}"
    if raw != raw.lower():
        return f"export_filename() must be lowercase: {raw!r}"
    if any(ch.isspace() for ch in raw) or "/" in raw or "\\" in raw:
        return f"export_filename() must be a filename stem without spaces or slashes: {raw!r}"
    if raw.lower().endswith(_EXPORT_EXTENSIONS):
        return f"export_filename() must not include a file extension: {raw!r}"
    if ".." in raw or not _VALID_STEM_RE.fullmatch(raw):
        return f"export_filename() must be a lowercase snake_case stem: {raw!r}"
    return None


def sanitize_filename_stem(raw: str, fallback: str) -> str:
    """Sanitize a candidate filename stem to safe lowercase snake_case without extension."""
    stem = Path(str(raw).strip()).name
    for ext in _EXPORT_EXTENSIONS:
        if stem.lower().endswith(ext):
            stem = stem[: -len(ext)]
            break
    stem = stem.strip().lower()
    stem = re.sub(r"[^a-z0-9._-]+", "_", stem)
    stem = re.sub(r"_+", "_", stem).strip("._-")
    return stem or fallback


def resolve_export_deflection(
    quality: str = "standard",
    linear_deflection: Any = None,
    angular_deflection: Any = None,
) -> tuple[float, float]:
    """Validate and resolve export tessellation deflections from preset or custom values."""
    q = str(quality or "standard").strip().lower()
    if q in EXPORT_QUALITY_PRESETS:
        return EXPORT_QUALITY_PRESETS[q]
    if q == "custom":
        if isinstance(linear_deflection, bool) or isinstance(angular_deflection, bool):
            raise errors.HttpError(400, "custom export deflection values must be numeric")
        try:
            lin = float(linear_deflection)
            ang = float(angular_deflection)
        except (TypeError, ValueError):
            raise errors.HttpError(
                400, "custom export quality requires numeric linear_deflection and angular_deflection"
            )
        if not (math.isfinite(lin) and math.isfinite(ang)):
            raise errors.HttpError(400, "custom export deflection values must be finite")
        if not (1e-5 <= lin <= 10.0) or not (1e-3 <= ang <= 3.15):
            raise errors.HttpError(400, "custom export deflection values out of allowed range")
        return lin, ang
    raise errors.HttpError(400, f"Unsupported export quality: {quality}")


def export_shape_to_file(
    result: Any,
    fmt: str,
    out_path: Path,
    linear_deflection: float = 0.001,
    angular_deflection: float = 0.1,
) -> None:
    """Export build123d shape or dict/list of shapes to .step, .stl, or .3mf."""
    import build123d as b3d

    fmt_lower = str(fmt or "").strip().lower().lstrip(".")
    if fmt_lower not in ALLOWED_EXPORT_FORMATS:
        raise errors.HttpError(400, f"Unsupported export format: {fmt}")

    named_parts = tessellate.collect_named_parts(result, "model")
    if not named_parts:
        raise ValueError("No geometry to export.")

    direct_shape = None
    if not isinstance(result, (dict, list, tuple)):
        candidate = result.shape if isinstance(result, tessellate.CapturedShape) else result
        candidate = tessellate.unwrap_shape(candidate)
        if candidate is not None and hasattr(candidate, "wrapped"):
            direct_shape = candidate

    if direct_shape is not None:
        export_obj = direct_shape
    elif len(named_parts) == 1:
        export_obj = named_parts[0][1]
    else:
        children = []
        for name, shp, _, _, _ in named_parts:
            # A shape has one parent, so putting the model's own in this Compound would take it out of the model's.
            shp = copy.copy(shp)
            try:
                shp.label = name
            except Exception:
                pass
            children.append(shp)
        export_obj = b3d.Compound(children=children)

    if fmt_lower in ("step", "stp"):
        b3d.export_step(export_obj, str(out_path))
    elif fmt_lower == "stl":
        b3d.export_stl(
            export_obj,
            str(out_path),
            tolerance=linear_deflection,
            angular_tolerance=angular_deflection,
        )
    elif fmt_lower == "3mf":
        loc = _shape_location(export_obj)
        children = getattr(export_obj, "children", None)
        if children and loc is not None:
            # build123d 0.12 writes a Compound's children without the Compound's own move, so move each instead.
            export_obj = b3d.Compound(children=[_apply_location(child, loc) for child in children])
        mesher = b3d.Mesher()
        mesher.add_shape(
            export_obj,
            linear_deflection=linear_deflection,
            angular_deflection=angular_deflection,
        )
        mesher.write(str(out_path))


def layout_stem(base_stem: str, layouts: Sequence[LayoutSpec], layout: LayoutSpec | None) -> str:
    """`layout_filename_stem`, safe to use as a file name."""
    return sanitize_filename_stem(layout_filename_stem(base_stem, layouts, layout), base_stem)


def select_items(items: Sequence[tuple[str, Any]], parts: Sequence[str] | None) -> list[tuple[str, Any]]:
    """Those of `items` that `parts` names, in the model's order, or all of them for None."""
    if parts is None:
        return list(items)
    if not isinstance(parts, (list, tuple)) or not parts or not all(isinstance(name, str) for name in parts):
        raise errors.HttpError(400, "parts must be a list of one or more part names")
    names = [name for name, _ in items]
    if unknown := [name for name in dict.fromkeys(parts) if name not in names]:
        raise errors.HttpError(400, f"No part named {', '.join(map(repr, unknown))} (available: {', '.join(names)})")
    return [(name, shape) for name, shape in items if name in parts]


def part_filenames(stem: str, items: Sequence[tuple[str, Any]], fmt: str) -> dict[str, str]:
    """The file each part goes in when each gets its own, by part name.

    `items` are all the parts there are, so that a part's file is called the same whichever are exported.
    """
    taken: set[str] = set()
    slugs = {name: unique_name(sanitize_filename_stem(name, "part"), taken) for name, _ in items}
    return {name: f"{stem}_{slug}.{fmt}" for name, slug in slugs.items()}


def zip_files(paths: Sequence[Path]) -> bytes:
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w", zipfile.ZIP_DEFLATED) as archive:
        for path in paths:
            archive.write(path, path.name)
    return buffer.getvalue()


def filename_stem(
    meta: dict[str, Any],
    module: Any,
    params_cls: type | None,
    params_dict: dict[str, Any],
    params_obj: Any = None,
) -> str:
    """The export file name (without extension) for a build.

    A model may define export_filename(params) to name its exports after its parameters;
    otherwise, or if that hook fails or returns nothing, the model file's own name is used.
    """
    fallback = sanitize_filename_stem(Path(meta["path"]).stem, "model")
    hook = getattr(module, "export_filename", None)
    if not callable(hook):
        return fallback
    try:
        if params_obj is None and params_cls is not None:
            params_obj = coercion.instantiate_dataclass(params_cls, params_dict)
        if params_obj is not None:
            raw = hook(params_obj)
        else:
            raw = hook(params_dict)
        if isinstance(raw, str) and raw.strip():
            return sanitize_filename_stem(raw, fallback)
    except Exception:
        pass
    return fallback
