"""Errors that carry an HTTP status back to the Go supervisor."""

from __future__ import annotations

import re
import traceback
from collections.abc import Sequence
from pathlib import Path
from typing import Any

from . import discovery


class HttpError(Exception):
    def __init__(self, status: int, message: str, extra: dict[str, Any] | None = None) -> None:
        super().__init__(message)
        self.status = status
        self.message = message
        self.extra = extra or {}


def refused(status: int, code: str, message: str) -> HttpError:
    """An HttpError with a `code` that tells Go, and through it the page, which refusal it is."""
    return HttpError(status, message, {"code": code})


class LayoutError(Exception):
    """An export layout failed on parts that did build. `original` is what it raised."""

    def __init__(self, layout: str, original: Exception) -> None:
        super().__init__(str(original))
        self.layout = layout
        self.original = original


_OUTPUT = "slidercad_build_output"


def set_output(exc: Exception, output: str) -> None:
    """Keep with `exc` what the model printed before it failed."""
    setattr(exc.original if isinstance(exc, LayoutError) else exc, _OUTPUT, output)


def output_of(exc: Exception) -> str:
    """What `set_output` kept with `exc`, or "" without any."""
    return getattr(exc.original if isinstance(exc, LayoutError) else exc, _OUTPUT, "")


_OCCT_NOT_DONE = ("StdFail_NotDone", "Standard_Failure", "Standard_ConstructionError")
_EMPTY_RESULT = re.compile(
    r"\bempty (shape|solid|compound|result|part|boolean)\b|\bnothing (left|remains)\b", re.IGNORECASE
)
_NULL_OR_INVALID = re.compile(
    r"null ?(topods_)?(shape|solid|object)|standard_nullobject|invalid (shape|solid)|not a valid (shape|solid)",
    re.IGNORECASE,
)
_FILLET_OR_CHAMFER = re.compile(r"fillet|chamfer", re.IGNORECASE)
_FAILED_LOFT = re.compile(r"failed to create (?:a )?valid loft", re.IGNORECASE)

_DRAFT_SUMMARY = "A draft operation failed, often because the draft angle is too steep for the adjacent faces."
_FILLET_SUMMARY = "A fillet or chamfer failed, often because its radius is too large for the edge."
_LOFT_SUMMARY = (
    "A loft failed, often because the section wires have mismatched edge counts, self-intersect, or are coplanar."
)

_OCCT_FRAME_HINTS: tuple[tuple[re.Pattern[str], str], ...] = (
    (re.compile(r"(?:^|_)(?:fillet|chamfer)(?:_|$)", re.IGNORECASE), _FILLET_SUMMARY),
    (re.compile(r"(?:^|_)loft(?:_|$)", re.IGNORECASE), _LOFT_SUMMARY),
    (
        re.compile(r"(?:^|_)sweep(?:_|$)", re.IGNORECASE),
        "A sweep failed, often because the profile self-intersects along tight bends or cannot follow the path.",
    ),
    (
        re.compile(r"(?:^|_)(?:offset|thicken)(?:_|$)", re.IGNORECASE),
        "An offset or shell operation failed, often because the thickness is too large for the geometry.",
    ),
    (
        re.compile(r"(?:^|_)revolve(?:_|$)", re.IGNORECASE),
        "A revolve operation failed, often because the profile crosses the revolution axis.",
    ),
    (
        re.compile(r"(?:^|_)extrude(?:_|$)", re.IGNORECASE),
        "An extrude operation failed, often because the sketch is invalid or the taper collapses the face.",
    ),
    (re.compile(r"(?:^|_)draft(?:_|$)", re.IGNORECASE), _DRAFT_SUMMARY),
    (
        re.compile(r"^(?:fuse|cut|intersect|split)$", re.IGNORECASE),
        "A boolean operation (cut, intersect or union) failed, often due to coplanar faces or tangent edges.",
    ),
)


def _frame_names(exc: BaseException) -> list[str]:
    """Names of the functions the exception passed through, outermost first."""
    names: list[str] = []
    tb = exc.__traceback__
    while tb is not None:
        names.append(tb.tb_frame.f_code.co_name)
        tb = tb.tb_next
    return names


# Enough to see how a helper was reached; a recursion would otherwise fill the screen.
_MAX_FRAMES = 6


# A frame's file, line, function ("" in a file that does not compile) and source.
_RawFrame = tuple[str, int | None, str, str | None]

