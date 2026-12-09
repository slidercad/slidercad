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
- **Don't touch version numbers.** They change only in a release commit.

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

### 2. Update the version everywhere

Every one of these must carry the new version before tagging:

1. `build/config.yml` (`info.version`) and the packaging files generated from
   it: `build/darwin/Info.plist`, `build/darwin/Info.dev.plist`,
   `build/linux/nfpm/nfpm.yaml`, `build/windows/info.json`,
   `build/windows/wails.exe.manifest`, `build/windows/nsis/wails_tools.nsh`
2. `frontend/package.json` (`version`) and `frontend/package-lock.json` (the two
   `"version"` entries for the root package; run `npm --prefix frontend install`
   to update them rather than editing by hand)
3. `README.md`: the `Status: Alpha (vX.Y.Z)` line near the top
4. `CHANGELOG.md`: rename `## [Unreleased]` to `## [X.Y.Z] - YYYY-MM-DD` and
   open a fresh, empty `## [Unreleased]` above it. Then update the links at the
   bottom of the file: point `[Unreleased]` at `compare/vX.Y.Z...HEAD`, and add
   a line for the new version comparing it with the previous one, e.g.
   `[0.2.0]: https://github.com/slidercad/slidercad/compare/v0.1.0...v0.2.0`
5. `docs/SECURITY.md`: the Supported Versions section, when a new minor (or
   major) line starts

Finally, search for the old version to catch anything this list misses, and add
it here if you find one:

```bash
git grep -n "X\.Y\.Z" -- ':!CHANGELOG.md' ':!examples/'   # the previous version
```

The hits that should stay are examples in prose (`docs/RELEASING.md`,
`docs/CONTRIBUTING.md`). If `python/slidercad/` changed since its last
`py-vX.Y.Z` tag, release the Python package in the same commit (see
[The `slidercad` Python package](#the-slidercad-python-package)).

Commit these together as `chore: release vX.Y.Z`.

### 3. Run every check

From the repository root:

```bash
npm --prefix frontend run check && npm --prefix frontend run test && npm --prefix frontend run build
pytest -v python/tests slidercad_worker/tests && python tools/sync_demo_library.py --check
go vet ./... && go vet -tags server ./... && go test -race -count=1 ./...
go build -o bin/slidercad . && go build -tags server -o bin/slidercad-server .
E2E_REQUIRE_CAD=1 go test -tags e2e -v -count=1 ./tests/e2e/...
```

The E2E suite runs only here, never in CI (see
[`TEST_INFRA.md`](TEST_INFRA.md)). It runs on Windows, Linux and macOS, but on
Windows the few assertions that walk the process table skip, so a Linux or macOS
run gives full coverage. On Windows, the `-race` step also needs MinGW `gcc` on
`PATH`.

Also run `python tests/validate_library.py` in a
[`slidercad/models`](https://github.com/slidercad/models) checkout, and make
sure `git status` shows no scratch files or `bin/` output.

### 4. Dry-run the packaging

Run [`release.yml`](../.github/workflows/release.yml) from the Actions tab ("Run
workflow") **before** tagging. Download the `release-bundle` artifact and check
that every expected installer is there and that `SHA256SUMS.txt` lists them all.

### 5. Smoke-test the installers

Ideally on a machine with no Python or `uv` already installed. On each platform,
go through the whole loop: first-launch setup (`uv`, managed Python, starter
library download) → move some sliders → save a preset → export a `.3mf`.

- **Windows:** run the NSIS installer, get past SmartScreen (_More info_ → _Run
  anyway_), and also try _Open in Slicer_ and _Reveal in Explorer_.
- **macOS:** open the `.dmg`, drag to Applications, and get past Gatekeeper as
  the README describes.
- **Linux:** install the `.deb` and the `.rpm`.

Then check that the **Demo Project** works with the network turned off, once
Python is set up.

### 6. Tag and publish

1. Make sure the starter library (`slidercad/models`) is clean and pushed.
2. Push the release commit, then an annotated tag:

    ```bash
    git tag -a vX.Y.Z -m "Release vX.Y.Z"
    git push origin main vX.Y.Z
    ```

3. Wait for `release.yml` to finish. It creates a **draft** GitHub Release with
   the matching `CHANGELOG.md` section pre-filled as the release notes.
4. Edit the draft: title it like `SliderCAD vX.Y.Z (Alpha)`, review the
   pre-filled notes, keep the unsigned-app instructions while builds are
   unsigned, and check the assets and `SHA256SUMS.txt`. Then publish.

Tags are permanent. Never move or delete a tag that has been pushed; if a
release is broken, fix it and release the next patch.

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

The `python/` package on PyPI is versioned separately from the app, with
`py-vX.Y.Z` tags. Release it only when `python/slidercad/` has changed:

1. Set the same version in `python/pyproject.toml` (`version`) and
   `python/slidercad/__init__.py` (`__version__`).
2. Tag and push `py-vX.Y.Z`.
   [`pypi-publish.yml`](../.github/workflows/pypi-publish.yml) publishes it.

This can happen alongside an app release or on its own.
