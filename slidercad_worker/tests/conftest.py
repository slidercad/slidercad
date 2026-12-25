from __future__ import annotations

import http.client
import json
import os
import sys
import threading
from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[2]
PYTHON_PKG_DIR = REPO_ROOT / "python"
# slidercad_worker is imported from the repository root; slidercad (which test models
# import) from python/, ahead of any copy installed in the environment.
for _p in (PYTHON_PKG_DIR, REPO_ROOT):
    if str(_p) not in sys.path:
        sys.path.insert(0, str(_p))

import pytest

from slidercad_worker import cad_warmup, http_api, library_isolation
from slidercad_worker.state import WorkerState


@pytest.fixture(autouse=True)
def unload_test_libraries(tmp_path_factory: pytest.TempPathFactory, monkeypatch: pytest.MonkeyPatch) -> Iterator[None]:
    """Take each test's libraries off sys.path and out of sys.modules: they reuse names such as `specs`."""
    monkeypatch.setattr(sys, "path", list(sys.path))
    yield
    roots = [tmp_path_factory.getbasetemp()]
    # Found before any is removed, as a namespace package finds its folders through its parent's.
    leaving = [n for n, m in list(sys.modules.items()) if library_isolation.module_belongs_to_roots(m, roots)]
    for name in leaving:
        del sys.modules[name]


@pytest.fixture
def cad_warmup_done(monkeypatch: pytest.MonkeyPatch) -> None:
    """Mark the CAD warmup as finished without importing build123d.

    Loading a model waits for the warmup thread, so a test that loads one would otherwise
    import (or wait on) the real CAD stack. Bytecode writing is turned off as well, so the
    model files a test writes to its tmp_path never leave __pycache__ behind.
    """
    done = threading.Event()
    done.set()
    monkeypatch.setattr(cad_warmup, "_DONE", done)
    monkeypatch.setattr(cad_warmup, "_STARTED", True)
    monkeypatch.setattr(sys, "dont_write_bytecode", True)


@pytest.fixture
def cad_available(cad_warmup_done: None, monkeypatch: pytest.MonkeyPatch) -> None:
    """As cad_warmup_done, and also report build123d as importable.

    Render and export refuse to run without build123d, so tests of those paths use this and
    stub out whatever CAD calls they reach (tessellation, file export, a fake build123d).
    """
    monkeypatch.setattr(cad_warmup, "HAS_BUILD123D", True)


@contextmanager
def running_worker_server(
    libraries: list[dict[str, Any]] | None = None,
    auth_token: str = "test-worker-token",
) -> Iterator[tuple[WorkerState, str, int]]:
    state = WorkerState(libraries)
    server = http_api.LoopbackThreadingHTTPServer(("127.0.0.1", 0), http_api.make_handler(state, auth_token=auth_token))
    port = server.server_address[1]
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        yield state, auth_token, port
    finally:
        server.shutdown()
        server.server_close()
        thread.join(timeout=2.0)


def http_request(
    port: int,
    method: str,
    path: str,
    *,
    headers: dict[str, str] | None = None,
    body: bytes | dict[str, Any] | None = None,
    host_header: str | None = None,
) -> tuple[int, dict[str, str], bytes]:
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5.0)
    try:
        req_headers = dict(headers or {})
        raw_body: bytes | None
        if isinstance(body, dict):
            raw_body = json.dumps(body).encode("utf-8")
            req_headers.setdefault("Content-Type", "application/json")
        else:
            raw_body = body

        conn.putrequest(method, path, skip_host=host_header is not None)
        if host_header:
            conn.putheader("Host", host_header)
        if raw_body is not None and "Content-Length" not in req_headers and "Transfer-Encoding" not in req_headers:
            req_headers["Content-Length"] = str(len(raw_body))
        for k, v in req_headers.items():
            conn.putheader(k, v)
        conn.endheaders()
        if raw_body is not None:
            conn.send(raw_body)

        resp = conn.getresponse()
        resp_body = resp.read()
        resp_headers = {k.lower(): v for k, v in resp.getheaders()}
        return resp.status, resp_headers, resp_body
    finally:
        conn.close()


PARAMETRIC_SRC = (
    '"""Gridfinity bin."""\n'
    "from build123d import Box\n"
    "from dataclasses import dataclass\n"
    "@dataclass\n"
    "class BinParams:\n"
    "    units: int = 2\n"
    "def create_bin(params: BinParams):\n"
    "    return None\n"
)


def _write(path: Path, source: str) -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(source, encoding="utf-8")
    # Discovery caches on (mtime_ns, size); bump mtime so rewrites are seen
    # even when a test runs faster than the filesystem's timestamp resolution.
    os.utime(path, ns=(0, _write.clock))
    _write.clock += 10_000_000
    return path


_write.clock = 1_000_000_000_000_000_000
