"""Run the checks a change needs, in parallel, and show only what failed.

    python tools/check.py           # checks for what changed since origin/main
    python tools/check.py --fix     # run the formatters first
    python tools/check.py --full    # every check, as CI runs them on one platform
    python tools/check.py --ci-jobs # the CI jobs a pull request needs, for GitHub Actions

"What changed" is every file that differs from the merge base with origin/main,
committed or not, plus untracked files. Each changed path selects check groups
(formatting, frontend, Python, Go, generated API types, demo mirror), and the groups
run side by side.
A passing group prints one line; a failing one prints the output of the step that
failed. CI still runs everything, on every platform, with the race detector and
the CAD end-to-end suite: on a pull request, every job the change can affect
(--ci-jobs), and once merged, all of them.
"""

from __future__ import annotations

import argparse
import shutil
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor, as_completed
from dataclasses import dataclass, field
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

# The pytest suites each changed path can affect. The slidercad package is used
# by everything; the CLI drives the worker in-process.
ALL_SUITES = ["python/tests", "slidercad_worker/tests", "slidercad_cli/tests", "tools"]
PYTEST_SUITES = {
    "python/": ALL_SUITES,
    "requirements-dev.txt": ALL_SUITES,
    "pytest.ini": ALL_SUITES,
    "conftest.py": ALL_SUITES,
    "slidercad_worker/": ["slidercad_worker/tests", "slidercad_cli/tests"],
    "examples/": ["slidercad_worker/tests", "slidercad_cli/tests"],
    "slidercad_cli/": ["slidercad_cli/tests"],
    # Cases the CLI's preset reading shares with Go.
    "internal/presets/testdata/": ["slidercad_cli/tests"],
    "tools/": ["tools"],
}

# Paths the Go build embeds or compiles, besides *.go files.
GO_PREFIXES = (
    "internal/",
    "cmd/",
    "tests/e2e/",
    "slidercad_worker/",
    "slidercad_cli/",
    "python/slidercad/",
    "examples/demo_library/",
    "skills/slidercad-modeling/",
    "build/appicon.png",
)
GO_FILES = ("go.mod", "go.sum")

# The page's API types, which tools/apitypes writes from the Go structs.
API_TYPES = "frontend/src/lib/apiTypes.gen.ts"
API_TYPES_COMMAND = ["go", "run", "./tools/apitypes"]

# Preset rules the page repeats from the slidercad package, run by Vitest as well as pytest.
PRESET_RULES = "python/tests/testdata/preset_rules.json"

# Markdown the app embeds and ships; any other .md only needs formatting.
SHIPPED_DOCS = ("skills/slidercad-modeling/", "examples/demo_library/")

# CI configuration, and the code that picks CI's jobs: a change here runs every job.
CI_CONFIG = (".github/", "tools/check.py")

# Folders the CAD e2e job never reads. Its suite reads files from across the repository (the
# frontend bundle, the demo library, the licences), so a pull request skips it only when every
# change is in one of these, or is prose.
E2E_UNSEEN = (".agents/", "frontend/ui-tests/", "tools/")
# The exceptions: the e2e job checks the demo mirror against the pinned library.
E2E_TOOLS = ("tools/slidercad-models.lock", "tools/sync_demo_library.py")

# Frontend files that change what the production bundle is, so the build runs.
BUILD_INPUTS = ("frontend/package.json", "frontend/package-lock.json", "frontend/index.html", "frontend/vite.config.")

# Run from frontend/, where Prettier's plugins are installed.
PRETTIER = [
    "node",
    "node_modules/prettier/bin/prettier.cjs",
    "--log-level",
    "warn",
    "--ignore-path",
    "../.gitignore",
    "--ignore-path",
    "../.prettierignore",
    "--ignore-unknown",
    # Changed files can all be ignored ones (a demo library file, say), which is not an error.
    "--no-error-on-unmatched-pattern",
]


@dataclass
class Step:
    """One command. With fail_on_output, any output is a failure (gofmt -l lists unformatted files)."""

    argv: list[str]
    cwd: str = "."
    fail_on_output: bool = False


@dataclass
class Group:
    name: str
    steps: list[Step] = field(default_factory=list)
    # Run every step even after one fails: formatters are independent, so report them all.
    keep_going: bool = False


@dataclass
class Plan:
    # Runs first, alone: the Go build embeds frontend/dist, so nothing may read it half-written.
    build: Group | None
    groups: list[Group]


