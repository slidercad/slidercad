from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import pytest
import qa_state

LATEST = "a" * 40
PREVIOUS = "b" * 40
INSTALLED = "c" * 40


def fake_commits(owner: str, repo: str) -> list[str]:
    assert (owner, repo) == ("slidercad", "models")
    return [LATEST, PREVIOUS]


@pytest.fixture
def config_dir(tmp_path: Path) -> Path:
    """A settings folder with one downloaded library and one the user added themselves."""
    library = tmp_path / "models"
    library.mkdir()
    settings = tmp_path / "slidercad"
    settings.mkdir()
    write(
        settings / "config.json",
        {
            "libraries": [
                {
                    "id": "models",
                    "name": "models",
                    "path": str(library),
                    "origin": {"source": "github.com/slidercad/models", "commit": INSTALLED, "tree_hash": "sha256:x"},
                },
                {"id": "mine", "name": "mine", "path": str(tmp_path / "mine")},
            ],
            "theme": "slider-dark",
            "dismissed_app_version": "0.5.0",
        },
    )
    return settings


def write(path: Path, data: dict[str, Any]) -> None:
    path.write_text(json.dumps(data), encoding="utf-8")


def read(path: Path) -> dict[str, Any]:
    return json.loads(path.read_text(encoding="utf-8"))


def run(config_dir: Path, *args: str) -> int:
    return qa_state.main(["--config-dir", str(config_dir), *args], list_commits=fake_commits)


def origin(config_dir: Path) -> dict[str, Any]:
    return read(config_dir / "config.json")["libraries"][0]["origin"]


def test_library_behind_and_current_record_upstream_commits(config_dir: Path) -> None:
    assert run(config_dir, "library-behind", "models") == 0
    assert origin(config_dir) == {"source": "github.com/slidercad/models", "commit": PREVIOUS, "tree_hash": "sha256:x"}

    assert run(config_dir, "library-current", "models") == 0
    assert origin(config_dir)["commit"] == LATEST


def test_library_edit_keeps_every_other_setting(config_dir: Path) -> None:
    before = read(config_dir / "config.json")
    run(config_dir, "library-behind", "models")
    after = read(config_dir / "config.json")
    after["libraries"][0]["origin"]["commit"] = INSTALLED
    assert after == before


def test_library_modified_adds_and_removes_a_marker(config_dir: Path) -> None:
    marker = Path(read(config_dir / "config.json")["libraries"][0]["path"]) / qa_state.MODIFIED_MARKER
    assert run(config_dir, "library-modified", "models") == 0
    assert marker.is_file()
    assert run(config_dir, "library-unmodified", "models") == 0
    assert not marker.exists()
    assert run(config_dir, "library-unmodified", "models") == 0


@pytest.mark.parametrize(("library_id", "message"), [("nope", "no library with ID"), ("mine", "not downloaded")])
def test_library_commands_refuse_unknown_and_untracked_libraries(
    config_dir: Path, capsys: pytest.CaptureFixture[str], library_id: str, message: str
) -> None:
    before = (config_dir / "config.json").read_bytes()
    assert run(config_dir, "library-behind", library_id) == 1
    assert message in capsys.readouterr().err
    assert (config_dir / "config.json").read_bytes() == before


def test_corrupt_config_is_left_untouched(config_dir: Path, capsys: pytest.CaptureFixture[str]) -> None:
    (config_dir / "config.json").write_text("{not json", encoding="utf-8")
    assert run(config_dir, "library-behind", "models") == 1
    assert "not valid JSON" in capsys.readouterr().err
    assert (config_dir / "config.json").read_text(encoding="utf-8") == "{not json"


def test_github_failure_writes_nothing(config_dir: Path, capsys: pytest.CaptureFixture[str]) -> None:
    def offline(owner: str, repo: str) -> list[str]:
        raise OSError("network is unreachable")

    before = (config_dir / "config.json").read_bytes()
    assert qa_state.main(["--config-dir", str(config_dir), "library-behind", "models"], list_commits=offline) == 1
    assert "network is unreachable" in capsys.readouterr().err
    assert (config_dir / "config.json").read_bytes() == before


def test_app_update_caches_a_newer_release_and_forgets_the_dismissal(config_dir: Path) -> None:
    write(config_dir / "update-cache.json", {"libraries": {"github.com/slidercad/models": {"commit": LATEST}}})

    assert run(config_dir, "app-update") == 0
    cache = read(config_dir / "update-cache.json")
    assert cache["app_release"]["tag_name"] == qa_state.FAKE_RELEASE_TAG
    assert cache["app_release"]["html_url"].startswith("https://github.com/slidercad/slidercad/releases/")
    assert cache["libraries"] == {"github.com/slidercad/models": {"commit": LATEST}}
    assert "dismissed_app_version" not in read(config_dir / "config.json")

    assert run(config_dir, "app-current") == 0
    assert "app_release" not in read(config_dir / "update-cache.json")


def test_app_update_creates_a_missing_cache(config_dir: Path) -> None:
    assert run(config_dir, "app-update") == 0
    assert read(config_dir / "update-cache.json")["app_release"]["tag_name"] == qa_state.FAKE_RELEASE_TAG
