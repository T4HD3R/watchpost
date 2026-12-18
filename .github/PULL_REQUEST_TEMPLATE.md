## Summary

<!-- Explain what this PR changes and why. Keep titles and descriptions in English. -->

## Changes

-

## Verification

- [ ] `go vet ./...` and `golangci-lint run ./...`
- [ ] `go test -count=1 ./...` (or `-race` on CGO-enabled runners)
- [ ] `pnpm --dir web openapi:gen` (if API contracts changed)
- [ ] `pnpm --dir web check` (if frontend changed)
- [ ] Single-binary / E2E smoke test verified (if applicable)

## Checklist

- [ ] Commit messages follow English Conventional Commits
- [ ] Security boundaries (`PathSandbox`, `SSRFPolicy`, secret redaction) preserved
- [ ] No private domains, internal IPs, local paths, or real credentials included