def format_steps(files: list[str], *, full: bool, fix: bool) -> list[Step]:
    """Prettier, Ruff and gofmt over the changed files, or the whole repository with full.

    With fix they write their changes; without it they report what is not formatted.
    """
    if full:
        every_type = ruff_formatted = python = go = ["."]
    else:
        every_type = files
        # Ruff also formats the Python code blocks in Markdown.
        ruff_formatted = [f for f in files if f.endswith((".py", ".md"))]
        python = [f for f in files if f.endswith(".py")]
        go = [f for f in files if f.endswith(".go")]

    # Given no files at all, each tool would do the whole repository, so an empty list is no step.
    steps: list[Step] = []
    if every_type:
        paths = [f"../{f}" for f in every_type]
        steps.append(Step([*PRETTIER, "--write" if fix else "--check", *paths], cwd="frontend"))
    if ruff_formatted:
        check = [] if fix else ["--check"]
        steps.append(Step(["ruff", "format", *check, "--quiet", "--force-exclude", *ruff_formatted]))
    if python:
        repair = ["--fix"] if fix else []
        steps.append(Step(["ruff", "check", *repair, "--quiet", "--force-exclude", *python]))
    if go:
        steps.append(Step(["gofmt", "-w" if fix else "-l", *go], fail_on_output=True))
    return steps


def is_prose(path: str) -> bool:
    """Markdown is prose to every check but formatting, unless the app ships it or it is a licence."""
    return path.endswith(".md") and not path.startswith(SHIPPED_DOCS) and "LICENSE" not in path


def touches_go(path: str) -> bool:
    return path.endswith(".go") or path in GO_FILES or path.startswith(GO_PREFIXES)


def touches_api_types(path: str) -> bool:
    """Whether a change can leave the generated API types out of date."""
    return path.endswith(".go") or path in ("go.mod", API_TYPES)


def ci_jobs(changed: list[str]) -> dict[str, bool]:
    """The CI jobs a pull request needs that do not always run, by job id."""
    if any(p.startswith(CI_CONFIG) for p in changed):
        return {"go": True, "e2e": True}
    code = [p for p in changed if not is_prose(p)]
    return {
        # The Go job also checks the generated types, so editing them by hand runs it.
        "go": any(touches_go(p) or p == API_TYPES for p in code),
        "e2e": any(p in E2E_TOOLS or not p.startswith(E2E_UNSEEN) for p in code),
    }


def pytest_suites(changed: list[str]) -> list[str]:
    """The suites the changed paths can affect, in ALL_SUITES order."""
    wanted = {
        suite for p in changed for prefix, suites in PYTEST_SUITES.items() if p.startswith(prefix) for suite in suites
    }
    return [s for s in ALL_SUITES if s in wanted]


def plan(changed: list[str], existing: list[str], *, full: bool, dist_exists: bool) -> Plan:
    """Picks the checks for the changed paths. existing is the subset still on disk, for the formatters."""

    code = [p for p in changed if not is_prose(p)]

    def any_path(test) -> bool:
        return full or any(test(p) for p in code)

    frontend = any_path(lambda p: p.startswith("frontend/") or p == PRESET_RULES)
    suites = ALL_SUITES if full else pytest_suites(code)
    go = any_path(touches_go)
    e2e = any_path(lambda p: p.startswith("tests/e2e/"))
    mirror = any_path(lambda p: p.startswith("examples/demo_library/"))
    needs_build = any_path(lambda p: p.startswith(BUILD_INPUTS)) or (go and not dist_exists)

    groups: list[Group] = []
    formatting = format_steps(existing, full=full, fix=False)
    if formatting:
        groups.append(Group("format", formatting, keep_going=True))
    if frontend:
        groups.append(
            Group(
                "frontend",
                [Step(["npm", "--prefix", "frontend", "run", "check"]), Step(["npm", "--prefix", "frontend", "test"])],
            )
        )
    if suites:
        groups.append(Group("python", [Step(["pytest", "-q", "-n", "auto", *suites])]))
    if go:
        steps = [
            Step(["go", "vet", "./..."]),
            Step(["go", "vet", "-tags", "server", "./..."]),
        ]
        if e2e:
            steps.append(Step(["go", "vet", "-tags", "e2e", "./tests/e2e/..."]))
        # Cached results stand in for unchanged packages; CI runs -race and -count=1.
        steps.append(Step(["go", "test", "./..."]))
        groups.append(Group("go", steps))
    if any_path(touches_api_types):
        groups.append(Group("api types", [Step([*API_TYPES_COMMAND, "--check"])]))
    if mirror:
        groups.append(Group("demo mirror", [Step([sys.executable, "tools/sync_demo_library.py", "--check"])]))

    build = Group("frontend build", [Step(["npm", "--prefix", "frontend", "run", "build"])]) if needs_build else None
    return Plan(build=build, groups=groups)


