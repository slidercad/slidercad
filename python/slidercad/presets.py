# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""What a preset means: the one implementation of preset layering, for SliderCAD and scripts.

Everything here is pure data in, data out, in the shape the worker's schema uses: ``values`` are
JSON-like dicts, ``fields`` are schema field dicts (``name``, ``path``, ``type``, ``children``,
and on a group ``component_id``, ``component_preset``, ``pinned_params``, ``set_params``,
``group_defaults`` and ``bind``), and ``components`` maps a component id to its bundle
(``library_id``, ``defaults``, ``fields``, ``presets``, each preset a dict with ``key``,
``params``, ``component_presets`` and ``links``). Nothing here reads a file or imports a model, so
SliderCAD can resolve presets without waiting for a CAD build, and a script (``load_preset``) runs
the same code on data built from its classes.

A preset resolves in layers:

1. the model's defaults, with the links of its library's Base (see below);
2. for each group the preset names a component preset for (``component_presets``), that
   component's defaults and preset, resolved the same way, then the values the model pins on
   the group's hidden fields (``group(params=...)``); a component preset named for a group
   inside that component goes on top;
3. the preset's own sparse ``params``, then its ``links``;
4. the user's changes to it (``user_layer``), when the app has them: its own
   ``component_presets``, sparse ``params`` and ``links``, measured against the preset below;
5. ``bind=`` values, outer groups first.

**Links.** A link puts a variable in place of a field's number. While the layers are applied a
``_Link`` stands where the number will, so whatever replaces a value replaces its link too: a
number, a group switched off, another component preset. Each link keeps the library it was made
in, and its name means that library's variable there, however many models are in between. Where
the variable is missing, or is no whole number for an int field, the field keeps the value below.

The ``links`` of a library's ``base`` entry are part of the model's defaults, so they are under
every preset of the model and never switch a group on. A model also has the links of the component
presets that its groups are on, except for a field it sets itself: one in ``set_params``, or one
whose default is neither the component's own number nor what the library's variable gives.

In what is resolved, a link is the variable's name, or ``<library id>/<name>`` when it is not of
the library of the model being shown.
"""

from __future__ import annotations

import copy
import math
from collections.abc import Collection, Container, Iterable, Iterator, Mapping, Sequence
from dataclasses import dataclass, replace
from dataclasses import field as dataclass_field
from typing import Any, NamedTuple, Self

from ._variables import is_finite_number

Values = dict[str, Any]
Fields = Sequence[Mapping[str, Any]]
Components = Mapping[str, Mapping[str, Any]]
Numbers = Mapping[str, Mapping[str, int | float]]  # the variables of each library, by its ID
Diagnostic = dict[str, Any]


@dataclass(frozen=True)
class Variables:
    """What links stand for, as seen from a model of the library ``library_id``.

    ``effective`` has the values in force, where the user's own win over a library's, and
    ``library`` only what each library itself says.
    """

    library_id: str = ""
    effective: Numbers = dataclass_field(default_factory=dict)
    library: Numbers = dataclass_field(default_factory=dict)

    def as_shipped(self) -> Variables:
        """The same without anything of the user's."""
        return replace(self, effective=self.library)


class LinkProblem(str):
    """What is wrong with a link, in words, with the ``path`` of its field and a ``code`` as ``validate_presets`` has."""

    code: str
    path: str

    def __new__(cls, code: str, path: str, message: str) -> Self:
        problem = super().__new__(cls, message)
        problem.code, problem.path = code, path
        return problem


class Resolved(NamedTuple):
    """The values that something gives, and which of them come from variables."""

    values: Values
    links: dict[str, str]  # by path, for the fields that the model shows
    hidden_links: dict[str, str]  # by path, for those of a component that the model hides
    overridden: dict[str, str]  # the links a library made whose value the user has changed
    problems: list[LinkProblem]


class PreparedSave(NamedTuple):
    """What saving the values on screen stores; see ``prepare_save``."""

    component_presets: dict[str, str]
    baseline: Values
    params: Values
    links: dict[str, str]
    user_links: dict[str, str]
    keep: list[str]


class LinkError(ValueError):
    """Links that cannot be saved, and why."""


@dataclass(frozen=True)
class _Link:
    """A field's variable, standing in place of its number while presets are layered."""

    name: str
    library_id: str
    kind: str  # "int" or "float"
    from_library: bool  # and not from the user's own presets or changes
    below: Any = None  # what the field has without this link: a value, or another link


class Model(NamedTuple):
    """A model or component to lay presets over, with the links that its defaults have.

    Each group in ``fields`` has a ``start``: its ``group_defaults`` with links, for when it is switched on.
    """

    defaults: Values
    fields: Fields
    linkable: dict[str, str]
    library_id: str


def _is_whole_number(value: float) -> bool:
    return float(value) == math.trunc(float(value))


def _as_kind(kind: str, value: float) -> int | float:
    return int(value) if kind == "int" else float(value)


def _in_library(numbers: Numbers, library_id: str) -> Mapping[str, int | float]:
    try:
        return numbers[library_id]  # not .get(): load_preset reads a library's file when it is asked for
    except KeyError:
        return {}


def _link_problem(path: str, kind: str, link: str, number: Any) -> LinkProblem | None:
    """Why the field at ``path`` cannot take the ``number`` of the variable ``link`` (None without one), if it cannot."""
    if number is None:
        return LinkProblem("unknown-variable", path, f"Field {path!r} links to unknown variable {link!r}")
    if not is_finite_number(number):
        return LinkProblem("invalid-link", path, f"Variable {link!r} linked to {path!r} must be a finite number")
    if kind == "int" and not _is_whole_number(number):
        message = f"Integer field {path!r} cannot link to non-integer variable {link!r} ({number})"
        return LinkProblem("non-integer-variable", path, message)
    return None


