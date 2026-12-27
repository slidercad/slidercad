"""Entry point: python -m slidercad_cli <command> ..."""

from __future__ import annotations

import sys

# Model code is imported from library folders; never leave __pycache__ behind in them.
sys.dont_write_bytecode = True

import argparse
import os
from collections.abc import Sequence


def _reconfigure_streams() -> None:
    """Write UTF-8 wherever the output goes: piped on Windows, it would be the system's code page."""
    for stream in (sys.stdout, sys.stderr):
        reconfigure = getattr(stream, "reconfigure", None)
        if callable(reconfigure):
            try:
                reconfigure(encoding="utf-8", errors="replace")
            except Exception:
                pass


def _add_with_argument(parser: argparse.ArgumentParser, help: str) -> None:
    parser.add_argument("--with", dest="settings", action="append", default=[], metavar="PATH=VALUE", help=help)


def _build_parser(kinds: Sequence[str]) -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="slidercad-cli",
        description="Validate and inspect SliderCAD model libraries without launching the desktop app.",
        epilog=(
            "Presets are the ones SliderCAD shows: the library's (presets.json / <stem>.presets.json), "
            "and the user's own, which it keeps in its settings folder."
        ),
    )
    parser.add_argument("--version", action="store_true", help="Print the SliderCAD CLI version and exit")

    subparsers = parser.add_subparsers(dest="command")
    model_target = "An ID from `list`, a model's file or its folder"

    check_parser = subparsers.add_parser(
        "check",
        help="Validate discovery, side-effect-free imports, schemas, presets, and geometry",
        epilog=(
            "Problems in the user's own presets are warnings that never fail the check, unless "
            "--preset names the preset."
        ),
    )
    check_parser.add_argument(
        "targets", nargs="+", metavar="ID_OR_PATH", help="IDs from `list`, model files or folders to check"
    )
    check_parser.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")
    check_parser.add_argument("--preset", default=None, help="Check only Base or the named preset key")
    _add_with_argument(
        check_parser,
        "Check one model with this value changed, on top of --preset or Base, instead of every preset (repeatable)",
    )
    check_parser.add_argument(
        "--no-build",
        action="store_true",
        help="Skip CAD geometry builds (still checks AST, imports, schemas, presets, and specs)",
    )
    check_parser.add_argument("--strict", action="store_true", help="Treat warnings as failures (exit 1)")
    check_parser.add_argument(
        "--sliders",
        action="store_true",
        help="Also move every slider, switch and choice to its ends, one at a time, and build (slower)",
    )
    check_parser.add_argument(
        "--library",
        action="append",
        default=[],
        metavar="DIR",
        help="Additional library directory for cross-library imports (repeatable)",
    )

    list_parser = subparsers.add_parser(
        "list",
        help="List what is in your libraries: models, components, specs, helpers and scripts",
    )
    list_parser.add_argument(
        "what",
        nargs="?",
        choices=["libraries", *kinds],
        metavar="WHAT",
        help=f"Only this: libraries, {', '.join(kinds)} (default: everything)",
    )
    list_parser.add_argument("--in", dest="folder", default=None, metavar="DIR", help="Only what is in this folder")
    list_fmt = list_parser.add_mutually_exclusive_group()
    list_fmt.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")
    list_fmt.add_argument("--markdown", action="store_true", help="Emit a catalog for a library's README")
    list_parser.add_argument(
        "--library",
        action="append",
        default=[],
        metavar="DIR",
        help="Additional library directory to list (repeatable)",
    )

    show_parser = subparsers.add_parser(
        "show",
        help="Show one item in full: its parameters, presets and links, or what a helper defines",
    )
    show_parser.add_argument("target", nargs="?", help="An ID from `list`, or a file")
    show_parser.add_argument(
        "--current",
        action="store_true",
        help="Show the model that is open in SliderCAD, with the preset and values on screen",
    )
    show_parser.add_argument(
        "--preset", default=None, help="Also show the limits, visibility and spec presets this preset gives"
    )
    _add_with_argument(
        show_parser,
        "The same as if this value were changed, on top of --preset, --current or Base; saves nothing (repeatable)",
    )
    show_parser.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")
    show_parser.add_argument(
        "--library",
        action="append",
        default=[],
        metavar="DIR",
        help="Additional library directory for cross-library imports (repeatable)",
    )

    export_parser = subparsers.add_parser(
        "export",
        help="Export a model to STL, STEP, or 3MF",
    )
    export_parser.add_argument("target", metavar="ID_OR_FILE", help=model_target)
    export_preset = export_parser.add_mutually_exclusive_group()
    export_preset.add_argument("--preset", default=None, help="Preset key to export (default: base)")
    export_preset.add_argument("--all-presets", action="store_true", help="Export Base and every other preset")
    _add_with_argument(
        export_parser, "Export with this value changed, on top of --preset or Base; saves nothing (repeatable)"
    )
    export_parser.add_argument(
        "--format",
        dest="formats",
        action="append",
        choices=["stl", "step", "stp", "3mf"],
        default=None,
        help="Export format (repeatable; default: stl)",
    )
    export_parser.add_argument(
        "--quality",
        choices=["draft", "standard", "fine"],
        default="standard",
        help="Mesh tessellation quality for STL/3MF (default: standard)",
    )
    export_parser.add_argument(
        "--out",
        default=None,
        metavar="DIR",
        help="Output directory (default: the export folder set in SliderCAD, else <library_root>/exports/)",
    )
    export_parser.add_argument(
        "--library",
        action="append",
        default=[],
        metavar="DIR",
        help="Additional library directory for cross-library imports (repeatable)",
    )

    measure_parser = subparsers.add_parser(
        "measure",
        help="Measure a model exactly: sizes, bed contact, clearances, overlaps and hole diameters",
    )
    measure_parser.add_argument("target", nargs="?", metavar="ID_OR_FILE", help=model_target)
    measure_parser.add_argument(
        "--current",
        action="store_true",
        help="Measure the model that is open in SliderCAD, with the preset and values on screen",
    )
    measure_parser.add_argument("--preset", default=None, help="Preset key to measure (default: base)")
    _add_with_argument(
        measure_parser, "Measure it with this value changed, on top of --preset, --current or Base (repeatable)"
    )
    measure_parser.add_argument(
        "--holes",
        action="store_true",
        help="Also list every cylindrical face: holes, pins and rounded edges, with their diameters",
    )
    measure_parser.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")
    measure_parser.add_argument(
        "--library",
        action="append",
        default=[],
        metavar="DIR",
        help="Additional library directory for cross-library imports (repeatable)",
    )

    preview_parser = subparsers.add_parser(
        "preview",
        help="Render a PNG of a model: six views, with one from below and a section",
    )
    preview_parser.add_argument("target", metavar="ID_OR_FILE", help=model_target)
    preview_parser.add_argument("--preset", default=None, help="Preset key to preview (default: base)")
    _add_with_argument(preview_parser, "Draw it with this value changed, on top of --preset or Base (repeatable)")
    preview_parser.add_argument(
        "--out",
        default=None,
        metavar="FILE.png",
        help="Output PNG path (default: <temp>/slidercad-preview/<stem>.png)",
    )
    preview_parser.add_argument(
        "--size",
        type=int,
        default=1536,
        metavar="PX",
        help="Image width in pixels; its height is two thirds of it (default: 1536)",
    )
    preview_parser.add_argument(
        "--section",
        default=None,
        metavar="AXIS[=MM]",
        help="Where the section view cuts: across x, y or z, at a position in mm (default: y, through the middle)",
    )
    preview_parser.add_argument(
        "--no-reference",
        action="store_true",
        help="Exclude preview_<stem> / show_reference() context geometry",
    )
    preview_parser.add_argument(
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

    import slidercad

    from . import check, export, items, listing, measure, preview, show, workspace

    parser = _build_parser([kind.plural for kind in items.KINDS])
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
        if args.command == "list":
            return listing.run(args)
        if args.command == "show":
            return show.run(args)
        if args.command == "export":
            return export.run(args)
        if args.command == "measure":
            return measure.run(args)
        if args.command == "preview":
            return preview.run(args)
    except workspace.SetupError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 2

    parser.print_help(sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main())
