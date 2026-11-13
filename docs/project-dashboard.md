# Project dashboard

The project dashboard brings planning and recorded work into one project-scoped view. Its first delivery is a read-only Go model; the mounted Overview follows as a separate unit. See [the approved design](design-project-dashboard.md) for the full layout and later seen-state contract.

## Read one project

```sh
commandem projects dashboard PROJECT --json
```

This additive subcommand leaves `commandem projects --json` unchanged. The version 1 result names the resolved project, collection time, bounded sections and their separate source state. Empty arrays with a missing or unavailable status do not mean there is no work. Nullable model, account, task and capacity values mean Unknown. `has_more` reports retained summary omissions; it is not a lifetime total.

## Evidence and limits

A stored chat-lane record reports what the app wrote. It does not prove that the process is alive, that a message can be delivered, or that the named account has free slots. Missing account, model, task and capacity information stays unknown. Workbench counts are not agent-slot counts.

Current work and last completed work remain separate. A run and a chat lane join only on compatible explicit identity. A receipt belongs to its exact run and project; recent timestamps or a shared provider cannot establish that relationship. Project News is recorded activity, not an inferred assignment.

Every section retains its own source state and observation age. A failed or unavailable read is not an empty successful result. Stored health and monitor facts are observations at their own timestamp, not fresh checks. Reading the dashboard does not run provider requests, paid analysis, new health checks or dispatch actions.

The summary is bounded. Its totals and coverage indicators disclose when more records exist; open the detailed destination for the rest. Account slots remain Unknown until account scheduling supplies actual bindings and configured limits.

Task display fields (`current_task`, `recorded_task` and the last completed task) retain a prefix of at most 256 UTF-8 bytes. A shortened field ends with ` … [preview; N UTF-8 bytes total]`, where N is the original stored text's UTF-8 byte count. Short fields and Unknown/null values are unchanged. This is a display preview; the complete stored task and all exact lane, run, session, provider, model and account identities remain unchanged. A queued run's recorded task still does not become a current executing task.

The notice is part of the displayed value and must remain visible in Overview, even when other task text is line-limited. Bounding task previews keeps long prompts from hiding every tracker row. It does not raise the eight-row, 64 KiB encoded section or 512 KiB response budgets. Oversized identity or other unsupported source data can still make a section explicitly unavailable.

## Overview delivery

The Overview tab is a page of cards: a row of vitals tiles (checks, uncommitted files, ahead/behind, Missions done, agent jobs in 7 days, tokens in 30 days), Needs you, Agents, Missions with task meters, a 30-day commits chart, the "Agent jobs: did they pass their checks?" chart. Its subtitle is "Queued and unattended jobs only. Chats aren't counted." It draws only when jobs span three or more days and at least one job finished in the last 14 days; otherwise a single summary gives the measured job count and last job date. What changed and Health (monitor and workbenches) follow. Existing saved project tab choices remain respected. A project without a saved choice adopts Overview.

Figures that come from saved records say so once in the header ("Saved data, read 3m ago"). A source that failed or was never measured reads Unknown or collapses to one line with its reason; it is never drawn as zero, an empty bar or an all-clear. Commit counts come from git history, run outcomes from `queue --receipts`, and Mission counts from the Roadmap view's own load.

A run reads Running only when its worker is verified alive (pid and start time match the run record). A chat-lane ledger entry is never verified live. Finished runs older than a day collapse to one line and are not counted as agents.

"Verified" means the check was seen to fail on the unchanged base and pass on the work (`docs/architecture/DECISIONS.md` decision 5). `queue --receipts --json` adds a derived `verdict` per receipt. Its `outcome`, `gate_state`, `gate_source` and optional `note` come from the gate reading Debrief uses and are frozen values, not grades: `outcome: "verified"` there means a gate passed on the work with no base run. The same `verdict` carries `trust`, `trust_state`, `trust_label` and `known_by` from the rule the Mission card uses (`internal/missiongrade`), and the Overview counts a job as Verified only when `trust_state` is `verified`. A gate or verify command that passed on the work only counts as Unverified, with the label "Check passed, not shown to discriminate" on hover. New receipts also carry an optional `title`; older receipts have none.

Tiles with an existing destination open it: Uncommitted opens Diff, Missions done opens Missions, Agent jobs opens Run Reports for the project, Tokens opens Usage and Checks opens Monitor. Needs-you rows open Inbox approvals, Agent runs or the run's report. Steer and Stop remain unavailable. See [the design](design-project-dashboard.md) for the ledger of what the earlier page offered and where each item went.

## Needs you and task titles (Overview polish)

Needs you is read from stored evidence only, without writing. It covers pending approvals with a live owner, and this project's plans awaiting approval, failed runs in the last 48 hours, blocked runs (the agent used the abort channel; read from the run's receipt), runs you stopped (folded into one row, as Inbox does), finished runs holding a branch to merge, and a run whose worker process is gone (shown as failed; this is the verdict reconciliation would write, computed without writing it).

Unreadable runs, receipts or approvals make the section unavailable and name which. An approvals read that skipped unreadable files, could not check an owner with `ps` (bounded to 2 seconds each), or hit the 256-file bound is `partial`: found items are still listed, and the card never reads as clear. A clear result says that PR reviews, reminders and sync conflicts are in Inbox, because this read does not cover them.

Task previews skip a leading generated preamble: an upper-case ENVIRONMENT, PREAMBLE or RULES header followed by `(` or `:`, up to the first TASK, GOAL or OBJECTIVE line. A title that merely starts with those words keeps its first line. The whole stored text is redacted (an unterminated private-key block is cut at its header), then bounded to 256 bytes; the byte count still names the whole stored text.

The Overview header says when this view read its sources ("Read just now", "Read 3m ago"): the collection time, nothing more. It does not say the data is current. A section whose own source last changed more than an hour ago says so in plain words ("Last changed 20d ago"). File modification time is weak evidence of currency and a quiet project's old time is not a problem, so nothing is ever called fresh and the header never reports an old source. A stale or missing health snapshot still gets a visible warning in the header and in its section.

Cost bounds: a task is scanned, redacted and previewed within a 64 KiB window (a private-key header whose END lies beyond the window is cut at the header). All approval owner checks share one 3 second deadline and all run-liveness checks share another; entries or runs not checked in time are counted, never guessed, and make Needs-you partial.

Known limit: a `receipts.jsonl` with more than 8192 lines or more than 8 MiB is refused whole, which keeps Needs-you unavailable (named as unreadable receipts) until the file is trimmed or the reader gains a tail read. This is a follow-up, not handled here.

Overview job totals and charts group registered workbench receipts under the parent project using the same directory resolver as `tokens --all-agents`. Stored receipt project names and outcome verdicts stay intact. An ambiguous repository owner is excluded and counted; a missing registration is unknown, without a name-based guess. Older CLIs show exact-name results with an ownership coverage notice. This grouping does not establish a run/chat identity join.

The "Agent activity per day" card shows 30 calendar days of archive token activity by agent, including chats and subagents. It reuses Usage's archive-only fetch, decoder, report cache, agent palette, legend and Canvas hover leaf. The existing token tile and the chart are prepared from the same report off the main thread. Pending files, unknown cache state, unreadable supported archives, missing numeric values and absent agent splits do not draw zero graphs. Unread agents are named once in full beside the activity chart, including while the cache is pending. Token volume measures activity, not quality; job outcomes remain a separate receipt-based measure.
