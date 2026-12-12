#!/usr/bin/env python3
"""Put SliderCAD's settings into a state that is hard to reach by hand, for manual testing.

Some screens only appear in states that take a release, an upstream commit or a week of use to
reach: a library update, a newer SliderCAD. This tool edits SliderCAD's settings files to fake
them, and every command has a partner that undoes it.

    python tools/qa_state.py library-behind slidercad-models    # Manage Libraries offers Update
    python tools/qa_state.py library-current slidercad-models   # ...and back
    python tools/qa_state.py library-modified slidercad-models  # it offers Restore
    python tools/qa_state.py library-unmodified slidercad-models
    python tools/qa_state.py app-update                         # Settings offers a newer SliderCAD
    python tools/qa_state.py app-current

Quit SliderCAD first: it keeps its settings in memory and writes them back over these edits.
``--config-dir`` points at another settings folder; on Linux, launching the app with
``XDG_CONFIG_HOME`` set gives it a throwaway profile, and this tool reads the same variable.
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import urllib.request
from collections.abc import Callable
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

CONFIG_FILE = "config.json"
UPDATE_CACHE_FILE = "update-cache.json"
# Left in a library folder to change its contents; any file would do, this one explains itself.
MODIFIED_MARKER = "SLIDERCAD-QA-MODIFIED.txt"
# Newer than any real release, so every version-stamped build sees an update.
FAKE_RELEASE_TAG = "v999.0.0"
FAKE_RELEASE_URL = "https://github.com/slidercad/slidercad/releases/latest"

# Returns the newest commit SHAs of a GitHub repository's default branch, newest first.
CommitLister = Callable[[str, str], list[str]]


class QAStateError(Exception):
    """A state could not be set; the message says why, and nothing was written."""


def default_config_dir() -> Path:
    """SliderCAD's settings folder, found the way Go's os.UserConfigDir finds it."""
    if sys.platform == "win32":
        base = Path(os.environ["APPDATA"])
    elif sys.platform == "darwin":
        base = Path.home() / "Library" / "Application Support"
    else:
        xdg = os.environ.get("XDG_CONFIG_HOME", "")
        base = Path(xdg) if xdg else Path.home() / ".config"
    return base / "slidercad"


def read_json(path: Path) -> dict[str, Any]:
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        raise QAStateError(f"{path} does not exist") from None
    except json.JSONDecodeError as err:
        raise QAStateError(f"{path} is not valid JSON ({err}); left untouched") from None
    if not isinstance(data, dict):
        raise QAStateError(f"{path} does not hold a JSON object; left untouched")
    return data


def write_json(path: Path, data: dict[str, Any]) -> None:
    """Writes beside the file and renames over it, as the app does, so a crash leaves the old file."""
    tmp = path.with_name(f".{path.name}.qa-tmp")
    tmp.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    os.replace(tmp, path)


def tracked_library(config: dict[str, Any], library_id: str) -> dict[str, Any]:
    """The configured library with this ID, which must have been downloaded from GitHub."""
    libraries = config.get("libraries") or []
    for library in libraries:
        if library.get("id") == library_id:
            if not (library.get("origin") or {}).get("commit"):
                raise QAStateError(f"library {library_id!r} was not downloaded by SliderCAD, so it has no update state")
            return library
    known = ", ".join(lib.get("id", "?") for lib in libraries) or "none"
    raise QAStateError(f"no library with ID {library_id!r} (configured: {known})")


def github_commits(owner: str, repo: str) -> list[str]:
    url = f"https://api.github.com/repos/{owner}/{repo}/commits?per_page=2"
    request = urllib.request.Request(
        url, headers={"Accept": "application/vnd.github+json", "User-Agent": "slidercad-qa-state"}
    )
    with urllib.request.urlopen(request, timeout=15) as response:
        return [entry["sha"] for entry in json.load(response)]


def upstream_commits(library: dict[str, Any], list_commits: CommitLister) -> list[str]:
    source = library["origin"].get("source", "")
    host, _, path = source.partition("/")
    owner, _, repo = path.partition("/")
    if host != "github.com" or not owner or not repo:
        raise QAStateError(f"library {library['id']!r} has an origin this tool cannot read: {source!r}")
    try:
        return list_commits(owner, repo)
    except OSError as err:
        raise QAStateError(f"could not ask GitHub for {source}'s commits: {err}") from None


def set_library_commit(config_dir: Path, library_id: str, behind: bool, list_commits: CommitLister) -> str:
    """Records the library as installed at upstream's latest commit, or the one before it.

    The files are not touched, and the recorded tree hash still matches them, so the library
    reads as an untouched install of that commit: behind, it offers Update with a working
    Changes link; current, it offers nothing.
    """
    config_path = config_dir / CONFIG_FILE
    config = read_json(config_path)
    library = tracked_library(config, library_id)
    commits = upstream_commits(library, list_commits)
    if len(commits) < (2 if behind else 1):
        raise QAStateError(f"{library['origin']['source']} has too few commits to go back one")
    commit = commits[1] if behind else commits[0]
    library["origin"]["commit"] = commit
    write_json(config_path, config)
    return f"{library_id} is recorded as installed at {commit[:12]}" + (", one commit behind" if behind else "")


def set_library_modified(config_dir: Path, library_id: str, modified: bool) -> str:
    """Adds or removes a file in the library folder, so it no longer matches what was installed."""
    library = tracked_library(read_json(config_dir / CONFIG_FILE), library_id)
    marker = Path(library["path"]) / MODIFIED_MARKER
    if modified:
        marker.write_text(
            "Added by slidercad's tools/qa_state.py so this library reads as modified.\n"
            f"Remove it with: python tools/qa_state.py library-unmodified {library_id}\n",
            encoding="utf-8",
        )
        return f"added {marker}"
    if not marker.exists():
        return f"{marker} was not there; nothing to remove"
    marker.unlink()
    return f"removed {marker}"


def set_app_update(config_dir: Path, available: bool) -> str:
    """Caches a release newer than any build, or forgets the cached release.

    The cached answer is trusted for six hours, so the notice shows without a network check;
    a manual Check for Updates replaces it with the real answer. Only a build stamped with a
    version can see an update: a plain ``go build`` reports itself as ``dev``.
    """
    cache_path = config_dir / UPDATE_CACHE_FILE
    cache = read_json(cache_path) if cache_path.exists() else {}
    if available:
        now = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
        cache["app_release"] = {
            "tag_name": FAKE_RELEASE_TAG,
            "html_url": FAKE_RELEASE_URL,
            "published_at": now,
            "checked_at": now,
        }
        # A dismissed notice would hide the update this fakes.
        config_path = config_dir / CONFIG_FILE
        config = read_json(config_path)
        if config.pop("dismissed_app_version", None) is not None:
            write_json(config_path, config)
    else:
        cache.pop("app_release", None)
    write_json(cache_path, cache)
    if available:
        return f"cached release {FAKE_RELEASE_TAG}; a version-stamped build now offers it"
    return "forgot the cached release; the next check asks GitHub"


def main(argv: list[str] | None = None, list_commits: CommitLister = github_commits) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument(
        "--config-dir", type=Path, default=None, help="SliderCAD's settings folder (default: the app's own)"
    )
    commands = parser.add_subparsers(dest="command", required=True)
    for name, help_text in [
        ("library-behind", "record a downloaded library as one commit behind upstream"),
        ("library-current", "record a downloaded library as at upstream's latest commit"),
        ("library-modified", f"add {MODIFIED_MARKER} to a downloaded library"),
        ("library-unmodified", f"remove {MODIFIED_MARKER} again"),
    ]:
        commands.add_parser(name, help=help_text).add_argument("library_id", help="the library's ID in config.json")
    commands.add_parser("app-update", help="cache a fake newer SliderCAD release")
    commands.add_parser("app-current", help="forget the cached release")
    args = parser.parse_args(argv)

    config_dir: Path = args.config_dir or default_config_dir()
    try:
        match args.command:
            case "library-behind" | "library-current":
                done = set_library_commit(config_dir, args.library_id, args.command == "library-behind", list_commits)
            case "library-modified" | "library-unmodified":
                done = set_library_modified(config_dir, args.library_id, args.command == "library-modified")
            case "app-update" | "app-current":
                done = set_app_update(config_dir, args.command == "app-update")
    except QAStateError as err:
        print(f"qa_state: {err}", file=sys.stderr)
        return 1
    print(
        f"{done}.\nStart SliderCAD to see it. If it was running, quit it and run this again: it writes its settings back."
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
