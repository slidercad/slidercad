"""Build one model with many sets of values and measure each, in processes that can be stopped when one hangs.

The CAD kernel can work on a bad shape for ever, and nothing in its own process can interrupt it. Only
measurements are kept, as the shapes themselves can neither cross processes nor all stay in memory.
"""

from __future__ import annotations

import contextlib
import io
import math
import multiprocessing
import os
import re
import signal
import sys
import threading
import time
from collections import deque
from collections.abc import Callable, Iterator, Mapping, Sequence
from dataclasses import dataclass
from multiprocessing import connection
from pathlib import Path
from typing import Any, NamedTuple

from slidercad_worker import cad_warmup, tessellate
from slidercad_worker import errors as worker_errors
from slidercad_worker.state import WorkerState

from . import geometry, workspace

Values = dict[str, Any]
# Called while builds run, with how many are done and how many there are.
Progress = Callable[[int, int], None]

# Each process loads build123d, which takes about two seconds and 400 MB.
_MAX_PROCESSES = 4
_WORTH_IT_SECONDS = 8.0
# How long a process may take to load build123d and the model before it counts as unable to start.
_START_SECONDS = 120.0
# How often progress is reported while waiting for a build.
_POLL_SECONDS = 0.5


@dataclass(frozen=True)
class BuiltLayout:
    """What one export layout made of the parts."""

    key: str
    arrange: bool
    geometry: geometry.Geometry
    shape: tuple[geometry.Fingerprint, ...]


@dataclass(frozen=True)
class Built:
    geometry: geometry.Geometry
    shape: tuple[geometry.Fingerprint, ...]
    file_stem: str
    layouts: tuple[BuiltLayout, ...] = ()


class Failed(NamedTuple):
    is_refusal: bool  # the model's own code raised ValueError for these values
    message: str
    lines: list[str]
    trace: list[dict[str, Any]]
    is_timeout: bool = False  # it was stopped for taking too long


Outcome = Built | Failed


@contextlib.contextmanager
def ending_on_sigterm() -> Iterator[None]:
    """Make SIGTERM, as a caller sends that will wait no longer, raise SystemExit, so that `Builder.close` still runs.

    A process that is stuck in the CAD kernel would not notice that this one is gone.
    """
    if threading.current_thread() is not threading.main_thread():  # only that one may handle signals
        yield
        return

    def end(number: int, _frame: Any) -> None:
        raise SystemExit(128 + number)

    previous = signal.signal(signal.SIGTERM, end)
    try:
        yield
    finally:
        signal.signal(signal.SIGTERM, previous or signal.SIG_DFL)


class _CannotStart(Exception):
    """No process gets as far as taking a build."""


