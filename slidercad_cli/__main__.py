"""Entry point: python -m slidercad_cli <command> ..."""

from __future__ import annotations

import sys

# Model code is imported from library folders; never leave __pycache__ behind in them.
sys.dont_write_bytecode = True

import argparse
import os
from collections.abc import Sequence

from slidercad_worker import bootstrap


def _reconfigure_streams() -> None:
    for stream in (sys.stdout, sys.stderr):
        reconfigure = getattr(stream, "reconfigure", None)
        if callable(reconfigure):
            try:
                reconfigure(errors="replace")
            except Exception:
                pass


def _build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="slidercad-cli",
        description="Validate and inspect SliderCAD model libraries without launching the desktop app.",
        epilog=(
            "Note: only project-scope presets (presets.json / <stem>.presets.json) are checked; "
            "user-scope presets stored in SliderCAD's config folder are ignored."
        ),
    )
    parser.add_argument("--version", action="store_true", help="Print the SliderCAD CLI version and exit")

    subparsers = parser.add_subparsers(dest="command")

    check_parser = subparsers.add_parser(
        "check",
        help="Validate discovery, side-effect-free imports, schemas, presets, and geometry",
        epilog=(
            "Note: checks project-scope presets beside each model only; user-scope presets stored "
            "in SliderCAD's config folder are not checked."
        ),
    )
    check_parser.add_argument("paths", nargs="+", help="Model file(s) or library folder(s) to check")
    check_parser.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")
    check_parser.add_argument("--preset", default=None, help="Check only Base or the named preset key")
    check_parser.add_argument(
        "--no-build",
        action="store_true",
        help="Skip CAD geometry builds (still checks AST, imports, schemas, presets, and specs)",
    )
    check_parser.add_argument("--strict", action="store_true", help="Treat warnings as failures (exit 1)")
    check_parser.add_argument(
        "--library",
        action="append",
        default=[],
        metavar="DIR",
        help="Additional library directory for cross-library imports (repeatable)",
    )

    info_parser = subparsers.add_parser(
        "info",
        help="Show configured libraries, discovered models, presets, and component links",
        epilog="Note: reports project-scope presets only; user-scope presets are not included.",
    )
    info_parser.add_argument("path", nargs="?", default=None, help="Optional model file or library folder")
    info_fmt = info_parser.add_mutually_exclusive_group()
    info_fmt.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")
    info_fmt.add_argument("--markdown", action="store_true", help="Emit a Model Catalog markdown table")
    info_parser.add_argument(
        "--library",
        action="append",
        default=[],
        metavar="DIR",
        help="Additional library directory for cross-library imports (repeatable)",
    )

    return parser


def main(argv: Sequence[str] | None = None) -> int:
    """Run the SliderCAD headless CLI and return an exit code (0=ok, 1=check failure, 2=usage/setup error)."""
    sys.dont_write_bytecode = True
    _reconfigure_streams()
    bootstrap.ensure_bundled_sdk(os.environ.get("SLIDERCAD_SDK_DIR") or None)

    import slidercad

    from . import check, info, workspace

    parser = _build_parser()
    args = parser.parse_args(list(argv) if argv is not None else None)

    if args.version:
        version = os.environ.get("SLIDERCAD_VERSION", "").strip() or slidercad.__version__
        print(f"slidercad-cli {version}")
        return 0

    if not args.command:
        parser.print_help(sys.stderr)
        return 2

    try:
        if args.command == "check":
            return check.run(args)
        if args.command == "info":
            return info.run(args)
    except workspace.SetupError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 2

    parser.print_help(sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main())
