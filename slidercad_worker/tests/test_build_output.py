"""What models print: in the file that the app reads while they build, in the answer, and in the log."""

from __future__ import annotations

import io
import json
import sys
import threading
from pathlib import Path
from typing import Any

import pytest

from conftest import http_request, running_worker_server
from slidercad_worker import errors, tessellate
from slidercad_worker.build_output import CUT_NOTE, MAX_CHARS, RenderOutput, recorded
from slidercad_worker.state import WorkerState


def _model(library: Path, name: str, source: str) -> str:
    library.mkdir(exist_ok=True)
    (library / f"{name}.py").write_text(source, encoding="utf-8")
    return f"lib/{name}"


def _state(library: Path, output_file: Path) -> WorkerState:
    return WorkerState([{"id": "lib", "name": "Lib", "path": str(library)}], output_file=str(output_file))


def _fail(state: WorkerState, model_id: str, build_id: str, **params: Any) -> str:
    """What a model printed in a render that fails, which needs no CAD packages."""
    with pytest.raises(RuntimeError, match="no shape") as failed:
        state.render(model_id, params, build_id=build_id)
    return errors.output_of(failed.value)


def test_text_is_in_the_file_as_soon_as_it_is_printed(tmp_path: Path) -> None:
    file = tmp_path / "output"
    render = RenderOutput(str(file))
    with render.of("first"):
        with recorded(render) as output:
            print("größe", 1)
            assert file.read_text(encoding="utf-8") == "first\ngröße 1\n"
            output.add("half \udc80\n")
        assert output.text == render.text == "größe 1\nhalf \udc80\n"
        assert file.read_text(encoding="utf-8") == "first\ngröße 1\nhalf \\udc80\n"
    with render.of("second"):
        assert (file.read_text(encoding="utf-8"), render.text) == ("second\n", "")