def linkable_field_types(fields: Fields, components: Components | None = None) -> dict[str, str]:
    """Dotted path -> ``"int"`` or ``"float"`` for every field that may link to a variable.

    Includes only visible, non-hidden, non-``bind=``-driven, non-spec, non-list scalar numeric fields.
    """
    comps = components or {}
    out: dict[str, str] = {}

    def walk(level: Fields, bound: Container[str]) -> None:
        for field in level:
            name = str(field["name"])
            if field.get("hidden") or name in bound:
                continue
            kind = field.get("type")
            if kind == "group":
                if _is_spec_group(field, comps):
                    continue
                walk(field.get("children") or (), field.get("bind") or ())
            elif kind in ("int", "float"):
                path = str(field.get("path") or name)
                out[path] = str(kind)

    walk(fields, ())
    return out


def base_links(presets: Iterable[Mapping[str, Any]] | None) -> Mapping[str, Any]:
    """The links of the ``base`` entry in a list of presets, which its library made."""
    base = next((preset for preset in presets or () if preset.get("key") == "base"), {})
    links = base.get("links")
    return links if isinstance(links, Mapping) else {}


def _stated_links(layer: Mapping[str, Any]) -> Iterator[tuple[str, str]]:
    """The path and variable of each link in a layer that names both."""
    links = layer.get("links")
    for path, name in links.items() if isinstance(links, Mapping) else ():
        if isinstance(name, str) and str(path).strip() and name.strip():
            yield str(path).strip(), name.strip()


def _link_mistakes(layer: Mapping[str, Any], model: Model, components: Components) -> Iterator[LinkProblem]:
    """What is wrong with the links that ``layer`` states, whatever the variables are."""

    def mistake(path: str, message: str) -> LinkProblem:
        return LinkProblem("invalid-link", path, message)

    links = layer.get("links")
    if links is None:
        return
    if not isinstance(links, Mapping):
        yield mistake("", "Preset 'links' must be an object")
        return
    params = layer.get("params") if isinstance(layer.get("params"), Mapping) else {}
    stated = dict(_stated_links(layer))
    for path in (str(path).strip() for path in links):
        if path and path not in stated:
            yield mistake(path, f"Link for {path!r} must name a variable")
    for path, name in stated.items():
        if "/" in name:
            yield mistake(path, f"Link for {path!r} must name a variable of the preset's own library, not {name!r}")
        if _has_param_path(params, path):
            message = f"Field {path!r} cannot have both a value in 'params' and a variable link in the same layer"
            yield mistake(path, message)
        if path not in model.linkable:
            yield mistake(path, _non_linkable_reason(model.fields, components, path))


def _non_linkable_reason(fields: Fields, components: Components, path: str) -> str:
    """Explain clearly why ``path`` cannot be linked to a variable."""
    segments = path.split(".")
    level = fields
    bound: Container[str] = ()
    for i, seg in enumerate(segments):
        field = next((f for f in level if str(f["name"]) == seg), None)
        if field is None:
            return f"Field {path!r} cannot be linked: unknown parameter"
        if field.get("hidden"):
            return f"Field {path!r} cannot be linked: hidden parameter"
        if seg in bound:
            return f"Field {path!r} cannot be linked: driven by bind="
        is_last = i == len(segments) - 1
        if field.get("type") == "group":
            if _is_spec_group(field, components):
                return f"Field {path!r} cannot be linked: spec fields cannot be linked"
            if is_last:
                return f"Field {path!r} cannot be linked: groups are not numeric fields"
            level = field.get("children") or ()
            bound = field.get("bind") or ()
            continue
        if not is_last:
            return f"Field {path!r} cannot be linked: unknown parameter"
        kind = str(field.get("type") or "")
        if kind == "list":
            return f"Field {path!r} cannot be linked: list fields are not scalar numeric fields"
        return f"Field {path!r} cannot be linked: type {kind!r} is not numeric"
    return f"Field {path!r} cannot be linked"


