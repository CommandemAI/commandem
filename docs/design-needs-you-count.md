# One answer to "what needs me"

Mission m-a78cf336. Status: shipped in the commit that adds this file.

## Trigger

Five surfaces gave five numbers for the same question (a 2026-11-12 capture
set): the sidebar filter said 8, Home said 10, the Inbox tab said 8, a
project Overview said "Nothing needs you" 20px under a red "2 failing" card,
and Monitor said "needs action 82" of 523 signals.

## Evidence: where each number came from (convicted)

| Surface | Number | Source | Definition |
|---|---|---|---|
| Sidebar "Attn (N)" | projects | stream `bucket` (rules.Bucket) via `model.attentionProjects` | Projects whose attention bucket is "attention". Counts projects, not items. Stalled sessions that rules.Bucket files as Active were not in it. |
| Home "Needs you N" | items | `inbox --next --json --no-prs` (internal/nextitem), rows counted in the Home panel's own `items` | Decisions, blocked or failed runs (48h window), stalled sessions, a review row, failing checks. A check row came from raw `rules.FailingChecks`, so it ignored `attention_excluded` (fixtures) and had no row at all for the other attention reasons (error, broken links, workbench to land, monitor down, ...). |
| Title-bar bell badge | items | `NeedsYouCount.badge` = max(live approvals, `review_total`) | A third definition: approvals plus the PR-less inbox, no stalled sessions, no checks. |
| Inbox "Notifications N" tab | notifications | NotificationCenterStore: inbox + approvals + attention + fleet + board + denials + update, minus seen/dismissed | A feed with dismiss state. It is history, not a list of things waiting. It keeps its own name and is not a needs-you number. |
| Project Overview "Nothing needs you" | items per project | the saved project dashboard's `needs_you` section | Approvals, plans and runs only. Failing checks and stalled sessions were never in it, so it could say "nothing" under a red check card. |
| Monitor "Needs action N" | signals | `observe --json`, severity critical/warning | Every critical or warning signal, including one engineering-hygiene finding per project (`project-health`) and every provider whose quota is simply not reported (`capacity` state `unknown`, emitted as warning). 82 of 523 was mostly those two. |

Window differences, so two counts are never mistaken for one: the needs-you
list reads runs finished or failed in the last 48 hours (the inbox default
lookback); `queue --json` keeps up to 200 finished runs with no time window;
receipts and the Usage tile use a 7-day period; Home's feed reads the newest 20.

Live check (this machine, 2026-11-12, `commandem status` vs
`inbox --next --json --no-prs`): status listed 6 attention projects, the
needs-you list 10 items. The difference was two stalled-only projects, a
research fixture whose failing check the list kept (it is excluded from
attention) and a workbench-to-land reason the list never had.

## Mechanism

Each surface derived its number from a different Go verb or field with a
different definition, and the Swift side counted on its own (Home counted a
view-local array; the badge and Overview used other fields). There was no one
value to agree with.

## Change

Go, the source of truth:

* `inbox --next` now has one definition. Check rows skip projects excluded
  from attention. Every project the attention bucket flags and that has no
  other row gets one plain-sentence row (`kind: "attention"`, tier "check").
  So needs-you is a superset of the bucket plus decisions and stalled sessions.
* Registrations whose folder is under /tmp, /private/tmp, /var/folders or
  /private/var/folders, or whose folder is gone, are stamped
  `attention_excluded` at snapshot assembly (the seam fixtures already use,
  `registrysrc.stampAttentionExclusion`), with the reason "temporary folder" or
  "missing folder" as `attention_excluded_tag`. They stay visible in the Idle
  group and in search (their status line states the reason); they never raise
  attention or a needs-you row. Opt out with `COMMANDEM_TEMP_ATTENTION=1`.
  Chosen at this seam, not in rules.Bucket, because Bucket is pure and hot and
  must not touch the disk.
* Observe: a provider quota that is not reported is `info`, not `warning`.

Swift, one model value:

* `NeedsYouStore` (app-lifetime, owned by CommandemModel) reads the Go list
  once; `model.needsYou` (`NeedsYouSummary`) is the only value anything reads.
* Home's card, the title-bar badge and the Inbox tab show `itemCount`.
  The sidebar filter is "Needs you" and a line under it says "N items across
  M projects need you" (items and projects are always named). The filter and
  the sidebar group list the projects of that same set.
* A project Overview shows that project's own rows of the shared list, and
  only says "Nothing needs you" when the list is known and has none for it.
* Monitor "Needs action" counts actionable items only: not hygiene findings
  (still in the Projects scope), not unreported quotas. Zero-valued stat chips
  collapse to one quiet line; the failed count is the heaviest chip.
* `NeedsYouSingleSourceTests` fails if a file labels a per-project attention
  count "Attn" or prints `attentionProjects.count` in a Text.

Left as they were, deliberately: the menu-bar extra and the Dock still list
the attention-bucket projects (per-project, labelled as such there), and the
Notifications tab still counts notifications.

Confidence: the Go mapping and the Swift single-source are proven by tests;
the exact live numbers vary per machine and were checked by hand once.


## Scoped sidebar projects (2026-11-14)

The title-bar badge and Inbox retain the raw item count. The sidebar line,
counted Needs filter, navigation order and filtered list share one projection
of base projects that can be shown in the current window scope. A waiting pin
appears once in that filter; quiet pins and expanded workbench children do not
inflate its rows. Items outside the scope keep their original identities and
contribute to the named Inbox-only item count instead of the project count.

Normalization uses registered workbench metadata and the existing exact cached
lane-to-base mapping. An unregistered name does not acquire a base from its
spelling. Unknown or unavailable names remain read-only details in Inbox; these
details confer no Review identity, dismissal or acknowledgment authority. An
empty Review list alongside those facts has neutral presentation, not an
all-clear message. While the raw item list is loading, its attention fallback
is not printed as a known global item total; existing navigation and badge
fallbacks remain available.

The summary names the raw total once: all-Inbox items read "5 items need you,
all in Inbox"; mixed items read "5 items need you: 3 in 2 projects, 2 in Inbox
only"; fully mapped items read "5 items in 3 projects need you". At 258 pt the
filter keeps "Needs you" and its count; only a narrower fitting tier abbreviates
the words. Inbox groups outside rows under "Outside this sidebar scope" and
"Project not in your list", retaining each original explanation in the tooltip.

The bounded fixture proves known-map, unknown-map, hidden and pinned cases.
The original owner five-item snapshot could not be reconstructed from the
permitted persisted source, so no actual dropped-name mapping is claimed.
Authoritative uncached lane metadata remains separate work. Component renders
and native receivers do not establish assembled-window behavior.
