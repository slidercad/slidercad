"""A model's presets as the app lists them: the library's, the user's changes to them, and the user's own.

The app keeps what the user saves outside the library, in one file for each model beside its config.json.
Go owns those files (`internal/presets`, docs/MODEL_CONTRACT.md section 6). This module repeats only what
reading them takes, and both sides run the cases in `internal/presets/testdata/listing.json`.
"""

from __future__ import annotations

import hashlib
import json
import re
from collections.abc import Mapping
from pathlib import Path
from typing import Any

BASE = "base"
_VERIFICATION_STATUSES = ("unverified", "unusable", "usable", "verified")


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
    if not error and not isinstance(doc.get("presets") or {}, dict):
        error = f"'presets' in {path.name} must be a JSON object"
    if error:
        raise ValueError(error)
    return doc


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
        # A library's Base has its values in the code, and its name is not the user's to change.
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


def origin(preset: Mapping[str, Any]) -> str:
    """How a preset differs from what the library ships, or "" when it does not."""
    if preset["source"] == "user":
        return "user preset"
    return "with user changes" if preset.get("user_layer") else ""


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
    """What an entry changes: its `params` and `component_presets`, without empty ones."""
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
    return out


def _entries(doc: Mapping[str, Any]) -> dict[str, Mapping[str, Any]]:
    return {str(key): entry for key, entry in _mapping(doc.get("presets")).items() if _is_preset(key, entry)}


def _is_preset(key: Any, entry: Any) -> bool:
    return key != BASE and isinstance(entry, Mapping)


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
