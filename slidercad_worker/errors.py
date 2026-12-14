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


_OCCT_NOT_DONE = ("StdFail_NotDone", "Standard_Failure")
_EMPTY_RESULT = re.compile(
    r"\bempty (shape|solid|compound|result|part|boolean)\b|\bnothing (left|remains)\b", re.IGNORECASE
)
_NULL_OR_INVALID = re.compile(
    r"null ?(topods_)?(shape|solid|object)|standard_nullobject|invalid (shape|solid)|not a valid (shape|solid)",
    re.IGNORECASE,
)
_FILLET_OR_CHAMFER = re.compile(r"fillet|chamfer", re.IGNORECASE)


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
    if _FILLET_OR_CHAMFER.search(message) or (
        not_done and any(_FILLET_OR_CHAMFER.search(n) for n in _frame_names(exc))
    ):
        return "A fillet or chamfer failed, often because its radius is too large for the edge."
    if _EMPTY_RESULT.search(message):
        return (
            "A boolean operation (cut, intersect or union) left no geometry, so the shapes may not overlap as expected."
        )
    if _NULL_OR_INVALID.search(message):
        return "An operation produced an invalid or empty shape, often from a zero or negative dimension."
    if not_done:
        return "A CAD operation could not be completed with these parameters."
    return None
