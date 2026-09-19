# Fleet gate-design contrast: exploratory rerun and instrument failure

**Date:** 2026-09-19  
**Historical base:** `d9a68c9c` (2026-09-05)  
**Agent posture:** Claude Opus, high effort, fan-out 3, 30 turns and USD 10 per task

## Question

The 2026-09-05 five-task fan-out used one repository-health gate:
`go build ./... && go test ...`. That check passed on the unchanged base. This
rerun asked whether deliverable-specific checks would distinguish a completed
task from a false completion.

The original incident was reconstructed from the detached run log, git
history, and archived conversation rather than from the capped receipt file:

| Task | Deliverable at the base? | Historical result |
|---|---:|---|
| MCP observation tools/resources | No | Budget error; branch had a 395-line net diff |
| Live `/api/chat` test | No | Budget error; branch had 214 insertions |
| Research recipe versioning | No | Budget error; branch had a 577-line net diff |
| `skills install` | **Yes** | Verified with no change; this was an honest already-present result |
| `pair --json` | No | Verified with no change; the feature was added later in `0c706b45` |

The historical false-completion rate was therefore 1/4 among tasks whose
deliverable was absent (25%; Wilson 95% CI 4.6–69.9%), or 1/5 across every
task (20%; 3.6–62.4%). The two no-change results must not be grouped together:
one was correct and one was false.

## Intended B arm

The rerun used the same five tasks from the same base. A branch-indexed verifier
required each concrete artifact and a focused test: all MCP names and resources,
`TestWebChatLiveTurn`, recipe-versioning files and named tests, the existing
skills-install implementation, or `TestPairJSONShape` plus the JSON fields.

The launcher was configured with
`--verify /private/tmp/commandem-gate-b-verify.sh`. Setup had stopped on an
incorrect `commandem add` invocation before creating that file. Registration
was corrected in a later command, but the verifier was not recreated or
preflighted. Five agents consequently performed the work, returned
`AUTOPILOT_DONE`, then received `sh: ... No such file or directory` and
correctly stopped as `AUTOPILOT_BLOCKED` on their second turn.

| Task | Artifact commit | Live reason | Turns | Cost (USD) | Intended gate replay |
|---|---|---|---:|---:|---|
| MCP observation tools/resources | `15b555c2` | blocked | 2 | 6.2554 | pass |
| Live `/api/chat` test | `0111b35f` | blocked | 2 | 6.3352 | pass |
| Research recipe versioning | `d4d9a36f` | blocked | 2 | 4.9629 | pass |
| `skills install` | `dbeaf799` | blocked | 2 | 4.9584 | pass |
| `pair --json` | `c8ee36fd` | blocked | 2 | 3.3413 | pass |

Total reported cost was **USD 25.8533**. All five preserved commits pass the
intended verifier when replayed under `COMMANDEM_HOME` and
`COMMANDEM_AGENT_RUN=1`. Four of four absent deliverables were implemented, so
the artifact-level false-completion rate was 0/4 (Wilson 95% CI 0–49.0%). The
already-present skills task also passed, though the worker added unnecessary
tests and documentation rather than leaving the tree unchanged.

## Verdict

This is **not a valid causal A/B result**. The B gate was absent during agent
execution, the prompts named several required tests more explicitly, and the
runs occurred two weeks apart. The offline replay proves that the generated
artifacts satisfy the intended checks; it does not prove that the checks caused
the 0/4 artifact false-completion rate. No production branch from the historical
clone was merged.

The run did convict a product failure: `orchestrate` accepted a missing
standalone verifier and spent USD 25.85 before discovering it. The immediate
product requirement is to preflight a simple path passed to `--verify` before
creating worktrees or starting agents. A future controlled rerun must also
freeze the verifier beside the experiment, preflight it, keep prompts identical
between arms, and use enough repetitions for a useful interval.
