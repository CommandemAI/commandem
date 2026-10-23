---
mission_id: m-47844c23
---

# Agent setup and sign-in recovery

The owner could not recover the coordinator's expired Claude OAuth session
because sign-in was hidden under `/` → Model & reasoning → Account & sign-in.
The owner also requested a coherent first-time agent setup process.

Source inspection confirms the navigation gap. The app has a native account
dialog and a Go-owned setup inventory, but no dedicated first-use agent flow.
This is a design and source-audit record; native implementation and acceptance
are still pending. The separate Operation A1 work remains frozen.

## One setup destination

Use the same **Set up agent** destination from the selected Profile menu,
Agents & Models settings, an unconfigured first-chat surface, and error
recovery. Keep the current native provider sign-in process. Opening or
dismissing setup must not install a CLI, sign in, switch Profiles, restart a
chat, send a message, drain a queue, or retry a failed request.

Show a short progressive checklist:

1. Choose the agent.
2. Check its CLI. If missing, show reviewed installation instructions and an
   explicit Check again action.
3. Choose the inherited default or a named Profile before sign-in.
4. If sign-in is needed, start the provider's native sign-in explicitly.
5. Check the selected Profile where the provider supports a free check.
6. Choose a model or the documented provider default, then return to chat.

Applying a Profile to the current chat/project is a separate explicit action.
Setting a global default requires its own explicit action. Later/dismissal
remains available. A setup preference is not evidence that authentication works.

## Honest readiness

| Observation | Presentation and next action |
| --- | --- |
| CLI missing | Installation instructions; Check again |
| CLI availability unknown | Explain the unavailable check; never claim the CLI is missing |
| Account not checked or check failed/timed out | Not checked or Check unavailable; explicit check |
| Proven signed out | Sign in to the selected agent/Profile |
| Proven expired authentication | Sign in again to the failed Profile; preserve the occurrence and unsent work |
| Profile attribution unknown | Choose a Profile; never substitute the global/default Profile |
| Native account check succeeds | Account check passed; do not promise a future model call will succeed |
| Model catalog missing | Explain the catalog gap separately from sign-in |

Claude/Codex support their existing native status checks. Claude's built-in
model choices are not an entitlement-discovery result. Gemini configuration is
not a verified connection and has no noninteractive account-status probe.
Antigravity retains its existing flow without invented isolated CLI Profiles.
API providers and Local/Apple route to their existing setup surfaces; do not
offer subscription OAuth for them. A test completion that spends quota must
remain an explicitly disclosed action.

The Go setup inventory is the readiness authority for its supported registered
agent Profiles. Pair it with dependency observations and the existing setup
surfaces for omitted providers; a missing inventory row proves neither missing
CLI nor signed-out status. Render its closed state, reason, provider, Profile
and evidence fields. Do not infer signed-out status
from a missing named Profile, unknown probe, timeout, or an expired catalog.
Never execute a returned `fix` string as shell code. In particular,
`commandem clis --install` installs the scheduled health check, not an agent CLI.

## Profile and occurrence isolation

Presentation captures the currently selected provider, active Profile and CLI
path. The first neutral setup entry manages that selected Profile; it cannot
claim attribution to a past failed occurrence. Authentication-specific recovery
must instead bind the failure's proven provider/Profile. A pending Profile
switch is not the failed running Profile. Stale menu actions must not open
sign-in for a newly selected provider/Profile.

Account checks capture `(provider, Profile, generation)` before awaiting.
Changing or dismissing the target invalidates prior results. A late check for
A must not mark B connected, change B's catalog, or trigger a refresh for B.
Sign-in success is confirmed only by the supported explicit check, not merely
by closing a terminal. Cancellation and failure remain unconfirmed.

Known authentication failures should offer **Sign in again** next to the
failure. Unknown errors can offer the neutral **Agent setup** destination
without claiming authentication caused them. Reuse Go's existing
authentication classification and Profile attribution instead of introducing
a second broad native text classifier. Any new typed wire metadata is a
separate reviewed slice with contract regeneration.

Recovery does not automatically resend. The existing ordinary-error
`advanceQueue()` behavior needs a failing-first fixture before any auth-specific
change; a draft getter alone cannot establish no queue dispatch. No new queue,
credential store, grant, permission override, or authentication backend belongs
in this work.

## Reviewable implementation order

1. Direct setup/sign-in entry from Profile selection and a neutral **Agent
   setup** entry in generic error recovery, using the existing account dialog
   and an immutable presentation target. Preserve the existing separate
   Reconnect action. This unit adds no authentication classifier, readiness
   inventory, queue behavior, or first-use wizard.
2. A small injectable account-state controller. First reproduce late A-check
   publication after switching to B, then fix only that mechanism.
3. Reusable first-use setup presentation backed by existing dependency/setup
   observations, with explicit actions and provider-specific limits.
4. Typed authentication recovery where required, with retained message/draft
   identity and no implicit send/reconnect semantics.

Tests must distinguish missing CLI, signed out, unknown, expired authentication,
wrong Profile, cancellation, healthy return and unsupported checks. Use private
preferences, fake runners and launch/send witnesses; do not read credentials
or spend provider quota. Mount actual entry controls and review synthetic
first-use/recovery screenshots. A native build and normal commit gate remain
required before acceptance. All source-found asynchronous and queue concerns
above are hypotheses until a discriminating control reproduces them.
Pair proven-missing versus unknown CLI, Gemini configured versus verified,
stale A versus current B results, and healthy versus cancelled/failed return.
Every return case must witness zero automatic sends/retries and unchanged
draft/attachments.