class Builder:
    """Builds and measures one model. `close` ends the processes it started, which it keeps between calls."""

    def __init__(
        self, state: WorkerState, meta: Mapping[str, Any], lib_root: Path, timeout: float | None = None
    ) -> None:
        self._state = state
        self._meta = meta
        self._lib_root = lib_root
        self._timeout = timeout  # in seconds, for each build
        self._uses_cad = False  # whether it was seen to build real CAD shapes
        self._workers: list[_Worker] = []

    def close(self) -> None:
        for worker in self._workers:
            worker.ask_to_stop()
        for worker in list(self._workers):
            self._stop(worker, grace=0.0 if worker.is_active else 1.0)

    def load(self) -> None:
        """Import what a build needs, so that the first one takes no longer than the others."""
        cad_warmup.wait()
        with contextlib.redirect_stdout(io.StringIO()), contextlib.suppress(Exception):  # a build says what is wrong
            self._state.load_model_module(str(self._meta["id"]))

    def build(self, params: Values) -> Outcome:
        # What the model prints was shown when its presets were built.
        with contextlib.redirect_stdout(io.StringIO()):
            model_id = str(self._meta["id"])
            try:
                _, result, _, file_stem = self._state.build_shape(model_id, params)
                params_obj = self._state.last_build.get("params_obj")
                laid_out = {
                    layout.key: self._state.apply_layout(model_id, layout.key, result, params_obj)
                    for layout in self._state.get_layouts(model_id)
                }
            except Exception as exc:
                return self._failure(exc)
            return self.measure(result, file_stem, laid_out)

    def measure(self, result: Any, file_stem: str, laid_out: Mapping[str, Any]) -> Outcome:
        """The outcome of a build, given what each export layout made of it, by key. One that failed is left out."""
        name = str(self._meta["name"])
        self._uses_cad = self._uses_cad or any(
            getattr(shape, "wrapped", None) is not None for _, shape, *_ in tessellate.collect_named_parts(result, name)
        )
        where = ""
        try:
            built, shape = geometry.describe(result, name), geometry.fingerprint(result, name)
            layouts = []
            for layout in self._state.get_layouts(str(self._meta["id"])):
                where = _in_layout(layout.key)
                if layout.key not in laid_out:
                    return Failed(False, f"{where}it did not build", [], [])
                made = laid_out[layout.key]
                layouts.append(
                    BuiltLayout(
                        layout.key, layout.arrange, geometry.describe(made, name), geometry.fingerprint(made, name)
                    )
                )
            return Built(built, shape, file_stem, tuple(layouts))
        except geometry.GeometryError as exc:
            return Failed(False, f"{where}invalid geometry: {exc}", [], [])

    def reference(self, params: Values) -> tuple[geometry.Fingerprint, ...] | None:
        """The reference geometry's fingerprint, or None when it cannot be built."""
        with contextlib.redirect_stdout(io.StringIO()):
            try:
                result = self._state.build_preview(str(self._meta["id"]), params)
                return () if result is None else geometry.fingerprint(result, str(self._meta["name"]))
            except Exception:
                return None

    def build_each(
        self, cases: Sequence[Values], seconds_each: float, on_progress: Progress | None = None
    ) -> Iterator[Outcome]:
        """The outcome of each case in order, given how long one build takes."""
        return self._each("build", cases, seconds_each, on_progress)

    def reference_of(
        self, params: Values, seconds_each: float, on_progress: Progress | None = None
    ) -> tuple[geometry.Fingerprint, ...] | None:
        """`reference`, stopped like a build when it takes too long."""
        [found] = self._each("reference", [params], seconds_each, on_progress)
        return None if isinstance(found, Failed) else found

    def _each(
        self, method: str, cases: Sequence[Values], seconds_each: float, on_progress: Progress | None
    ) -> Iterator[Any]:
        """What `method` gives for each case: in other processes when it may hang, or when that saves waiting."""
        report = on_progress or (lambda done, total: None)
        processes = min(_MAX_PROCESSES, (os.cpu_count() or 1) // 2, len(cases))
        if seconds_each * len(cases) < _WORTH_IT_SECONDS:
            processes = 1
        may_hang = self._uses_cad and self._timeout is not None
        done = 0
        if processes > 1 or may_hang:
            try:
                for answer in self._each_in_processes(method, cases, max(processes, 1), report):
                    yield answer
                    done += 1
                return
            except _CannotStart:
                pass
        for params in cases[done:]:
            report(done, len(cases))
            yield getattr(self, method)(params)
            done += 1

    def _each_in_processes(
        self, method: str, cases: Sequence[Values], processes: int, report: Progress
    ) -> Iterator[Any]:
        waiting = deque(range(len(cases)))
        answers: dict[int, Any] = {}  # by case, until those before it have been given
        crashed: set[int] = set()
        given = 0
        try:
            while given < len(cases):
                self._hand_out(method, cases, waiting, processes)
                active = [worker for worker in self._workers if worker.is_active]
                patience = min(worker.seconds_left(self._timeout) for worker in active)
                answered = connection.wait([w.pipe for w in active], min(max(patience, 0.0), _POLL_SECONDS))
                for worker in active:
                    case, is_overdue = worker.case, worker.seconds_left(self._timeout) <= 0
                    if worker.pipe in answered:
                        try:
                            answer = worker.receive()
                        except (EOFError, OSError):
                            is_overdue = False  # it is gone, which is not for taking long
                        else:
                            if case is not None:
                                answers[case] = answer
                            continue
                    elif not is_overdue:
                        continue

                    exit_code = self._stop(worker, grace=0.0 if is_overdue else 1.0)
                    if is_overdue and case is not None:
                        message = f"still building after {self._timeout:g} s, so it was stopped"
                        answers[case] = Failed(False, message, [], [], is_timeout=True)
                        continue
                    # Memory may have run out, so go on with one fewer, and give the case another chance.
                    processes -= 1
                    if case is None:
                        if processes < 1:
                            raise _CannotStart
                    elif case in crashed:
                        answers[case] = Failed(False, f"the build crashed Python (exit code {exit_code})", [], [])
                    else:
                        crashed.add(case)
                        waiting.appendleft(case)
                    processes = max(processes, 1)
                report(given + len(answers), len(cases))
                while given in answers:
                    yield answers.pop(given)
                    given += 1
        finally:
            for worker in [worker for worker in self._workers if worker.case is not None]:
                self._stop(worker, grace=0.0)

    def _hand_out(self, method: str, cases: Sequence[Values], waiting: deque[int], processes: int) -> None:
        """Give each free process a case, and start processes for the cases left over."""
        for worker in self._workers:
            if waiting and worker.is_ready and worker.case is None:
                case = waiting.popleft()
                worker.give(case, (method, cases[case]))
        starting = sum(not worker.is_ready for worker in self._workers)
        for _ in range(min(processes - len(self._workers), len(waiting) - starting)):
            libraries = [{key: lib[key] for key in ("id", "name", "path")} for lib in self._state.libraries]
            self._workers.append(_Worker(libraries, str(self._meta["id"]), self._lib_root))

    def _stop(self, worker: _Worker, *, grace: float) -> int | None:
        self._workers.remove(worker)
        return worker.stop(grace)

    def _failure(self, exc: Exception) -> Failed:
        found = workspace.failure(self._state, exc, self._lib_root)
        where = ""
        if isinstance(exc, worker_errors.LayoutError):
            where, exc = _in_layout(exc.layout), exc.original
        if isinstance(exc, ValueError) and _is_raised_by_a_library(exc, found.trace):
            return Failed(True, f"{where}the model refuses it: {exc}", found.lines, found.trace)
        return Failed(False, f"{where}{found.message}", found.lines, found.trace)


def _in_layout(key: str) -> str:
    """What a message about an export layout starts with."""
    return f"export layout {key!r}: "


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


class _Worker:
    """A process that does one case at a time, so that one that hangs can be stopped without losing the others."""

    def __init__(self, libraries: list[dict[str, Any]], model_id: str, lib_root: Path) -> None:
        # A fork would copy the CAD kernel's threads in whatever state they are in.
        context = multiprocessing.get_context("spawn")
        self.pipe, theirs = context.Pipe()
        self._process = context.Process(target=_serve, args=(theirs, libraries, model_id, lib_root), daemon=True)
        self._process.start()
        theirs.close()  # so that the pipe ends when the process does
        self.is_ready = False
        self.case: int | None = None
        self._since = time.monotonic()

    @property
    def is_active(self) -> bool:
        """Whether something is to come from it."""
        return self.case is not None or not self.is_ready

    def seconds_left(self, timeout: float | None) -> float:
        limit = timeout if self.is_ready else _START_SECONDS
        return math.inf if limit is None else self._since + limit - time.monotonic()

    def give(self, case: int, task: tuple[str, Values]) -> None:
        self.case, self._since = case, time.monotonic()
        with contextlib.suppress(OSError):  # the process is gone, which reading its answer shows
            self.pipe.send(task)

    def receive(self) -> Any:
        """Its answer to what it was given, or None when it only says that it is ready."""
        answer = self.pipe.recv()
        self.is_ready, self.case = True, None
        return answer

    def ask_to_stop(self) -> None:
        if not self.is_active:
            with contextlib.suppress(OSError):
                self.pipe.send(None)

    def stop(self, grace: float) -> int | None:
        """End the process, by force when it has not ended by itself in `grace` seconds. Returns its exit code."""
        self._process.join(grace)
        for end, seconds in ((self._process.terminate, 1.0), (self._process.kill, 2.0)):
            if self._process.is_alive():
                end()
                self._process.join(seconds)
        self.pipe.close()
        return self._process.exitcode


# The builder of a process that a `Builder` started.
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
    state = WorkerState(libraries, reuse=False)
    _builder = Builder(state, state.models[model_id], lib_root)


def _serve(pipe: connection.Connection, libraries: list[dict[str, Any]], model_id: str, lib_root: Path) -> None:
    """What a `_Worker` runs: say when it is ready, then answer each task until there are no more."""
    _start_process(libraries, model_id, lib_root)
    assert _builder is not None
    _builder.load()
    pipe.send(None)
    with contextlib.suppress(EOFError, KeyboardInterrupt):  # the command itself has ended
        while (task := pipe.recv()) is not None:
            method, params = task
            pipe.send(getattr(_builder, method)(params))
