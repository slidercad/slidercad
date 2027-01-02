# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Structured parameter helpers for build123d dataclass models.

Produces standard ``dataclasses.Field.metadata`` consumed by SliderCAD
(``label``, ``description``, ``unit``, ``min``, ``max``, ``step``, ``when``,
``callout``, ``component_preset``) with zero external dependencies.
"""

from __future__ import annotations

import enum
import inspect
import json
import sys
from collections.abc import Callable, Iterable, Mapping, Sequence
from dataclasses import MISSING, field, fields, is_dataclass, replace
from pathlib import Path
from typing import Any, Literal, TypeVar, cast, get_args, get_origin, overload

from ._typing import create_params_class, has_default, public_fields, safe_get_type_hints, unwrap_optional
from .bindings import binding_field
from .callout import CalloutInput, check_callout
from .dynamic import check_function, is_dynamic
from .when import check_when_shape

T = TypeVar("T")


def is_spec(cls: type) -> bool:
    """Whether ``cls`` is the ``*Params`` dataclass of a module that declares ``__role__ = "spec"``."""
    module = sys.modules.get(getattr(cls, "__module__", ""))
    return getattr(module, "__role__", None) == "spec" and is_dataclass(cls) and cls.__name__.endswith("Params")


def _name(cls: Any) -> str:
    """What errors call a class or factory."""
    return getattr(cls, "__name__", repr(cls))


_DISALLOWED_SPEC_GROUP_KEYS = (
    "component_preset",
    "auto_preset",
    "group_params",
    "bind",
    "compatible",
    "hidden_fields",
)


def validate_spec_class(cls: type, *, _seen: frozenset[type] = frozenset()) -> None:
    """Raise ValueError if a spec or any group inside it breaks the spec field rules.

    A spec has no Base defaults, so every field either omits its default (required) or uses
    ``None`` with an optional annotation (``T | None``). Non-``None`` defaults and nested
    component/spec links are rejected.
    """
    if cls in _seen or not is_dataclass(cls):
        return
    seen = _seen | {cls}
    hints = safe_get_type_hints(cls)
    for f in public_fields(cls):
        unwrapped, is_nullable = unwrap_optional(hints.get(f.name, f.type))
        if f.default_factory is not MISSING or (f.default is not MISSING and f.default is not None):
            raise ValueError(
                f"{cls.__name__}.{f.name}: a spec has no Base defaults, so fields may only omit a default or default to None"
            )
        if f.default is None and not is_nullable:
            raise ValueError(f"{cls.__name__}.{f.name}: default None requires an optional type (e.g. T | None)")
        if isinstance(unwrapped, type) and is_dataclass(unwrapped):
            for key in _DISALLOWED_SPEC_GROUP_KEYS:
                if key in f.metadata:
                    raise ValueError(
                        f"{cls.__name__}.{f.name}: groups inside a spec cannot use {key} or link to another component/spec"
                    )
            if is_spec(unwrapped):
                raise ValueError(f"{cls.__name__}.{f.name}: a spec cannot nest another spec ({unwrapped.__name__})")
            validate_spec_class(unwrapped, _seen=seen)


def _check_limit(limit: Any, keyword: str) -> Any:
    """A ``min=``/``max=`` value: kept as given, but a function must take the params object."""
    return check_function(limit, keyword, 1) if is_dynamic(limit) else limit


def _metadata(*, when: Any = None, callout: Any = None, **given: Any) -> dict[str, Any]:
    """A field's metadata: the keywords that were passed, without those left at None or a callout without text."""
    meta = {keyword: value for keyword, value in given.items() if value is not None}
    if when is not None:
        meta["when"] = check_when_shape(when)
    if (checked := check_callout(callout)) is not None:
        meta["callout"] = checked
    return meta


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
    callout: CalloutInput | None = None,
) -> Any:
    """Define a parametric dataclass field with structured UI metadata.

    ``min``, ``max`` and ``when`` take a fixed value or a function of the params object
    (``max=lambda p: p.width / 2``); SliderCAD calls the function, a script never does.

    ``callout`` is a short note always shown under the control: a string, a ``(severity, text)``
    tuple with severity ``"info"`` (what a plain string means), ``"warning"`` or ``"critical"``, or
    a function of the params object returning either, or ``None`` to show nothing.

    Leave out ``default`` for a spec's fields: a spec has no values of its own, so Python
    itself rejects a preset that does not set every field.
    """
    meta = _metadata(
        label=label,
        description=description,
        item_label=item_label,
        unit=unit,
        min=_check_limit(min, "min"),
        max=_check_limit(max, "max"),
        step=step,
        when=when,
        callout=callout,
    )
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
    callout: CalloutInput | None = None,
) -> list[T]:
    """Define a list-of-items parameter field with structured UI metadata.

    ``min`` and ``max`` bound each item and must be fixed values; ``when`` may be a function
    deciding whether the whole list is shown. ``callout`` is a note under the whole list, as in ``param``.
    """
    for keyword, limit in (("min", min), ("max", max)):
        if is_dynamic(limit):
            raise TypeError(
                f"param_list {keyword}= bounds each item, and a function is not supported there yet: use a fixed number"
            )
    meta = _metadata(
        label=label,
        description=description,
        item_label=item_label,
        unit=unit,
        min=min,
        max=max,
        step=step,
        when=when,
        callout=callout,
    )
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


