"""Library manifests, import roots, and cross-library namespace modules."""

from __future__ import annotations

import importlib.machinery
import importlib.util
import json
import keyword
from pathlib import Path
import re
import types
from typing import Any


def library_import_roots(root: Path) -> list[Path]:
    """Return sys.path roots for a library (including parent if user selected models/ directly)."""
    roots = [root]
    if root.name == "models" and (
        (root.parent / "components").is_dir() or (root.parent / "utils").is_dir()
    ):
        roots.append(root.parent)
    return roots


def normalize_namespace_id(raw: Any) -> str:
    """Normalize a string into a valid lowercase Python identifier, or empty string."""
    if not isinstance(raw, str):
        return ""
    s = re.sub(r"[^a-z0-9_]+", "_", raw.strip().lower()).strip("_")
    if not s or not s.isidentifier() or keyword.iskeyword(s):
        return ""
    return s


def _normalize_source(raw: Any) -> str:
    """Normalize a repository source URL/slug for matching (e.g. github.com/owner/repo)."""
    if not isinstance(raw, str):
        return ""
    s = raw.strip()
    if not s:
        return ""
    for prefix in ("https://", "http://", "ssh://", "git://"):
        if s.lower().startswith(prefix):
            s = s[len(prefix):]
            break
    if s.startswith("git@") and ":" in s:
        host, rest = s[4:].split(":", 1)
        s = f"{host}/{rest}"
    s = s.rstrip("/")
    if s.lower().endswith(".git"):
        s = s[:-4]
    return s.rstrip("/").lower()


def _repo_name_from_source(source: str) -> str:
    if not source:
        return ""
    return normalize_namespace_id(source.rsplit("/", 1)[-1])


def parse_library_manifest(root: Path) -> tuple[dict[str, Any], str]:
    """Read optional `library.json` at `root`, returning (manifest_dict, error_message)."""
    empty: dict[str, Any] = {"id": "", "source": "", "requires": []}
    manifest_path = root / "library.json"
    if not manifest_path.is_file():
        return empty, ""
    try:
        raw = json.loads(manifest_path.read_text(encoding="utf-8-sig"))
    except (OSError, ValueError) as exc:
        return empty, f"Invalid library.json: {exc}"
    if not isinstance(raw, dict):
        return empty, "Invalid library.json: root must be a JSON object"

    manifest_id = normalize_namespace_id(raw.get("id"))
    source = _normalize_source(raw.get("source"))
    requires: list[dict[str, str]] = []
    raw_reqs = raw.get("requires")
    if isinstance(raw_reqs, list):
        for item in raw_reqs:
            if not isinstance(item, dict):
                continue
            req_id = normalize_namespace_id(item.get("id"))
            req_source = _normalize_source(item.get("source"))
            alias = (
                normalize_namespace_id(item.get("as"))
                or req_id
                or _repo_name_from_source(req_source)
            )
            if not alias or (not req_id and not req_source):
                continue
            requires.append({"id": req_id, "source": req_source, "alias": alias})

    return {"id": manifest_id, "source": source, "requires": requires}, ""


def make_library_namespace_module(alias: str, import_roots: list[Path]) -> types.ModuleType:
    """Create a synthetic PEP 420 namespace package mapping `alias` to `import_roots`."""
    locs = [str(r) for r in import_roots]
    spec = importlib.machinery.ModuleSpec(alias, loader=None, is_package=True)
    spec.submodule_search_locations = locs
    mod = importlib.util.module_from_spec(spec)
    mod.__path__ = list(locs)
    setattr(mod, "__slidercad_library_namespace__", True)
    return mod


def module_belongs_to_roots(mod: Any, roots: list[Path]) -> bool:
    """Detect whether a loaded module or namespace package originates under any of `roots`."""
    if not roots:
        return False
    mod_file = getattr(mod, "__file__", None)
    if mod_file:
        try:
            if path_is_within(Path(mod_file).resolve(), roots):
                return True
        except Exception:
            pass

    # Handle PEP 420 namespace packages (e.g. utils/ or components/ without __init__.py)
    mod_path = getattr(mod, "__path__", None)
    if mod_path is not None:
        try:
            for entry in list(mod_path):
                if path_is_within(Path(str(entry)).resolve(), roots):
                    return True
        except Exception:
            pass

    spec = getattr(mod, "__spec__", None)
    locs = getattr(spec, "submodule_search_locations", None) if spec is not None else None
    if locs is not None:
        try:
            for entry in list(locs):
                if path_is_within(Path(str(entry)).resolve(), roots):
                    return True
        except Exception:
            pass

    return False


def path_is_within(candidate: Path, roots: list[Path]) -> bool:
    for root in roots:
        try:
            candidate.relative_to(root)
            return True
        except ValueError:
            continue
    return False
