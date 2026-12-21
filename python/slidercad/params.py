# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Structured parameter helpers for build123d dataclass models.

Produces standard ``dataclasses.Field.metadata`` consumed by SliderCAD
(``label``, ``description``, ``unit``, ``min``, ``max``, ``step``, ``when``,
``component_preset``) with zero external dependencies.
"""

from __future__ import annotations

import inspect
import json
import sys
from collections.abc import Callable, Sequence
from dataclasses import MISSING, Field, field, fields, is_dataclass, replace
from pathlib import Path
from typing import Any, Literal, TypeVar, cast, get_origin, overload

from ._typing import safe_get_type_hints, unwrap_optional
from .bindings import binding_field
from .dynamic import check_function, is_dynamic
from .when import check_when_shape

T = TypeVar("T")


def is_spec(cls: type) -> bool:
    """Whether ``cls`` is defined in a module that declares ``__role__ = "spec"``."""
    module = sys.modules.get(getattr(cls, "__module__", ""))
    return getattr(module, "__role__", None) == "spec"


def required_fields(cls: type) -> list[Field[Any]]:
    """The dataclass fields of ``cls`` that have no default, which only a spec may have."""
    return [f for f in fields(cls) if f.default is MISSING and f.default_factory is MISSING]


def _check_limit(limit: Any, keyword: str) -> Any:
    """A ``min=``/``max=`` value: kept as given, but a function must take the params object."""
    return check_function(limit, keyword, 1) if is_dynamic(limit) else limit


def param(
    default: Any = MISSING,
    *,
    label: str | None = None,
    description: str | None = None,
    item_label: str | None = None,
    unit: str | None = None,
    min: float | Callable[[Any], float] | None = None,
    max: float | Callable[[Any], float] | None = None,
    step: float | None = None,
    when: dict[str, Any] | Callable[[Any], Any] | None = None,
) -> Any:
    """Define a parametric dataclass field with structured UI metadata.

    ``min``, ``max`` and ``when`` take a fixed value or a function of the params object
    (``max=lambda p: p.width / 2``); SliderCAD calls the function, a script never does.

    Leave out ``default`` for a spec's fields: a spec has no values of its own, so Python
    itself rejects a preset that does not set every field.
    """
    meta: dict[str, Any] = {}
    if label is not None:
        meta["label"] = label
    if description is not None:
        meta["description"] = description
    if item_label is not None:
        meta["item_label"] = item_label
    if unit is not None:
        meta["unit"] = unit
    if min is not None:
        meta["min"] = _check_limit(min, "min")
    if max is not None:
        meta["max"] = _check_limit(max, "max")
    if step is not None:
        meta["step"] = step
    if when is not None:
        meta["when"] = check_when_shape(when)
    return field(default=default, metadata=meta)


def param_list(
    factory: Callable[[], list[T]],
    *,
    label: str | None = None,
    description: str | None = None,
    item_label: str | None = None,
    unit: str | None = None,
    min: float | None = None,
    max: float | None = None,
    step: float | None = None,
    when: dict[str, Any] | Callable[[Any], Any] | None = None,
) -> list[T]:
    """Define a list-of-items parameter field with structured UI metadata.

    ``min`` and ``max`` bound each item and must be fixed values; ``when`` may be a function
    deciding whether the whole list is shown.
    """
    meta: dict[str, Any] = {}
    if label is not None:
        meta["label"] = label
    if description is not None:
        meta["description"] = description
    if item_label is not None:
        meta["item_label"] = item_label
    if unit is not None:
        meta["unit"] = unit
    for keyword, limit in (("min", min), ("max", max)):
        if is_dynamic(limit):
            raise TypeError(
                f"param_list {keyword}= bounds each item, and a function is not supported there yet: use a fixed number"
            )
    if min is not None:
        meta["min"] = min
    if max is not None:
        meta["max"] = max
    if step is not None:
        meta["step"] = step
    if when is not None:
        meta["when"] = check_when_shape(when)
    return cast(list[T], field(default_factory=factory, metadata=meta))


def _read_presets_doc(src_path: Path) -> dict[str, Any]:
    """Read the parsed presets.json (or <stem>.presets.json) beside ``src_path``, or {} when missing/invalid."""
    resolved = src_path.resolve()
    parent = resolved.parent
    presets_path = parent / "presets.json" if parent.name == resolved.stem else parent / f"{resolved.stem}.presets.json"
    if not presets_path.is_file():
        return {}
    try:
        data = json.loads(presets_path.read_text(encoding="utf-8-sig"))
    except Exception:
        return {}
    return data if isinstance(data, dict) else {}


def _read_preset_entries(factory: Callable[[], Any]) -> dict[str, Any]:
    """The ``presets`` object of the presets.json beside ``factory``'s module, or {} when there is none."""
    try:
        src = inspect.getsourcefile(factory)
    except Exception:
        src = None
    if not src:
        return {}
    data = _read_presets_doc(Path(src))
    presets = data.get("presets")
    return presets if isinstance(presets, dict) else {}