def source_file(factory: Callable[[], Any]) -> Path | None:
    """The file that defines ``factory``, or None for code that is in no file."""
    try:
        src = inspect.getsourcefile(factory)
    except Exception:
        src = None
    return Path(src) if src else None


def _read_preset_entries(factory: Callable[[], Any]) -> dict[str, Any]:
    """The ``presets`` object of the presets.json beside ``factory``'s module, or {} when there is none."""
    src = source_file(factory)
    presets = _read_presets_doc(src).get("presets") if src else None
    return presets if isinstance(presets, dict) else {}


def read_base_links(cls: type) -> dict[str, Any]:
    """The variable links of Base in the presets.json beside ``cls``'s module, or {} when there are none.

    That file is about the class that the module's ``create`` takes. Its Base says nothing of the
    other classes there, which are groups inside that one.
    """
    create = getattr(sys.modules.get(cls.__module__), "create", None)
    src = source_file(cls)
    if src is None or (callable(create) and create_params_class(create, cls.__module__) is not cls):
        return {}
    base = _read_presets_doc(src).get("base")
    links = base.get("links") if isinstance(base, dict) else None
    return links if isinstance(links, dict) else {}


def set_params(cls: type, overrides: Mapping[str, Any], prefix: str = "") -> list[str]:
    """The dotted path of each field that ``group(params=overrides)`` sets, for a group of class ``cls``.

    Switching a group inside it on or off sets none of that group's fields.
    """
    hints = safe_get_type_hints(cls)
    out: list[str] = []
    for name, value in overrides.items():
        child, _ = unwrap_optional(hints.get(name))
        if not (isinstance(child, type) and is_dataclass(child)):
            out.append(prefix + name)
        elif isinstance(value, Mapping):
            out.extend(set_params(child, value, f"{prefix}{name}."))
    return out


def _missing_spec_fields(
    cls: type,
    params: Mapping[str, Any],
    *,
    spec_name: str,
    preset_key: str,
    prefix: str = "",
) -> list[str]:
    """Dotted paths of required fields missing (or null when non-nullable) in a spec preset."""
    hints = safe_get_type_hints(cls)
    missing: list[str] = []
    for f in public_fields(cls):
        unwrapped, is_nullable = unwrap_optional(hints.get(f.name, f.type))
        path = f"{prefix}.{f.name}" if prefix else f.name
        if f.name not in params:
            if not has_default(f):
                missing.append(path)
            continue
        val = params[f.name]
        if val is None:
            if not is_nullable:
                missing.append(path)
            continue
        if isinstance(unwrapped, type) and is_dataclass(unwrapped):
            if not isinstance(val, Mapping):
                raise ValueError(
                    f"Preset {preset_key!r} of spec {spec_name} sets group {path!r} to "
                    f"{type(val).__name__}, expected an object"
                )
            missing.extend(
                _missing_spec_fields(unwrapped, val, spec_name=spec_name, preset_key=preset_key, prefix=path)
            )
    return missing


