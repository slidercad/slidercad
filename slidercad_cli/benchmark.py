"""`slidercad-cli benchmark`: how long a model takes to open, and to build again after each edit."""

from __future__ import annotations

import argparse
import json
import math
import statistics
import sys
import time
from collections.abc import Iterator, Mapping, Sequence
from decimal import Decimal, InvalidOperation
from pathlib import Path
from typing import Any, NamedTuple

from slidercad_worker import cad_warmup, http_api
from slidercad_worker.state import WorkerState

from . import evaluate, items, workspace

# More edits than this in one range is a slip of the step rather than a session worth waiting for.
MAX_VALUES = 1000

STAGES = ("parts_ms", "reference_ms", "mesh_ms")
_REUSE = ("components_reused", "components_built", "meshes_reused", "meshes_built")


class Edit(NamedTuple):
    label: str  # `hook.reach=40`, or `open` for opening the model
    params: dict[str, Any]


def varied_values(vary: str) -> list[str]:
    """`PATH=6,7` or `PATH=36:60:0.5` as a `PATH=VALUE` for each value. Raises SetupError when it is neither."""
    path, equals, text = vary.partition("=")
    if not equals or not path.strip() or not text.strip():
        raise workspace.SetupError(f"--vary takes PATH=VALUES, got {vary!r}")
    bounds = text.split(":")
    if len(bounds) != 3:
        return [f"{path}={value.strip()}" for value in text.split(",")]
    try:
        start, stop, step = (Decimal(bound.strip()) for bound in bounds)
    except InvalidOperation:
        raise workspace.SetupError(f"--vary {path}: a range is START:STOP:STEP in numbers, got {text!r}") from None
    if not (start.is_finite() and stop.is_finite() and step.is_finite()):
        raise workspace.SetupError(f"--vary {path}: range bounds and step must be finite numbers, got {text!r}")
    if step == 0:
        raise workspace.SetupError(f"--vary {path}: step cannot be 0 in {text!r}")
    if (stop - start) * step < 0:
        raise workspace.SetupError(f"--vary {path}: step {step} moves away from {stop} starting at {start}")
    count = int((stop - start) / step) + 1
    if not 0 < count <= MAX_VALUES:
        raise workspace.SetupError(f"--vary {path}: {text} has to give 1 to {MAX_VALUES} values")
    return [f"{path}={start + step * index}" for index in range(count)]


def resident_mb() -> float | None:
    """The memory this process has in use, or None where the system does not say (anywhere but on Linux)."""
    try:
        for line in Path("/proc/self/status").read_text(encoding="utf-8").splitlines():
            if line.startswith("VmRSS:"):
                return round(int(line.split()[1]) / 1024, 1)
    except (OSError, ValueError, IndexError):
        pass
    return None


def cache_mb(state: WorkerState) -> float:
    """How much of the worker's memory holds what it may use again, as it counts that against its limits."""
    return round(state.cache_bytes() / 1024 / 1024, 1)


class Screen(NamedTuple):
    """The keys of the meshes that the app shows, which are those it has."""

    parts: tuple[str, ...] = ()
    reference: tuple[str, ...] = ()

    def after(self, answer: Mapping[str, Any]) -> Screen:
        """What it shows after an answer. Reference geometry stays until its replacement is there."""
        reference_ids = set(answer.get("reference_part_ids", ()))
        keys = [(part["mesh"], part.get("id") in reference_ids) for part in answer["shapes"].get("parts", ())]
        parts, reference = (tuple(key for key, is_reference in keys if is_reference is each) for each in (False, True))
        return Screen(parts, self.reference if answer.get("reference_pending") else reference)


def time_build(
    state: WorkerState, model_id: str, edit: Edit, screen: Screen, *, reuse: bool = True
) -> tuple[dict[str, Any], Screen]:
    """Build one edit as the app asks for it, and return what it took with what is then on screen.

    The app asks for the parts first and for slow reference geometry after them, and says which meshes it
    has. Without `reuse`, everything is asked for at once and made from scratch.
    """
    row: dict[str, Any] = {"edit": edit.label, "parts_shown_ms": 0.0, "total_ms": 0.0, "sent_bytes": 0}
    row |= dict.fromkeys((*STAGES, *_REUSE), 0)
    if not reuse:
        state.clear_caches()
    started = time.perf_counter()
    pending, first, parts_shown = True, True, 0
    while pending:
        answer = state.render(
            model_id,
            edit.params,
            defer_reference=reuse and first,
            known_meshes=(*screen.parts, *screen.reference) if reuse else (),
        )
        elapsed = (time.perf_counter() - started) * 1000.0
        if warning := answer.get("preview_warning"):
            return {"edit": edit.label, "error": str(warning)}, Screen()
        pending = bool(answer.get("reference_pending"))
        stages, reused = answer.get("stages") or {}, answer.get("reuse") or {}
        row["parts_ms"] += stages.get("parts_ms", 0.0)
        row["reference_ms"] += stages.get("reference_ms", 0.0)
        row["mesh_ms"] += answer["tessellate_time_ms"]
        for name in ("components_reused", "components_built", "meshes_built"):
            row[name] += reused.get(name, 0)
        # The answer with the reference geometry has the parts in it again.
        row["meshes_reused"] += max(0, reused.get("meshes_reused", 0) - parts_shown)
        if first:
            row["parts_shown_ms"] = elapsed
            row["cached"] = bool(answer["cached"])
        row["total_ms"] = elapsed
        # Measuring what is sent is not part of what a build takes.
        before = time.perf_counter()
        row["sent_bytes"] += len(http_api.encoded(answer))
        screen = screen.after(answer)
        parts_shown = len(screen.parts)
        started += time.perf_counter() - before
        first = False
    for name in ("parts_shown_ms", "total_ms", *STAGES):
        row[name] = round(row[name], 1)
    row["memory_mb"] = resident_mb()
    row["cache_mb"] = cache_mb(state)
    return row, screen


