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


def _add_current_argument(parser: argparse.ArgumentParser, help: str) -> None:
    parser.add_argument("--current", action="store_true", help=help)


def _add_layout_argument(parser: argparse.ArgumentParser, help: str) -> None:
    parser.add_argument("--layout", default=None, metavar="KEY", help=help)


def _add_write_arguments(parser: argparse.ArgumentParser) -> None:
    """What the commands that save values take alike."""
    _add_current_argument(parser, "Save what is on screen in SliderCAD: the open model's preset and unsaved values")
    parser.add_argument("--from", dest="preset", default=None, metavar="PRESET", help="Start from this preset's values")
    _add_with_argument(parser, "Save with this value changed, on top of what it starts from (repeatable)")
    parser.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")
    parser.add_argument(
        "--library",
        action="append",
        default=[],
        metavar="DIR",
        help="Additional library directory, whose models can be written to (repeatable)",
    )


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
        "targets", nargs="*", metavar="ID_OR_PATH", help="IDs from `list`, model files or folders to check"
    )
    _add_current_argument(
        check_parser, "Check the model that is open in SliderCAD, with only the preset and values on screen"
    )
    check_parser.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")
    check_parser.add_argument(
        "-q", "--quiet", action="store_true", help="Show only the files with warnings or errors, and the summary"
    )
    check_parser.add_argument("--preset", default=None, help="Check only Base or the named preset key")
    _add_with_argument(
        check_parser,
        "Check one model with this value changed, on top of --preset, --current or Base, "
        "instead of every preset (repeatable)",
    )
    check_parser.add_argument(
        "--no-build",
        action="store_true",
        help="Skip CAD geometry builds (still checks AST, imports, schemas, presets, and specs)",
    )
    check_parser.add_argument("--strict", action="store_true", help="Treat warnings as failures (exit 1)")
    check_parser.add_argument(
        "--print",
        dest="print_checks",
        action="store_true",
        help="Also warn about walls too thin to print, unsupported overhangs and long bridges; never a failure",
    )
    check_parser.add_argument(
        "--sliders",
        action="store_true",
        help="Also move every slider, switch and choice to its ends, one at a time, and build (slower)",
    )
    check_parser.add_argument(
        "--only",
        dest="only_paths",
        action="append",
        default=[],
        metavar="PATH",
        help="With --sliders, try only this parameter, or what is in this group (repeatable)",
    )
    check_parser.add_argument(
        "--timeout",
        type=float,
        default=30.0,
        metavar="SECONDS",
        help="With --sliders, stop a build that takes longer than this and report it (default: 30)",
    )
    check_parser.add_argument(
        "--preview",
        nargs="?",
        const="",
        default=None,
        metavar="FILE.png",
        help=(
            "Also draw what is built, as `preview` does, for one model and preset "
            "(default file: <temp>/slidercad-preview/<stem>.png)"
        ),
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
    _add_current_argument(show_parser, "Show the model that is open in SliderCAD, with the preset and values on screen")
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
    export_parser.add_argument("target", nargs="?", metavar="ID_OR_FILE", help=model_target)
    _add_current_argument(
        export_parser, "Export the model that is open in SliderCAD, with the preset and values on screen"
    )
    export_preset = export_parser.add_mutually_exclusive_group()
    export_preset.add_argument("--preset", default=None, help="Preset key to export (default: base)")
    export_preset.add_argument("--all-presets", action="store_true", help="Export Base and every other preset")
    _add_with_argument(
        export_parser,
        "Export with this value changed, on top of --preset, --current or Base; saves nothing (repeatable)",
    )
    _add_layout_argument(
        export_parser,
        "Export layout to export, or `assembled` (default: the one on screen with --current, else the first one)",
    )
    export_parser.add_argument(
        "--part",
        dest="parts",
        action="append",
        default=[],
        metavar="NAME",
        help="Export only the part with this name (repeatable)",
    )
    export_parser.add_argument("--separate", action="store_true", help="Write one file for each part")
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
    _add_current_argument(
        measure_parser, "Measure the model that is open in SliderCAD, with the preset and values on screen"
    )
    measure_parser.add_argument("--preset", default=None, help="Preset key to measure (default: base)")
    _add_with_argument(
        measure_parser, "Measure it with this value changed, on top of --preset, --current or Base (repeatable)"
    )
    _add_layout_argument(
        measure_parser, "Measure this export layout (default: the one on screen with --current, else `assembled`)"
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

    benchmark_parser = subparsers.add_parser(
        "benchmark",
        help="Time how long a model takes to open and to build again after edits, stage by stage",
    )
    benchmark_parser.add_argument("target", metavar="ID_OR_FILE", help=model_target)
    benchmark_parser.add_argument("--preset", default=None, help="Preset key to start from (default: base)")
    _add_with_argument(benchmark_parser, "Start with this value changed, on top of --preset or Base (repeatable)")
    benchmark_parser.add_argument(
        "--vary",
        action="append",
        default=[],
        metavar="PATH=VALUES",
        help=(
            "Edit this value and build, for each of VALUES: `6,7,8`, or `36:60:0.5` for every 0.5 from 36 to 60 "
            "(repeatable; without it, only opening the model is timed)"
        ),
    )
    benchmark_parser.add_argument(
        "--no-reuse", action="store_true", help="Build and mesh everything from scratch each time, to compare with"
    )
    benchmark_parser.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")
    benchmark_parser.add_argument(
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
    preview_parser.add_argument("target", nargs="?", metavar="ID_OR_FILE", help=model_target)
    _add_current_argument(
        preview_parser, "Draw the model that is open in SliderCAD, with the preset and values on screen"
    )
    preview_parser.add_argument("--preset", default=None, help="Preset key to preview (default: base)")
    _add_with_argument(
        preview_parser, "Draw it with this value changed, on top of --preset, --current or Base (repeatable)"
    )
    _add_layout_argument(
        preview_parser, "Draw this export layout (default: the one on screen with --current, else `assembled`)"
    )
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
        help="Image width in pixels, which the views share; all six make it two thirds as high (default: 1536)",
    )
    preview_parser.add_argument(
        "--section",
        dest="sections",
        action="append",
        default=None,
        metavar="AXIS[=MM]",
        help=(
            "Where the section view cuts: across x, y or z, at a position in mm "
            "(repeatable, for a view of each; default: y, through the middle)"
        ),
    )
    preview_parser.add_argument(
        "--views",
        default=None,
        metavar="VIEWS",
        help="Draw only these, larger: some of iso,front,right,below,top,section, separated by commas",
    )
    preview_parser.add_argument(
        "--focus",
        default=None,
        metavar="X,Y,Z",
        help="Zoom in on this point, in mm, with --radius (write --focus=-5,0,2 when X is negative)",
    )
    preview_parser.add_argument(
        "--radius", default=None, metavar="MM", help="How far around --focus each view shows, in mm"
    )
    preview_parser.add_argument(
        "--no-reference",
        action="store_true",
        help="Exclude reference() / show_reference() context geometry",
    )
    preview_parser.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")
    preview_parser.add_argument(
        "--library",
        action="append",
        default=[],
        metavar="DIR",
        help="Additional library directory for cross-library imports (repeatable)",
    )

    defaults_parser = subparsers.add_parser("defaults", help="Change a model's defaults, in its code")
    defaults_actions = defaults_parser.add_subparsers(dest="action", required=True)
    defaults_update = defaults_actions.add_parser(
        "update", help="Make these values the model's defaults, by editing its Params class"
    )
    defaults_update.add_argument("target", nargs="?", metavar="ID_OR_FILE", help="A model or component")
    defaults_update.add_argument("--dry-run", action="store_true", help="Show what would change, and write nothing")
    _add_write_arguments(defaults_update)

    preset_parser = subparsers.add_parser("preset", help="Add or change a preset")
    preset_actions = preset_parser.add_subparsers(dest="action", required=True)
    preset_save = preset_actions.add_parser(
        "save",
        help="Save values as a preset, a new one or one that is there",
        usage="%(prog)s (ID_OR_FILE | --current) KEY [options]",
    )
    preset_save.add_argument(
        "first",
        nargs="?",
        metavar="ID_OR_FILE",
        help="A model, component or spec, left out with --current",
    )
    preset_save.add_argument("second", nargs="?", metavar="KEY", help="The key of the preset")
    preset_save.add_argument("--label", default=None, metavar="TEXT", help="Its name (default: kept, or made from KEY)")
    preset_save.add_argument("--description", default=None, metavar="TEXT", help="What it is for (default: kept)")
    preset_save.add_argument(
        "--scope",
        choices=["library", "user"],
        default=None,
        help="Save in the library's presets or your own (default: where it is, else where SliderCAD puts new ones)",
    )
    _add_write_arguments(preset_save)

    doc_parser = subparsers.add_parser(
        "doc",
        help="Show the signature and docstring of a build123d or slidercad name, as installed",
    )
    doc_parser.add_argument(
        "symbol", metavar="SYMBOL", help="A public name, such as Box, Part.split, param or build123d.Box"
    )
    doc_parser.add_argument("--json", action="store_true", help="Emit machine-readable JSON output")

    return parser


def main(argv: Sequence[str] | None = None) -> int:
    """Run the SliderCAD headless CLI and return an exit code (0=ok, 1=check failure, 2=usage/setup error)."""
    sys.dont_write_bytecode = True
    _reconfigure_streams()

    import slidercad

    from . import (
        benchmark,
        check,
        current,
        defaults,
        doc,
        export,
        items,
        listing,
        measure,
        preset_save,
        preview,
        show,
        workspace,
    )

    parser = _build_parser([kind.plural for kind in items.KINDS])
    args = parser.parse_args(list(argv) if argv is not None else None)

    if args.version:
        version = os.environ.get("SLIDERCAD_VERSION", "").strip() or slidercad.__version__
        print(f"slidercad-cli {version}")
        return 0

    if not args.command:
        parser.print_help(sys.stderr)
        return 2

    if action := getattr(args, "action", None):
        args.command = f"{args.command} {action}"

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
        if args.command == "benchmark":
            return benchmark.run(args)
        if args.command == "preview":
            return preview.run(args)
        if args.command == "defaults update":
            return defaults.run(args)
        if args.command == "preset save":
            return preset_save.run(args)
        if args.command == "doc":
            return doc.run(args)
    except workspace.SetupError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 2
    except current.NothingOpen as exc:
        print(exc, file=sys.stderr)
        return 2

    parser.print_help(sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main())