class Resolver:
    """Works out presets against one set of components and variables.

    ``components`` are the bundles of every component that the models given to it use.
    """

    def __init__(self, components: Components, variables: Variables | None = None) -> None:
        self.components = components
        self.variables = variables or Variables()
        self._component_models: dict[tuple[str, frozenset[str]], Model] = {}

    def model(self, defaults: Mapping[str, Any], fields: Fields, links: Mapping[str, Any] | None = None) -> Model:
        """The model being shown, for the other methods. ``links`` are those of its library's Base."""
        return self._model(defaults, fields, links or {}, self.variables.library_id, frozenset())

    def resolve(self, model: Model, preset: Mapping[str, Any] | None) -> Resolved:
        """What ``preset`` gives the model; ``None`` gives its defaults.

        Problems are those of the links in force, and of any that the preset itself states.
        """
        values = copy.deepcopy(model.defaults)
        mistakes: list[LinkProblem] = []
        if preset:
            self._apply_preset(values, model, preset, frozenset())
            for layer in (preset, preset.get("user_layer")):
                if isinstance(layer, Mapping):
                    mistakes.extend(_link_mistakes(layer, model, self.components))
        resolved = self._finish(values, model.linkable, model.fields)
        bind_values(resolved.values, model.fields)
        return resolved._replace(problems=[*mistakes, *resolved.problems])

    def group_starts(self, model: Model) -> dict[str, Resolved]:
        """Linked starts for optional groups. The model's preset may leave them switched off.

        Values are local to the group, links use full field paths as in a model preset.
        """
        starts: dict[str, Resolved] = {}

        def walk(fields: Fields) -> None:
            for field in fields:
                if field.get("type") != "group" or field.get("hidden") or self._is_spec(field):
                    continue
                children = field.get("children") or ()
                if field.get("nullable"):
                    path = field["path"]
                    given = self._finish(copy.deepcopy(field["start"]), model.linkable, children, prefix=path + ".")
                    if given.links or given.hidden_links:
                        starts[path] = given
                walk(children)

        walk(model.fields)
        return starts

    def link_problems(self, model: Model, layer: Mapping[str, Any]) -> list[LinkProblem]:
        """What is wrong with the links that ``layer`` states, those not in force included.

        That is an entry of a presets.json, Base's too, whose links in a group that is off ``resolve`` does
        not get to.
        """
        problems = list(_link_mistakes(layer, model, self.components))
        for path, link in _own_links(layer, model, from_library=True).items():
            _, problem = self._number(link, path, self.variables.effective)
            if problem:
                problems.append(problem)
        return problems

    def resolve_component(
        self,
        component_id: str,
        key: str,
        *,
        fallback: Mapping[str, Any] | None = None,
        pinned: Mapping[str, Any] | None = None,
    ) -> Resolved:
        """What a group takes when its component preset ``key`` is picked.

        ``fallback`` stands in for the component's defaults when its bundle has none (the group's
        own defaults); ``pinned`` is what the declaring model pins on the group's hidden fields.
        """
        values = self._component_values(component_id, key, fallback or {}, pinned, frozenset())
        fields = (self.components.get(component_id) or {}).get("fields") or ()
        resolved = self._finish(values, linkable_field_types(fields, self.components), fields)
        bind_values(resolved.values, fields)
        return resolved

    def baseline(
        self, model: Model, component_presets: Mapping[str, str], below: Mapping[str, Any] | None = None
    ) -> Resolved:
        """What a preset saved with ``component_presets`` starts from, so it stores only what differs.

        That is the model's defaults, or for a user's changes to a preset, the preset ``below`` them,
        with ``component_presets`` applied just as opening the saved preset applies them. ``bind=`` is not.
        """
        values = copy.deepcopy(model.defaults)
        if below:
            self._apply_preset(values, model, below, frozenset())
        self._layer(values, model.fields, component_presets, None, {}, frozenset())
        return self._finish(values, model.linkable, model.fields)

    def _model(
        self,
        defaults: Mapping[str, Any],
        fields: Fields,
        links: Mapping[str, Any],
        library_id: str,
        visited: frozenset[str],
        *,
        is_spec: bool = False,
    ) -> Model:
        linkable = {} if is_spec else linkable_field_types(fields, self.components)
        model = Model(copy.deepcopy(dict(defaults)), fields, linkable, library_id)
        placed = _own_links({"links": links}, model, from_library=True)
        self._inherit(model.defaults, fields, visited)
        _place(model.defaults, placed)
        return model._replace(fields=self._with_starts(fields, placed, visited))

    def _component_model(self, component_id: str, visited: frozenset[str]) -> Model:
        """A component's defaults and fields, with the links of its library's Base."""
        found = self._component_models.get((component_id, visited))
        if found is None:
            bundle = self.components[component_id]
            found = self._component_models[component_id, visited] = self._model(
                bundle.get("defaults") or {},
                bundle.get("fields") or (),
                base_links(bundle.get("presets")),
                str(bundle.get("library_id") or ""),
                visited | {component_id},
                is_spec=bundle.get("role") == "spec",
            )
        return found

    def _gives_links(self, field: Mapping[str, Any], visited: frozenset[str]) -> bool:
        """Whether a group takes the links of the component preset that it is on."""
        component_id = field.get("component_id")
        return component_id in self.components and component_id not in visited and not self._is_spec(field)

    def _is_spec(self, field: Mapping[str, Any]) -> bool:
        return _is_spec_group(field, self.components)

    def _inherit(self, values: Values, fields: Fields, visited: frozenset[str]) -> None:
        """Link the groups in ``values``, a model's defaults, as the component presets that they are on are."""
        for field in fields:
            group = values.get(field["name"])
            if field.get("type") != "group" or not isinstance(group, dict):
                continue
            if self._gives_links(field, visited):
                # The model's code names this preset, so it is the library's, without the user's changes.
                given = self._component_values(
                    field["component_id"], field.get("component_preset") or "", {}, None, visited, with_user=False
                )
                component = self._component_model(field["component_id"], visited)
                self._take_links(group, given, component.fields, field.get("set_params") or ())
            else:
                self._inherit(group, field.get("children") or (), visited)

    def _take_links(
        self, values: Values, given: Mapping[str, Any], component_fields: Fields, own: Collection[str]
    ) -> None:
        """Put the links of ``given``, a component's values, in ``values``, what a model has for them.

        Not for a field that the model sets itself: one of the paths ``own``, or another number. A group that
        only the model switches on takes those of its ``start``.
        """
        for field in component_fields:
            name, path = field["name"], field["path"]
            source, value = given.get(name), values.get(name)
            if isinstance(source, _Link):
                shipped, _ = self._number(source, path, self.variables.library)
                if name in values and path not in own and value in (_without_links(source), shipped):
                    values[name] = replace(source, below=value)
            elif isinstance(value, dict) and field.get("type") == "group":
                inside = source if isinstance(source, Mapping) else field["start"]
                self._take_links(value, inside, field.get("children") or (), own)

    def _with_starts(self, fields: Fields, links: Mapping[str, _Link], visited: frozenset[str]) -> list[dict[str, Any]]:
        """``fields`` with the ``start`` of each group; ``links`` are those of the model's own Base, by path."""
        out: list[dict[str, Any]] = []
        for field in fields:
            if field.get("type") != "group":
                out.append(dict(field))
                continue
            start = copy.deepcopy(dict(field.get("group_defaults") or {}))
            self._inherit({field["name"]: start}, (field,), visited)
            _place(start, links, f"{field['path']}.")
            children = field.get("children") or ()
            if self._gives_links(field, visited):
                component = self._component_model(field["component_id"], visited)
                inside = self._with_component_starts(children, component.fields, field.get("set_params") or (), links)
            else:
                inside = self._with_starts(children, links, visited)
            out.append({**field, "start": start, "children": inside})
        return out

    def _with_component_starts(
        self, fields: Fields, component_fields: Fields, own: Collection[str], links: Mapping[str, _Link]
    ) -> list[dict[str, Any]]:
        """``_with_starts`` for the fields inside a component's group, which take theirs from the component."""
        sources = {field["name"]: field for field in component_fields if field.get("type") == "group"}
        out: list[dict[str, Any]] = []
        for field in fields:
            if field.get("type") != "group":
                out.append(dict(field))
                continue
            source = sources.get(field["name"]) or {}
            given_fields = source.get("children") or ()
            start = copy.deepcopy(dict(field.get("group_defaults") or {}))
            self._take_links(start, source.get("start") or {}, given_fields, own)
            _place(start, links, f"{field['path']}.")
            inside = self._with_component_starts(field.get("children") or (), given_fields, own, links)
            out.append({**field, "start": start, "children": inside})
        return out

    def _apply_preset(
        self,
        target: Values,
        model: Model,
        preset: Mapping[str, Any],
        visited: frozenset[str],
        *,
        with_user: bool = True,
    ) -> None:
        # The links of Base are in the model's defaults already, and there they switch no group on.
        stated = {**preset, "links": None} if preset.get("key") == "base" else preset
        self._apply_layer(target, model, stated, visited, from_library=preset.get("source") != "user")
        user_layer = preset.get("user_layer")
        if with_user and isinstance(user_layer, Mapping):
            self._apply_layer(target, model, user_layer, visited, from_library=False)

    def _apply_layer(
        self, target: Values, model: Model, layer: Mapping[str, Any], visited: frozenset[str], *, from_library: bool
    ) -> None:
        params = layer.get("params")
        links = _own_links(layer, model, from_library=from_library)
        self._layer(
            target,
            model.fields,
            layer.get("component_presets") or {},
            params if isinstance(params, Mapping) else {},
            links,
            visited,
        )
        _place(target, links)

    def _component_values(
        self,
        component_id: str,
        key: str,
        fallback: Mapping[str, Any],
        pinned: Mapping[str, Any] | None,
        visited: frozenset[str],
        *,
        with_user: bool = True,
    ) -> Values:
        """A component's values for its preset ``key``, then the pins of the group that holds it.

        ``visited`` stops a component whose presets reach back to itself.
        """
        bundle = self.components.get(component_id)
        key = (key or "").strip()
        if bundle is None or component_id in visited:
            values = copy.deepcopy(dict((bundle or {}).get("defaults") or fallback))
        else:
            model = self._component_model(component_id, visited)
            values = copy.deepcopy(model.defaults or dict(fallback))
            preset = next((p for p in bundle.get("presets") or () if p.get("key") == key), None)
            if preset is not None and key != "base":
                self._apply_preset(values, model, preset, visited | {component_id}, with_user=with_user)
        return _merge(values, pinned) if pinned else values

    def _layer(
        self,
        target: Values,
        fields: Fields,
        component_presets: Mapping[str, str],
        overrides: Mapping[str, Any] | None,
        links: Mapping[str, _Link],
        visited: frozenset[str],
    ) -> None:
        """Apply one preset's ``component_presets`` and sparse ``overrides`` to ``target`` in place.

        ``overrides`` is None below a group the preset does not mention, where only component
        presets or variable links can still apply. One named inside a group that is off turns
        that group on. The links themselves are placed afterwards.
        """
        for field in fields:
            name = field["name"]
            has_override = overrides is not None and name in overrides
            override = overrides.get(name) if has_override else None  # type: ignore[union-attr]
            if field.get("type") != "group":
                if has_override:
                    target[name] = copy.deepcopy(override)
                continue
            if has_override and override is None:
                target[name] = None  # the preset disables a nullable group
                continue
            children = field.get("children") or ()
            override_map = override if isinstance(override, Mapping) and not self._is_spec(field) else None
            key = (component_presets.get(field.get("path", "")) or "").strip() if field.get("component_id") else ""
            current = target.get(name)
            if key:
                fallback = field.get("group_defaults") or (
                    _without_links(current) if isinstance(current, Mapping) else {}
                )
                target[name] = self._component_values(
                    field["component_id"], key, fallback, field.get("pinned_params"), visited
                )
            elif not isinstance(current, dict):
                if override_map is None and not (
                    current is None and (_picks_inside(component_presets, field) or _links_inside(links, field))
                ):
                    continue
                target[name] = copy.deepcopy(field["start"])
            self._layer(target[name], children, component_presets, override_map, links, visited)

    def _number(self, link: _Link, path: str, numbers: Numbers) -> tuple[Any, LinkProblem | None]:
        """The number of a link by the variables ``numbers``, or the value below it and what is wrong."""
        number = _in_library(numbers, link.library_id).get(link.name)
        problem = _link_problem(path, link.kind, self._link_name(link), number)
        if not problem:
            return _as_kind(link.kind, number), None  # type: ignore[arg-type]
        below = link.below
        return (self._number(below, path, numbers)[0] if isinstance(below, _Link) else below), problem

    def _link_name(self, link: _Link) -> str:
        """A link as the model being shown sees it."""
        return link.name if link.library_id == self.variables.library_id else f"{link.library_id}/{link.name}"

    def _is_overridden(self, link: _Link) -> bool:
        shipped = _in_library(self.variables.library, link.library_id).get(link.name)
        effective = _in_library(self.variables.effective, link.library_id).get(link.name)
        return link.from_library and None not in (shipped, effective) and effective != shipped

    def _finish(self, values: Values, linkable: Container[str], fields: Fields, *, prefix: str = "") -> Resolved:
        """``values`` with a number in place of every link, and what those links are. Changes ``values``."""
        out = Resolved(values, {}, {}, {}, [])

        def walk(level: Values, level_fields: Fields, bound: Container[str], prefix: str, is_bound: bool) -> None:
            by_name = {field["name"]: field for field in level_fields}
            for name, value in level.items():
                path, follows_source = prefix + name, is_bound or name in bound
                if isinstance(value, dict):
                    field = by_name.get(name) or {}
                    walk(value, field.get("children") or (), field.get("bind") or (), f"{path}.", follows_source)
                elif isinstance(value, _Link):
                    level[name], problem = self._number(value, path, self.variables.effective)
                    if follows_source:
                        continue  # bind= replaces it
                    shown = self._link_name(value)
                    (out.links if path in linkable else out.hidden_links)[path] = shown
                    if problem:
                        out.problems.append(problem)
                    if self._is_overridden(value):
                        out.overridden[path] = shown

        walk(values, fields, (), prefix, False)
        return out