def spec_preset_params(spec: Any, preset_key: str) -> dict[str, Any]:
    """The complete values of one library preset of a spec, or ValueError naming what is wrong.

    A spec's catalog lives entirely in its presets.json and every preset sets every field, so a
    key the file lacks, or a field a preset leaves out, is a mistake to report rather than
    something to fill in.
    """
    name = getattr(spec, "__name__", repr(spec))
    entries = _read_preset_entries(spec)
    if preset_key not in entries:
        known = ", ".join(entries) or "none"
        raise ValueError(f"{name} is a spec with no preset {preset_key!r} (its presets: {known})")
    entry = entries[preset_key]
    raw_params = entry.get("params") if isinstance(entry, dict) else None
    params = dict(raw_params) if isinstance(raw_params, dict) else {}
    missing = [f.name for f in required_fields(spec) if f.name not in params]
    if missing:
        raise ValueError(f"Preset {preset_key!r} of spec {name} is missing field(s): {', '.join(missing)}")
    return params


def check_spec_presets(spec: Any) -> None:
    """Raise ValueError unless the spec's presets.json holds at least one preset and every preset is complete."""
    entries = _read_preset_entries(spec)
    if not entries:
        name = getattr(spec, "__name__", repr(spec))
        raise ValueError(f"Spec {name} has no presets: add a presets.json with at least one complete preset")
    for key in entries:
        spec_preset_params(spec, key)


def _apply_group_overrides(instance: T, overrides: dict[str, Any]) -> T:
    """Return a copy of ``instance`` with sparse ``overrides`` applied recursively."""
    if not is_dataclass(instance) or not isinstance(overrides, dict) or not overrides:
        return instance
    hints = safe_get_type_hints(type(instance))

    updates: dict[str, Any] = {}
    for f in fields(instance):
        if f.name not in overrides:
            continue
        val = overrides[f.name]
        cur = getattr(instance, f.name)
        if is_dataclass(cur):
            if val is None:
                updates[f.name] = None
            elif isinstance(val, dict):
                updates[f.name] = _apply_group_overrides(cur, val)
        elif cur is None and isinstance(val, dict):
            unwrapped, _ = unwrap_optional(hints.get(f.name, f.type))
            if is_dataclass(unwrapped) and isinstance(unwrapped, type):
                updates[f.name] = _apply_group_overrides(unwrapped(), val)
        elif isinstance(cur, tuple) and isinstance(val, list):
            updates[f.name] = tuple(val)
        elif isinstance(cur, float) and isinstance(val, int) and not isinstance(val, bool):
            updates[f.name] = float(val)
        else:
            updates[f.name] = val

    return replace(instance, **updates) if updates else instance


def _coerce_to_hint(value: Any, hint: Any) -> Any:
    """JSON gives ints for floats and lists for tuples; turn them into what the field declares."""
    hint, _ = unwrap_optional(hint)
    if hint is float and isinstance(value, int) and not isinstance(value, bool):
        return float(value)
    if (hint is tuple or get_origin(hint) is tuple) and isinstance(value, list):
        return tuple(value)
    return value


def build_spec_instance(factory: Callable[[], T], params: dict[str, Any]) -> T:
    """A spec built from one preset's complete values: it has no defaults to start from."""
    hints = safe_get_type_hints(factory)
    names = {f.name for f in fields(factory)}  # type: ignore[arg-type]
    return factory(**{k: _coerce_to_hint(v, hints.get(k)) for k, v in params.items() if k in names})  # type: ignore[call-arg]


def _build_group_instance(
    factory: Callable[[], T],
    preset_key: str,
    overrides: dict[str, Any] | None,
) -> T:
    """``factory``'s preset ``preset_key`` (or its defaults), then the group's ``params=`` overrides."""
    from .class_presets import load_preset  # class_presets builds on this module

    instance = load_preset(factory, preset_key or "base")  # type: ignore[arg-type]
    return _apply_group_overrides(instance, overrides) if overrides else instance


