"""Which preset each component and spec group of a model is on, the hidden and the bound ones included.

`slidercad.presets.component_picks` answers for the groups the app shows a picker for. A command that says
what a model uses, or names the preset behind a value, needs the others too.
"""

from __future__ import annotations

from collections.abc import Mapping, Sequence
from typing import Any

from slidercad.presets import _all_groups, component_picks

Fields = Sequence[Mapping[str, Any]]
Bundles = Mapping[str, Mapping[str, Any]]


def _unhidden(fields: Fields) -> list[dict[str, Any]]:
    return [{**field, "hidden": False, "children": _unhidden(field.get("children") or ())} for field in fields]


def all_picks(fields: Fields, bundles: Bundles, preset: Mapping[str, Any] | None = None) -> dict[str, str]:
    """The preset each linked group is on under `preset` (the model's defaults without one), before `bind=`."""
    shown = {key: {**bundle, "fields": _unhidden(bundle.get("fields") or ())} for key, bundle in bundles.items()}
    return component_picks(_unhidden(fields), shown, preset)


def groups_by_path(fields: Fields) -> dict[str, Mapping[str, Any]]:
    """Every group in `fields`, at any depth."""
    return dict(_all_groups(fields))


def pick(picks: dict[str, str], path: str, key: str, fields: Fields, bundles: Bundles) -> None:
    """Put the group at `path` on `key`, and the groups inside it on what that preset uses."""
    inside = all_picks(fields, bundles, {"component_presets": {path: key}})
    picks.update({p: k for p, k in inside.items() if p.startswith(f"{path}.")})
    picks[path] = key


def bound_sources(fields: Fields) -> dict[str, str]:
    """The group that `bind=` gives each bound group its values from, by path, at the end of any chain."""
    groups = groups_by_path(fields)
    binds: dict[str, str] = {}
    for path, group in groups.items():
        level = path.rpartition(".")[0]  # a source is named from the class that declares the group
        for target, source in (group.get("bind") or {}).items():
            binds[f"{path}.{target}"] = f"{level}.{source}" if level else source

    def source_of(path: str) -> str:
        for _ in binds:  # no chain is longer than this, unless it goes round
            parts = path.split(".")
            # The inner group binds last, so the longest bound part of the path decides.
            starts = (".".join(parts[:count]) for count in range(len(parts), 0, -1))
            bound = next((start for start in starts if start in binds), None)
            if bound is None:
                break
            path = binds[bound] + path[len(bound) :]
        return path

    return {path: source for path in groups if (source := source_of(path)) != path}


def follow_bindings(picks: Mapping[str, str], fields: Fields) -> dict[str, str]:
    """`picks` with each bound group on the preset of the group it takes its values from."""
    return {**picks, **{path: picks[source] for path, source in bound_sources(fields).items() if source in picks}}
