"""Errors that carry an HTTP status back to the Go supervisor."""

from __future__ import annotations

from typing import Any


class HttpError(Exception):
    def __init__(self, status: int, message: str, extra: dict[str, Any] | None = None) -> None:
        super().__init__(message)
        self.status = status
        self.message = message
        self.extra = extra or {}
