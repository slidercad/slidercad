## Summary

<!-- Briefly describe what changed and why. -->

## Linked Issues

<!-- e.g. Closes #123 (or N/A) -->

## Type of Change

- [ ] Bug fix (`fix`)
- [ ] New feature (`feat`)
- [ ] Refactor / performance (`refactor` / `perf`)
- [ ] Tests (`test`)
- [ ] Documentation / build / CI (`docs` / `build` / `ci` / `chore`)
- [ ] Changes an on-disk format (`config.json`, `presets.json`) or the model
      contract (explain the impact in the summary)

## Verification

<!-- Summarize the checks/tests you ran locally. -->

- [ ] `python tools/check.py` passes
- [ ] Updated any E2E tests whose asserted behaviour this changes _(the suite
      itself runs before releases; see `docs/TEST_INFRA.md`)_

## Checklist

- [ ] PR title follows Conventional Commits (`<type>(<scope>): <subject>`)
- [ ] `CHANGELOG.md` has a line under `## [Unreleased]` _(if users would notice
      the change)_
- [ ] Documentation updated _(if contracts, CLI/env vars, or behavior changed)_
- [ ] No Wails imports added to `internal/server` and no security invariants
      weakened