def _own_links(layer: Mapping[str, Any], model: Model, *, from_library: bool) -> dict[str, _Link]:
    """The links that ``layer``, of ``model`` itself, makes; without those that a field cannot have."""
    return {
        path: _Link(name, model.library_id, model.linkable[path], from_library)
        for path, name in _stated_links(layer)
        if path in model.linkable and "/" not in name
    }


def _place(values: Values, links: Mapping[str, _Link], prefix: str = "") -> None:
    """Put each link at its path in ``values``, unless it is in a group that is off.

    ``values`` are what is at ``prefix``, and links elsewhere are left out.
    """
    for path, link in links.items():
        if path.startswith(prefix):
            inside = path.removeprefix(prefix)
            _set_path(values, inside, replace(link, below=_get_path(values, inside)))


def _without_links(values: Any) -> Any:
    """``values`` as they are without any links, or the value under a single one."""
    while isinstance(values, _Link):
        values = values.below
    return {k: _without_links(v) for k, v in values.items()} if isinstance(values, Mapping) else values


def resolve_preset(
    defaults: Mapping[str, Any],
    fields: Fields,
    preset: Mapping[str, Any] | None,
    components: Components,
    *,
    variables: Variables | None = None,
) -> Values:
    """Only the values of ``Resolver.resolve``, for a model whose library links nothing in Base."""
    resolver = Resolver(components, variables)
    return resolver.resolve(resolver.model(defaults, fields), preset).values


