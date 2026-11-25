# Bridge command view v1

`commandem projects dashboard --fleet --json` emits one JSON object with
`schema_version: 1`, an RFC 3339 `observed_at`, and `bridge_view`. The existing
`projects dashboard PROJECT --json` response is unchanged. Fleet and project
scope are mutually exclusive. The fleet read bypasses startup cleanup and never
writes caches, acknowledges an alert, dispatches work, or calls a provider.

## Bridge view

| Field | Shape and meaning |
| --- | --- |
| `lanes` | Array of rows ordered by project then ID. A row has `id`, `kind` (`workbench`, `squadron_member`, `chat_lane`), `name`, `project`, `agent`, `model`, `status`, `current_task`, `mission_ref`, `last_result`, `last_update`, `age_seconds`, `chat_address`, `workbench`. Optional facts are null. A registered workbench alone supplies only its identity and path. |
| `busy`, `waiting_on_you` | Counts of projected lanes reporting `running` or `waiting_owner`. Use source completeness when interpreting them. |
| `squadrons` | Open boards linked to registered projects. Each has `id`, `title`, `project`, nullable `mission_ref`, the squadron `summary` (member status counts), and `overlaps` (members, reported claims or paths and reserved paths). |
| `campaigns` | Rows with `id`, `title`, `project`, `done` and `total` linked Missions, optional `due`, `deadline_state`, and nullable `at_risk`. Includes non-archived Campaigns with unfinished Missions. |
| `missions` | Rows with `id`, `title`, `project`, `done` and `total` tasks excluding skips, nullable `owning_lane` (a unique explicit Mission link), and nullable `last_update`. |
| `updates` | At most 60 entries with `at`, `kind`, `project`, `ref`, `summary`. Kinds are `landing`, `mission_comment`, `lane_beat`, and `needs_you`. Newest first, tied by project, kind, ref and summary. `updates_has_more` indicates that the cap was reached and rows omitted. |
| `sources` | Named source reports with `status`, nullable `as_of` and `reason`. Partial, missing or invalid evidence does not establish an empty fleet. |

Mission and Campaign rows follow canonical roadmap order within each
lexicographically ordered base project. References use durable
`Project@m-xxxxxxxx` identities where present. Chat status uses a matching
proxy birth, live app-owner birth and parent ID from one process inventory.
A named chat uses its exact stored tab binding. Missing status is
`not_reported`. A bound run supplies model or result evidence when present.
Addresses and paths are inspection metadata, with no delivery or execution
authority.

Campaign deadline states use the shared Plan decision table in
`plan-deadline-policy.json`. The local calendar supplies the end of the due
day and the three-day window. Completion requires both landing and verified
check evidence for each supporting Mission. Cached Plan landing evidence and
bounded retained receipts can be incomplete. Read the source report alongside
the derived state. The update feed reads recent first-parent merge commits
within a bounded fleet budget and reports missed histories as partial.

Text previews are bounded and redact recognized credential formats. Treat
the output as local project information.