def _check_bind(
    factory: Callable[[], Any], bind: Any, pins: dict[str, Any] | None, show: Sequence[str] | None
) -> dict[str, str]:
    """Validate ``group(bind=...)`` against the nested class, which is all that exists yet.

    Source paths are checked by ``slidercad.bindings.validate_bindings`` once the declaring
    class is complete.
    """
    cls_name = getattr(factory, "__name__", repr(factory))
    if not isinstance(bind, dict):
        raise TypeError(f'group({cls_name}) bind= must be a dict of {{"field": "source.path"}}, got {bind!r}')
    if not is_dataclass(factory):
        raise ValueError(f"group() 'bind' requires a dataclass factory, got {factory!r}")
    valid_names = {f.name for f in fields(factory) if not f.name.startswith("_")}
    unknown = sorted(set(bind) - valid_names)
    if unknown:
        valid_list = ", ".join(sorted(valid_names)) or "(none)"
        raise ValueError(
            f"Unknown field(s) in group({cls_name}, bind=...): {', '.join(unknown)} (valid fields: {valid_list})"
        )
    for target, source in bind.items():
        segments = source.split(".") if isinstance(source, str) else []
        if not segments or not all(seg.isidentifier() for seg in segments):
            raise ValueError(
                f"group({cls_name}, bind=...): source for {target!r} must be a dotted field path, got {source!r}"
            )
    pinned = sorted(set(bind) & set(pins or {}))
    if pinned:
        raise ValueError(f"group({cls_name}): {', '.join(pinned)} cannot be both bound and pinned with params=")
    shown = sorted(set(bind) & set(show or ()))
    if shown:
        raise ValueError(
            f"group({cls_name}): bound field(s) {', '.join(shown)} are always hidden; drop them from show="
        )
    return dict(bind)


@overload
def group(
    factory: Callable[[], T],
    *,
    enabled: Literal[True] = True,
    preset: str | Callable[[Any], str] | None = None,
    params: dict[str, Any] | None = None,
    label: str | None = None,
    description: str | None = None,
    when: dict[str, Any] | Callable[[Any], Any] | None = None,
    show: Sequence[str] | None = None,
    hide: Sequence[str] | None = None,
    bind: dict[str, str] | None = None,
    compatible: Callable[[T, Any], bool | str] | None = None,
) -> T: ...


@overload
def group(
    factory: Callable[[], T],
    *,
    enabled: Literal[False],
    preset: str | Callable[[Any], str] | None = None,
    params: dict[str, Any] | None = None,
    label: str | None = None,
    description: str | None = None,
    when: dict[str, Any] | Callable[[Any], Any] | None = None,
    show: Sequence[str] | None = None,
    hide: Sequence[str] | None = None,
    bind: dict[str, str] | None = None,
    compatible: Callable[[T, Any], bool | str] | None = None,
) -> T | None: ...


