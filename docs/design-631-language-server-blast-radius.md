---
mission_id: m-6ef67b51
status: draft
---

# Mission 631 — Language-server-backed blast radius for structured review

## Trigger and evidence

Same CodeRabbit comparison as mission 630. CodeRabbit's "Change Stack"
claims blast-radius/architecture analysis from a proprietary,
years-in-development "codegraph." `commandem review --structured`
(`cmd/commandem/review_structured.go`, owner decision 2026-08-14)
already produces the same SHAPE of output -- intent groups, contracts
affected, migration notes, risk flags -- but the "contracts affected"
and blast-radius reasoning today comes from an LLM reading retrieved
chunks (`internal/coderag`), which can miss non-obvious cross-file
callers a real reference index would catch, and re-derives the same
answer on every invocation instead of querying an index.

## Mechanism

Building a proprietary cross-file dependency graph (parsing every
supported language's AST ourselves) is explicitly NOT the right move:
it is deep, narrow, single-repo intelligence -- the opposite of
Commandem's cross-project fleet moat -- and every language already has
a purpose-built tool that answers "who calls this": a Language Server
Protocol (LSP) implementation. gopls (Go), pyright (Python),
typescript-language-server, rust-analyzer, sourcekit-lsp (Swift) all
speak the same `textDocument/references` request. This is a "route,
never rebuild" case: Commandem becomes an LSP CLIENT for one query
type, not a static-analysis engine.

Confirmed on this machine: gopls is installed
(`/Users/scarcrux/go/bin/gopls`); the fleet's language mix from
`commandem projects --json` is 13 Node, 10 Python, 2 Go, 2 Rust, 2
Swift (worktrees excluded) -- Go is the smallest population but the
only one with its server already present, so it is the correct first
pilot for cost/risk, not for fleet coverage.

## Design

- **New package `internal/blastradius`.** A minimal LSP CLIENT (JSON-RPC
  over stdio, the same framing `internal/mcp` already implements for a
  DIFFERENT protocol -- reuse the framing code, not the semantics) that:
  1. Spawns the project's language server (`gopls`, resolved via
     PATH, `Available()` gated like every other optional external
     tool).
  2. Sends `initialize` scoped to the project's working dir.
  3. For a given `file:line:col` (a function/method definition site),
     sends `textDocument/references` and returns the caller list:
     `[]Reference{File, Line, Snippet string}`.
  4. Shuts the server down cleanly (`shutdown` + `exit`, never a bare
     kill -- some servers persist an index cache keyed by clean
     shutdown).
  - No persistent index, no daemon: one short-lived LSP session per
    `review --structured` invocation. If server startup cost proves
    too high in practice (cold gopls indexing on a large repo),
    revisit a warm-server-per-project-session model then -- do not
    pre-optimize for a cost not yet measured.
- **Integration point: `review_structured.go`'s existing prompt-shape
  seam.** For each changed function/method in the diff (already
  identified by the existing intent-grouping pass), call
  `blastradius.References` and fold the real caller list into the
  prompt context alongside the retrieved chunks, so the model's
  "contracts affected" / migration-note reasoning is grounded in an
  actual reference list, not a guess from nearby text. The output
  contract (`StructuredReview` JSON) gains one additive field per
  `IntentGroup`: `Callers []blastradius.Reference` (omitempty; absent
  when the language has no configured server, e.g. Node/Python/Rust/
  Swift until piloted).
- **Language rollout order:** Go first (server already present, real
  proof of the pattern before spending on new servers), then whichever
  of TypeScript/Python covers more of the 13+10 = 23 Node+Python
  projects, evaluated after Go's pilot lands and is measured (see
  below) -- not committed to now.

## Honest limits (state up front)

- **Not complete, and never framed as complete.** LSP `references`
  finds STATIC/LEXICAL callers. It misses dynamic dispatch, reflection,
  and callers wired through configuration (a string naming a handler,
  a DI container) -- the same class of miss any static tool has, LSP or
  hand-rolled. `Callers` is a floor on blast radius, not a ceiling; the
  structured review's prose should say so, not imply completeness.
- **Per-language, not universal.** A language with no server configured
  gets no `Callers` field, disclosed as absent, never silently empty
  (an empty list would misread as "provably no callers," which is
  false when the tool simply wasn't run).
- **Cold-start cost.** A language server's first-query latency on a
  large repo can be seconds; `review --structured` already caches per
  (HEAD sha + diff hash), so this only pays once per actual change, but
  the FIRST call after a fresh clone or a `go mod` change should be
  measured, not assumed cheap.
- **No cross-customer learning, ever.** This closes the deterministic-
  structure half of what a codegraph gets you; the half that comes from
  training pattern recognition across thousands of other companies'
  codebases stays permanently out of scope, by the local-first design
  this project doesn't trade away (see the CodeRabbit comparison
  discussion this mission originates from).

## Verification plan

- Unit tests for the LSP client's JSON-RPC framing against a fixture
  server (a tiny fake speaking just enough LSP to answer `initialize`
  + `textDocument/references` deterministically) -- no real gopls
  spawn in the unit suite.
- One integration test that spawns the REAL gopls against a small
  fixture Go module with a known call site and asserts the exact
  caller list, gated behind a `gopls`-on-PATH check (skips cleanly
  when absent, like every other real-external-tool integration test
  in this repo).
- `review --structured --json` golden-style test: a fixture diff to a
  Go function with a known caller in another file; assert the
  `Callers` field is present and correct. A second fixture on a
  language with no configured server asserts `Callers` is ABSENT
  (omitted), not an empty array.

## Effect (what done looks like)

`commandem review --structured` on a Go project's change names real,
LSP-verified callers of each changed function in its migration-note
section, with an explicit, undisclosed-nowhere-else caveat that this is
lexical reachability, not proof of safety. Every other language reports
honestly that blast radius wasn't computed rather than implying zero
impact.