def resolve_component_preset(
    component_id: str,
    key: str,
    components: Components,
    *,
    fallback: Mapping[str, Any] | None = None,
    pinned: Mapping[str, Any] | None = None,
    variables: Variables | None = None,
) -> Values:
    """Only the values of ``Resolver.resolve_component``."""
    return Resolver(components, variables).resolve_component(component_id, key, fallback=fallback, pinned=pinned).values


def save_baseline(
    defaults: Mapping[str, Any],
    fields: Fields,
    component_presets: Mapping[str, str],
    components: Components,
    below: Mapping[str, Any] | None = None,
) -> Values:
    """Only the values of ``Resolver.baseline``, without variables."""
    resolver = Resolver(components)
    return resolver.baseline(resolver.model(defaults, fields), component_presets, below).values


def prepare_save(
    defaults: Mapping[str, Any],
    fields: Fields,
    components: Components,
    current: Mapping[str, Any],
    chosen: Mapping[str, str],
    links: Mapping[str, Any],
    *,
    base: Mapping[str, Any] | None = None,
    below: Mapping[str, Any] | None = None,
    variables: Variables | None = None,
    to_library: bool = False,
) -> PreparedSave:
    """What a preset stores to open as the UI is now: the values ``current``, and the component presets ``chosen``.

    ``links`` are all those in force in the UI, as ``resolve`` gives them, and ``base`` those of the
    library's Base. The result has the ``component_presets`` worth keeping, the ``baseline`` they imply
    (what the preset's sparse ``params`` are measured against), and ``params``, the values to measure:
    without ``bind=`` fields, and with the number of every link. It also has

    - ``links``: those the preset makes, which are all but the ones that the baseline gives;
    - ``user_links``: with ``to_library``, those to variables that only the user has. The library gets
      the number, and the user's own file can keep the link;
    - ``keep``: the fields that the baseline links and this preset does not. Their number must be
      stored though it may be the baseline's, or the link would come back.

    With ``to_library`` every number is the library's own, so nothing of the user's gets into its
    files. A preset can link only to its own library's variables: where the UI has another library's
    that the baseline does not give, the number is stored. Raises LinkError for a link that cannot be.
    """
    variables = variables or Variables()
    resolver = Resolver(components, variables.as_shipped() if to_library else variables)
    model = resolver.model(defaults, fields, base)
    kept = normalize_component_presets(chosen, current, defaults, fields, components, below)
    baseline = resolver.baseline(model, kept, below)
    given = {**baseline.hidden_links, **baseline.links}

    numbers = resolver.variables.effective
    params: Values = copy.deepcopy(dict(current))
    stored: dict[str, str] = {}
    user_links: dict[str, str] = {}
    errors: list[str] = []
    followed = set(baseline.hidden_links)  # nobody can change these in the UI
    for path, link in _stated_links({"links": links}):
        if _group_is_disabled(current, path.rpartition(".")[0]):
            continue
        if link == given.get(path):
            followed.add(path)
            continue
        if path not in model.linkable:
            errors.append(_non_linkable_reason(fields, components, path))
            continue
        library_id, _, name = link.rpartition("/")
        number = _in_library(numbers, library_id or variables.library_id).get(name)
        into = {} if library_id else stored
        if to_library and number is None and not library_id:
            number, into = _in_library(variables.effective, variables.library_id).get(name), user_links
        kind = model.linkable[path]
        if problem := _link_problem(path, kind, link, number):
            if not library_id:
                errors.append(problem)
            continue
        into[path] = name
        _set_path(params, path, _as_kind(kind, number))  # type: ignore[arg-type]
    if errors:
        raise LinkError("; ".join(errors))
    for path in followed:
        _set_path(params, path, _get_path(baseline.values, path))
    keep = [
        path
        for path in baseline.links
        if path not in followed and path not in stored and not _group_is_disabled(current, path.rpartition(".")[0])
    ]
    return PreparedSave(kept, baseline.values, strip_bound(params, fields), stored, user_links, sorted(keep))


def component_picks(fields: Fields, components: Components, preset: Mapping[str, Any] | None = None) -> dict[str, str]:
    """The component preset each visible linked group is on under ``preset``; ``None`` is the model's defaults.

    A group nobody picked for is on what the component around it uses: the pick of that
    component's own preset, else the one its ``group(preset=...)`` declares, or Base.
    """
    return _picks(fields, components, preset, frozenset())