def spec_preset_params(spec: Any, preset_key: str) -> dict[str, Any]:
    """The complete values of one library preset of a spec, or ValueError naming what is wrong.

    A spec's catalog lives entirely in its presets.json and every preset sets every required
    field (including inside any present group), so a key the file lacks, or a field a preset
    leaves out, is a mistake to report rather than something to fill in.
    """
    name = _name(spec)
    entries = _read_preset_entries(spec)
    if preset_key not in entries:
        known = ", ".join(entries) or "none"
        raise ValueError(f"{name} is a spec with no preset {preset_key!r} (its presets: {known})")
    entry = entries[preset_key]
    raw_params = entry.get("params") if isinstance(entry, dict) else None
    params = dict(raw_params) if isinstance(raw_params, dict) else {}
    missing = _missing_spec_fields(spec, params, spec_name=name, preset_key=preset_key)
    if missing:
        raise ValueError(f"Preset {preset_key!r} of spec {name} is missing field(s): {', '.join(missing)}")
    return params


def check_spec_presets(spec: Any) -> None:
    """Raise ValueError unless the spec class is valid and its presets.json holds at least one complete preset."""
    validate_spec_class(spec)
    entries = _read_preset_entries(spec)
    if not entries:
        name = _name(spec)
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
                updates[f.name] = _apply_group_overrides(group_start(unwrapped, f.metadata), val)
        elif isinstance(cur, tuple) and isinstance(val, list):
            updates[f.name] = tuple(val)
        elif isinstance(cur, float) and isinstance(val, int) and not isinstance(val, bool):
            updates[f.name] = float(val)
        else:
            updates[f.name] = val

    return replace(instance, **updates) if updates else instance


def build_instance(cls: type[T], values: Mapping[str, Any]) -> T:
    """``cls`` built from complete values, such as one preset of a spec, turning JSON into the declared types."""
    hints = safe_get_type_hints(cls)
    kwargs = {
        f.name: _typed(values[f.name], hints.get(f.name, f.type)) for f in fields(cls) if f.init and f.name in values
    }
    return cls(**kwargs)


def _typed(value: Any, hint: Any) -> Any:
    """JSON gives ints for floats, lists for tuples, plain values for Enums and dicts for nested groups."""
    tp, _ = unwrap_optional(hint)
    if value is None:
        return None
    if isinstance(tp, type) and is_dataclass(tp):
        return build_instance(tp, value) if isinstance(value, Mapping) else value
    if isinstance(tp, type) and issubclass(tp, enum.Enum):
        return value if isinstance(value, tp) else tp(value)
    if get_origin(tp) is list and isinstance(value, list):
        (item,) = get_args(tp) or (Any,)
        return [_typed(v, item) for v in value]
    if tp is float and isinstance(value, int) and not isinstance(value, bool):
        return float(value)
    if (tp is tuple or get_origin(tp) is tuple) and isinstance(value, list):
        return tuple(value)
    return value


def _build_group_instance(
    factory: Callable[[], T],
    preset_key: str,
    overrides: dict[str, Any] | None,
) -> T:
    """``factory``'s preset ``preset_key`` (or its defaults), then the group's ``params=`` overrides."""
    from .class_presets import load_preset  # class_presets builds on this module

    instance = load_preset(factory, preset_key or "base")  # type: ignore[arg-type]
    return _apply_group_overrides(instance, overrides) if overrides else instance


def group_start(cls: type[T], metadata: Mapping[str, Any]) -> T | None:
    """What a group field of class ``cls`` starts from when it is on: its ``preset=``, then its ``params=``.

    None when there is nothing to build it from: an Auto spec, or a group inside a spec, whose fields
    have no defaults.
    """
    preset_key, overrides = str(metadata.get("component_preset") or ""), metadata.get("group_params")
    if not preset_key and not all(map(has_default, fields(cls))):
        return None
    return _build_group_instance(cls, preset_key, overrides) if preset_key or overrides else cls()


