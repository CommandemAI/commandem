# Local models for harness stress tests (owner notes, 2026-11-13)

Status: owner notes, kept as written, with the real download sizes filled in
(2026-11-13). The battery built from them is `commandem model --stress`; its
design, specification and frozen preregistration are in
`internal/harnesstest/testdata/` (SPEC.md, PREREGISTRATION.md) and its code in
`internal/harnesstest/`. The real-model arm has not been run.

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
  control per behaviour (fake server arm, 13 mutant binaries). Run it with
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
