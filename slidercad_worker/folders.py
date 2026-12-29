"""A library's folders as the Explorer lists and deletes them.

A folder is empty when nothing is in it but what tools and the operating system leave behind. The
Explorer lists such folders beside those holding models, and Delete removes one outright, so what
counts as left behind is decided here and nowhere else: the app removes only the entries this
module names.
"""

from __future__ import annotations

import hashlib
import os
import stat
from collections.abc import Collection, Iterator
from dataclasses import dataclass
from pathlib import Path

from . import discovery

# Folders tools generate, safe to lose with everything in them.
CACHE_DIRS = frozenset({"__pycache__", ".mypy_cache", ".pytest_cache", ".ruff_cache"})
# Files an operating system drops into folders people look at, in lower case.
OS_FILES = frozenset({".ds_store", "thumbs.db", "desktop.ini"})
_BYTECODE_SUFFIXES = (".pyc", ".pyo")
# Files a library keeps at its root about itself, which are not something to find in the Explorer.
_LIBRARY_FILES = frozenset(
    {
        "library.json",
        "README.md",
        "AGENTS.md",
        "LICENSE",
        "LICENSE.md",
        "LICENSE.txt",
        "pyproject.toml",
        "ruff.toml",
    }
)


@dataclass(frozen=True)
class Entry:
    """One thing in a folder."""

    # Relative to the folder asked about, with forward slashes.
    path: str
    # "dir", "file", "link" (a symlink or junction) or "repository" (a .git, not looked into).
    kind: str
    # Left behind by a tool or the operating system, so no reason to keep the folder.
    generated: bool
    # What about it changes when its contents do.
    stamp: str = ""


def _is_link(entry: os.DirEntry[str]) -> bool:
    """Whether `entry` is a symlink, or a Windows junction, which Python does not count as one."""
    if entry.is_symlink():
        return True
    junction = getattr(stat, "IO_REPARSE_TAG_MOUNT_POINT", None)
    return junction is not None and getattr(entry.stat(follow_symlinks=False), "st_reparse_tag", 0) == junction


def _scan(directory: str) -> list[os.DirEntry[str]]:
    with os.scandir(directory) as entries:
        return sorted(entries, key=lambda entry: entry.name)


def entries(folder: str, rel: str = "", cache: str = "") -> Iterator[Entry]:
    """Everything below `folder`, what a folder holds before the folder itself. Links are never followed.

    `cache` names the generated folder the walk is inside, if it is inside one. Raises OSError
    when something cannot be read, since what it holds is then unknown.
    """
    for item in _scan(os.path.join(folder, rel)):
        path = f"{rel}/{item.name}" if rel else item.name
        # Python writes nothing but bytecode into __pycache__, so anything else there is someone's file.
        in_tool_cache = cache not in ("", "__pycache__")
        if _is_link(item):
            yield Entry(path, "link", in_tool_cache, os.readlink(item.path))
        elif item.name == ".git" and not cache:
            yield Entry(path, "repository", False)
        elif item.is_dir(follow_symlinks=False):
            inside = cache or (item.name if item.name in CACHE_DIRS else "")
            below = list(entries(folder, path, inside))
            yield from below
            yield Entry(path, "dir", bool(inside) and all(entry.generated for entry in below))
        else:
            info = item.stat(follow_symlinks=False)
            regular = stat.S_ISREG(info.st_mode)
            if cache == "__pycache__":
                generated = regular and item.name.endswith(_BYTECODE_SUFFIXES)
            else:
                generated = in_tool_cache or (regular and item.name.lower() in OS_FILES)
            yield Entry(path, "file", generated, f"{info.st_size}:{info.st_mtime_ns}")


def is_empty(contents: list[Entry]) -> bool:
    """Whether a folder holding `contents` has nothing in it worth keeping."""
    return all(entry.generated or entry.kind == "dir" for entry in contents)


def fingerprint(contents: list[Entry]) -> str:
    """Changes whenever something worth keeping is added, removed or edited. Generated files are
    left out: a build between describing and deleting a folder writes bytecode into it."""
    digest = hashlib.sha256()
    for entry in sorted(contents, key=lambda entry: entry.path):
        if not entry.generated:
            digest.update(f"{entry.kind}\0{entry.path}\0{entry.stamp}\0".encode("utf-8", "surrogateescape"))
    return digest.hexdigest()


def empty_folders(root: Path) -> list[str]:
    """Every empty folder discovery would list under the library at `root`, as slash paths from it."""
    found: list[str] = []

    def scan(directory: str, rel: str) -> bool:
        """Whether `directory` is empty. Adds the empty folders below it to `found`."""
        empty = True
        try:
            for item in _scan(directory):
                if _is_link(item):
                    empty = False
                elif not item.is_dir(follow_symlinks=False):
                    empty = empty and item.is_file(follow_symlinks=False) and item.name.lower() in OS_FILES
                elif item.name in CACHE_DIRS:
                    empty = is_empty(list(entries(item.path, cache=item.name))) and empty
                elif discovery.is_skipped_dir(item.name, at_root=not rel):
                    empty = False
                else:
                    child = f"{rel}/{item.name}" if rel else item.name
                    if scan(item.path, child):
                        found.append(child)
                    else:
                        empty = False
        except OSError:
            return False
        return empty

    scan(str(root), "")
    return found


def other_files(root: Path, listed: Collection[str], own: Collection[str], known: Collection[str]) -> dict[str, int]:
    """How many files each folder the Explorer lists holds that it does not show, for those with any.

    Folders and files are slash paths from `root`, whose own is "". `listed` are the folders the Explorer
    lists; a folder it does not, such as assets/, has its files counted in the one that holds it. `own` are
    the folders of single models and helpers, whose files belong to that row and are not counted. `known`
    are the files the Explorer shows, with their presets files.
    """
    counts: dict[str, int] = {}

    def scan(directory: str, rel: str, counted_in: str | None) -> None:
        try:
            items = _scan(directory)
        except OSError:
            return
        for item in items:
            path = f"{rel}/{item.name}" if rel else item.name
            if item.name.startswith("."):
                continue
            if not _is_link(item) and item.is_dir(follow_symlinks=False):
                if discovery.is_skipped_dir(item.name, at_root=not rel):
                    continue
                scan(item.path, path, path if path in listed else None if path in own else counted_in)
            elif counted_in is not None and not (
                path in known or item.name == "__init__.py" or item.name.lower() in OS_FILES or path in _LIBRARY_FILES
            ):
                counts[counted_in] = counts.get(counted_in, 0) + 1

    scan(str(root), "", "")
    return counts