def _check_field_names(cls: Any, names: Iterable[str], where: str, *, prefix: str = "") -> None:
    """Raise ValueError for a name that is no field of ``cls``.

    ``where`` is the call to blame, and ``prefix`` the dotted path of ``cls`` inside it.
    """
    valid = {f.name for f in public_fields(cls)}
    if unknown := sorted(str(n) for n in names if n not in valid):
        raise ValueError(
            f"Unknown field(s) in {where}: {', '.join(prefix + n for n in unknown)} "
            f"(valid fields: {', '.join(sorted(valid)) or '(none)'})"
        )


def _check_overrides(
    factory: Callable[[], Any], overrides: Mapping[str, Any], *, cls: Any = None, prefix: str = ""
) -> None:
    """Raise for anything in ``group(params=...)`` that building the group would silently leave out.

    That is a name the class lacks, or a value for a nested group that is neither a dict nor None.
    A nested spec takes only None, which switches an optional one off: its values are edited in the
    spec. ``cls`` and ``prefix`` are the nested group being checked.
    """
    cls = cls or factory
    _check_field_names(cls, overrides, f"group({_name(factory)}, params=...)", prefix=prefix)
    hints = safe_get_type_hints(cls)
    for name, value in overrides.items():
        child, _ = unwrap_optional(hints.get(name))
        if value is None or not (isinstance(child, type) and is_dataclass(child)):
            continue
        path = prefix + name
        if is_spec(child):
            problem = (
                f"cannot set the values of spec {path!r} ({child.__name__}), which are edited only in the spec. "
                f"To use another of its presets"
                if isinstance(value, Mapping)
                else f"cannot choose the preset of spec {path!r} ({child.__name__})"
            )
            raise TypeError(
                f"group({_name(factory)}, params=...) {problem}: "
                f"declare a {child.__name__} field on your class and bind= this one to it, or name with preset= "
                f"a component preset whose component_presets picks it"
            )
        if isinstance(value, Mapping):
            _check_overrides(factory, value, cls=child, prefix=f"{path}.")
        else:
            raise TypeError(
                f"group({_name(factory)}, params=...): {path!r} is a group, so it takes a dict of its fields, "
                f"not {type(value).__name__}"
            )


def _check_bind(
    factory: Callable[[], Any], bind: Any, pins: dict[str, Any] | None, show: Sequence[str] | None
) -> dict[str, str]:
    """Validate ``group(bind=...)`` against the nested class, which is all that exists yet.

    Source paths are checked by ``slidercad.bindings.validate_bindings`` once the declaring
    class is complete.
    """
    cls_name = _name(factory)
    if not isinstance(bind, dict):
        raise TypeError(f'group({cls_name}) bind= must be a dict of {{"field": "source.path"}}, got {bind!r}')
    if not is_dataclass(factory):
        raise ValueError(f"group() 'bind' requires a dataclass factory, got {factory!r}")
    _check_field_names(factory, bind, f"group({cls_name}, bind=...)")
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


def _hidden_by(factory: Callable[[], Any], show: Sequence[str] | None, hide: Sequence[str] | None) -> set[str]:
    """The nested fields that ``show=`` (all but these) or ``hide=`` (just these) keeps out of the UI."""
    option, names = ("show", show) if show is not None else ("hide", hide)
    if names is None:
        return set()
    if not is_dataclass(factory):
        raise ValueError(f"group() 'show'/'hide' requires a dataclass factory, got {factory!r}")
    if isinstance(names, (str, bytes)):
        raise TypeError(
            f"group() '{option}' must be a tuple or list of field names, not a string "
            f"(did you mean {option}=({names!r},)?)"
        )
    listed = set(names)
    _check_field_names(factory, listed, f"group({_name(factory)}, ...)")
    return listed if option == "hide" else {f.name for f in public_fields(factory)} - listed


