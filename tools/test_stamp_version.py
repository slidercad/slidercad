from __future__ import annotations

import shutil
from pathlib import Path

import pytest
import stamp_version
from stamp_version import PACKAGE_INIT, PLACEHOLDER, TARGETS, numeric_version, stamp

PATHS = sorted({t.path for t in TARGETS})


@pytest.fixture
def packaging_copy(tmp_path: Path) -> Path:
    """A copy of the repository's packaging files, so stamping never touches the checkout."""
    for rel in PATHS:
        dest = tmp_path / rel
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(stamp_version.REPO_ROOT / rel, dest)
    return tmp_path


@pytest.mark.parametrize(
    ("version", "expected"),
    [
        ("v0.4.0", "0.4.0"),
        ("0.4.0", "0.4.0"),
        ("v0.10.12", "0.10.12"),
        ("v0.5.0-beta.1", "0.5.0"),
        ("dev-1a2b3c4", PLACEHOLDER),
        (PLACEHOLDER, PLACEHOLDER),
    ],
)
def test_numeric_version(version: str, expected: str) -> None:
    assert numeric_version(version) == expected


@pytest.mark.parametrize("version", ["", "v0.4", "py-v0.3.1", "latest", "v0.4.0.1"])
def test_numeric_version_rejects_non_versions(version: str) -> None:
    with pytest.raises(ValueError):
        numeric_version(version)


@pytest.mark.parametrize(
    ("version", "code"),
    [("v1.2.3", 0), ("v1.2.3-rc.1", 0), ("dev-1a2b3c4", 0), ("v1.2.4", 1)],
)
def test_check_wants_the_package_at_the_release_version(
    version: str, code: int, tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    init = tmp_path / PACKAGE_INIT
    init.parent.mkdir(parents=True)
    init.write_text('"""Docs."""\n\n__version__ = "1.2.3"\n', encoding="utf-8")
    monkeypatch.setattr(stamp_version, "REPO_ROOT", tmp_path)

    assert stamp_version.main(["--check", version]) == code
    if code:
        assert f"{PACKAGE_INIT} has 1.2.3, not 1.2.4" in capsys.readouterr().err


def test_committed_files_hold_the_placeholder(packaging_copy: Path) -> None:
    # Stamping the placeholder over the committed files must change nothing; if it does, a
    # release version was committed and the next dry run would ship it.
    before = {rel: (packaging_copy / rel).read_bytes() for rel in PATHS}
    stamp(packaging_copy, PLACEHOLDER)
    assert {rel: (packaging_copy / rel).read_bytes() for rel in PATHS} == before


def test_stamp_writes_every_version_field(packaging_copy: Path) -> None:
    assert sorted(stamp(packaging_copy, "v1.22.333")) == PATHS
    for rel in PATHS:
        text = (packaging_copy / rel).read_text(encoding="utf-8")
        assert "1.22.333" in text, rel

    manifest = (packaging_copy / "build/windows/wails.exe.manifest").read_text(encoding="utf-8")
    assert 'name="com.slidercad.app" version="1.22.333.0"' in manifest
    # The Common-Controls dependency keeps its own version.
    assert 'version="6.0.0.0"' in manifest


def test_stamp_fails_when_a_field_is_missing(packaging_copy: Path) -> None:
    nfpm = packaging_copy / "build/linux/nfpm/nfpm.yaml"
    nfpm.write_text(nfpm.read_text(encoding="utf-8").replace('version: "0.0.0"', ""), encoding="utf-8")
    with pytest.raises(ValueError, match="nfpm.yaml"):
        stamp(packaging_copy, "v1.0.0")
