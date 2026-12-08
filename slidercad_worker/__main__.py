"""Entry point: python -m slidercad_worker --port 0 [--sdk-dir DIR] [--libraries-json JSON]."""

from __future__ import annotations

import sys

# Model code is imported from the user's library folders; never leave __pycache__ behind
# in them. This has to run before the imports below so it covers the worker's own modules.
sys.dont_write_bytecode = True

import argparse  # noqa: E402
import json  # noqa: E402
import os  # noqa: E402
from pathlib import Path  # noqa: E402
import secrets  # noqa: E402
from typing import Any  # noqa: E402


def _ensure_bundled_sdk(sdk_dir: str | Path | None = None) -> Path | None:
    """Ensure the bundled pure-Python slidercad package is importable on sys.path."""
    candidate: Path | None = None
    if sdk_dir:
        p = Path(sdk_dir).expanduser().resolve()
        if (p / "slidercad" / "__init__.py").is_file():
            candidate = p
    if candidate is None:
        repo_sdk = Path(__file__).resolve().parent.parent / "python"
        if (repo_sdk / "slidercad" / "__init__.py").is_file():
            candidate = repo_sdk.resolve()
    if candidate is None:
        return None
    cand_str = str(candidate)
    norm_cand = os.path.normcase(os.path.normpath(cand_str))
    sys.path[:] = [
        entry
        for entry in sys.path
        if not (entry and os.path.normcase(os.path.normpath(entry)) == norm_cand)
    ]
    sys.path.insert(0, cand_str)
    return candidate


def main() -> None:
    """Bind the API, print READY with the port for Go to read, then import CAD and serve until killed."""
    parser = argparse.ArgumentParser(description="SliderCAD Python worker")
    parser.add_argument("--libraries-json", default="", help="JSON array of configured libraries")
    parser.add_argument("--port", type=int, default=0, help="Port to bind (0 for ephemeral)")
    parser.add_argument("--sdk-dir", default="", help="Path containing the bundled slidercad Python package")
    args = parser.parse_args()

    # Models and the worker itself import slidercad; prefer the copy Go extracted beside the
    # worker (or, when run from a checkout, the repository's python/ folder) over whatever the
    # venv has installed. The worker's own modules are imported only after this, so nothing
    # caches an older installed copy first.
    _ensure_bundled_sdk(args.sdk_dir or None)

    from . import cad_warmup, http_api
    from .state import WorkerState

    libraries: list[dict[str, Any]] = []
    if args.libraries_json:
        try:
            parsed = json.loads(args.libraries_json)
            if isinstance(parsed, list):
                libraries = parsed
        except Exception:
            libraries = []

    auth_token = os.environ.get("SLIDERCAD_WORKER_TOKEN", "").strip() or secrets.token_hex(32)
    state = WorkerState(libraries)
    server = http_api.LoopbackThreadingHTTPServer(("127.0.0.1", args.port), http_api.make_handler(state, auth_token=auth_token))
    actual_port = server.server_address[1]

    # Signal readiness to the Go supervisor immediately, then warm up CAD imports
    # in the background so GET /models returns without waiting on build123d/OCP.
    print(f"READY {actual_port}", flush=True)
    cad_warmup.start()
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