def _check_preset_key(factory: Callable[[], Any], preset: Any) -> str:
    """The key of the preset a group starts from, or "" for Base. ValueError when there is no such preset."""
    key = preset.strip() if isinstance(preset, str) else ""
    if is_spec(factory):
        if key == "base":
            raise ValueError(f"group({_name(factory)}, preset='base'): specs have no Base; name one of its presets")
        if not key:
            known = ", ".join(_read_preset_entries(factory)) or "none"
            raise ValueError(
                f"group({_name(factory)}) needs preset=<key>: a spec has no Base, so a model must name the preset "
                f"it was designed around (presets: {known})"
            )
        spec_preset_params(factory, key)
        return key
    if key in ("", "base"):
        return ""
    known = _read_preset_entries(factory)
    if key not in known:
        raise ValueError(f"group({_name(factory)}) has no preset {key!r} (its presets: {', '.join(known) or 'none'})")
    return key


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
    callout: CalloutInput | None = None,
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
    callout: CalloutInput | None = None,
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
    callout: CalloutInput | None = None,
    show: Sequence[str] | None = None,
    hide: Sequence[str] | None = None,
    bind: dict[str, str] | None = None,
    compatible: Callable[[T, Any], bool | str] | None = None,
) -> Any:
    """Define a nested parameter-group dataclass field with optional UI metadata.

    Pass ``enabled=False`` on a nullable group (``T | None``) to make the section
    optional and disabled by default (``None``). Optionally pass ``preset`` (a
    component preset key from the component's ``presets.json``) and/or ``params``
    (sparse per-model overrides) to customize a shared component's defaults; a section that
    is off by default starts from them when it is switched on. A group inside takes a dict of
    its own overrides, or ``None`` when it is optional. ``params`` cannot choose a spec's preset
    or set its values, and an unknown field name or a value of the wrong kind for a group is an error.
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

    ``callout`` is a short note always shown with the group, as in ``param``. A spec group takes one too.

    ``bind`` keeps a nested field equal to a value the parent already has, so a shared
    spec is chosen once: ``bind={"profile": "profile"}`` sets this group's ``profile`` to
    the declaring class's ``profile``. A source path is read from the class that declares
    this group (``"mount.style"`` reaches into a sibling group). Bound fields are hidden,
    cannot be pinned with ``params``, and take their value whenever the declaring class is
    built, in a script or in SliderCAD, and whenever a source or this group is assigned on it
    (see ``slidercad.bindings``).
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

    meta = _metadata(label=label, description=description, when=when, callout=callout)
    if compatible is not None:
        meta["compatible"] = check_function(compatible, "compatible", 2)
    hidden = _hidden_by(factory, show, hide)
    if show is not None or hide is not None or bound:
        meta["hidden_fields"] = tuple(sorted(hidden | set(bound)))
    if bound:
        meta["bind"] = bound

    preset_key = ""
    if is_dynamic(preset):  # Auto, which has no fixed preset to check or record
        if not is_spec(factory) or enabled:
            raise ValueError(
                f"group({_name(factory)}, preset=<function>) means Auto and needs an "
                f"optional spec: screw: Spec | None = group(Spec, preset=lambda p: ..., enabled=False)"
            )
        meta["auto_preset"] = check_function(preset, "preset", 1)
    else:
        preset_key = _check_preset_key(factory, preset)
    if preset_key:
        meta["component_preset"] = preset_key
    overrides = dict(params) if params else None
    if overrides:
        if is_dataclass(factory):
            _check_overrides(factory, overrides)
        meta["group_params"] = dict(overrides)

    if not enabled:
        built = field(default=None, metadata=meta)
    elif preset_key or overrides:
        built = field(default_factory=lambda: _build_group_instance(factory, preset_key, overrides), metadata=meta)
    elif is_dataclass(factory) and not all(map(has_default, fields(factory))):
        built = field(default=MISSING, metadata=meta)  # it cannot be built, so the field is required too
    else:
        built = field(default_factory=factory, metadata=meta)
    return binding_field(built) if bound else built
