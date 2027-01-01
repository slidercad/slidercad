"""What a model prints while it is imported and built, kept for the page as well as the worker's own log."""

from __future__ import annotations

import sys
import threading
from collections.abc import Iterator
from contextlib import contextmanager
from typing import Any

MAX_CHARS = 16_000


class BuildOutput:
    """The start of what was printed, up to MAX_CHARS."""

    def __init__(self) -> None:
        self._pieces: list[str] = []
        self._room = MAX_CHARS
        self._cut = False

    def add(self, text: str) -> None:
        if len(text) > self._room:
            self._cut = True
            text = text[: self._room]
        if text:
            self._pieces.append(text)
            self._room -= len(text)

    @property
    def text(self) -> str:
        printed = "".join(self._pieces)
        return f"{printed.rstrip()}\n… (the rest is in the worker's log)" if self._cut else printed


class _Tee:
    """A stream that passes everything on, and also records what one thread writes."""

    def __init__(self, stream: Any, output: BuildOutput) -> None:
        self._stream = stream
        self._output = output
        self._thread = threading.get_ident()

    def write(self, text: str) -> int:
        if threading.get_ident() == self._thread:
            self._output.add(text)
        return self._stream.write(text)

    def writelines(self, lines: Any) -> None:
        for line in lines:
            self.write(line)

    def __getattr__(self, name: str) -> Any:
        return getattr(self._stream, name)


@contextmanager
def recorded() -> Iterator[BuildOutput]:
    """Record what this thread prints to stdout and stderr while the block runs."""
    output = BuildOutput()
    before = sys.stdout, sys.stderr
    sys.stdout, sys.stderr = _Tee(sys.stdout, output), _Tee(sys.stderr, output)
    try:
        yield output
    finally:
        sys.stdout, sys.stderr = before
