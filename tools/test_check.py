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
    assert names(["internal/config/config.go"]) == ["format", "go", "api types"]
    assert names(["internal/config/config.go"], dist_exists=False) == ["frontend build", "format", "go", "api types"]


def test_embedded_python_runs_python_and_go():
    assert names(["slidercad_worker/server.py"]) == ["format", "python", "go"]


def test_demo_library_runs_the_mirror_check():
    assert names(["examples/demo_library/gridfinity_bin/gridfinity_bin.py"]) == [
        "format",
        "python",
        "go",
        "demo mirror",
    ]


def test_the_shared_preset_rules_run_both_sides():
    assert names([check.PRESET_RULES]) == ["format", "frontend", "python"]
    assert check.pytest_suites([check.PRESET_RULES]) == check.ALL_SUITES
    assert (check.ROOT / check.PRESET_RULES).is_file()


def test_python_runs_only_the_suites_a_change_can_affect():
    assert check.pytest_suites(["tools/qa_state.py"]) == ["tools"]
    assert check.pytest_suites(["slidercad_cli/check.py"]) == ["slidercad_cli/tests"]
    assert check.pytest_suites(["slidercad_worker/server.py"]) == ["slidercad_worker/tests", "slidercad_cli/tests"]
    assert check.pytest_suites(["python/slidercad/params.py"]) == check.ALL_SUITES
    assert check.pytest_suites(["pytest.ini"]) == check.pytest_suites(["conftest.py"]) == check.ALL_SUITES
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


def test_no_formatter_runs_when_every_changed_file_is_gone():
    # Prettier, Ruff and gofmt take an empty file list to mean the whole repository.
    assert check.plan(["gone.py"], [], full=False, dist_exists=True).groups == []
    assert check.format_steps([], full=False, fix=True) == []


def test_full_runs_every_group():
    assert names([], full=True) == [
        "frontend build",
        "format",
        "frontend",
        "python",
        "go",
        "api types",
        "demo mirror",
    ]


def test_the_generated_api_types_are_checked_when_they_or_go_change():
    assert names([check.API_TYPES]) == ["format", "frontend", "api types"]
    # A deleted struct file changes the types too, with nothing left to format.
    assert names(["internal/server/gone.go"])[-1] == "api types"
    assert names(["frontend/src/lib/types.ts"]) == ["format", "frontend"]


def test_fix_writes_the_api_types_after_formatting():
    steps = [s.argv for s in check.fix_steps(["internal/x.go"], ["internal/x.go"], full=False)]
    assert steps[-1] == ["go", "run", "./tools/apitypes"]
    assert ["gofmt", "-w", "internal/x.go"] in steps[:-1]
    assert check.fix_steps(["docs/CLI.md"], [], full=False) == []
    assert check.fix_steps([], [], full=True)[-1].argv == ["go", "run", "./tools/apitypes"]


def test_gofmt_output_is_a_failure(monkeypatch):
    class Done:
        returncode = 0
        stdout = "internal/x.go\n"

    monkeypatch.setattr(check.subprocess, "run", lambda *a, **k: Done())
    monkeypatch.setattr(check.shutil, "which", lambda name: name)
    assert check.run_step(check.Step(["gofmt", "-l", "x.go"], fail_on_output=True)) == (False, "internal/x.go")
    assert check.run_step(check.Step(["go", "vet"]))[0] is True


def test_ci_skips_go_and_e2e_for_docs():
    assert check.ci_jobs(["docs/CLI.md", "CHANGELOG.md", "frontend/AGENTS.md"]) == {"go": False, "e2e": False}


def test_ci_runs_e2e_for_the_frontend_but_not_go():
    assert check.ci_jobs(["frontend/src/lib/api.ts"]) == {"go": False, "e2e": True}


def test_ci_runs_go_for_the_generated_api_types():
    assert check.ci_jobs([check.API_TYPES]) == {"go": True, "e2e": True}


def test_ci_runs_both_for_embedded_python():
    assert check.ci_jobs(["slidercad_worker/server.py"]) == {"go": True, "e2e": True}


def test_ci_skips_both_for_tools():
    assert check.ci_jobs(["tools/qa_state.py"]) == {"go": False, "e2e": False}


def test_ci_runs_e2e_for_python_tests_as_it_has_the_cad_they_need():
    assert check.ci_jobs(["python/tests/test_params.py"]) == {"go": False, "e2e": True}


def test_ci_runs_e2e_for_what_it_reads_outside_the_code():
    assert check.ci_jobs(["tools/slidercad-models.lock"])["e2e"]
    assert check.ci_jobs(["LICENSE-EXCEPTIONS.md"])["e2e"]
    assert check.ci_jobs(["docs/LICENSE"])["e2e"]
    assert check.ci_jobs(["slidercad_cli/tests/test_cli.py"])["e2e"]


def test_ci_runs_everything_when_ci_itself_changes():
    for path in [".github/workflows/ci.yml", ".github/actions/require-ci/action.yml", "tools/check.py"]:
        assert check.ci_jobs([path]) == {"go": True, "e2e": True}
