from __future__ import annotations

import subprocess
import sys
from pathlib import Path

import pytest
import sync_demo_library
from sync_demo_library import MIRRORED


def git(repo: Path, *args: str) -> str:
    return subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True, text=True).stdout.strip()


@pytest.fixture
def upstream(tmp_path: Path) -> Path:
    """A slidercad-models stand-in holding the mirrored files, committed."""
    repo = tmp_path / "slidercad-models"
    for rel in MIRRORED.values():
        path = repo / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(f"# {rel}\n", encoding="utf-8")
    git(repo.parent, "init", "-q", repo.name)
    git(repo, "add", ".")
    git(repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "models")
    return repo


@pytest.fixture
def demo(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    """An empty demo folder and a lock pinned to another commit, so a sync never touches the checkout."""
    demo = tmp_path / "demo_library"
    lock = tmp_path / "slidercad-models.lock"
    lock.write_text(sync_demo_library.LOCK_HEADER + "0" * 40 + "\n", encoding="utf-8")
    monkeypatch.setattr(sync_demo_library, "DEMO", demo)
    monkeypatch.setattr(sync_demo_library, "LOCK", lock)
    return demo


def run(monkeypatch: pytest.MonkeyPatch, *args: str) -> int:
    monkeypatch.setattr(sys, "argv", ["sync_demo_library.py", *args])
    return sync_demo_library.main()


def test_a_sync_copies_the_files_and_pins_the_commit(
    upstream: Path, demo: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    assert run(monkeypatch, "--check", "--models-repo", str(upstream)) == 1

    assert run(monkeypatch, "--models-repo", str(upstream)) == 0
    for rel, up_rel in MIRRORED.items():
        assert (demo / rel).read_bytes() == (upstream / up_rel).read_bytes()
    assert sync_demo_library.pinned_commit() == git(upstream, "rev-parse", "HEAD")
    assert run(monkeypatch, "--check", "--models-repo", str(upstream)) == 0


def test_a_sync_refuses_uncommitted_files_ci_could_not_fetch(
    upstream: Path, demo: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    edited = upstream / next(iter(MIRRORED.values()))
    edited.write_text("# edited\n", encoding="utf-8")

    assert run(monkeypatch, "--models-repo", str(upstream)) == 1
    assert not demo.exists()
    assert sync_demo_library.pinned_commit() == "0" * 40