def normalize_component_presets(
    chosen: Mapping[str, str],
    current: Mapping[str, Any],
    defaults: Mapping[str, Any],
    fields: Fields,
    components: Components,
    below: Mapping[str, Any] | None = None,
) -> dict[str, str]:
    """The ``component_presets`` worth saving from the component presets ``chosen`` in the UI.

    Keeps only visible component groups that are on in ``current``, and of those only the picks
    that differ from where the group would be without them: on what the preset ``below`` (or the
    model) and the picks already kept for the groups around it give. A group that would be off
    records its pick to say the preset turns it on.
    """
    links = component_links(fields)
    picked = component_picks(fields, components, {"component_presets": chosen})
    without = component_picks(fields, components, below)
    resolver = Resolver(components)
    model = resolver.model(defaults, fields)
    baseline = resolver.baseline(model, {}, below).values
    out: dict[str, str] = {}
    for path, field in links.items():  # outer groups first
        if _group_is_disabled(current, path):
            continue  # a disabled group (or one under a disabled ancestor) carries no component preset
        turned_on = _get_path(current, path) is not None and _group_is_disabled(baseline, path)
        if picked[path] == without[path] and not turned_on:
            continue
        out[path] = picked[path]
        _pick(without, path, field, picked[path], components, frozenset())
        baseline = resolver.baseline(model, out, below).values
    return out


def strip_bound(params: Mapping[str, Any], fields: Fields) -> Values:
    """``params`` without the fields ``bind=`` sets, which a saved preset never needs."""
    out = dict(params)
    for field in fields:
        name = field["name"]
        child = out.get(name)
        if field.get("type") != "group" or not isinstance(child, Mapping):
            continue
        kept = strip_bound(child, field.get("children") or ())
        for target in field.get("bind") or {}:
            kept.pop(target, None)
        if kept:
            out[name] = kept
        else:
            del out[name]
    return out


def bind_values(values: Values, fields: Fields) -> Values:
    """``values`` with every ``bind=`` target set from its source, outer groups first.

    A source path is read from the values of the level that declares the group, as in a params
    class. A disabled (None) group is skipped. Changes and returns ``values``.
    """
    for field in fields:
        child = values.get(field["name"])
        if field.get("type") != "group" or not isinstance(child, dict):
            continue
        for target, source in (field.get("bind") or {}).items():
            child[target] = copy.deepcopy(_get_path(values, source))
        bind_values(child, field.get("children") or ())
    return values


def component_links(fields: Fields) -> dict[str, Mapping[str, Any]]:
    """Every visible group linked to a component, by path, at any depth."""
    links: dict[str, Mapping[str, Any]] = {}
    for field in fields:
        if field.get("hidden") or field.get("type") != "group":
            continue
        if field.get("component_id"):
            links[field["path"]] = field
        links.update(component_links(field.get("children") or ()))
    return links


def _picks(
    fields: Fields, components: Components, preset: Mapping[str, Any] | None, visited: frozenset[str]
) -> dict[str, str]:
    links = component_links(fields)  # outer groups first
    picks: dict[str, str] = {}
    for path, field in links.items():
        if path not in picks:
            own = (field.get("component_preset") or "").strip() or "base"
            _pick(picks, path, field, own, components, visited)
    for layer in (preset or {}, (preset or {}).get("user_layer") or {}):
        named = layer.get("component_presets") or {}
        for path, field in links.items():
            if key := (named.get(path) or "").strip():
                _pick(picks, path, field, key, components, visited)
    return picks


def _pick(
    picks: dict[str, str],
    path: str,
    field: Mapping[str, Any],
    key: str,
    components: Components,
    visited: frozenset[str],
) -> None:
    """Put the group at ``path`` on ``key``, and the groups inside it on what that preset uses."""
    picks[path] = key
    component_id = field["component_id"]
    bundle = components.get(component_id)
    if bundle is None or component_id in visited:
        return
    preset = next((p for p in bundle.get("presets") or () if p.get("key") == key), None)
    inside = _picks(bundle.get("fields") or (), components, preset, visited | {component_id})
    visible = component_links(field.get("children") or ())  # the model may hide some of the component's groups
    picks.update({f"{path}.{inner}": inner_key for inner, inner_key in inside.items() if f"{path}.{inner}" in visible})


def _is_spec_group(field: Mapping[str, Any], components: Components) -> bool:
    if field.get("component_role") == "spec":
        return True
    comp_id = field.get("component_id")
    if not comp_id:
        return False
    return (components.get(str(comp_id)) or {}).get("role") == "spec"


def _picks_inside(component_presets: Mapping[str, str], group: Mapping[str, Any]) -> bool:
    """True if ``component_presets`` names a component preset for a group inside ``group``."""
    prefix = f"{group.get('path', '')}."
    return any(
        path.startswith(prefix) and isinstance(key, str) and key.strip() != ""
        for path, key in component_presets.items()
    )


def _links_inside(links: Mapping[str, _Link], group: Mapping[str, Any]) -> bool:
    """True if ``links`` links a field inside ``group``."""
    return any(path.startswith(f"{group.get('path', '')}.") for path in links)


def _merge(base: Mapping[str, Any], top: Mapping[str, Any]) -> Values:
    """``base`` with ``top`` laid over it, nested dicts merged rather than replaced."""
    out = copy.deepcopy(dict(base))
    for key, value in top.items():
        below = out.get(key)
        if isinstance(value, Mapping) and isinstance(below, Mapping):
            out[key] = _merge(below, value)
        else:
            out[key] = copy.deepcopy(value)
    return out


def _get_path(values: Any, path: str) -> Any:
    for seg in path.split("."):
        if not isinstance(values, Mapping):
            return None
        values = values.get(seg)
    return values


