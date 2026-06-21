<!-- Thanks for contributing to Polaris! -->

## What & why

What does this change, and why? (The diff shows *what*; explain *why*.)

## Checklist

- [ ] Follows [Conventional Commits](https://www.conventionalcommits.org/)
      (`type(scope): subject`); see `CONVENTIONS.md`.
- [ ] `go test ./...` passes locally (there is no CI gate; tests are
      contributor-run).
- [ ] `gofmt -w` + `go vet ./...` clean (the pre-commit hook enforces this).
- [ ] Stays within scope (coordinates *coding* work; not a PM tool — see
      `CLAUDE.md` → Scope boundary).
- [ ] Docs updated if a verb/flag/contract changed (`CLAUDE.md`, `--help`).

## Notes for the reviewer

Anything non-obvious, trade-offs made, or follow-ups deferred.
