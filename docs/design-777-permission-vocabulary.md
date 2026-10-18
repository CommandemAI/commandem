---
mission_id: m-29151c24
---
# Mission 777: permission-state vocabulary declaration

## Trigger and measured scope

Bounded child `t-ea700816` follows the typed permission-evidence foundation
(`t-e28439b3`). The original G8 task `t-ba7c7be8` asks for a permission catalog,
report reader and canonical permission-state vocabulary. At base `a5c86d74`,
`internal/setupstate/permissions.go` defines ten typed projection states while
`contract/vocab.json` has no permission-state category. This source inventory is
not yet a passed runtime discriminator.

The proposed addition is only `permission_states` in the existing canonical
vocabulary, plus a Go-side contract check. It declares an intended boundary;
it does not establish a Swift consumer or app producer. No report file schema,
schema version, app observation ID, permission probe or new permission policy
is introduced. Full G8 remains open.

## Criteria frozen before baseline or vocabulary treatment

1. Build the real `setupstate.ProjectPermissions` projection with fixed in-memory
   current evidence. Exercise each of the nine accepted observation states on
   Screen Recording, and obtain `not_needed` from the existing Full Disk Access
   catalog decision. Require the ten actual projected states to equal the
   proposed canonical category as a multiset; duplicates and unknown extras
   cannot substitute for a state. A missing category must fail semantically
   after compilation, not because a symbol or file is missing.
2. Qualify the contract instrument with private in-memory declarations: the
   exact projected set passes; omission, rename, duplication and an undeclared
   extra state each fail the comparison. In particular, an omitted or renamed
   `needs_relaunch` must be detected. These are authored new-feature controls,
   not evidence of a historical app/wire regression.
3. Preserve policy: an app observation cannot make Screen Recording
   `not_needed`, an unknown observation remains `unknown`, and Full Disk Access
   stays `not_needed`. These synthetic opposite controls perform no OS query.
4. Freeze vocabulary and projector source hashes before the current-source
   baseline. Do not add the category until the actual semantic failure has
   been reported and root authorizes the narrow treatment. Then add only the
   ten declared values; preserve all existing category order and bytes.
5. After treatment, run the same matching controls and existing Go vocabulary
   checks, with focused normal/race checks only. Root owns the roadmap and
   integration. No Swift/native builds, generated TS/Kotlin, CLI changes,
   settings reads, app report reads, network or owner permission probes.

## Confidence boundary

The future report writer, raw file reader, actual report schema/identity
binding and Swift `WireVocab` parity remain unqualified. This unit neither
requests permissions nor changes any projected state, need class or reason.
Missing or stale report evidence still means unknown under the existing
projection policy. The existing shared vocabulary's other categories remain
unchanged; accepting an additional JSON key is not proof of consumer parity.

## Actual results

On unchanged base `a5c86d74`, the new contract check compiled and failed on the
actual ten projected states versus the absent category (`[]`). The bounded
baseline ended exit 1 in 11.552 seconds: one expected semantic failure, ten
passing test nodes, no skipped tests or timeout. This qualifies a requested
missing declaration, not a historical permission misclassification. The
in-memory exact/omission/rename/duplicate/extra instrument arms and the three
policy opposites all passed.

After root reviewed the baseline, the only treatment appended the ten existing
literals as `permission_states`. Removing that exact addition restores the
original vocabulary bytes (`a8e2c9c2`); every existing category, value and order
is preserved. The projector (`fd2ce088`) and test (`deec54e3`) remained identical
between baseline and matching. The identical matching check passed all eleven
nodes, exit 0 in 3.305 seconds. The broader focused set also included all seven
existing Go vocabulary checks: eighteen nodes passed normally (3.553 seconds)
and eighteen under `-race` (18.496 seconds), zero failures or skips.

All runs used the pinned cached Go 1.27.2 SDK, an existing private build cache,
the shared module cache with network/module fetching disabled, private HOME,
support and temporary roots, jobs 2, nice 15 and explicit child umask 022.
Every launched Go child was waited and its process group was absent afterward;
all source pins stayed identical during each gate. The first launch's UI tool
session metadata was not retained, so its actual outcome is taken from the
launcher's durable terminal/closure receipt, not inferred from PID absence or
rerun. Evidence lives under the private
`cm-permission-vocabulary-20261017` evidence directory; no private fixture or
result path is part of the production contract.

An independent source review confirmed the real projector calls, exact
multiset comparison, additive scope and unchanged policy. No full Go/CLI/e2e
suite, Swift test, raw report read, OS permission probe, provider request or
generated platform-code check was run for this unit. Its measured claim is
Go projection-to-declaration parity only; the broader G8 limitations above
remain open.