def time_builds(state: WorkerState, model_id: str, edits: Sequence[Edit], *, reuse: bool) -> Iterator[dict[str, Any]]:
    """What each edit took, in order. One that fails has only its `error`, and the next goes on from there."""
    screen = Screen()
    for edit in edits:
        try:
            row, screen = time_build(state, model_id, edit, screen, reuse=reuse)
        except Exception as exc:
            row, screen = {"edit": edit.label, "error": f"{type(exc).__name__}: {exc}"}, Screen()
        yield row


def summarize(rows: Sequence[Mapping[str, Any]]) -> dict[str, Any] | None:
    """The edits taken together, without the opening and those that failed or that were built before."""
    edits = [row for row in rows[1:] if "error" not in row and not row["cached"]]
    if not edits:
        return None
    totals = sorted(row["total_ms"] for row in edits)
    summary: dict[str, Any] = {
        "edits": len(edits),
        "median_ms": round(statistics.median(totals), 1),
        "p90_ms": totals[math.ceil(len(totals) * 0.9) - 1],
        "max_ms": totals[-1],
        "median_parts_shown_ms": round(statistics.median(row["parts_shown_ms"] for row in edits), 1),
        "cache_mb_max": max(row["cache_mb"] for row in edits),
    }
    memory = [row["memory_mb"] for row in edits if row["memory_mb"] is not None]
    if memory:
        # Halfway and at the end: a session that keeps growing shows here.
        summary |= {"memory_mb_half": memory[len(memory) // 2], "memory_mb_end": memory[-1]}
    return summary


_COLUMNS = (
    ("parts shown", "parts_shown_ms"),
    ("total", "total_ms"),
    ("parts", "parts_ms"),
    ("reference", "reference_ms"),
    ("meshing", "mesh_ms"),
)


def format_row(row: Mapping[str, Any], width: int) -> str:
    if "error" in row:
        return f"{row['edit']:<{width}}  failed: {row['error'].splitlines()[0]}"
    times = "".join(f"{row[key]:>{max(len(title), 8) + 2}.0f}" for title, key in _COLUMNS)
    components = f"{row['components_reused']}/{row['components_reused'] + row['components_built']}"
    meshes = f"{row['meshes_reused']}/{row['meshes_reused'] + row['meshes_built']}"
    memory = "-" if row["memory_mb"] is None else f"{row['memory_mb']:.0f}"
    sent = f"{row['sent_bytes'] / 1024:.0f}"
    note = "  cached" if row["cached"] else ""
    return f"{row['edit']:<{width}}{times}{components:>12}{meshes:>8}{sent:>9}{memory:>8}{note}"


def format_header(width: int) -> str:
    times = "".join(f"{title:>{max(len(title), 8) + 2}}" for title, _ in _COLUMNS)
    return f"{'times in ms':<{width}}{times}{'components':>12}{'meshes':>8}{'sent KB':>9}{'MB used':>8}"


def format_summary(summary: Mapping[str, Any]) -> str:
    speed = (
        f"{summary['edits']} edits: median {summary['median_ms']:.0f} ms, 90% within {summary['p90_ms']:.0f} ms, "
        f"slowest {summary['max_ms']:.0f} ms; parts shown after {summary['median_parts_shown_ms']:.0f} ms (median)"
    )
    if "memory_mb_end" not in summary:
        return speed
    return f"{speed}\nmemory: {summary['memory_mb_half']:.0f} MB halfway, {summary['memory_mb_end']:.0f} MB at the end"


def run(args: argparse.Namespace) -> int:
    """Execute `slidercad-cli benchmark` and return an exit code."""
    variations = [setting for vary in args.vary for setting in varied_values(vary)]
    state, [target] = items.open_targets([args.target], args.library)
    state.components.enabled = reuse = not args.no_reuse
    meta, lib_root = workspace.resolve_single_model(state, target)
    model_id = str(meta["id"])

    with workspace.model_output_to_stderr() as stdout:
        cad_warmup.wait()
        if not cad_warmup.HAS_BUILD123D:
            raise workspace.SetupError(f"build123d is not available in {sys.executable}")
        try:
            settings = [[*args.settings], *([*args.settings, varied] for varied in variations)]
            cases = [evaluate.case_with(state, meta, args.preset, each).case for each in settings]
        except workspace.SetupError:
            raise
        except Exception as exc:
            workspace.print_failure(workspace.resolve_failure(state, exc, lib_root))
            return 1
        # Reading the values imported the model and all that it uses, which opening it includes.
        state.reload_project()

        edits = [Edit(label, case.params) for label, case in zip(["open", *variations], cases, strict=True)]
        width = max(len(edit.label) for edit in edits) + 2
        rows = []
        for row in time_builds(state, model_id, edits, reuse=reuse):
            if not args.json:
                if not rows:
                    print(f"{meta['name']} ({model_id})\n\n{format_header(max(width, 13))}", file=stdout)
                print(format_row(row, max(width, 13)), file=stdout, flush=True)
            rows.append(row)

    summary = summarize(rows)
    if args.json:
        payload = {
            "version": 1,
            "id": model_id,
            "name": str(meta["name"]),
            "preset": cases[0].key,
            "with": args.settings,
            "reuse": reuse,
            "builds": rows,
            "summary": summary,
        }
        print(json.dumps(payload, indent=2, ensure_ascii=False))
    elif summary:
        print(f"\n{format_summary(summary)}")
    return 1 if any("error" in row for row in rows) else 0