def group(
    factory: Callable[[], T],
    *,
    enabled: bool = True,
    preset: str | Callable[[Any], str] | None = None,
    params: dict[str, Any] | None = None,
    label: str | None = None,
    description: str | None = None,
    when: dict[str, Any] | Callable[[Any], Any] | None = None,
    show: Sequence[str] | None = None,
    hide: Sequence[str] | None = None,
    bind: dict[str, str] | None = None,
    compatible: Callable[[T, Any], bool | str] | None = None,
) -> Any:
    """Define a nested parameter-group dataclass field with optional UI metadata.

    Pass ``enabled=False`` on a nullable group (``T | None``) to make the section
    optional and disabled by default (``None``). Optionally pass ``preset`` (a
    component preset key from the component's ``presets.json``) and/or ``params``
    (sparse per-model overrides) to customize a shared component's defaults.
    Pass ``show`` (allow-list) or ``hide`` (deny-list) to scope which fields of
    the nested dataclass appear in the UI. A spec (``__role__ = "spec"``) has no Base,
    so ``preset`` is required for it and must name a preset in the spec's presets.json.
    Its values are edited only in the spec, so it takes no ``show``, ``hide``, ``params`` or ``bind``.

    ``compatible=lambda s, p: ...`` is for a spec only. SliderCAD calls it with each of the
    spec's presets as ``s`` and the params object as ``p``, and greys out the presets that do
    not fit: return ``False`` or a string that says why for those, and anything else (``True``,
    ``None``) for the rest. It never changes the selected preset or any value.

    ``preset=`` as a function means Auto, and needs an optional spec
    (``screw: Spec | None = group(Spec, preset=lambda p: "m5", enabled=False)``). ``None`` then
    means "let the model choose" rather than "off", and the function names the preset Auto
    stands for. It is only metadata: plain Python gets ``None`` and resolves it itself, ideally
    by calling the same function.

    ``bind`` keeps a nested field equal to a value the parent already has, so a shared
    spec is chosen once: ``bind={"profile": "profile"}`` sets this group's ``profile`` to
    the declaring class's ``profile``. A source path is read from the class that declares
    this group (``"mount.style"`` reaches into a sibling group). Bound fields are hidden,
    cannot be pinned with ``params``, and take their value whenever the declaring class is
    built, in a script or in SliderCAD (see ``slidercad.bindings``).
    """
    if show is not None and hide is not None:
        raise ValueError("group() accepts either 'show' or 'hide', not both")
    if is_spec(factory) and any(option is not None for option in (show, hide, params, bind)):
        raise ValueError(
            f"group({getattr(factory, '__name__', repr(factory))}) cannot use show=, hide=, params= or bind=: a spec's "
            f"values are edited in the spec. Add a preset to it, or give the model a parameter of its own"
        )
    if compatible is not None and not is_spec(factory):
        raise ValueError(
            f"group({getattr(factory, '__name__', repr(factory))}) cannot use compatible=: it applies only to "
            f"a spec, where it greys out the presets that do not fit"
        )
    bound = _check_bind(factory, bind, params, show) if bind is not None else {}

    meta: dict[str, Any] = {}
    if label is not None:
        meta["label"] = label
    if description is not None:
        meta["description"] = description
    if when is not None:
        meta["when"] = check_when_shape(when)
    if compatible is not None:
        meta["compatible"] = check_function(compatible, "compatible", 2)

    if show is not None or hide is not None:
        if not is_dataclass(factory):
            raise ValueError(f"group() 'show'/'hide' requires a dataclass factory, got {factory!r}")
        raw_seq = show if show is not None else hide
        if isinstance(raw_seq, (str, bytes)):
            kw = "show" if show is not None else "hide"
            raise TypeError(
                f"group() '{kw}' must be a tuple or list of field names, not a string "
                f"(did you mean {kw}=({raw_seq!r},)?)"
            )
        raw_names = list(raw_seq)  # type: ignore[arg-type]
        valid_names = {f.name for f in fields(factory) if not f.name.startswith("_")}
        unknown = sorted(set(raw_names) - valid_names)
        if unknown:
            cls_name = getattr(factory, "__name__", repr(factory))
            valid_list = ", ".join(sorted(valid_names)) or "(none)"
            raise ValueError(
                f"Unknown field(s) in group({cls_name}, ...): {', '.join(unknown)} (valid fields: {valid_list})"
            )
        hidden_set = (valid_names - set(raw_names)) if show is not None else set(raw_names)
        meta["hidden_fields"] = tuple(sorted(hidden_set | set(bound)))
    elif bound:
        meta["hidden_fields"] = tuple(sorted(bound))
    if bound:
        meta["bind"] = bound

    auto_preset = preset if is_dynamic(preset) else None
    if auto_preset is not None:
        if not is_spec(factory) or enabled:
            raise ValueError(
                f"group({getattr(factory, '__name__', repr(factory))}, preset=<function>) means Auto and needs an "
                f"optional spec: screw: Spec | None = group(Spec, preset=lambda p: ..., enabled=False)"
            )
        meta["auto_preset"] = check_function(auto_preset, "preset", 1)
    clean_preset = preset.strip() if isinstance(preset, str) else ""
    if auto_preset is not None:
        pass  # Auto has no fixed preset to validate or record
    elif is_spec(factory):
        spec_name = getattr(factory, "__name__", repr(factory))
        if clean_preset == "base":
            raise ValueError(f"group({spec_name}, preset='base'): specs have no Base; name one of its presets")
        if not clean_preset:
            known = ", ".join(_read_preset_entries(factory)) or "none"
            raise ValueError(
                f"group({spec_name}) needs preset=<key>: a spec has no Base, so a model must name the preset "
                f"it was designed around (presets: {known})"
            )
        spec_preset_params(factory, clean_preset)
    elif clean_preset == "base":
        clean_preset = ""
    elif clean_preset:
        known = _read_preset_entries(factory)
        if clean_preset not in known:
            name = getattr(factory, "__name__", repr(factory))
            raise ValueError(
                f"group({name}) has no preset {clean_preset!r} (its presets: {', '.join(known) or 'none'})"
            )
    if clean_preset:
        meta["component_preset"] = clean_preset
    overrides = dict(params) if params else None
    if overrides:
        meta["group_params"] = dict(overrides)
    if not enabled:
        built = field(default=None, metadata=meta)
    elif not clean_preset and not overrides:
        built = field(default_factory=factory, metadata=meta)
    else:
        built = field(
            default_factory=lambda: _build_group_instance(factory, clean_preset, overrides),
            metadata=meta,
        )
    return binding_field(built) if bound else built