def _set_path(target: Values, path: str, value: Any) -> bool:
    """Set leaf ``path`` in ``target`` only when every enclosing group already exists as a dict."""
    *parents, leaf = path.split(".")
    curr: Any = target
    for seg in parents:
        if not isinstance(curr, dict):
            return False
        nxt = curr.get(seg)
        if not isinstance(nxt, dict):
            return False
        curr = nxt
    if not isinstance(curr, dict):
        return False
    curr[leaf] = value
    return True


def _has_param_path(params: Mapping[str, Any], path: str) -> bool:
    """Return True if ``params`` sets a scalar/leaf value at ``path``."""
    *parents, leaf = path.split(".")
    curr: Any = params
    for seg in parents:
        if not isinstance(curr, Mapping) or seg not in curr:
            return False
        curr = curr[seg]
    return isinstance(curr, Mapping) and leaf in curr and not isinstance(curr[leaf], Mapping)


def _group_is_disabled(values: Mapping[str, Any], path: str) -> bool:
    """Return True if ``path`` or any ancestor group is present in ``values`` with value ``None``."""
    curr: Any = values
    for seg in path.split("."):
        if not isinstance(curr, Mapping) or seg not in curr:
            return False
        curr = curr[seg]
        if curr is None:
            return True
    return False


def _error(code: str, message: str, key: str | None = None, path: str | None = None) -> Diagnostic:
    return _diagnostic("error", code, message, key, path)


def _warning(code: str, message: str, key: str | None = None, path: str | None = None) -> Diagnostic:
    return _diagnostic("warning", code, message, key, path)


def _diagnostic(severity: str, code: str, message: str, key: str | None, path: str | None) -> Diagnostic:
    out: Diagnostic = {"code": code, "severity": severity, "message": message}
    if key is not None:
        out["key"] = key
    if path is not None:
        out["path"] = path
    return out


def missing_spec_fields(fields: Fields, params: Mapping[str, Any], *, use_labels: bool = False) -> list[str]:
    """Paths (or display labels) of required spec fields missing or null in ``params``.

    A schema field is required when it carries no ``default`` key. Optional groups that are
    omitted or ``None`` are skipped; present groups are checked recursively.
    """
    sep = " · " if use_labels else "."
    missing: list[str] = []

    def walk(level_fields: Fields, values: Mapping[str, Any], prefix: str) -> None:
        for field in level_fields:
            name = str(field["name"])
            label = str(field.get("label") or name) if use_labels else name
            path = f"{prefix}{sep}{label}" if prefix else label
            is_required = "default" not in field
            is_nullable = bool(field.get("nullable"))
            if name not in values:
                if is_required:
                    missing.append(path)
                continue
            val = values[name]
            if val is None:
                if not is_nullable:
                    missing.append(path)
                continue
            if field.get("type") == "group" and isinstance(val, Mapping):
                walk(field.get("children") or (), val, path)

    walk(fields, params, "")
    return missing


def validate_preset_values(
    fields: Fields,
    key: str,
    entry: Mapping[str, Any],
    components: Components,
    *,
    is_spec: bool = False,
) -> list[Diagnostic]:
    """Validate what the preset entry ``key`` sets, its ``params`` and ``component_presets``, against the model.

    With ``is_spec`` the entry must also set every required field, as a spec's own presets do.
    """
    diagnostics: list[Diagnostic] = []

    params = entry.get("params")
    if params is None or isinstance(params, Mapping):
        params = params or {}
        diagnostics.extend(_check_params(params, fields, key, components))
        if is_spec:
            for path in missing_spec_fields(fields, params):
                message = f"Preset {key!r} is missing required field {path!r}"
                diagnostics.append(_error("spec-missing-field", message, key, path))
    else:
        diagnostics.append(_error("invalid-params", f"Preset {key!r} 'params' must be an object", key))

    picks = entry.get("component_presets")
    if picks is None or isinstance(picks, Mapping):
        diagnostics.extend(_check_component_presets(picks or {}, fields, key, components))
    else:
        message = f"Preset {key!r} 'component_presets' must be an object"
        diagnostics.append(_error("invalid-component-presets", message, key))
    return diagnostics


def _check_params(
    params: Mapping[str, Any],
    fields: Fields,
    key: str,
    components: Components,
    *,
    prefix: str = "",
    bound: Container[str] = (),
) -> Iterator[Diagnostic]:
    """Check the values preset ``key`` sets at one level; ``bound`` names the fields there that ``bind=`` sets."""
    by_name = {str(field["name"]): field for field in fields}
    for name, value in params.items():
        path = f"{prefix}{name}"
        field = by_name.get(str(name))
        if field is None:
            yield _error("unknown-param", f"Preset {key!r} sets unknown parameter {path!r}", key, path)
            continue
        if name in bound:
            message = f"Preset {key!r} sets bound parameter {path!r}, which bind= overwrites"
            yield _warning("bound-param", message, key, path)
        choices = field.get("choices")
        if choices and value is not None and str(value) not in choices:
            message = f"Preset {key!r} sets {path!r} to {value!r}, which is not one of: {', '.join(choices)}"
            yield _warning("unknown-choice", message, key, path)
        if field.get("type") == "group":
            yield from _check_group(value, field, key, components, path)


def _check_group(
    value: Any, field: Mapping[str, Any], key: str, components: Components, path: str
) -> Iterator[Diagnostic]:
    """Check what preset ``key`` sets the group at ``path`` to: null, or the values inside it."""
    if value is None:
        if not field.get("nullable"):
            message = f"Preset {key!r} sets non-nullable group {path!r} to null"
            yield _error("invalid-group-value", message, key, path)
    elif not isinstance(value, Mapping):
        message = f"Preset {key!r} sets group {path!r} to {type(value).__name__}, expected an object"
        yield _error("invalid-group-value", message, key, path)
    elif _is_spec_group(field, components):
        message = (
            f"Preset {key!r} overrides fields of spec group {path!r}; "
            "edit the spec or pick one of its presets in 'component_presets' instead"
        )
        yield _error("spec-param-override", message, key, path)
    else:
        children, bound = field.get("children") or (), field.get("bind") or {}
        yield from _check_params(value, children, key, components, prefix=f"{path}.", bound=bound)


