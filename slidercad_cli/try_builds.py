"""Build one model with many sets of values and measure each, in several processes when it takes long.

Only measurements are kept, as the shapes themselves can neither cross processes nor all stay in memory.
"""

from __future__ import annotations

import contextlib
import io
import multiprocessing
import os
import re
import sys
from collections.abc import Iterator, Mapping, Sequence
from concurrent.futures import Future, ProcessPoolExecutor
from concurrent.futures.process import BrokenProcessPool
from dataclasses import dataclass
from pathlib import Path
from typing import Any, NamedTuple

from slidercad_worker.state import WorkerState

from . import geometry, workspace

Values = dict[str, Any]

# Each process loads build123d, which takes about two seconds and 400 MB.
_MAX_PROCESSES = 4
_WORTH_IT_SECONDS = 8.0


@dataclass(frozen=True)
class Built:
    geometry: geometry.Geometry
    shape: tuple[geometry.Fingerprint, ...]
    file_stem: str


class Failed(NamedTuple):
    is_refusal: bool  # the model's own code raised ValueError for these values
    message: str
    lines: list[str]
    trace: list[dict[str, Any]]


Outcome = Built | Failed


class Builder:
    """Builds and measures one model."""

    def __init__(self, state: WorkerState, meta: Mapping[str, Any], lib_root: Path) -> None:
        self._state = state
        self._meta = meta
        self._lib_root = lib_root

    def build(self, params: Values) -> Outcome:
        # What the model prints was shown when its presets were built.
        with contextlib.redirect_stdout(io.StringIO()):
            try:
                _, result, _, file_stem = self._state.build_shape(str(self._meta["id"]), params)
            except Exception as exc:
                return self._failure(exc)
            return self.measure(result, file_stem)

    def measure(self, result: Any, file_stem: str) -> Outcome:
        name = str(self._meta["name"])
        try:
            return Built(geometry.describe(result, name), geometry.fingerprint(result, name), file_stem)
        except geometry.GeometryError as exc:
            return Failed(False, f"invalid geometry: {exc}", [], [])

    def reference(self, params: Values) -> tuple[geometry.Fingerprint, ...] | None:
        """The reference geometry's fingerprint, or None when it cannot be built."""
        with contextlib.redirect_stdout(io.StringIO()):
            try:
                result = self._state.build_preview(str(self._meta["id"]), params)
                return () if result is None else geometry.fingerprint(result, str(self._meta["name"]))
            except Exception:
                return None

    def build_each(self, cases: Sequence[Values], seconds_each: float) -> Iterator[Outcome]:
        """The outcome of each case in order, given how long one build takes."""
        processes = min(_MAX_PROCESSES, (os.cpu_count() or 1) // 2, len(cases))
        if processes < 2 or seconds_each * len(cases) < _WORTH_IT_SECONDS:
            yield from map(self.build, cases)
            return

        done = 0
        try:
            for outcome in self._build_in_processes(cases, processes):
                yield outcome
                done += 1
        except BrokenProcessPool:  # one was killed, as when memory runs out
            yield from map(self.build, cases[done:])

    def _build_in_processes(self, cases: Sequence[Values], processes: int) -> Iterator[Outcome]:
        libraries = [{key: lib[key] for key in ("id", "name", "path")} for lib in self._state.libraries]
        setup = (libraries, str(self._meta["id"]), self._lib_root)
        # A fork would copy the CAD kernel's threads in whatever state they are in.
        context = multiprocessing.get_context("spawn")
        pool = ProcessPoolExecutor(processes, context, initializer=_start_process, initargs=setup)
        try:
            futures: list[Future[Outcome]] = [pool.submit(_build_in_this_process, params) for params in cases]
            for future in futures:
                yield future.result()
        finally:
            pool.shutdown(cancel_futures=True)

    def _failure(self, exc: Exception) -> Failed:
        found = workspace.failure(self._state, exc, self._lib_root)
        if isinstance(exc, ValueError) and _is_raised_by_a_library(exc, found.trace):
            return Failed(True, f"the model refuses it: {exc}", found.lines, found.trace)
        return Failed(False, found.message, found.lines, found.trace)


def _is_raised_by_a_library(exc: BaseException, trace: Sequence[Mapping[str, Any]]) -> bool:
    """Whether a library's own `raise` statement threw `exc`, rather than something it called."""
    traceback = exc.__traceback__
    if traceback is None or not trace:
        return False
    while traceback.tb_next is not None:
        traceback = traceback.tb_next
    innermost = trace[0]
    return (
        Path(traceback.tb_frame.f_code.co_filename).resolve() == Path(innermost["file"])
        and traceback.tb_lineno == innermost["line"]
        and re.search(r"(^|:\s*)raise\b", innermost["code"]) is not None
    )


# The builder of a process that `Builder.build_each` started.
_builder: Builder | None = None


def _silence_stderr() -> None:
    """Discard what is written to stderr, by the CAD kernel's own code too."""
    devnull_fd = os.open(os.devnull, os.O_WRONLY)
    if devnull_fd != 2:  # it is 2 when stderr was closed
        try:
            os.dup2(devnull_fd, 2)
        finally:
            os.close(devnull_fd)


def _start_process(libraries: list[dict[str, Any]], model_id: str, lib_root: Path) -> None:
    global _builder
    sys.dont_write_bytecode = True  # as in __main__: never leave __pycache__ in a library
    # Whatever matters is in what a build returns; the rest would be said once by every process.
    _silence_stderr()
    state = WorkerState(libraries)
    _builder = Builder(state, state.models[model_id], lib_root)


def _build_in_this_process(params: Values) -> Outcome:
    assert _builder is not None
    return _builder.build(params)
