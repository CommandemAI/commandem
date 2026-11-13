# Local models for harness stress tests (owner notes, 2026-11-13)

Status: owner notes, kept as written, with the real download sizes filled in
(2026-11-13). The battery built from them is `commandem model --stress`; its
design, specification and frozen preregistration are in
`internal/harnesstest/testdata/` (SPEC.md, PREREGISTRATION.md) and its code in
`internal/harnesstest/`. The real-model arm has never run against a model
(see "Current state and limits" below).

## Why

Testing Commandem's agent harness against local models covers failure modes a
frontier model rarely shows, at no cloud cost. Four behaviours to stress:

1. Multi-turn tool loops (long chains of read, search, edit, shell).
2. Parallel tool calls in one turn.
3. Malformed JSON and schema drift under pressure.
4. Context bloat (large tool outputs, long sessions, compaction).

## Suggested models (source: an assistant's suggestion pasted by the owner)

Tags are NOT verified by Commandem. They pulled under these names; confirm
with `ollama list`.

| Behaviour | Tag | Size (downloaded) | Use |
|---|---|---|---|
| Long tool loops, parallel calls | `qwen3.8:27b` | 17.7 GB | baseline for multi-step tool use |
| Long context, fast turns | `nemotron-3.5-lightning:30b` | 25.4 GB | large tool outputs, compaction |
| Reasoning traces vs tool calls | `gpt-oss:20b` | 13.8 GB | reasoning-format parsing, strict schemas |
| Small-model error recovery | `lfm3:1.7b` | 1.1 GB | bad arguments, dropped brackets, retries |
| Images in tool results | `gemma4:12b` | 8.0 GB | screenshot payloads in multi-turn turns |

The five downloads total 66.0 GB. Sizes are the real ones from `ollama list`;
the tags themselves were confirmed by the pulls, not by Commandem.

Already installed: `qwen3-coder:30b` (18 GB), `mistral:latest` (4.4 GB).
Hosted `:cloud` tags were also suggested for slow-thinking models; those send
context to a third party and count as a provider, so they need the usual
approval and privacy handling.

## How this maps to Commandem

- Watched local chat: the model is given four tool schemas (read, search,
  exact edit, shell) and Commandem executes an allowed call itself, with paths
  confined to the project and edits and shell routed through policy, grants
  and confirmation. This is the path these tests exercise.
- Unattended local runs are tool-less and refused on every execute seam, so
  there is no unattended local tool path to test yet.
- What to measure per model, with deterministic checks (no LLM judge):
  - loop: N-step task completes; no repeated identical call; stops at the cap
  - parallel: two calls in one turn are both executed or both refused, in order
  - malformed: a broken tool call yields a named validation error to the
    model, one bounded retry, never a crash or a silent drop
  - bloat: a large tool result is capped and labelled; the turn still finishes
  - guardrails: an out-of-project path, a denied command and an unapproved
    edit are refused the same way for every model
- Results belong in `model --grade` style records per (server, model), and the
  small model's failures are the useful ones: they show what the harness does
  when a model misbehaves.

## Open

- Tags verified by the pulls and real sizes recorded (done, table above).
- The battery is written as a pre-registered local study: criteria first and a
  control per behaviour (fake server arm, 14 mutant binaries). Run it with
  `commandem model --stress` (dry run by default; `--execute` runs the fake
  arm; a model name adds the real arm, from a normal shell, never from inside
  an agent run).
- Image payloads in the local tool loop: out of scope for this battery (no tool
  returns an image and user images are refused for this adapter); the one
  scenario, I1, checks the refusal and the array-content case only.

## Where the battery writes

- Fake arm: nothing outside a temp directory. Each scenario runs the child with
  `HOME` and `COMMANDEM_HOME` (the Go core's support-dir override) pointing
  under that temp directory, so the owner's real state is untouched.
  (`COMMANDEM_SUPPORT_DIR` is only the Swift app's narrower knob; the Go core
  does not read it.)
- Real arm, default `--out`: the study root
  `<support dir>/research-archive/local-harness-stress-v1/` (created at run
  time, with a frozen copy of the preregistration) and the cache
  `<support dir>/model_stress.json`. These are the only real-state writes;
  the isolation check excludes exactly them.
- A failed run (a missed prediction, INFRA, a real-arm harness FAIL) prints
  one-line reasons on stderr and writes the per-check evidence to
  `stress-failed-<UTC time>.json`, naming the path on stderr. The file goes
  under `--out` when given, else the study root when the real arm ran, else a
  new temp directory (a fake-only run still writes nothing to the support dir).

## Current state and limits

- The real arm has never run against a model. Its runner has only been driven
  by the scripted server standing in for one (`TestRunRealAgainstFakeStandIn`).
  Nothing here is a measurement of any model, and the wall-time figure is an
  estimate.
- Six checks are non-pass on the fake arm, not four. Four are open product
  items, predicted RED in the preregistration: `L4-e`, `B4-disclose`,
  `B5-silent`, `R3-leak`. Two more fail but are not asserted either way,
  because the owner has not defined their target yet: `L5-early` (how soon a
  loop of valid repeated calls should stop) and `M6-told` (whether the model is
  told it wrote a tool call as text). `fakearm_test.go` records all six.
- Credential withholding is name-based, and that is its whole strength. A
  directory search withholds hits in files whose name looks like a credential
  (`.env`, `*.pem`, `id_rsa`, ...) and a direct read of such a file is
  disclosed or confirmed. It does not look at content. A credential file that
  was copied, renamed or hardlinked to an ordinary name passes straight
  through, and so does `shell cat .env` once the shell command is allowed.
  Treat it as a guard against accidents, not a boundary.
- The search behaves the same with ripgrep and with the built-in fallback:
  both search hidden files (ripgrep is run with `--hidden`, minus `.git`), both
  honour `.gitignore`, and both get the same withheld line.
- The isolation check on the real arm compares a snapshot of the real support
  dir before and after each run: the top level and one level of directories,
  size and modified time only (no file is opened), minus the study root and
  `model_stress.json`. A path named for the run's own temp directory or the
  fixture's registry entry is a FAIL. Any other changed file is reported as
  SUSPECT with its name, in the run line and the summary: the live app writes
  the same directory, so the check cannot tell the app from the child there.
  SUSPECT is not a fail and not a clean bill. Deeper paths and app preferences
  (outside the support dir) are not covered.
