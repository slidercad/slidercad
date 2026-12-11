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

- [ ] `npm --prefix frontend run format:check && ruff format --check . && ruff check . && test -z "$(gofmt -l .)"`
- [ ] `npm --prefix frontend run check && npm --prefix frontend run test && npm --prefix frontend run build`
- [ ] `pytest -v python/tests slidercad_worker/tests tools && python tools/sync_demo_library.py --check`
- [ ] `go vet ./... && go vet -tags server ./... && go test -race -count=1 ./...`
- [ ] Updated any E2E tests whose asserted behaviour this changes _(the suite
      itself runs before releases; see `docs/TEST_INFRA.md`)_

## Checklist

- [ ] PR title follows Conventional Commits (`<type>(<scope>): <subject>`)
- [ ] `CHANGELOG.md` has a line under `## [Unreleased]` _(if users would notice
      the change)_
- [ ] Documentation updated _(if contracts, CLI/env vars, or behavior changed)_
- [ ] No Wails imports added to `internal/server` and no security invariants
      weakened
