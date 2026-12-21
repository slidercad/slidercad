#!/usr/bin/env python3
"""Mirror the demo library from a slidercad-models checkout, or check that it matches.

The demo library in ``examples/demo_library`` is not a separate, simplified model: it is the
same Gridfinity bin the reference library ships, so that a user who downloads
``slidercad-models`` next finds what the demo already taught them. That only holds if the files
stay byte-identical, and they live in two repositories, so this script is how they are kept so.

    python tools/sync_demo_library.py --check            # fail if anything has drifted
    python tools/sync_demo_library.py                    # copy upstream over the demo, and pin it
    python tools/sync_demo_library.py --models-repo PATH # non-default checkout location

Syncing also records the checkout's commit in ``tools/slidercad-models.lock``. CI checks out that
commit, never the library's moving ``main``, so a merge in one repository cannot turn the other's
CI red. Run a sync to move the pin even when no mirrored file changed.

With no ``--models-repo``, the sibling directory ``../slidercad-models`` is used. When the
checkout is absent, ``--check`` reports that and exits 0, so CI stays green on a machine that
only has this repository; ``slidercad_worker/tests/test_demo_library_parity.py`` covers what can be
checked from here alone.
"""

from __future__ import annotations

import argparse
import shutil
import subprocess
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[1]
DEMO = REPO_ROOT / "examples" / "demo_library"
LOCK = REPO_ROOT / "tools" / "slidercad-models.lock"
LOCK_HEADER = """\
# The slidercad-models commit CI tests this repository against: the source of the mirrored demo
# library and the reference library the e2e suite uses. tools/sync_demo_library.py writes it.
"""

# Mirrored file -> path in the slidercad-models checkout. The demo carries the bin, the three
# components it imports and the magnet spec its base links; the library's other models stay upstream.
MIRRORED: dict[str, str] = {
    "gridfinity_bin/gridfinity_bin.py": "gridfinity_bin/gridfinity_bin.py",
    "gridfinity_bin/presets.json": "gridfinity_bin/presets.json",
    "gridfinity_bin/README.md": "gridfinity_bin/README.md",
    "components/gridfinity_base/__init__.py": "components/gridfinity_base/__init__.py",
    "components/gridfinity_base/gridfinity_base.py": "components/gridfinity_base/gridfinity_base.py",
    "components/gridfinity_base/presets.json": "components/gridfinity_base/presets.json",
    "components/gridfinity_label_holder/__init__.py": "components/gridfinity_label_holder/__init__.py",
    "components/gridfinity_label_holder/gridfinity_label_holder.py": "components/gridfinity_label_holder/gridfinity_label_holder.py",
    "components/gridfinity_label_holder/presets.json": "components/gridfinity_label_holder/presets.json",
    "components/gridfinity_stacking_lip/__init__.py": "components/gridfinity_stacking_lip/__init__.py",
    "components/gridfinity_stacking_lip/gridfinity_stacking_lip.py": "components/gridfinity_stacking_lip/gridfinity_stacking_lip.py",
    "components/gridfinity_stacking_lip/presets.json": "components/gridfinity_stacking_lip/presets.json",
    "specs/magnet_disc/__init__.py": "specs/magnet_disc/__init__.py",
    "specs/magnet_disc/magnet_disc.py": "specs/magnet_disc/magnet_disc.py",
    "specs/magnet_disc/presets.json": "specs/magnet_disc/presets.json",
}


def pinned_commit() -> str:
    """Return the commit recorded in the lock file."""
    lines = [ln.strip() for ln in LOCK.read_text(encoding="utf-8").splitlines()]
    return next(ln for ln in lines if ln and not ln.startswith("#"))


def git(upstream: Path, *args: str) -> str:
    return subprocess.run(
        ["git", "-C", str(upstream), *args], check=True, capture_output=True, text=True
    ).stdout.strip()


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--check", action="store_true", help="report drift instead of copying")
    ap.add_argument(
        "--models-repo",
        type=Path,
        help="path to the slidercad-models checkout (default: ../slidercad-models)",
    )
    args = ap.parse_args()

    # A path the caller named must exist; only the implicit sibling checkout is optional.
    upstream: Path = args.models_repo or REPO_ROOT.parent / "slidercad-models"
    if not upstream.is_dir():
        print(f"no slidercad-models checkout at {upstream}; nothing to compare against")
        return 1 if args.models_repo else 0

    head = git(upstream, "rev-parse", "HEAD")
    if not args.check:
        # The pin names a commit, so the bytes copied must be that commit's.
        uncommitted = git(upstream, "status", "--porcelain", "--", *MIRRORED.values())
        if uncommitted:
            print(f"ERROR commit these in {upstream} first; CI checks out the pinned commit:", file=sys.stderr)
            print(uncommitted, file=sys.stderr)
            return 1

    drifted: list[str] = []
    absent: list[str] = []
    for rel, up_rel in MIRRORED.items():
        src = upstream / up_rel
        dst = DEMO / rel
        if not src.is_file():
            absent.append(up_rel)
            continue
        same = dst.is_file() and src.read_bytes() == dst.read_bytes()
        if same:
            continue
        drifted.append(rel)
        if not args.check:
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(src, dst)

    if absent:
        print(f"ERROR missing upstream files in {upstream}:", file=sys.stderr)
        for rel in absent:
            print(f"  {rel}", file=sys.stderr)
        return 1

    if args.check:
        if drifted:
            print("ERROR the demo library has drifted from slidercad-models:", file=sys.stderr)
            for rel in drifted:
                print(f"  {rel}", file=sys.stderr)
            print("\nRun: python tools/sync_demo_library.py", file=sys.stderr)
            return 1
        print(f"demo library matches {upstream} ({len(MIRRORED)} files)")
        if head != pinned_commit():
            print(f"CI tests slidercad-models at {pinned_commit()[:12]}, not {head[:12]}; sync to move the pin")
        return 0

    if drifted:
        print(f"synced {len(drifted)} file(s) from {upstream}:")
        for rel in drifted:
            print(f"  {rel}")
    else:
        print(f"demo library already matches {upstream} ({len(MIRRORED)} files)")
    if head != pinned_commit():
        LOCK.write_text(LOCK_HEADER + head + "\n", encoding="utf-8")
        print(f"pinned slidercad-models at {head[:12]}; push that commit there so CI can fetch it")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
