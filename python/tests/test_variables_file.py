"""The one parser of variables.json, and finding the library whose file counts."""

from __future__ import annotations

import json
import sys
from pathlib import Path
from typing import Any

PKG_ROOT = Path(__file__).resolve().parents[1]
if str(PKG_ROOT) not in sys.path:
    sys.path.insert(0, str(PKG_ROOT))

import pytest
from slidercad import _library_imports
from slidercad._variables import library_values, parse_entries
from slidercad.libraries import _find_current_library_root


def test_entries_are_trimmed_and_unknown_keys_ignored() -> None:
    raw = {"gap": {"value": 0.1, "unit": " mm ", "description": "  ", "later": {"x": 1}}, "count": {"value": 4}}
    assert parse_entries(raw, "variables") == {"gap": {"value": 0.1, "unit": "mm"}, "count": {"value": 4}}


@pytest.mark.parametrize(
    ("raw", "message"),
    [
        (None, "variables must be a JSON object"),
        ([], "variables must be a JSON object"),
        ({"bad-name": {"value": 1}}, "invalid variable name 'bad-name'"),
        ({"gap\n": {"value": 1}}, "invalid variable name"),
        ({"a/b": {"value": 1}}, "invalid variable name"),
        ({"x" * 65: {"value": 1}}, "exceeds 64 characters"),
        ({"gap": 1}, "variables.gap must be a JSON object"),
        ({"gap": {"unit": "mm"}}, "missing required numeric field 'value'"),
        ({"gap": {"value": True}}, "must be a finite number"),
        ({"gap": {"value": "1"}}, "must be a finite number"),
        ({"gap": {"value": float("inf")}}, "must be a finite number"),
        ({"gap": {"value": 10**400}}, "must be a finite number"),
        ({"gap": {"value": 1, "unit": None}}, "variables.gap.unit must be a string"),
    ],
)
def test_anything_else_is_refused(raw: Any, message: str) -> None:
    with pytest.raises(ValueError, match=message):
        parse_entries(raw, "variables")


def test_library_values_read_the_file_at_the_root(tmp_path: Path) -> None:
    assert library_values(tmp_path) == {}, "a library without the file has no variables"
    path = tmp_path / "variables.json"
    path.write_text("\ufeff" + json.dumps({"variables": {"gap": {"value": 0.1}}, "later": 1}), encoding="utf-8")
    assert library_values(tmp_path) == {"gap": 0.1}
    path.write_text("{}", encoding="utf-8")
    assert library_values(tmp_path) == {}
    for broken in ("", "{", "[]", '{"variables": null}'):
        path.write_text(broken, encoding="utf-8")
        with pytest.raises(ValueError, match="variables.json"):
            library_values(tmp_path)


def test_the_library_of_a_file_is_the_innermost_one_in_play(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    """SliderCAD's worker has libraries that no marker file and no config.json of the user's names."""
    monkeypatch.setattr("slidercad.libraries._slidercad_config_path", lambda: tmp_path / "none.json")
    model = tmp_path / "outer" / "inner" / "box" / "box.py"
    model.parent.mkdir(parents=True)
    model.touch()
    assert _find_current_library_root(model) == model.parent
    for roots, expected in (["outer"], "outer"), (["outer", "outer/inner"], "outer/inner"):
        names = frozenset(_library_imports._norm(tmp_path / root) for root in roots)
        monkeypatch.setattr(_library_imports, "_library_roots", names)
        assert _find_current_library_root(model) == tmp_path / expected
