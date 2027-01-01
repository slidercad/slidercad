"""What a model prints while it is imported and built: for the page, also while the build goes on, and for the log."""

from __future__ import annotations

import sys
import threading
from collections.abc import Iterator
from contextlib import contextmanager
from typing import Any

from . import errors

MAX_CHARS = 16_000
CUT_NOTE = f"[only the first {MAX_CHARS:,} characters are kept]\n"


class RenderOutput:
    """All that the render under way has printed so far, also in a file that the app reads meanwhile.

    The app cannot ask the worker for it: a call into the CAD kernel holds Python's lock, so nothing in here would
    answer until the step that hangs is over. For the same reason the text is in the file before print() returns,
    and not left to a thread. The file's first line names the build, and the rest is what it printed, as UTF-8.

    Without a path there is no app, and what is printed goes to the user's terminal.
    """

    def __init__(self, path: str = "") -> None:
        # Open for as long as the worker runs.
        self._file = open(path, "wb", buffering=0) if path else None  # noqa: SIM115
        self.has_reader = self._file is not None
        self._pieces: list[str] = []
        self._active = False

    @contextmanager
    def of(self, build_id: str) -> Iterator[None]:
        """Take in what is added while the block runs, as the output of the build that the app calls `build_id`.

        An exception that leaves the block, wherever it came from, has all of it.
        """
        self._pieces.clear()
        self._active = True
        self._write(f"{build_id}\n", anew=True)
        try:
            yield
        except Exception as exc:
            errors.set_output(exc, self.text)
            raise
        finally:
            self._active = False

    def add(self, text: str) -> None:
        if self._active and text:
            self._pieces.append(text)
            self._write(text)

    @property
    def text(self) -> str:
        return "".join(self._pieces)

    def _write(self, text: str, *, anew: bool = False) -> None:
        if self._file is None:
            return
        try:
            if anew:
                self._file.seek(0)
                self._file.truncate()
            self._file.write(text.encode("utf-8", "backslashreplace"))
        except OSError:  # a full disk is no reason for a build to fail
            self._file = None


class BuildOutput:
    """The start of what one call of model code printed, up to MAX_CHARS. Passes it on to the render it is part of."""

    def __init__(self, render: RenderOutput) -> None:
        self._render = render
        self._pieces: list[str] = []
        self._room = MAX_CHARS
        self._cut = False

    def add(self, text: str) -> str:
        """Keep what there is room for, and return that."""
        if self._cut or not text:
            return ""
        if len(text) > self._room:
            self._cut = True
            text = text[: self._room]
            before = text or self._pieces[-1]
            text += CUT_NOTE if before.endswith("\n") else f"\n{CUT_NOTE}"
        else:
            self._room -= len(text)
        self._pieces.append(text)
        self._render.add(text)
        return text

    @property
    def text(self) -> str:
        return "".join(self._pieces)


class _Tee:
    """Stands in for sys.stdout or sys.stderr: records what one thread writes, and passes it on."""

    def __init__(self, name: str, output: BuildOutput, *, limited: bool) -> None:
        self._name = name
        self._stream = getattr(sys, name)
        self._output: BuildOutput | None = output
        # Whether only what is kept is passed on: a model that prints without end would flood the app's log.
        self._limited = limited
        self._thread = threading.get_ident()

    def stop(self) -> None:
        self._output = None

    def write(self, text: str) -> int:
        if self._output is None:
            # A logging handler made while a model was imported keeps this, and writes to it in later builds.
            current = getattr(sys, self._name)
            return (self._stream if current is self else current).write(text)
        if threading.get_ident() == self._thread:
            kept = self._output.add(text)
            if self._limited:
                if kept:
                    self._stream.write(kept)
                return len(text)
        return self._stream.write(text)

    def writelines(self, lines: Any) -> None:
        for line in lines:
            self.write(line)

    def __getattr__(self, name: str) -> Any:
        return getattr(self._stream, name)


@contextmanager
def recorded(render: RenderOutput) -> Iterator[BuildOutput]:
    """Record what this thread prints to stdout and stderr while the block runs, as part of `render`."""
    output = BuildOutput(render)
    before = sys.stdout, sys.stderr
    tees = [_Tee(name, output, limited=render.has_reader) for name in ("stdout", "stderr")]
    sys.stdout, sys.stderr = tees
    try:
        yield output
    finally:
        sys.stdout, sys.stderr = before
        for tee in tees:
            tee.stop()