# One frame as Python prints it, and what stands between an exception and the one it caused.
_PRINTED_FRAME = re.compile(
    r'^ *File "(?P<file>[^"\n]+)", line (?P<line>\d+)(?:, in (?P<function>.+))?$(?:\n {4}(?P<code>.+)$)?', re.MULTILINE
)
_PRINTED_CHAIN = re.compile(
    r"^(?:The above exception was the direct cause of|During handling of the above exception).*$", re.MULTILINE
)


def library_frames(exc: BaseException, roots: Sequence[Path]) -> list[dict[str, Any]]:
    """Where in the library files under `roots` an exception was raised, innermost first.

    Each frame has `file` (absolute), `line`, `function` and `code`. Frames of SliderCAD, build123d and the
    standard library are left out. An exception that was never in a library file itself, such as an import
    error reworded on the way out, is placed by the one that caused it.
    """
    seen: set[int] = set()
    cause: BaseException | None = exc
    while cause is not None and id(cause) not in seen:
        seen.add(id(cause))
        if frames := _in_library(_raised(cause), roots):
            return frames
        cause = cause.__cause__ or (None if cause.__suppress_context__ else cause.__context__)
    return []


def printed_library_frames(text: str, roots: Sequence[Path]) -> list[dict[str, Any]]:
    """What `library_frames` gives, from a traceback that has been printed."""
    for block in reversed(_PRINTED_CHAIN.split(text)):
        raised = [(f["file"], int(f["line"]), f["function"] or "", f["code"]) for f in _PRINTED_FRAME.finditer(block)]
        if frames := _in_library(raised, roots):
            return frames
    return []


def _raised(exc: BaseException) -> list[_RawFrame]:
    raised: list[_RawFrame] = [(f.filename, f.lineno, f.name, f.line) for f in traceback.extract_tb(exc.__traceback__)]
    # A file that does not compile has no frame of its own.
    if isinstance(exc, SyntaxError) and exc.filename:
        raised.append((exc.filename, exc.lineno, "", exc.text))
    return raised


def _in_library(raised: Sequence[_RawFrame], roots: Sequence[Path]) -> list[dict[str, Any]]:
    frames: list[dict[str, Any]] = []
    for filename, line, function, code in reversed(raised):
        path = _library_file(filename, roots)
        if path is None:
            continue
        frame = {"file": str(path), "line": line or 0, "function": function, "code": (code or "").strip()}
        if not frames or frames[-1] != frame:
            frames.append(frame)
    return frames if len(frames) <= _MAX_FRAMES else [*frames[: _MAX_FRAMES - 1], frames[-1]]


def _library_file(filename: str, roots: Sequence[Path]) -> Path | None:
    path = Path(filename)
    # Names such as `<string>` are not files, though they would resolve to one in the current folder.
    if not path.is_file():
        return None
    path = path.resolve()
    for root in roots:
        if path.is_relative_to(root):
            folders = set(path.relative_to(root).parts[:-1])
            if not folders & (discovery.ALWAYS_SKIP_DIRS | {"site-packages"}):
                return path
    return None


def describe_build_error(exc: BaseException) -> str | None:
    """One plain sentence for a common geometry failure, or None when nothing is recognised.

    Matches by exception type name and message rather than importing OCP, so it works
    without build123d. The raw message and traceback still go to the UI beside this.
    """
    type_name = type(exc).__name__
    message = str(exc)
    not_done = type_name in _OCCT_NOT_DONE or "command not done" in message
    # build123d turns most fillet/chamfer failures into a ValueError that names the operation.
    if _FILLET_OR_CHAMFER.search(message):
        return _FILLET_SUMMARY
    if type_name == "DraftAngleError":
        return _DRAFT_SUMMARY
    if _FAILED_LOFT.search(message):
        return _LOFT_SUMMARY
    if _EMPTY_RESULT.search(message):
        return (
            "A boolean operation (cut, intersect or union) left no geometry, so the shapes may not overlap as expected."
        )
    if _NULL_OR_INVALID.search(message):
        return "An operation produced an invalid or empty shape, often from a zero or negative dimension."
    if not_done:
        for name in reversed(_frame_names(exc)):
            for pattern, summary in _OCCT_FRAME_HINTS:
                if pattern.search(name):
                    return summary
        return "A CAD operation could not be completed with these parameters."
    return None
