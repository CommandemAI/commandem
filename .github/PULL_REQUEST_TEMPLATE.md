<!-- Thanks for contributing to Commandem! -->

## What and why

What does this change, and why? (The diff shows *what*; explain *why*.)

## How this lands

This repository is a one-way export of a private source repository. Your pull
request is not merged here: a maintainer applies your diff in the source
repository, credits you on that commit, and closes this PR with a link to the
release that ships it. See `CONTRIBUTING.md`, "How outside pull requests land".

## Checklist

- [ ] Every commit is signed off for the DCO (`git commit -s`; see
      `CONTRIBUTING.md`, "License and sign-off").
- [ ] Follows [Conventional Commits](https://www.conventionalcommits.org/)
      (`type(scope): subject`).
- [ ] `go build ./... && go vet ./...` and `gofmt` are clean.
- [ ] `go test` passes locally for the packages you changed (the full suite
      is `make test`).
- [ ] CI is green: `.github/workflows/ci.yml` runs on pull requests (build,
      test, vet and format on Ubuntu, plus vulnerability and lint jobs).
- [ ] Stays within scope: Commandem coordinates *coding* work across projects;
      it is not a project-management tool.
- [ ] Docs updated if a verb, flag or contract changed (`--help`,
      `docs/verb-index.md`).

## Notes for the reviewer

Anything non-obvious, trade-offs made, or follow-ups deferred.
