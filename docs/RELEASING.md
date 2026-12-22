# Releasing SliderCAD

How SliderCAD decides on version numbers and cuts a release. Most of this is for
the maintainer; contributors only need [Day to day](#day-to-day).

---

## Version numbers

SliderCAD follows [Semantic Versioning 2.0.0](https://semver.org/). While it is
in pre-release (`0.y.z`) nothing is promised to stay stable, so the two numbers
mean:

| Release   | Example           | Contains                                                                             |
| :-------- | :---------------- | :----------------------------------------------------------------------------------- |
| **Minor** | `0.1.3` → `0.2.0` | New features, or anything that breaks a config, preset or model. Read the changelog. |
| **Patch** | `0.2.0` → `0.2.1` | Bug fixes only. Safe to upgrade without reading anything.                            |

From `1.0.0` the usual rules apply: major for breaking changes, minor for
features, patch for fixes.

The version belongs to a _release_, not to a commit. Nobody bumps a version
number while working; the number is chosen when a release is cut, from what has
collected in the changelog since the last one.

---

## Day to day

- **Keep `main` releasable.** Any commit on `main` could become the next
  release, so `main` never holds a half-finished feature that a user can reach.
  Small changes go straight to `main`; work that spans several sessions lives on
  a branch until it is done (see
  [Branching & Pull Requests](CONTRIBUTING.md#5-branching--pull-requests)).
- **Write the changelog as you go.** Every change a user would notice adds a
  line under `## [Unreleased]` in [`CHANGELOG.md`](../CHANGELOG.md), in the same
  commit as the change, using the
  [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) headings (`Added`,
  `Changed`, `Fixed`, `Removed`, `Security`). Internal refactors and test-only
  changes don't need a line.
- **Don't touch version numbers.** The app's version is the release tag, and no
  file carries it in git; the Python package's changes only in a release commit.

---

## When to release

- **Minor:** when a coherent set of features is finished. Give each minor
  release a rough theme and a rough date, and don't hold it for one more
  feature: ship what's done and move the rest to the next one.
- **Patch:** when a fix matters to people on the current release — a crash, lost
  data, a security issue, a platform that won't launch. Small fixes that don't
  can wait for the next minor.

---

## Cutting a release

### 1. Pick the version

First, check the changelog didn't miss anything. Skim what landed since the last
release and make sure every change a user would notice has a line under
`## [Unreleased]`:

```bash
git log --oneline vLAST..HEAD   # e.g. v0.1.0..HEAD
```

Then read `## [Unreleased]`. If it has any `Added` or `Removed` entries, or a
`Changed` entry that breaks something, it's a minor release. If it only has
fixes, it's a patch.

If anything breaks what an existing install already has on disk (a library
download, `config.json`, saved presets, a model's parameters), open the
release's changelog section with a short **Upgrading from X.Y** paragraph saying
what existing users will notice and what, if anything, to do about it. The
release workflow copies that section into the release notes, so it reaches the
people upgrading.

### 2. Write the release commit

The version itself goes only into the tag (step 6). The binary reads it at build
time, and [`release.yml`](../.github/workflows/release.yml) writes it into the
packaging files (`tools/stamp_version.py`), which hold `0.0.0` in git. So the
release commit only closes the changelog section:

1. In `CHANGELOG.md`, rename `## [Unreleased]` to `## [X.Y.Z] - YYYY-MM-DD` and
   open a fresh, empty `## [Unreleased]` above it.
2. Update the links at the bottom of the file: point `[Unreleased]` at
   `compare/vX.Y.Z...HEAD`, and add a line for the new version comparing it with
   the previous one, e.g.
   `[0.2.0]: https://github.com/slidercad/slidercad/compare/v0.1.0...v0.2.0`

If `python/slidercad/` changed since its last `py-vX.Y.Z` tag, release the
Python package in the same commit, numbered to this release's minor (see
[The `slidercad` Python package](#the-slidercad-python-package)): app `v0.7.0`
ships `slidercad` `0.7.0`.

Commit as `chore: release vX.Y.Z`.

### 3. Verify CI and local-only checks

1. Confirm **CI is green on `main`** (`.github/workflows/ci.yml` runs
   formatting, frontend check/test/build, Python tests, Go `vet`/`-race`/builds
   across Linux, macOS, and Windows, and `cad-e2e` at both `highest` and
   `lowest-direct`). The release and PyPI workflows do not run the tests again:
   they publish nothing until CI's run on the tagged commit has passed.
2. To support a newer `build123d` or `ocp_tessellate`, raise the upper bound in
   [`internal/setup/cad-requirements.txt`](../internal/setup/cad-requirements.txt)
   in a PR and verify its `cad-e2e` (`highest`) job passes on the new version.
   Never raise it without that run: fresh installs and upgrades follow the file,
   and the panel warns about any version above it.
3. Run the local-only checks CI does not cover:
    - `python tools/sync_demo_library.py` with `slidercad-models` checked out
      beside `slidercad` at its `main`: it syncs the demo library and pins that
      commit for CI. Commit any change, so CI tests the release against the
      library people will download.
    - `python -m slidercad_cli check ../slidercad-models` against a
      [`slidercad/models`](https://github.com/slidercad/models) checkout beside
      `slidercad`: that library's CI runs it only when the library changes
    - Verify `git status` shows no scratch files or `bin/` output.

### 4. Dry-run the packaging

Run [`release.yml`](../.github/workflows/release.yml) from the Actions tab ("Run
workflow") **before** tagging, with the version you are about to tag (`vX.Y.Z`)
so the installers carry it; left empty, a dry run is stamped `0.0.0`. Download
the `release-bundle` artifact and check that every expected installer is there
and that `SHA256SUMS.txt` lists them all.

GitHub sometimes has no macOS runner free, and a job that waits too long is
cancelled with _"The job was not acquired by Runner"_.
[`retry-starved-runners.yml`](../.github/workflows/retry-starved-runners.yml)
re-runs the failed jobs of such a CI or Release run once, by itself. If the job
starves again, re-run the failed jobs from the run page (or
`gh run rerun <run-id> --failed`); there is no need to start the whole release
again.

### 5. Smoke-test the installers

Ideally on a machine with no Python or `uv` already installed. On each platform,
go through the whole loop: first-launch setup (`uv`, managed Python, starter
library download) → move some sliders → save a preset → export a `.3mf`.

- **Windows:** run the NSIS installer, get past SmartScreen (_More info_ → _Run
  anyway_), and also try _Open in Slicer_ and _Reveal in Explorer_.
- **macOS:** open the `.dmg`, drag to Applications, and get past Gatekeeper as
  the README describes.
- **Linux:** install the `.deb` and the `.rpm`.

Then check that the **Demo Library** works with the network turned off, once
Python is set up.

### 6. Tag and publish

1. Make sure the starter library (`slidercad/models`) is clean and pushed,
   except for changes held back for this release (below).
2. Push the release commit, then an annotated tag:

    ```bash
    git tag -a vX.Y.Z -m "Release vX.Y.Z"
    git push origin main vX.Y.Z
    ```

3. Wait for `release.yml` to finish. It builds the installers while CI is still
   running, and once CI has passed on the release commit it creates a **draft**
   GitHub Release. The release notes are pre-filled with the matching
   `CHANGELOG.md` section and a link to the README's steps for opening an
   unsigned app. If it stops with _"CI did not pass"_, get CI green on that
   commit (re-run its failed jobs if a runner was the problem), then re-run the
   release's failed jobs: the installers already built are kept.
4. Edit the draft: title it like `vX.Y.Z (Alpha)`, review the pre-filled notes,
   and check the assets and `SHA256SUMS.txt`. Then publish.
5. If this release includes the Python package, push its `py-vX.Y.Z` tag now.
   That tag publishes to PyPI by itself, so it waits until the app's release is
   out.
6. Push any `slidercad/models` change that needs this release's SDK. Such a
   change waits on a branch until now: the library is downloaded from its
   `main`, so pushing it earlier hands people on the current release models that
   fail to import. Its CI already tested it against the app's `main`.

**Published releases are permanent.** Never move or delete the tag of one; if it
is broken, fix it and release the next patch.

Until you publish the draft, nobody has the build, so a `vX.Y.Z` tag can still
move to pick up a late fix. Commit and push the fix, wait for CI, delete the
draft, then move the tag, which builds a new draft:

```bash
git tag -f -a vX.Y.Z -m "Release vX.Y.Z"
git push --force origin vX.Y.Z
```

A `py-vX.Y.Z` tag never moves once pushed, because PyPI does not accept the same
version twice.

### 7. Afterwards

If anything about this process surprised you, fix this file so the next release
doesn't trip on it.

---

## Patching an older release

Normally a patch release is just a release from `main`, because `main` is kept
releasable. If `main` already holds unreleased work that isn't ready to ship,
patch from a maintenance branch instead:

```bash
git switch -c release/0.2 v0.2.0   # branch from the release being patched
git cherry-pick <fix-commit>       # the fix lands on main first, then is copied here
```

Then follow [Cutting a release](#cutting-a-release) from this branch, tagging
`v0.2.1`. Always fix `main` first and copy the fix back, never the other way
round, so `main` can't miss it. The further `main` has moved on, the more likely
the cherry-pick needs adjusting by hand, so keep this for the rare case it's
needed.

---

## Pre-release tags

Plain `vX.Y.Z` tags are the norm, so that GitHub's "latest release" link always
points at them. A tag with a suffix (`v0.5.0-beta.1`, `v1.0.0-rc.1`) is
published as a GitHub pre-release, which "latest" skips. They're reserved for
opt-in test builds, expected closer to `1.0.0`.

---

## The `slidercad` Python package

The `python/` package on PyPI is released with `py-vX.Y.Z` tags, and only when
`python/slidercad/` has changed since its last one. Its **minor follows the
app's**: a change released with app `0.7.0` is `slidercad` `0.7.0`, so "models
for SliderCAD 0.7 need `slidercad` 0.7 or later" holds without a lookup table.
An app minor that does not touch the package does not release it, so its minors
skip numbers (`0.5.0`, then `0.7.0`); semantic versioning allows the gap.
Patches are the package's own: a fix to the package alone is the next `0.7.z`,
whatever the app's patch number.

1. Set `__version__` in `python/slidercad/__init__.py`, the package's only
   version (`pyproject.toml` reads it).
2. Tag and push `py-vX.Y.Z`.
   [`pypi-publish.yml`](../.github/workflows/pypi-publish.yml) publishes it.

A minor goes out with its app release, in the same `chore: release` commit. A
patch to the package alone can go out on its own.
