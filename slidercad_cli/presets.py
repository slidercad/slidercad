"""A model's presets as the app lists them: the library's, the user's changes to them, and the user's own.

The app keeps what the user saves outside the library, in one file for each model beside its config.json.
Go owns those files (`internal/presets`, docs/MODEL_CONTRACT.md section 6). This module repeats only what
reading them takes, and both sides run the cases in `internal/presets/testdata/listing.json`.
"""

from __future__ import annotations

import hashlib
import json
import re
from collections.abc import Iterator, Mapping
from pathlib import Path
from typing import Any

BASE = "base"
_VERIFICATION_STATUSES = ("unverified", "unusable", "usable", "verified")

# The types in a presets file (PresetFile in Go). The app refuses a file with any other, takes null for a
# value that is not set, and ignores keys it does not know. _EACH is for the keys that users choose.
_EACH = "*"
_ENTRY = {
    "label": str,
    "description": str,
    "tags": [str],
    "verification": {"status": str, "note": str},
    "component_presets": {_EACH: str},
    "params": {},
    "links": {_EACH: str},
}
_FILE = {
    "model": str,
    "deleted_at": str,
    "preferred": str,
    "tags": [str],
    BASE: _ENTRY,
    "presets": {_EACH: _ENTRY},
}


def read_file(path: Path) -> tuple[dict[str, Any], str]:
    """A presets file and "", or {} and what is wrong with it. A file that is not there is empty."""
    if not path.is_file():
        return {}, ""
    try:
        raw = json.loads(path.read_text(encoding="utf-8-sig"))
    except (OSError, ValueError) as exc:
        return {}, f"Invalid JSON in {path.name}: {exc}"
    if not isinstance(raw, dict):
        return {}, f"{path.name} must hold a JSON object"
    return raw, ""


def load(path: Path) -> dict[str, Any]:
    """A presets file, empty when there is none. Raises ValueError for one that cannot be used."""
    doc, error = read_file(path)
    if not error and (wrong := wrong_types(doc)):
        error = f"{path.name}: {'; '.join(message for _, message in wrong)}"
    if error:
        raise ValueError(error)
    return doc


def wrong_types(doc: Mapping[str, Any]) -> list[tuple[str | None, str]]:
    """The preset it is in, if any, and what is wrong, for each value the app does not take."""
    out: list[tuple[str | None, str]] = []
    for path, expected in _mismatches(doc, _FILE, ()):
        key = path[1] if path[0] == "presets" and len(path) > 1 else BASE if path[0] == BASE else None
        out.append((key, f"'{'.'.join(path)}' must be {expected}"))
    return out


def _mismatches(value: Any, shape: Any, path: tuple[str, ...]) -> Iterator[tuple[tuple[str, ...], str]]:
    if value is None:
        return
    if isinstance(shape, dict):
        if not isinstance(value, dict):
            yield path, "an object"
            return
        for key, item in value.items():
            yield from _mismatches(item, shape.get(key, shape.get(_EACH, object)), (*path, key))
    elif isinstance(shape, list):
        if not isinstance(value, list):
            yield path, "a list"
            return
        for i, item in enumerate(value):
            yield from _mismatches(item, shape[0], (*path, str(i)))
    elif not isinstance(value, shape):
        yield path, "text"


def user_file(root: Path, model_id: str) -> Path:
    """Where the app keeps the user's presets for a model, in its folder `root`. It may not exist yet."""
    library_id, _, local_id = model_id.partition("/")
    checksum = hashlib.sha256(model_id.encode()).hexdigest()[:8]
    return root / _file_slug(library_id, "_default") / f"{_file_slug(local_id, 'model')}--{checksum}.json"


def _file_slug(raw: str, fallback: str) -> str:
    slug = re.sub(r"[^a-z0-9_-]+", "_", raw.strip().lower()).strip("_-")
    return slug[:64].strip("_-") or fallback


def listing(library: Mapping[str, Any], user: Mapping[str, Any], *, is_spec: bool) -> list[dict[str, Any]]:
    """Every preset in the app's order: Base (which a spec lacks), the library's, then the user's own.

    Each has its `key`, `label` and `source` ("base", "library" or "user"), and whatever else it sets. The
    user's changes to a library preset or to Base are its `user_layer`, which `slidercad.presets` applies.
    Values the model no longer takes are left in, for `check` to name.
    """
    library_presets, user_presets = _entries(library), _entries(user)
    out: list[dict[str, Any]] = []
    if not is_spec:
        # A library's Base has its values in the code, besides its links, and its name is not the user's to change.
        about = {k: v for k, v in _mapping(library.get(BASE)).items() if k not in ("params", "component_presets")}
        out.append(_preset(BASE, "base", about, _mapping(user.get(BASE)), renames=False))
    for key, entry in library_presets.items():
        out.append(_preset(key, "library", entry, user_presets.get(key)))
    out.extend(_preset(key, "user", entry, None) for key, entry in user_presets.items() if key not in library_presets)
    return out


