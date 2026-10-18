---
mission_id: m-29151c24
---
# Claude status: ambiguous duplicate login assertions

## Trigger and source-derived hypothesis

Bounded child `t-056a7045` is a schema-ambiguity investigation within Mission
777, separate from the prior setup-remediation projection.

The setup design requires malformed or unknown native status to remain unknown,
never invented signed-in or signed-out evidence. Existing Claude status checks
already refuse missing, null and wrong-type `loggedIn`, and Codex uses its
separate qualified exact text grammar. Those are not new gaps.

The shared `agentaccount.ParseClaudeStatus` currently decodes a JSON struct.
Go's decoder accepts repeated recognized fields, including case aliases and
escaped spellings, with later values replacing earlier ones. A source-derived
candidate is `{"loggedIn":false,"loggedIn":true}`: contradictory assertions
can become healthy in the existing public account/model check. Reversing the
order can become an explicit signed-out assertion to the setup probe. This is
not an observed real Claude output, credential failure or vendor-schema claim.

`ParseClaudeStatus` returns status plus **decode validity**; the legacy
`ClaudeStatus` wrapper instead requires validity **and signed in**. Tests must
not confuse an invalid assertion with a valid explicit `false` or interpret
the legacy wrapper's false result as sign-out evidence.

## Frozen criteria before baseline or treatment

1. Use literal raw JSON strings, not map serialization, to preserve repeated
   keys. Conflicting `loggedIn` orders, null followed by true, identical repeated
   assertions, case aliases and a decoded escaped-key duplicate must not supply
   a valid login assertion. Baseline failure must be semantic after successful
   compilation using the current APIs, not a missing future symbol.
2. Keep one canonical true assertion valid and healthy; keep one canonical false
   valid but refused by the legacy healthy-only wrapper. Null, absent, wrong
   type and a future differently named field without a recognized login member
   stay invalid. Preserve existing accepted single-case/escaped aliases and
   optional metadata behavior. Nested objects and unknown future keys may have
   their own repeated keys; this unit must not impose a new global JSON policy.
3. Exercise both actual public handlers: `account --agent claude status Work.1
   --json` and `model --agent claude --account Work.1 --check-account --json`.
   Their real private registry must select Work.1, and a pinned fake must witness
   exactly `auth status --json` and that selected home. An ambiguous duplicate
   response must not emit healthy/billing JSON. Healthy and explicit signed-out
   opposites retain existing output/exit semantics. No native version probe,
   real provider, sign-in, credential or account read is permitted.
4. The public fixture creates only private roots. Prepare the existing guarded
   environment before the compared snapshot; do not remove or change the guard.
   Compare every fixture path, mode and file byte before/after the status call,
   excluding only the declared delivery witness. Native secret/body canaries
   must never escape. A missing or mismatched argv/home/witness, changed tree,
   wrong handler state or a watchdog is INVALID, not an auth-schema RED. This
   compares persistent state, not the number of idempotent write syscalls.
5. Freeze production, tests and criteria before the current-source baseline.
   Do not treat until root reviews actual valid failures. Any eventual product
   change is limited to an unambiguous top-level recognized login assertion in
   `internal/agentaccount/claude_status.go`, preserving current healthy billing,
   optional-field independence, privacy filtering, errors, profile selection,
   environment preparation and login behavior. Root owns roadmap/integration.

## Proposed exact scope and limits

Four paths: the shared Claude decoder (future narrow treatment only), new
`internal/agentaccount/claude_status_duplicate_test.go`, new
`cmd/commandem/claude_status_duplicate_test.go`, and this document. The two
existing public handlers already share the decoder; no caller change is
proposed. No model catalog, Codex grammar, Gemini settings, probe timeout,
notification, native UI, cache, approval, transport or billing policy changes.

## Actual results and graded effect

The frozen current-source pure baseline compiled and ended exit 1 in 0.760
seconds. Eight repeated-core leaves were incorrectly admitted as valid; five
of those also became healthy in the legacy wrapper. The parent also failed
(nine failed nodes). Thirteen nodes passed, including the already-unknown
true-then-null duplicate and all eleven unique/missing/wrong-type/future-object
opposites plus their parent. Both raw key order and decoded alias mattered;
the tests did not serialize away those distinctions.

The actual public-handler baseline ended exit 1 in 9.159 seconds: six leaves
plus their parent failed, and eight opposite nodes passed. Both `account` and
`model` emitted healthy `logged_in=true` plus subscription billing on the raw
false-then-true, case-alias and escaped-key contradictions. Each verdict came
after the real private registry selection, exact single fake `auth status
--json` call and selected-home witness. Persistent tree and no-canary checks
passed; no setup, timeout or delivery condition was INVALID. This qualifies
a defensive ambiguous-input gap, not a real vendor incident.

After root reviewed that evidence, the only product change added a uniqueness
guard before the existing shared typed decoder. It counts decoded top-level
`loggedIn` members using the decoder's existing case-insensitive matching.
More than one recognized member cannot provide login evidence. The existing
typed decode still owns syntax/type admission, optional billing/privacy fields
are unchanged, and nested/unknown future objects are not subjected to a global
duplicate-key refusal. No caller or environment/spawn path changed.

The identical matching controls passed all 22 pure nodes (0.705 seconds) and
all 15 actual public-handler nodes (10.390 seconds), zero failures or skips.
Valid explicit false remained a parse-valid signed-out assertion while the
legacy healthy-only wrapper refused it; invalid/missing evidence did not
become false sign-out proof. The single aliases and future nested/unknown
duplicate objects retained their previous accepted behavior. This is local
decoder compatibility evidence, not certification of vendor-supported aliases.

On frozen final implementation and test bytes, expanded focused checks passed:

| Scope | Normal | Race |
| --- | --- | --- |
| All `internal/agentaccount` | 79 nodes, 0.396s | 79 nodes, 1.772s |
| All `internal/setupstate` | 114 nodes, 3.480s | 114 nodes, 9.205s |
| Focused Claude/status/setup/account command fixtures | 121 nodes, 6.892s | 121 nodes, 32.653s |

All nodes passed without skips. The command selector was
`^Test(ClaudeAccount|ClaudeStatus|CodexStatusBillingKind$|GeminiStatusFromSettings$|LegacyStatusNoRawDetail$|Setup|AccountLoginConsoleArgv$)`.
It retains the previously accepted optional metadata/billing/privacy and profile
status fixtures, alongside the actual account/model receiver and setup checks.

Each launcher used cached Go 1.27.2, an existing private build cache, offline
module settings, private HOME/support/short TMP roots, jobs 2, nice 15 and child
umask 022. Source pins remained identical during every gate; each controller
was waited and its process group was absent afterward. Evidence is retained in
the private `cm-claude-core777-p3yxf2k1` directory. No baseline attempt was
INVALID. No owner account/config, real provider/version probe, sign-in,
notification, native app, install or full Go/CLI/e2e chain was involved.

Actual contradictory native output remains unobserved. The measured effect is
that the qualified local ambiguous input cannot manufacture login/billing
success in the two existing public paths; broad account/setup schema
completeness and live authentication remain unqualified.
