"""Errors that carry an HTTP status back to the Go supervisor."""

from __future__ import annotations

import re
from typing import Any


class HttpError(Exception):
    def __init__(self, status: int, message: str, extra: dict[str, Any] | None = None) -> None:
        super().__init__(message)
        self.status = status
        self.message = message
        self.extra = extra or {}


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
