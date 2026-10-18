---
mission_id: m-29151c24
---
# Bounded setup inventory remediation projection

## Trigger, requirement and boundary

Bounded child `t-50ce6bb8` follows the existing agent-only setup projection.
The original accounts wizard design, section 4.2, gives each setup item a
`fix`; section 4.5 says an expired-token remedy must address that profile.
The shipped agent-only `setupstate.AgentItem` has state, reason and evidence,
but no remediation. `cmdSetup` serializes it unchanged. This is a source-derived
missing requested projection, not evidence that an owner's credentials failed.
Runtime G7 notices have their own qualified remedies; this unit does not alter
those notices, authentication, routing, process creation or sign-in behavior.

The proposed optional `fix` string names the existing documented command
`commandem account --agent VENDOR login PROFILE`. `cmdAgentAccount` resolves the
selected registered profile and hands sign-in to the existing action when a
human actually invokes it. This unit only prints that command. It must not
execute login, inspect credentials, probe a CLI version or infer `--console`,
an API key, a billing route or an OAuth repair. No new import into `agents` is
needed. Other kinds, interactive setup, cache and the broad G2/G3 tasks remain
open.

## Criteria frozen before current-source baseline

1. The compiled existing `Inventory` must receive an explicit private profile
   and typed negative authentication evidence. Its actual marshaled JSON must
   include the exact profile-scoped `fix` only for Claude/Codex
   `native_status_signed_out` or attributable `last_real_use_auth_failed`.
   Mixed-case/dotted profile spellings must be retained. The baseline tests
   inspect JSON dynamically, so an absent future field is a semantic failure,
   not a missing-symbol compile failure.
2. Healthy, unknown, timeout, canceled, failed, malformed and unavailable free
   probes must not suggest sign-in. Gemini configuration-only observations and
   unsupported OAuth/client diagnostics must not be treated as a repairable
   expired sign-in. Another profile's auth-failure receipt must not attach a
   fix to the healthy selected profile. Unknown or unsafe profile identities
   and inherited-default roots must not receive a targeted command.
3. The actual `cmdSetup --json --check --only agent.claude.Work.1` path must
   enumerate a real private registry and deliver the existing free status argv
   to a pinned fake executable with exactly that profile home. Its JSON must
   show `needs_setup` plus the profile-specific command, exit 1, and omit all
   fake native secret/detail canaries. A healthy second profile remains
   independently healthy with no fix. No sign-in executable or OS helper runs.
4. Snapshot the private fixture tree after deliberate registry/fixture creation
   and before setup. After reading, paths, file modes and bytes must match,
   excluding only the predeclared fake-delivery witness. Do not use the owner's
   settings, profile directories or executable. An absent/mismatched receiver,
   home, state or protocol witness is INVALID, not a missing-fix RED.
5. Freeze source/test hashes before the baseline. Report each intended positive
   failure and every healthy opposite. No production treatment until root
   reviews the actual semantic result. Then make the minimal additive JSON/text
   projection, run the identical controls and affected focused normal/race
   setup tests. No full Go, provider call, notification, native app or login.

## Scope and grading

Proposed implementation: a small optional projection in
`internal/setupstate/inventory.go`; new pure remediation tests; new focused CLI
fixture evidence; this causal doc. Existing input selection, profile/home
resolution, typed probe parser, timeouts, evidence reducer and check exit codes
stay unchanged. Unknown remains unknown. An unsigned/raw caller label is not
proof of a profile. Private pure fixtures exercise the trusted registry-adapter
boundary; the CLI fixture supplies actual private registry evidence.

## Actual results and confidence

The frozen current-source pure baseline compiled and ended exit 1 in 3.420
seconds. Six expected leaves lacked `fix` (four signed-out profile/provider
cases and two attributable last-use failures); two parent nodes also failed.
The other nineteen nodes passed. The private CLI baseline ended exit 1 in
18.985 seconds: only the Work.1 missing-fix leaf and its parent failed; the
Personal healthy leaf passed. Both actual receiver homes and free-status argv
were witnessed, and the complete compared private tree remained unchanged
apart from the declared witness. No state, source delivery, canary, timeout or
read-only guard was INVALID. This is an absent requested projection, not an
observed authentication failure on an owner's account.

After root reviewed those results, the sole product change added the optional
`fix` and a suggested-manual-action line to `InventoryReport.Text`. It uses the
two final state/reason pairs only, excludes unsafe/unbound/inherited identity,
and formats the existing account-login command. No provider, reducer, parser,
credential/home selection or login behavior changed. The identical pure
matching run passed all 27 nodes (1.811 seconds); the identical actual private
CLI matching run passed all 3 nodes (12.823 seconds).

A separate public Inventory/Text control was then added. A private Go source
overlay of the exact original `inventory.go` (`97f4fd99`) produced the intended
signed-out text failure (one leaf plus parent), while healthy and unknown text
opposites passed. The unchanged candidate passed all four nodes. This is an
exact-original-source projection control, not additional runtime provider
delivery. An initial overlay launcher put the build flag before the `test`
subcommand and exited 2 with zero tests: that attempt is retained as INVALID,
not a RED. Fixing only the launcher produced the semantic control above.

On the first expanded implementation and test bytes, all 114 nodes in
`internal/setupstate` passed normally (4.630 seconds) and under `-race` (11.608
seconds). Focused command tests selected by
`^Test(Setup|AccountLoginConsoleArgv$)` passed all 18 nodes normally (5.294
seconds) and under `-race` (27.129 seconds), with zero skips or failures. These
include the private status delivery/tree check and existing Console-login argv
fixtures; no sign-in action actually executes.

Before commit, source review found that the new pure positive fixtures reused
an older `/fixture` helper. That is absolute on this Mac, but not on Windows;
the production guard correctly expects the registry's native absolute home.
Only the new pure fixture helper changed to use a native `t.TempDir` path.
This was a source-derived test portability correction, not an executed Windows
failure or any production change. The original 27/3 matching and first expanded
receipts remain historical evidence for their original fixture bytes.

On the final corrected pure-fixture bytes, the exact original-source Text
overlay again failed only the intended signed-out leaf plus parent (1.447
seconds), with the two healthy opposites passing. Final expanded checks then
passed all 114 setupstate nodes normally (3.473 seconds) and under `-race`
(8.549 seconds), and all 18 focused command nodes normally (5.686 seconds) and
under `-race` (6.670 seconds), zero failures or skips. This final set includes
all current pure remediation/Text cases and the unchanged actual private CLI
registry/delivery/tree control. Windows-native runtime remains unqualified.

All launched children were waited and their owned process groups were absent
at closure; source pins stayed fixed during each gate. The first matching
preflight refused before any Go process because a historical test PGID had
been reused by a system `mdworker_shared`. The separate identity recheck
classified that process as unowned; no foreign signal was sent and PID reuse
was not treated as completion. The refused preflight remains in the evidence.

Private receipts are under `cm-setup-rem777-t7tssehl`, including the original
plans, baseline, matching, original-source text overlay and expanded gates.
The launchers used the pinned cached Go 1.27.2 SDK, an existing private build
cache, offline module settings, private HOME/support/short TMP roots, nice 15,
jobs 2 and explicit child umask 022. No full Go/CLI/e2e chain, owner settings,
native app, OS notifier, login or provider request was run. The printed command
is a suggested manual action, not proof that sign-in fixes every auth cause
or that its billing choice matches the owner's intent. Broad G2/G3 and actual
credentials, billing and wizard readiness remain open.
