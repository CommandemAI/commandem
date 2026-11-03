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

The native Overview will use one selectable document with bounded sections for Needs you, Agent tracker, Now/Next, Project News and Health. Existing saved project tab choices remain respected. A project without a saved choice adopts Overview. Existing explicit global preferences are treated as saved choices.

Overview reuses the existing stream for coalesced refreshes rather than introducing a polling loop per section. Hidden views release their subscription. Unresolved or unauthorized lane actions explain why they are unavailable; they do not route to another lane or send to a whole project.

The already-shipped style-only News badge retains its existing timestamp-based seen behavior. This model does not claim the stronger published-and-exposed seen semantics from the design.

## Needs you and task titles (Overview polish)

Needs you is read from stored evidence only: pending approvals with a live owner (read without pruning), plus this project's plans awaiting approval, failed runs in the last 48 hours and finished runs holding a branch to merge. Unreadable approvals or runs make the section unavailable and name which one; they never read as clear. A clear result still says that pull-request reviews, reminders and roadmap-sync conflicts are checked in Inbox, because this read does not cover them. Task previews skip a leading ENVIRONMENT-style preamble (the first line starting with TASK, GOAL or OBJECTIVE after it), are redacted by the shared secret masker, and stay bounded; the byte count still names the whole stored text.