def test_a_model_that_prints_without_end_fills_neither_the_file_nor_the_log(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    file = tmp_path / "output"
    render = RenderOutput(str(file))
    with render.of("loop"), recorded(render) as output:
        for _ in range(200_000):
            print("again")
    assert output.text == capsys.readouterr().out == file.read_text(encoding="utf-8").removeprefix("loop\n")
    assert output.text.endswith(f"\n{CUT_NOTE}")
    assert len(output.text) <= MAX_CHARS + 1 + len(CUT_NOTE)


def test_what_fits_exactly_is_not_cut() -> None:
    render = RenderOutput()
    with recorded(render) as output:
        sys.stdout.write("x" * MAX_CHARS)
        assert output.text == "x" * MAX_CHARS
        sys.stdout.write("y")
    assert output.text == "x" * MAX_CHARS + "\n" + CUT_NOTE


def test_a_command_prints_everything(capsys: pytest.CaptureFixture[str]) -> None:
    with recorded(RenderOutput()):
        for _ in range(MAX_CHARS):
            print("again")
    assert capsys.readouterr().out == "again\n" * MAX_CHARS


def test_output_outside_a_render_is_not_taken_for_its(tmp_path: Path) -> None:
    file = tmp_path / "output"
    render = RenderOutput(str(file))
    with render.of("shown"), recorded(render):
        print("shown")
    with recorded(render) as exported:
        print("exported")
    assert exported.text == "exported\n"
    assert (file.read_text(encoding="utf-8"), render.text) == ("shown\nshown\n", "shown\n")


def test_a_full_disk_does_not_fail_the_build(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    class Full(io.BytesIO):
        def write(self, _: Any) -> int:
            raise OSError("No space left on device")

    render = RenderOutput(str(tmp_path / "output"))
    monkeypatch.setattr(render, "_file", Full())
    with render.of("full"), recorded(render):
        print("still built")
    assert render.text == "still built\n"


def test_a_stream_kept_from_an_earlier_block_writes_to_the_current_one(capsys: pytest.CaptureFixture[str]) -> None:
    render = RenderOutput()
    with recorded(render):
        kept = sys.stdout
    with recorded(render) as output:
        kept.write("from a handler\n")
        sys.stdout = kept  # as a model does that puts back what it found when it was imported
        print("put back")
    assert output.text == "from a handler\n"
    assert capsys.readouterr().out == "from a handler\nput back\n"


@pytest.mark.usefixtures("cad_available")
def test_a_failure_has_all_that_the_build_printed(tmp_path: Path) -> None:
    model = _model(
        tmp_path / "lib",
        "talks",
        "import logging\nlog = logging.getLogger('talks')\nlog.propagate = False\n"
        "log.addHandler(logging.StreamHandler())\nprint('imported')\n"
        "def create(w: float = 1.0):\n    print('width', w)\n    log.warning('logged')\n"
        "    raise RuntimeError('no shape')\n",
    )
    file = tmp_path / "output"
    state = _state(tmp_path / "lib", file)
    for build_id, width in (("a", 2.0), ("b", 3.0)):
        printed = _fail(state, model, build_id, w=width)
        assert printed == f"imported\nwidth {width}\nlogged\n"
        assert file.read_text(encoding="utf-8") == f"{build_id}\n{printed}"


@pytest.mark.usefixtures("cad_available")
@pytest.mark.parametrize(
    ("returned", "layout", "error", "printed"),
    [
        ("[]", "", "Model returned no geometry.", "imported\nparts\nreference\n"),
        ("object()", "", "no mesh", "imported\nparts\nreference\n"),
        ("object()", "flat", "does not fit", "imported\nparts\nflat\n"),
        ("object()", "missing", "missing", "imported\n"),
    ],
    ids=["no geometry", "no mesh, also without the reference", "a layout", "before the build"],
)
def test_a_failure_after_the_build_has_what_it_printed_too(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, returned: str, layout: str, error: str, printed: str
) -> None:
    source = f"""from slidercad import export_layout
print('imported')
def create():
    print('parts')
    return {returned}
def reference():
    print('reference')
    return object()
@export_layout("Flat")
def flat(model):
    print('flat')
    raise RuntimeError('does not fit')
"""

    def no_mesh(*_: Any, **__: Any) -> Any:
        raise RuntimeError("no mesh")

    model = _model(tmp_path / "lib", "shelf", source)
    if returned != "[]":
        monkeypatch.setattr(tessellate, "tessellate_result", no_mesh)
    with running_worker_server([{"id": "lib", "name": "Lib", "path": str(tmp_path / "lib")}]) as (_, token, port):
        path = f"/models/{model.replace('/', '%2F')}/render"
        headers = {"Authorization": f"Bearer {token}"}
        _, _, raw = http_request(port, "POST", path, headers=headers, body={"params": {}, "layout": layout})
    answer = json.loads(raw)
    assert error in answer["error"]
    assert (answer["output"], answer.get("stage")) == (printed, "layout" if layout == "flat" else None)


@pytest.mark.usefixtures("cad_available")
def test_the_file_is_of_the_build_that_runs_and_not_of_one_that_waits(tmp_path: Path) -> None:
    """A build that hangs holds the worker's lock, which reading its output must not take."""
    library = tmp_path / "lib"
    hangs = _model(
        library,
        "hangs",
        "import builtins\ndef create(w: float = 1.0):\n    print('at width', w)\n"
        "    builtins.test_build_reached.set()\n    builtins.test_build_goes_on.wait(20)\n"
        "    raise RuntimeError('no shape')\n",
    )
    other = _model(library, "other", "def create():\n    print('other')\n    raise RuntimeError('no shape')\n")
    file = tmp_path / "output"
    state = _state(library, file)
    reached, goes_on = threading.Event(), threading.Event()
    with pytest.MonkeyPatch.context() as patch:
        patch.setattr("builtins.test_build_reached", reached, raising=False)
        patch.setattr("builtins.test_build_goes_on", goes_on, raising=False)
        answers: dict[str, Any] = {}
        first = threading.Thread(target=lambda: answers.update(first=state.render(hangs, {}, build_id="first")))
        second = threading.Thread(target=lambda: answers.update(second=_fail(state, other, "second")))
        first.start()
        assert reached.wait(10)
        before = state._render_seq
        second.start()
        while state._render_seq == before:
            second.join(0.01)
        assert file.read_text(encoding="utf-8") == "first\nat width 1.0\n"
        goes_on.set()
        first.join(10)
        second.join(10)
    assert answers == {"first": {"ok": False, "superseded": True, "model_id": hangs}, "second": "other\n"}
    assert file.read_text(encoding="utf-8") == "second\nother\n"


@pytest.mark.cad
def test_reference_geometry_that_comes_after_the_parts_adds_to_their_output(tmp_path: Path) -> None:
    pytest.importorskip("build123d")
    pytest.importorskip("ocp_tessellate")
    model = _model(
        tmp_path / "lib",
        "shelf",
        "from build123d import Box\nprint('imported')\ndef create(w: float = 4.0):\n    print('parts')\n"
        "    return Box(w, 4, 4)\ndef reference(w: float = 4.0):\n    print('reference')\n    return Box(w, 9, 1)\n",
    )
    file = tmp_path / "output"
    state = _state(tmp_path / "lib", file)
    parts = state.render(model, {}, defer_reference=True, build_id="edit")
    assert (parts["reference_pending"], parts["output"]) == (True, "imported\nparts\n")
    whole = state.render(model, {}, build_id="edit")
    assert whole["output"] == "imported\nparts\nreference\n"
    assert file.read_text(encoding="utf-8") == f"edit\n{whole['output']}"

    cached = state.render(model, {}, build_id="again")
    assert (cached["cached"], cached["output"]) == (True, whole["output"])
    assert file.read_text(encoding="utf-8") == "again\n"
