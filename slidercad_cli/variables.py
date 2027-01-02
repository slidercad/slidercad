"""The variables that links stand for: the user's (<config>/variables.json) over each library's own.

Go's `internal/variables` reads the same files by the same rules.
"""

from __future__ import annotations

from collections.abc import Callable, Mapping
from pathlib import Path
from typing import Any

from slidercad._variables import VariablesError, parse_entries, read_document, values

Number = float | int


def user_values(path: Path, library_id: str | None) -> dict[str, Number]:
    """The user's variables for a library: their global ones, and over those the ones for it alone.

    `library_id` is None for a library that is not in SliderCAD, which only has the global ones. Raises
    VariablesError, which names the file, when anything in it is not as it should be.
    """
    try:
        doc = read_document(path)
        for_all = parse_entries(doc.get("global", {}), "global")
        libraries = doc.get("libraries", {})
        if not isinstance(libraries, dict):
            raise VariablesError("libraries must be a JSON object")
        if any(not key.strip() for key in libraries):
            raise VariablesError("libraries key must not be empty")
        for_one = {key: parse_entries(raw, f"libraries.{key}") for key, raw in libraries.items()}
    except VariablesError as exc:
        raise VariablesError(f"{path}: {exc}") from exc
    return values({**for_all, **for_one.get(library_id or "", {})})


class ByLibrary(dict[str, Mapping[str, Number]]):
    """The variables of each library by its ID, read when a link first needs them.

    So a file that cannot be read is in the way of nothing but the links into its library.
    """

    def __init__(self, read: Callable[[str], Mapping[str, Number]]) -> None:
        super().__init__()
        self._read = read

    def __missing__(self, library_id: str) -> Mapping[str, Number]:
        found = self[library_id] = self._read(library_id)
        return found


def split_link(link: str, library_id: str) -> tuple[str, str]:
    """The library and the name of the variable that a resolved `link` stands for in a model of `library_id`."""
    other, _, name = link.rpartition("/")
    return other or library_id, name


def override_texts(overrides: list[dict[str, Any]]) -> list[str]:
    """`tab_size = 8.0 instead of the library's 6.0 (tab.size)` for each variable in `Case.variable_overrides`."""
    paths: dict[tuple[Any, ...], list[str]] = {}
    for entry in overrides:
        paths.setdefault((entry["variable"], entry["value"], entry["library_value"]), []).append(entry["path"])
    return [
        f"{name} = {value} instead of the library's {library_value} ({', '.join(fields)})"
        for (name, value, library_value), fields in paths.items()
    ]
