from __future__ import annotations

import json
from typing import Any

import pytest
from conftest import http_request, running_worker_server

from slidercad_worker.errors import describe_build_error


class StdFail_NotDone(Exception):
    pass


class Standard_ConstructionError(Exception):
    pass


class DraftAngleError(Exception):
    pass


def fillet(radius: float) -> None:
    raise StdFail_NotDone("BRep_API: command not done")


def make_hole() -> None:
    raise StdFail_NotDone("BRep_API: command not done")


def _make_loft() -> None:
    raise StdFail_NotDone("BRep_API: command not done")


def build_loft_part() -> None:
    fillet(5)


def sweep_multi() -> None:
    raise StdFail_NotDone("BRep_API: command not done")


def offset_3d() -> None:
    raise StdFail_NotDone("BRep_API: command not done")


def thicken() -> None:
    raise StdFail_NotDone("BRep_API: command not done")


def revolve() -> None:
    raise Standard_ConstructionError("gp_Dir() - input vector has zero norm")


def extrude_taper() -> None:
    raise StdFail_NotDone("BRep_API: command not done")


def draft() -> None:
    raise StdFail_NotDone("BRep_API: command not done")


def cut() -> None:
    raise StdFail_NotDone("BRep_API: command not done")


def _raised(fn: Any, *args: Any) -> BaseException:
    try:
        fn(*args)
    except BaseException as exc:
        return exc
    raise AssertionError("did not raise")


def test_fillet_failure_from_a_fillet_frame() -> None:
    assert describe_build_error(_raised(fillet, 5)) == (
        "A fillet or chamfer failed, often because its radius is too large for the edge."
    )


def test_fillet_and_chamfer_value_errors_from_build123d() -> None:
    fillet_msg = "Failed creating a fillet with radius of 20, try a smaller value or use max_fillet()"
    chamfer_msg = "Failed creating a chamfer, try a smaller length value(s)"
    for msg in (fillet_msg, chamfer_msg):
        assert "fillet or chamfer" in (describe_build_error(ValueError(msg)) or "")


def test_empty_boolean_result() -> None:
    summary = describe_build_error(ValueError("Boolean left an empty compound"))
    assert summary is not None and "boolean" in summary.lower()


def test_null_or_invalid_shape() -> None:
    for msg in ("Null TopoDS_Shape object", "invalid solid produced"):
        summary = describe_build_error(RuntimeError(msg))
        assert summary is not None and "invalid" in summary


def test_generic_occt_failure_is_not_blamed_on_fillets() -> None:
    assert describe_build_error(_raised(make_hole)) == "A CAD operation could not be completed with these parameters."
    assert describe_build_error(RuntimeError("BRep_API: command not done")) is not None


def test_loft_failure_from_frame_and_recovery_error() -> None:
    frame_summary = describe_build_error(_raised(_make_loft))
    assert frame_summary is not None and "loft" in frame_summary.lower()
    recovery_summary = describe_build_error(RuntimeError("Failed to create valid loft"))
    assert recovery_summary == frame_summary


def test_other_occt_operations_from_frames_and_types() -> None:
    assert "sweep" in (describe_build_error(_raised(sweep_multi)) or "").lower()
    assert "offset" in (describe_build_error(_raised(offset_3d)) or "").lower()
    assert "offset" in (describe_build_error(_raised(thicken)) or "").lower()
    assert "revolve" in (describe_build_error(_raised(revolve)) or "").lower()
    assert "extrude" in (describe_build_error(_raised(extrude_taper)) or "").lower()
    assert "draft" in (describe_build_error(_raised(draft)) or "").lower()
    assert "draft" in (describe_build_error(DraftAngleError("Draft operation failed.")) or "").lower()
    assert "boolean" in (describe_build_error(_raised(cut)) or "").lower()


def test_innermost_frame_wins_over_outer_helper() -> None:
    summary = describe_build_error(_raised(build_loft_part))
    assert summary is not None and "fillet or chamfer" in summary.lower()


def test_unrecognised_error_has_no_summary() -> None:
    assert describe_build_error(KeyError("x")) is None
    assert describe_build_error(ValueError("name must not be empty")) is None


def test_serve_adds_summary_to_the_500_body(monkeypatch: pytest.MonkeyPatch, tmp_path: Any) -> None:
    with running_worker_server(auth_token="tok") as (state, token, port):
        auth = {"Authorization": f"Bearer {token}"}

        def boom(*_a: Any, **_k: Any) -> Any:
            fillet(5)

        monkeypatch.setattr(state, "render", boom)
        status, _, raw = http_request(port, "POST", "/models/demo%2Fm/render", headers=auth, body={"params": {}})
        assert status == 500
        body = json.loads(raw)
        assert body["summary"].startswith("A fillet or chamfer failed")
        assert body["error"] == "BRep_API: command not done"
        assert "traceback" in body

        monkeypatch.setattr(state, "render", lambda *_a, **_k: (_ for _ in ()).throw(KeyError("x")))
        status, _, raw = http_request(port, "POST", "/models/demo%2Fm/render", headers=auth, body={"params": {}})
        assert status == 500 and "summary" not in json.loads(raw)
