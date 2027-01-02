"""Entry point: python -m slidercad_worker --port 0 [--sdk-dir DIR] [--libraries-json JSON] [--output-file FILE]."""

from __future__ import annotations

import sys

# Model code is imported from the user's library folders; never leave __pycache__ behind
# in them. This has to run before the imports below so it covers the worker's own modules.
sys.dont_write_bytecode = True

import argparse
import json
import os
import secrets
from typing import Any

from . import bootstrap


def main() -> None:
    """Bind the API, print READY with the port for Go to read, then import CAD and serve until killed."""
    parser = argparse.ArgumentParser(description="SliderCAD Python worker")
    parser.add_argument("--libraries-json", default="", help="JSON array of configured libraries")
    parser.add_argument("--port", type=int, default=0, help="Port to bind (0 for ephemeral)")
    parser.add_argument("--sdk-dir", default="", help="Path containing the bundled slidercad Python package")
    parser.add_argument("--output-file", default="", help="Where to keep what the render under way prints")
    args = parser.parse_args()

    # Models and the worker itself import slidercad; prefer the copy Go extracted beside the
    # worker (or, when run from a checkout, the repository's python/ folder) over whatever the
    # venv has installed. The worker's own modules are imported only after this, so nothing
    # caches an older installed copy first.
    bootstrap.ensure_bundled_sdk(args.sdk_dir or None)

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

    # Started without a token, the worker makes one nobody knows: it refuses every request rather
    # than accepting all.
    auth_token = os.environ.get("SLIDERCAD_WORKER_TOKEN", "").strip() or secrets.token_hex(32)
    state = WorkerState(libraries, output_file=args.output_file)
    server = http_api.LoopbackThreadingHTTPServer(
        ("127.0.0.1", args.port), http_api.make_handler(state, auth_token=auth_token)
    )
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