def fix_steps(changed: list[str], existing: list[str], *, full: bool) -> list[Step]:
    """What --fix writes: the formatting, then the API types from the Go comments as formatted."""
    steps = format_steps(existing, full=full, fix=True)
    if full or any(touches_api_types(p) for p in changed):
        steps.append(Step(API_TYPES_COMMAND))
    return steps


@dataclass
class Result:
    group: str
    seconds: float
    # Each failed step with its output; empty when the group passed.
    failures: list[tuple[Step, str]] = field(default_factory=list)

    @property
    def ok(self) -> bool:
        return not self.failures


def run_step(step: Step) -> tuple[bool, str]:
    exe = shutil.which(step.argv[0])
    if exe is None:
        return False, f"{step.argv[0]} is not installed or not on PATH"
    proc = subprocess.run(
        [exe, *step.argv[1:]],
        check=False,
        cwd=ROOT / step.cwd,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
        encoding="utf-8",
        errors="replace",
    )
    out = proc.stdout.strip()
    ok = proc.returncode == 0 and not (step.fail_on_output and out)
    return ok, out


def run_group(group: Group) -> Result:
    start = time.monotonic()
    failures: list[tuple[Step, str]] = []
    for step in group.steps:
        ok, out = run_step(step)
        if not ok:
            failures.append((step, out))
            if not group.keep_going:
                break
    return Result(group.name, time.monotonic() - start, failures)


def report(result: Result) -> None:
    status = "PASS" if result.ok else "FAIL"
    print(f"{status}  {result.group}  ({result.seconds:.1f}s)", flush=True)
    for step, output in result.failures:
        where = f" (in {step.cwd})" if step.cwd != "." else ""
        print(f"      $ {' '.join(step.argv)}{where}")
        if output:
            print(output)
        print(flush=True)


def git(*args: str) -> str:
    proc = subprocess.run(["git", *args], cwd=ROOT, capture_output=True, text=True, check=True)
    return proc.stdout


def changed_paths(base: str) -> list[str]:
    merge_base = git("merge-base", base, "HEAD").strip()
    tracked = git("diff", "--name-only", merge_base).splitlines()
    untracked = git("ls-files", "--others", "--exclude-standard").splitlines()
    return sorted({p for p in tracked + untracked if p})


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--full", action="store_true", help="run every check, whatever changed")
    parser.add_argument("--fix", action="store_true", help="run the formatters and generator before checking")
    parser.add_argument("--base", default="origin/main", help="compare against this ref (default: origin/main)")
    parser.add_argument(
        "--ci-jobs", action="store_true", help="print the CI jobs the change needs as id=true|false lines, and exit"
    )
    args = parser.parse_args(argv)

    if args.ci_jobs:
        for job, needed in ci_jobs(changed_paths(args.base)).items():
            print(f"{job}={str(needed).lower()}")
        return 0

    changed: list[str] = []
    if not args.full:
        try:
            changed = changed_paths(args.base)
        except subprocess.CalledProcessError as err:
            print(f"Could not compare with {args.base}: {err.stderr.strip()}", file=sys.stderr)
            return 2
        if not changed:
            print(f"Nothing differs from {args.base}. Use --full to check everything.")
            return 0
    existing = [p for p in changed if (ROOT / p).is_file()]

    if args.fix:
        for step in fix_steps(changed, existing, full=args.full):
            ok, out = run_step(step)
            if not ok:
                print(f"FAIL  fix\n      $ {' '.join(step.argv)}\n{out}", flush=True)
                return 1

    work = plan(changed, existing, full=args.full, dist_exists=(ROOT / "frontend/dist/index.html").is_file())
    scope = "everything" if args.full else f"{len(changed)} changed path{'s' if len(changed) != 1 else ''}"
    print(f"Checking {scope}: {', '.join(g.name for g in ([work.build] if work.build else []) + work.groups)}")

    ok = True
    if work.build:
        result = run_group(work.build)
        report(result)
        ok = result.ok
    if ok:
        with ThreadPoolExecutor(max_workers=len(work.groups) or 1) as pool:
            for future in as_completed([pool.submit(run_group, g) for g in work.groups]):
                result = future.result()
                report(result)
                ok = ok and result.ok
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
