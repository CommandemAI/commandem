# Contributing to Polaris

Concise guide for contributors. See [CLAUDE.md](CLAUDE.md) for detailed conventions, architecture, and scope boundaries.

## Your first contribution

New here? Welcome. Polaris has opinions — the [CLAUDE.md](CLAUDE.md) doctrine,
the anti-goals — and those exist to keep a large surface coherent, **not to
gatekeep**. You do not need to absorb all of it to contribute. The short path:

1. **Build it:** `make install`. Run tests: `go test ./...`. That's the whole loop.
2. **Grab a `good first issue`** (labeled). They're scoped so you can land a
   change without touching the doctrine.
3. **Don't over-think the conventions.** Open the PR — the pre-commit hook runs
   gofmt/vet/tests, and we'll sort the rest in review. Real-but-imperfect beats
   perfect-but-never.

### Good first issues we'd love help with

- **Linux parity** for a macOS-only verb (graceful degradation).
- **A small `--json` consumer** or a new `eval` / `recall` output format.
- **An example plugin** (`examples/plugins/`) — a self-contained executable.
- **Docs**: a quickstart, a recipe, or a screenshot refresh.
- **A test for an untested verb** — the surface is large; coverage gaps are
  genuine entry points.

### What we'll push back on (so you don't waste effort)

The [scope boundary](CLAUDE.md) is real: no PM/task-tracking, no SaaS/hosted
service, no reimplementing single-repo agents (we *dispatch* to the native
CLIs). If your idea is cross-project coordination, it's probably in scope —
**open an issue first** and we'll sanity-check the fit before you build.

## Prerequisites

- **Go 1.25+** (check `go.mod` for the exact toolchain line)
- **Swift toolchain** (Xcode CLI tools or full Xcode) for the macOS menubar app
- **pre-commit** (`pip install pre-commit` or `brew install pre-commit`)

## Build

```bash
# CLI (Go binary, version-stamped via git describe)
make install

# macOS menubar app (Swift, no Xcode project required)
./menubar/build.sh release              # build only
./menubar/build.sh release install      # build + copy to /Applications
```

## Test

```bash
# Go tests
go test ./...

# Swift tests (menubar)
cd menubar && swift test
```

No CI -- tests run locally via pre-commit hooks and manual invocation.

## Adding a new CLI command

1. Create `cmd/polaris/<verb>.go` with a handler. If the verb takes flags,
   its signature is `cmdXxx(cmd *cobra.Command, args []string) int`; read
   each flag off `cmd.Flags()` with the typed getter matching how it was
   registered (`GetBool`/`GetString`/`GetInt`/`GetFloat64`/`GetDuration`).
   A flag-less verb uses `cmdXxx(args []string) int`.
2. Register it in the `subcommands()` list in `cmd/polaris/cobracmd.go`:
   `leafCobra` for a flag-carrying verb (declare its flags in the register
   func), or plain `leaf` for a flag-less one.
3. Add the verb to its `polaris -h` group in `verbGroupID`.
4. Add tests in `cmd/polaris/<verb>_test.go` (drive the verb through the
   real tree via the `execVerb` helper) or the appropriate `internal/`
   package.
5. Keep the CLAUDE.md verb index in step (`TestEveryVerbDocumented` guards it).

## Commit conventions

Polaris follows [Conventional Commits 1.0](https://www.conventionalcommits.org/en/v1.0.0/) on a trunk-based workflow. All work commits directly to `master`.

**Format:** `<type>(<scope>): <subject>` -- imperative mood, 72 chars max.

**Types:** `feat`, `fix`, `refactor`, `chore`, `docs`, `test`, `style`.

**Scopes:** `cli`, `lang`, `admin`, `ui`, `ux`, `install`, `claude` (see the scopes table in CLAUDE.md for details).

Rules:
- No force-push to `master`.
- No `--no-verify` to skip pre-commit hooks. Fix the issue instead.
- Small, atomic commits per module/feature.
- No `Co-Authored-By` trailers (single-author project).

## Pre-commit hooks

```bash
pre-commit install   # run once after cloning
```

Hooks: `gofmt` + `go vet` (defined in `.pre-commit-config.yaml`).

## Code style

- **stdlib-first.** Add a dependency only when stdlib genuinely does not fit.
- **`gofmt -w`** and **`go vet ./...`** must pass (enforced by pre-commit).
- Errors flow up via `return ..., fmt.Errorf("context: %w", err)`.
- No em-dashes in user-facing strings; use periods or parenthetical detail.

## Architecture (30-second version)

```
polaris CLI (Go)          -- owns ALL business logic
    |
    +-- NDJSON stream     -- the protocol between CLI and app
    |
Polaris.app (Swift/SwiftUI) -- pure rendering shell, no business logic
```

The Go CLI is the source of truth. The macOS app consumes `polaris stream` for display and shells back to `polaris <verb>` for actions. If you are adding a feature, the logic goes in Go; the Swift side only renders it.

See CLAUDE.md for the full project layout, migration triggers, and dependency policy.
