from __future__ import annotations

import check


def names(changed: list[str], *, full: bool = False, dist_exists: bool = True) -> list[str]:
    work = check.plan(changed, changed, full=full, dist_exists=dist_exists)
    return ([work.build.name] if work.build else []) + [g.name for g in work.groups]


def test_docs_only_run_formatting():
    assert names(["docs/CLI.md", "CHANGELOG.md"]) == ["format"]


def test_docs_beside_code_run_only_formatting():
    assert names(["frontend/AGENTS.md", "slidercad_worker/README.md", "internal/AGENTS.md"]) == ["format"]


def test_shipped_docs_run_the_go_build():
    assert names(["skills/slidercad-modeling/SKILL.md"]) == ["format", "go"]


def test_frontend_source_skips_the_build():
    assert names(["frontend/src/lib/api.ts"]) == ["format", "frontend"]


def test_frontend_build_inputs_run_the_build():
    assert names(["frontend/package.json"])[0] == "frontend build"
    assert names(["frontend/vite.config.ts"])[0] == "frontend build"


def test_go_builds_the_frontend_only_when_dist_is_missing():
    assert names(["internal/config/config.go"]) == ["format", "go"]
    assert names(["internal/config/config.go"], dist_exists=False) == ["frontend build", "format", "go"]


def test_embedded_python_runs_python_and_go():
    assert names(["slidercad_worker/server.py"]) == ["format", "python", "go"]


def test_demo_library_runs_the_mirror_check():
    assert names(["examples/demo_library/gridfinity_bin/gridfinity_bin.py"]) == [
        "format",
        "python",
        "go",
        "demo mirror",
    ]


def test_python_runs_only_the_suites_a_change_can_affect():
    assert check.pytest_suites(["tools/qa_state.py"]) == ["tools"]
    assert check.pytest_suites(["slidercad_cli/check.py"]) == ["slidercad_cli/tests"]
    assert check.pytest_suites(["slidercad_worker/server.py"]) == ["slidercad_worker/tests", "slidercad_cli/tests"]
    assert check.pytest_suites(["python/slidercad/params.py"]) == check.ALL_SUITES
    assert check.pytest_suites(["skills/slidercad-modeling/SKILL.md", "docs/CLI.md"]) == []


def test_e2e_changes_vet_the_e2e_build():
    work = check.plan(["tests/e2e/harness_test.go"], [], full=False, dist_exists=True)
    go = next(g for g in work.groups if g.name == "go")
    assert ["go", "vet", "-tags", "e2e", "./tests/e2e/..."] in [s.argv for s in go.steps]


def test_formatters_get_only_files_still_on_disk():
    work = check.plan(["gone.py", "kept.py"], ["kept.py"], full=False, dist_exists=True)
    fmt = work.groups[0]
    argvs = [s.argv for s in fmt.steps]
    assert all("gone.py" not in a and "../gone.py" not in a for a in argvs)
    assert ["ruff", "format", "--check", "--quiet", "--force-exclude", "kept.py"] in argvs


def test_full_runs_every_group():
    assert names([], full=True) == ["frontend build", "format", "frontend", "python", "go", "demo mirror"]


def test_gofmt_output_is_a_failure(monkeypatch):
    class Done:
        returncode = 0
        stdout = "internal/x.go\n"

    monkeypatch.setattr(check.subprocess, "run", lambda *a, **k: Done())
    monkeypatch.setattr(check.shutil, "which", lambda name: name)
    assert check.run_step(check.Step(["gofmt", "-l", "x.go"], fail_on_output=True)) == (False, "internal/x.go")
    assert check.run_step(check.Step(["go", "vet"]))[0] is True
