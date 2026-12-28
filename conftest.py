"""What every pytest suite in the repository shares."""

from __future__ import annotations

import importlib.util

import pytest


def pytest_collection_modifyitems(items: list[pytest.Item]) -> None:
    if importlib.util.find_spec("build123d") is not None:
        return
    skip = pytest.mark.skip(reason="build123d is not installed")
    for item in items:
        if item.get_closest_marker("cad"):
            item.add_marker(skip)
