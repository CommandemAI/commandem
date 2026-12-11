# Contributing to Commandem

Start with a small, verified change. The [product handbook](gallery/docs.html)
explains user workflows; [CLAUDE.md](CLAUDE.md) is the shared architecture and
contribution guide, and [known limitations](docs/known-limitations.md) names
capabilities that are not yet supported.

## First contribution: build without installing

Use an authorized checkout while the release is private. You need Git and the
Go version/toolchain declared in [go.mod](go.mod); Go may download that toolchain
and module dependencies. Provider accounts, Xcode, Docker and a running agent
are not required for the portable CLI build and its fictional smoke fixture.

```sh
make build
./commandem version
./commandem --help
go test ./...
```

`make build` creates the ignored native `./commandem` executable. It does not
replace your installed CLI, launch a provider, register your projects or install
the app. The full Go suite uses temporary fixture state; tests requiring absent
optional capabilities disclose skips. Python 3 is needed for the release-export
fixture checks; without it that e2e check explicitly skips. Before release, run
`python3 scripts/test_release_public.py` explicitly.

Pick one bounded issue or propose a small change, add a regression test, and
open a pull request from your branch. Do not work directly on the integration
checkout while another agent is editing it. Coding agents in registered
projects must use the durable workbench workflow in [CLAUDE.md](CLAUDE.md)
and honor their applicable AGENTS.md instructions.
Never discard or stash another contributor's work.

## Optional native app and installation

The desktop app targets macOS 14+. Building it requires the selected full
Xcode toolchain/SDK and the repository wrappers, not an arbitrary standalone
Swift installation. Some on-device features require newer macOS/hardware.

The app uses the repository-owned, system-framework-only
[RelaunchSupport](menubar/RelaunchSupport/Package.swift) package. Mission 640
replaces the former private AppRelaunch dependency with independently authored
code, not a copy of that repository. See its
[design and verification limits](docs/design-independent-relaunch.md).
A maintainer's cached build alone is not public-contributor build evidence;
fresh credential-free resolution/build remains a separate release gate.
No additional repository publication or private-source redistribution is
authorized by this replacement.

For an authorized native checkout with those prerequisites:

```sh
./menubar/build.sh release
(cd menubar && ./swiftpm.sh test)
```

UI changes also need scripted visual evidence; see the snapshot and assembled
window instructions in CLAUDE.md. Building the app packages a local bundle but
is not a public notarization or physical-device acceptance result.

Only when you intend to change installed artifacts:

```sh
make install
./menubar/build.sh release install
```

Do not install over a binary used by a frozen study. `make hooks` is an optional
maintainer workflow that can rebuild/install after commits, not a first-clone
prerequisite. Signing/Keychain setup is a separate deliberate local action.

## Checks and CI

Install pre-commit if you want the local framework, then configure both stages:

```sh
pre-commit install --hook-type pre-commit --hook-type pre-push
```

[Local hooks](.pre-commit-config.yaml) run gofmt, vet, tidy, secret and roadmap
checks plus workbench isolation; Swift tests run for changed native sources
when the Xcode toolchain is available. Full Go tests are a **pre-push** gate,
not guaranteed by a successful commit. The secret hook can skip when the CLI
is missing; that is disclosed, not a clean security verdict. Never bypass
verification with `--no-verify` or report a skipped check as passed.

[CI](.github/workflows/ci.yml) exists for pull requests and manual dispatch, not
every push. It builds/tests/vets/formats on Ubuntu and runs vulnerability/lint
jobs. Linux full-suite portability remains open on Mission 589; a successful
Linux cross-build is not a green runtime or full-suite certificate. Consult the
[platform matrix](README.md#platform-support) before assuming macOS integrations
or security properties exist on another OS. Windows/WSL support is not certified.

## Adding a CLI command

1. Add `cmd/commandem/<verb>.go`. A flag-carrying handler is
   `cmdXxx(cmd *cobra.Command, args []string) int`; read typed getters from
   `cmd.Flags()`. A flagless handler can use `cmdXxx(args []string) int`.
2. Register it in `subcommands()` in `cmd/commandem/cobracmd.go`, using
   `leafCobra` for flags or `leaf` otherwise. Add it to `verbGroupID`.
3. Add command-tree tests via `execVerb` and package tests where appropriate.
   Use `test/e2e` for real-binary/flag/fixture proof. No real credentials or
   provider quota belong in a routine test.
4. Update help/reference and the CLAUDE.md verb index; `TestEveryVerbDocumented`
   guards the latter. UI consumers should reuse the shared contract and explain
   failed, unavailable and pending states rather than duplicating a data path.

## License and sign-off (DCO)

Commandem is licensed under the [Apache License 2.0](LICENSE). By contributing
you agree that your contribution is licensed under Apache-2.0 (section 5 of the
License). There is no CLA. Instead, every commit carries a Developer
Certificate of Origin sign-off, the text at
[developercertificate.org](https://developercertificate.org).

A `Signed-off-by:` line is your statement that you wrote the change, or
otherwise have the right to submit it under the project's open-source
license, and that you understand the contribution and your sign-off are
public and kept on record. It is a certification, not a copyright transfer.
Add it with:

```sh
git commit -s -m "fix(scope): subject"
```

`-s` appends `Signed-off-by: Your Name <you@users.noreply.github.com>` using
your configured git identity. Use a GitHub noreply address. Forgot it? Run
`git commit --amend -s` for the last commit, or `git rebase --signoff` on your
own branch. The name "Commandem" and its logo are covered by
[TRADEMARK.md](TRADEMARK.md), not by the license.

## How outside pull requests land

This public repository is a one-way export of a private source repository.
An outside pull request is reviewed here but **not merged here**:

1. A maintainer applies the pull request's diff in the private source
   repository and lands it through the normal checks.
2. That ported commit credits you with a `Co-authored-by: Your Name
   <you@users.noreply.github.com>` trailer, using the identity on your
   signed-off commits.
3. The change ships in the next export, and the pull request is closed with a
   link to that release.

The rule against `Co-Authored-By` trailers below is about maintainers and
agents crediting themselves. A trailer that credits an outside author is
attribution, not self-attribution, and is allowed. Note: the current export
script removes every `Co-Authored-By` trailer from exported commits, so until
it learns to keep outside-author credit, the release notes for that release
also name you.

## Review and privacy

- Use Conventional Commits: `<type>(<scope>): <subject>`, imperative and concise.
  Land one coherent workbench unit at a time; preserve concurrent edits.
- Include the causal chain: trigger, evidence, mechanism, change, measured
  effect and confidence. Keep failed trials and untested limits visible.
- Use a GitHub noreply author address. Do not commit personal identifying data,
  credentials, private transcripts or self-crediting `Co-Authored-By`
  trailers (crediting an outside author is fine; see above).
- No force-push or history rewrite. Public exports use a separately validated
  fresh history; changing visibility or publishing is an owner decision.
- Stdlib-first; use gofmt/vet and add dependencies only for a documented need.
  Local release staging is not permission to push, tag or deploy.

Useful first changes: a small regression test, a clear error/empty state, a
verified guide, or an example plugin. Discuss larger routing, safety, storage
or provider changes before implementing them. For security issues use the
private reporting policy in [SECURITY.md](SECURITY.md) (security@commandem.ai),
not a public exploit report. General questions: hello@commandem.ai.
