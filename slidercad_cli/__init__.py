"""Headless CLI for validating and inspecting SliderCAD model libraries."""

import os

from slidercad_worker import bootstrap

# Here and not in __main__, as a process that `try_builds` spawns imports this package before `slidercad`, but
# never runs `main`.
bootstrap.ensure_bundled_sdk(os.environ.get("SLIDERCAD_SDK_DIR") or None)
