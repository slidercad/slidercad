#!/usr/bin/env python3
"""Write a release version into the packaging files before an installer is built.

The release tag is where SliderCAD's version is written down. The packaging files below must carry
it (Windows reads it from the executable's resources, macOS from Info.plist, the .deb and .rpm from
nfpm.yaml), so the committed copies hold 0.0.0 and
``.github/workflows/release.yml`` runs this script on each build runner before packaging:

    python tools/stamp_version.py v0.4.0          # a release tag
    python tools/stamp_version.py dev-1a2b3c4     # a dry run: stamps 0.0.0
    python tools/stamp_version.py --check v0.4.0  # validate only, print 0.4.0

The Python package has the same version, but it is not stamped: the release commit sets its
``__version__``, and ``--check`` fails when that differs from the tag.

Packaging formats take only a numeric X.Y.Z, so a pre-release suffix is dropped
(``v0.5.0-beta.1`` stamps 0.5.0) and a ``dev-`` build stamps 0.0.0. Anything else that is not a
version is an error, so a mistyped tag fails the release instead of shipping 0.0.0.

Every pattern must match exactly as often as expected: if a Wails template changes shape, this
script fails rather than leaving a file unstamped.
"""

from __future__ import annotations

import argparse
import re
import sys
from dataclasses import dataclass
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[1]

PLACEHOLDER = "0.0.0"
PACKAGE_INIT = "python/slidercad/__init__.py"
_PACKAGE_VERSION_RE = re.compile(r'(?m)^__version__\s*=\s*"([^"]+)"')
_RELEASE_RE = re.compile(r"^v?(\d+\.\d+\.\d+)(?:-[0-9A-Za-z.-]+)?$")


@dataclass(frozen=True)
class Target:
    path: str
    pattern: str
    count: int = 1
    # The Win32 assembly identity needs a four-part version.
    four_part: bool = False


TARGETS = (
    Target("build/config.yml", r'(?m)^(\s+version:\s*")[^"]*(")'),
    Target("build/windows/info.json", r'("file_version":\s*")[^"]*(")'),
    Target("build/windows/info.json", r'("ProductVersion":\s*")[^"]*(")'),
    # SliderCAD's own identity, not the Common-Controls dependency that also has a version.
    Target(
        "build/windows/wails.exe.manifest",
        r'(<assemblyIdentity\b[^>]*\bname="com\.slidercad\.app"[^>]*\bversion=")[^"]*(")',
        four_part=True,
    ),
    Target("build/windows/nsis/wails_tools.nsh", r'(!define INFO_PRODUCTVERSION ")[^"]*(")'),
    Target("build/linux/nfpm/nfpm.yaml", r'(?m)^(version:\s*")[^"]*(")'),
    *(
        Target(plist, r"(<key>CFBundle(?:ShortVersionString|Version)</key>\s*<string>)[^<]*(</string>)", count=2)
        for plist in ("build/darwin/Info.plist", "build/darwin/Info.dev.plist")
    ),
)


def numeric_version(version: str) -> str:
    """Return the X.Y.Z to stamp for a tag or build version."""
    if version.startswith("dev-") or version == PLACEHOLDER:
        return PLACEHOLDER
    match = _RELEASE_RE.match(version)
    if not match:
        raise ValueError(f"{version!r} is not a release version (vX.Y.Z) or a dev- build")
    return match.group(1)


def check_package_version(root: Path, numeric: str) -> None:
    """Fail unless the Python package under ``root`` has the release's version."""
    match = _PACKAGE_VERSION_RE.search((root / PACKAGE_INIT).read_text(encoding="utf-8"))
    found = match.group(1) if match else "no version"
    if found != numeric:
        raise ValueError(f"{PACKAGE_INIT} has {found}, not {numeric}: set __version__ in the release commit")


def stamp(root: Path, version: str) -> list[str]:
    """Write the numeric form of ``version`` into every target under ``root``; return the paths."""
    numeric = numeric_version(version)
    texts: dict[str, str] = {}
    for target in TARGETS:
        text = texts.get(target.path)
        if text is None:
            with open(root / target.path, encoding="utf-8", newline="") as f:
                text = f.read()
        value = f"{numeric}.0" if target.four_part else numeric
        text, n = re.subn(target.pattern, lambda m, v=value: f"{m.group(1)}{v}{m.group(2)}", text)
        if n != target.count:
            raise ValueError(f"{target.path}: expected {target.count} version field(s), found {n}")
        texts[target.path] = text
    for rel, text in texts.items():
        # newline="" on both read and write keeps each file's line endings.
        with open(root / rel, "w", encoding="utf-8", newline="") as f:
            f.write(text)
    return list(texts)


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Stamp a release version into the packaging files.")
    parser.add_argument("version", help="a release tag (v0.4.0) or a dev- build version")
    parser.add_argument(
        "--check",
        action="store_true",
        help="only validate the version, against the Python package's too, and print what would be stamped",
    )
    args = parser.parse_args(argv)
    try:
        numeric = numeric_version(args.version)
        if args.check:
            if numeric != PLACEHOLDER:
                check_package_version(REPO_ROOT, numeric)
            print(numeric)
            return 0
        paths = stamp(REPO_ROOT, args.version)
    except (OSError, ValueError) as exc:
        print(f"stamp_version: {exc}", file=sys.stderr)
        return 1
    print(f"Stamped {numeric} into {len(paths)} packaging files")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
