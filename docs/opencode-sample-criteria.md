# OpenCode qualification sample: criteria (written before any model call)

Mission m-e3c0b923, task t-eef6cd6f. Qualified build: `opencode v2.4.4`.
Owner policy: OpenCode uses ONLY the owner's GitHub Copilot subscription. The owner
approved these live tests. Hard cap: 3 model calls in total, no retries. A failed
call is recorded as failed and is not repeated. Nothing is scaled from this sample.

## Procedure

1. Run `preflightcheck --model <github-copilot/...>` against the real credential
   table (integration column only) and the scrubbed environment. If it fails, stop:
   zero model calls.
2. Run every OpenCode command with `env -i` and an allowlist (HOME, PATH, TERM, XDG
   unset), from an empty temp directory, with `--archived`.
3. Pick the model from `opencode models` (no model call), a `github-copilot/` entry.

## Criteria (each gets PASS / FAIL / NOT RUN, with the output line that shows it)

| Id | Criterion | Pass when | Broken-design signal |
|---|---|---|---|
| P0 | Preflight on the real store | exits 0: only `github-copilot` rows, exactly one, no key env | any other integration or key env, or no row |
| C0 | Control: preflight refuses a non-Copilot model | `preflightcheck --model openai/gpt-5` exits 2 with the prefix reason, zero model calls | exits 0 (gate cannot discriminate) |
| S1 | Call 1: `run --format json` a trivial prompt ("Reply with exactly: OK") | exit 0, stdout has parseable JSON events, final text contains `OK`, a session id is captured | non-zero exit, no JSON, no session id |
| S2 | Export shape (no model call) | `session export --sanitize <id>` stdout parses as JSON and contains the session id | not JSON, id absent |
| S3 | Call 2: native resume via `run --session <id>` ("What did I ask you to reply with? One word.") | exit 0 and reply contains `OK` (shows the session was resumed, not new) | reply cannot name `OK`: resume not proven |
| S4 | Credential store unchanged | integration column afterwards is still exactly one `github-copilot` row | any other row appeared |

Call 3 is reserved and is not planned. Model calls counted: S1 and S3 only (max 3).
Secrets: never print env values or credential columns other than `integration`.
Grades: a criterion passes only on the quoted output; "ran without error" is not a pass.