def _check_component_presets(
    picks: Mapping[str, Any], fields: Fields, key: str, components: Components
) -> Iterator[Diagnostic]:
    """Check that preset ``key`` picks component presets that exist, for groups that take one."""
    groups = dict(_all_groups(fields))
    bound_paths = {f"{path}.{target}" for path, group in groups.items() for target in group.get("bind") or {}}
    for path, picked in picks.items():
        if path in bound_paths:
            message = f"Preset {key!r} sets component_presets for bound group {path!r}, which bind= overwrites"
            yield _warning("bound-param", message, key, path)
        group = groups.get(path)
        if group is None or not group.get("component_id"):
            message = f"Preset {key!r} references unknown or unlinked component group {path!r}"
            yield _error("unknown-component-group", message, key, path)
            continue
        wanted = picked.strip() if isinstance(picked, str) else ""
        if not wanted:
            message = f"Preset {key!r} has an empty component preset key for {path!r}"
            yield _error("unknown-component-preset", message, key, path)
            continue
        if wanted == "base":
            if _is_spec_group(group, components):
                message = f"Preset {key!r} sets spec group {path!r} to 'base', but a spec has no Base"
                yield _error("spec-base-preset", message, key, path)
            continue
        component_id = str(group["component_id"])
        bundle = components.get(component_id)
        if bundle is None:
            continue
        known = [str(p["key"]) for p in bundle.get("presets") or () if isinstance(p, Mapping) and "key" in p]
        if wanted not in known:
            message = (
                f"Preset {key!r}: component {component_id!r} for {path!r} has no preset {wanted!r} "
                f"(defines: {', '.join(known) or 'none'})"
            )
            yield _error("unknown-component-preset", message, key, path)


def _all_groups(fields: Fields, prefix: str = "") -> Iterator[tuple[str, Mapping[str, Any]]]:
    """Every group by path, at any depth, hidden and unlinked ones included."""
    for field in fields:
        if field.get("type") == "group":
            path = str(field.get("path") or f"{prefix}{field['name']}")
            yield path, field
            yield from _all_groups(field.get("children") or (), f"{path}.")


def validate_presets(
    fields: Fields,
    presets_doc: Mapping[str, Any],
    components: Components,
    *,
    is_spec: bool = False,
) -> list[Diagnostic]:
    """Validate a `presets.json` document against a model's schema fields and component bundles.

    Pure data-in, data-out diagnostics (`{code, severity, message, key?, path?}`):
    - Top-level: invalid `presets` type, invalid/missing/unknown `preferred`, non-object `"base"` (or `base` / empty presets on a spec), and a warning for missing/generic `base.label` when a non-spec `presets.json` defines entries in `presets`.
    - Per preset: reserved key `"base"`, non-object entry, missing/blank `label`.
    - `params`: unknown field paths, invalid values for groups, and warnings for `bind=`-managed fields and unknown choices.
    - `component_presets`: unknown or unlinked group paths, `"base"` on a spec group, and missing component preset keys.
    """
    diagnostics: list[Diagnostic] = []
    presets = presets_doc.get("presets")
    if presets is None:
        presets = {}
    elif not isinstance(presets, Mapping):
        diagnostics.append(_error("invalid-presets", "'presets' in presets.json must be an object"))
        presets = None

    diagnostics.extend(_check_base(presets_doc.get("base"), bool(presets), is_spec))
    if is_spec and presets is not None and not presets:
        diagnostics.append(_error("spec-no-presets", "A spec requires at least one preset in presets.json"))
    diagnostics.extend(_check_preferred(presets_doc.get("preferred"), presets, is_spec))

    for key, entry in (presets or {}).items():
        if key == "base":
            message = "Preset key 'base' is reserved for the model's defaults (use top-level 'base' for metadata)"
            diagnostics.append(_error("reserved-preset-key", message, key))
            continue
        if not isinstance(entry, Mapping):
            diagnostics.append(_error("invalid-preset", f"Preset {key!r} must be an object", key))
            continue
        label = entry.get("label")
        if not isinstance(label, str) or not label.strip():
            diagnostics.append(_error("missing-label", f"Preset {key!r} has no label for the UI", key))
        diagnostics.extend(validate_preset_values(fields, key, entry, components, is_spec=is_spec))
    return diagnostics


def _check_base(base: Any, has_presets: bool, is_spec: bool) -> Iterator[Diagnostic]:
    if is_spec:
        if base is not None:
            message = "A spec has no Base, so its presets.json must not define a 'base' block"
            yield _error("spec-base-block", message)
    elif base is not None and not isinstance(base, Mapping):
        yield _error("invalid-base", "'base' in presets.json must be an object", "base")
    elif has_presets:
        label = (base or {}).get("label")
        if not isinstance(label, str) or label.strip().lower() in ("", "base"):
            message = (
                "Base preset has no descriptive label in presets.json "
                "(set 'base.label' instead of leaving it as 'Base')"
            )
            yield _warning("missing-base-label", message, "base")


def _check_preferred(preferred: Any, presets: Mapping[str, Any] | None, is_spec: bool) -> Iterator[Diagnostic]:
    """Check which preset the model opens on. ``presets`` is None when the document's own are unusable."""
    if preferred is None or (isinstance(preferred, str) and not preferred.strip()):
        if is_spec:
            yield _error("missing-preferred", "A spec's presets.json must name a 'preferred' preset")
    elif not isinstance(preferred, str):
        yield _error("invalid-preferred", "'preferred' in presets.json must be a string")
    elif preferred == "base" and not is_spec:
        message = "'preferred' cannot be 'base' in presets.json (omit 'preferred' to open on Base)"
        yield _error("invalid-preferred", message, "base")
    elif presets is not None and preferred not in presets:
        message = f"'preferred' preset {preferred!r} does not exist (defines: {', '.join(presets) or 'none'})"
        yield _error("unknown-preferred", message, preferred)
