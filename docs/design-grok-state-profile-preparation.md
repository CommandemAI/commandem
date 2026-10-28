---
mission_id: m-0dbd288f
---

# Grok state-profile preparation

The six-engine expansion needs an explicit state-root selection before the
inactive Grok adapter can be qualified. This unit prepares local profile
metadata. It does not activate Grok in chat, Terminal, unattended dispatch,
the model picker or setup readiness.

The existing-API baseline reproduced three failures: adding a named Grok
profile was unsupported, a default profile could not deliver an explicitly
selected root, and passive inspection could not resolve a named profile.
The Claude, Codex and Gemini controls passed. The mechanism was the closed
account-provider registry; named `Profile.RuntimeHome` already worked and
needed no change.

## Selection and metadata

`commandem account --agent grok add NAME` creates a private state directory
and records its name and root. `list [--json]` reports non-secret metadata;
`remove NAME` forgets the record and preserves the directory and its contents.
Adding a profile does not sign in, copy credentials or establish entitlement.
The human output says native use is qualification-pending.

Grok has no inferred default such as `~/.grok`. An explicit absolute
`GROK_HOME` is required to select the default profile. An unset or blank
variable omits the default row from `list`; a malformed nonempty value
refuses the list. Exact named resolution and passive inspection remain
independent of that ambient value. Missing names never fall back to default.

Existing roots must be real directories with no group/world mode access;
filesystem roots, final symlinks and files refuse. Missing roots are permitted
as metadata and created privately by `add`. Existing unsafe directories are
never chmodded to make them pass. These are final-path and mode checks, not
proof of ancestor ownership, ACL isolation, race resistance or containment.
Passive inspection retains its existing bounded, non-migrating registry
reader. The ordinary account reader is unchanged; this unit does not claim
global registry hardening.

## Boundaries that remain closed

Grok `account login`, `status`, `logout` and `privacy` refuse with a fixed
qualification-pending explanation before registry resolution or native
actions. Copy is unsupported. Native product families are not invented and
effective data-use posture stays unknown.

Adding a provider also broadens `agentaccount.Supports`. A direct retry of
an existing failed Grok run with `--account` could otherwise newly stage an
unattended run. That selected-account route explicitly refuses; existing
retry behavior without an account override is unchanged. Public turn and
Terminal registries remain inactive. The existing explicit enqueue and role
parsing gates still reject Grok; no speculative dispatch change was needed.

## Qualification and limits

The three original failing predicates pass after the provider and resolver
changes, and the existing-provider controls remain green. Owned fixtures
exercise independent named roots, explicit-default selection, passive reads,
unsafe-root refusals without repair, metadata removal and unknown data use.
An inert executable file checks delivery from the selected profile to
`grokbin.EnvAt`; it is never started. This establishes the constructed
environment, not a real vendor's use of it.

The native-account and selected-account retry controls pass with their guards
present. Omitting each guard separately produces its named assertion failure;
the exact original source is restored afterward. The account control uses a
malformed owned registry and a substituted Go sign-in closure. The retry
control uses an owned synthetic store and detects an actually staged run.
Neither launches a provider.

No Grok executable, help/version command, authentication action, real session,
model response or paid turn ran in this unit. Earlier native qualification
reached session creation and synthetic prompts but produced no prepared
model response, permission request or write effect. Native permission
authority, sticky configuration, plugin/managed discovery, egress,
cancellation, resume and steering remain unqualified. A separately approved
bounded canary is required before activation; see the
[qualification runbook](agent-qualification-runbook.md) and
[inactive adapter assessment](design-grok-build-offline-adapter.md).

Private receipts, exact source pins, original RED runs, restored guard controls
and independent reviews are under
`orchestration/evidence/codex-new-agent-support-20261028/grok/account-unit/`.