def preferred_key(library: Mapping[str, Any], user: Mapping[str, Any]) -> str:
    """The preset the model is set to open on, or "" for none: the user's pin, else the library's."""
    pinned = str(user.get("preferred") or "").strip() or str(library.get("preferred") or "").strip()
    return "" if pinned == BASE else pinned


def opening_key(presets: list[dict[str, Any]], preferred: str) -> str:
    """The preset the model does open on: the preferred one if it is there, else the first."""
    keys = [preset["key"] for preset in presets]
    return preferred if preferred in keys else next(iter(keys), "")


def origin(preset: Mapping[str, Any], *, has_overrides: bool = False) -> str:
    """How a preset differs from what the library ships, or "" when it does not.

    `has_overrides` is whether the user has given a variable of the library in it another value.
    """
    if preset["source"] == "user":
        return "user preset"
    return "with user changes" if preset.get("user_layer") or has_overrides else ""


def verifications(user: Mapping[str, Any]) -> dict[str, dict[str, str]]:
    """The user's own verification of each preset in their file, without those that say nothing."""
    entries = {**_entries(user), BASE: _mapping(user.get(BASE))}
    return {key: found for key, entry in entries.items() if (found := _verification(entry.get("verification")))}


def _preset(
    key: str, source: str, entry: Mapping[str, Any], user_entry: Mapping[str, Any] | None, *, renames: bool = True
) -> dict[str, Any]:
    out: dict[str, Any] = {"key": key, "source": source}
    layer = _values(user_entry or {})
    named = [entry, user_entry] if user_entry and renames else [entry]
    for text in ("label", "description"):
        if value := next((v for e in reversed(named) if (v := str(e.get(text) or "").strip())), ""):
            out[text] = value
    if tags := next((t for e in reversed(named) if (t := normalize_tags(e.get("tags")))), []):
        out["tags"] = tags
    # A verification describes the values it was given for, so the user's changes have their own.
    if verification := _verification((user_entry if layer and user_entry else entry).get("verification")):
        out["verification"] = verification
    out.setdefault("label", "Base" if key == BASE else key)
    out.update(_values(entry))
    if layer:
        out["user_layer"] = layer
    return out


def _verification(raw: Any) -> dict[str, str]:
    """A verification as the app reads it, or {} for one that says nothing."""
    status = str(_mapping(raw).get("status") or "").strip().lower()
    if status not in _VERIFICATION_STATUSES:
        status = "unverified"
    note = str(_mapping(raw).get("note") or "").strip()
    if note:
        return {"status": status, "note": note}
    return {} if status == "unverified" else {"status": status}


def _values(entry: Mapping[str, Any]) -> dict[str, Any]:
    """What an entry changes: its `params`, `component_presets`, and `links`, without empty ones."""
    out: dict[str, Any] = {}
    picks = {
        str(path).strip(): str(key).strip()
        for path, key in _mapping(entry.get("component_presets")).items()
        if str(path).strip() and str(key).strip()
    }
    if picks:
        out["component_presets"] = picks
    if params := _mapping(entry.get("params")):
        out["params"] = dict(params)
    links = {
        str(path).strip(): str(var).strip()
        for path, var in _mapping(entry.get("links")).items()
        if str(path).strip() and str(var).strip()
    }
    if links:
        out["links"] = links
    return out


def _entries(doc: Mapping[str, Any]) -> dict[str, Mapping[str, Any]]:
    return {str(key): _mapping(entry) for key, entry in _mapping(doc.get("presets")).items() if key != BASE}


def _mapping(value: Any) -> Mapping[str, Any]:
    return value if isinstance(value, Mapping) else {}


def normalize_tags(raw: Any) -> list[str]:
    """Trim, deduplicate by lowercase slug keeping first-seen label, and sort case-insensitively."""
    if not isinstance(raw, list):
        return []
    by_slug: dict[str, str] = {}
    for item in raw:
        if not isinstance(item, str):
            continue
        label = item.strip()
        slug = re.sub(r"[^a-z0-9]+", "-", label.lower()).strip("-")
        if slug and slug not in by_slug:
            by_slug[slug] = label
    return sorted(by_slug.values(), key=str.casefold)
