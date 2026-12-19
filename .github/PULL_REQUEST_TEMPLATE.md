## Summary

<!-- Explain what this PR changes and why. Keep titles and descriptions in English. -->
<!-- Docs site: https://t4hd3r.github.io/watchpost/ | Contributing guide: CONTRIBUTING.md -->

## Changes

-

## Verification

- [ ] `go vet ./...` and `golangci-lint run ./...`
- [ ] `go test -count=1 ./...` (or `-race` on CGO-enabled runners)
- [ ] `pnpm --dir web openapi:gen` & `pnpm --dir docs openapi:sync` (if API contracts changed)
- [ ] `pnpm --dir web check` (if frontend changed)
- [ ] `pnpm --dir docs build` (if documentation changed)
- [ ] Single-binary / E2E smoke test verified (if applicable)

## Checklist

- [ ] Commit messages follow English Conventional Commits
- [ ] Security boundaries (`PathSandbox`, `SSRFPolicy`, `O(1)` streaming, secret redaction) preserved
- [ ] User-facing docs updated in `docs/` (and `README.md` / `README.zh-CN.md` if applicable)
- [ ] No private domains, internal IPs, personal emails, local paths, or real credentials included
