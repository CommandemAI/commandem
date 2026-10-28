# Qualifying an agent transport

Use this runbook before claiming that a new engine supports Commandem's
streaming, approvals, cancellation, state isolation or resume contract.
The trigger is the six-engine expansion: reusable ACP plumbing reduces adapter
work, but a launch recipe alone does not establish those capabilities.

Each result names the exact engine version, executable identity, platform,
transport, launch options and evidence scope. Keep these grades separate:

| Grade | What the evidence establishes |
| --- | --- |
| Source reviewed | A documented command or code path exists; runtime behavior is unknown. |
| Fixture qualified | Commandem delivers and handles a controlled peer's protocol messages. |
| Native negotiation observed | The pinned real process completed the recorded negotiation only. |
| Native behavior qualified | The pinned real process passed the explicitly approved behavioral canary. |

An unsupported operation is refused; an unobserved operation remains unknown.
Do not turn a source or fixture grade into a native capability declaration.
A vendor update requires reviewing the identity and affected evidence again.

## 1. Record identity and scope

Before execution, record the purpose, pass/fail criteria, expected refusal,
control cases, command argv, cwd, environment **key names**, owned paths,
bounds and cleanup in a private study directory. Pin the Commandem source,
fixture bytes and executable bytes. Record version and signing identity when
available; a hash identifies bytes and does not establish trust by itself.

Separate passive local file inspection from executing even a version/help
command. Do not install, update, sign in, invoke a provider or reuse an owner's
profile without the authorization needed for that exact action. Never log
credentials, personal paths or prompt contents into committed evidence.

## 2. Observe native negotiation only when separately authorized

A proposed initialize-only probe specifies the exact pinned executable, one
process tree, an initialization request, a fixed deadline and no session or
prompt request. It still requires a reviewed confinement setup and permission
to run that real process. The current six-engine implementation assignment
allows fake/fixture tests only; this runbook grants no additional execution.

Use a fresh owned HOME and explicit provider-state roots, with no inherited
credentials, credential helpers, hooks or plugins. Environment cleanup alone
is insufficient: a process can consult cached files, Keychain, helpers or
other OS services. Require supported process-tree confinement and an explicit
network-denial mechanism; if either is unavailable, stop rather than fall back
to an unconfined run. Record actual enforcement controls and limitations.

Capture content-free protocol facts, exit status and owned child closure.
An initialize response proves only the fields actually returned. ACP permission
requests occur during operations; initialize success, advertised tool support,
or absence of a permission field does not establish whether a vendor requests
or obeys permission decisions. Do not infer that no observed traffic means
network denial was enforced.

## 3. Qualify Commandem with controlled peers

Use the existing transport pipeline and hermetic fake executables. Prove exact
argv, initialization, session creation, prompt delivery, request correlation,
permission decisions, cancellation and process closure for the paths changed.
Fixtures write only inside their owned temporary directory.

For permission work, include a denied write with an absent target and an
allowed write with the exact expected bytes, correlated to the actual request
and response. Add a falsifying control: deliberately bypass or corrupt the
relevant Commandem decision and show the same assertion fail, then restore
and show it pass. Include healthy refusal and malformed/foreign-request
controls. Record treatment delivery from the actual protocol/fixture ledger,
not from an expected-looking final message.

These controls qualify Commandem's handling of that fake peer. They do **not**
prove that a real vendor emits a request for every tool or obeys its answer.
A fixture that simply chooses to obey cannot certify vendor enforcement.
Keep existing transport regression controls and admission checks intact.

## 4. Prepare an owner-approved native canary

Only after offline acceptance, present a concrete per-vendor proposal. A real
session, including a read-only prompt or an allegedly offline authenticated
startup, can spend subscription quota. No universal zero-cost assumption is
valid. Obtain explicit approval before each proposed live canary; a runbook,
installed binary or another vendor's approval does not supply it.

Use this template in the study root before requesting approval:

- **Identity:** vendor, exact version/hash, platform, Commandem source,
  transport and executable argv; list prerequisites without executing them.
- **Authorization:** owner approval reference, specific account/profile,
  allowed operations and paths, quota/currency cap, turn/process count and
  wall deadline. Unknown cost means stop and clarify before running.
- **Isolation:** fresh throwaway project and state roots; supported process
  and egress confinement; no owner preferences, registry, credentials or
  unrelated files may be changed. State the limits of endpoint observations.
- **Hypothesis and delivery:** the native vendor emits a correlated permission
  request for the chosen operation and receives the recorded decision.
- **Opposite outcomes:** deny one harmless write and verify the target remains
  absent; allow a separate harmless write and verify exact bytes. A read-only
  listing alone cannot establish write denial. Include a discriminating control
  through the same observer before interpreting the sample.
- **Other claims:** test cancel, resume, effort, models or usage only if each is
  in the approved scope. Never infer them from a successful turn.
- **Stop criteria:** missing/foreign permission request, unsupported argv,
  unexpected state/network access, auth requirement, protocol mismatch, cap,
  deadline, missing child closure or failed isolation observation. Stop without
  automatic retry, widening, mode fallback or promotion.
- **Receipts:** content-free request/decision IDs and timings, actual filesystem
  effects, exit status, joined owned descendants, before/after observations,
  per-criterion verdict, negatives and an independent review.

If the vendor has no qualified per-call approval channel, disclose that fact
and refuse claims of live per-call enforcement. A launch-time permission profile
and Commandem's own dispatch checks are distinct mechanisms; neither is evidence
that a missing native request was gated.

## Reporting and promotion

Report source, fixture and native outcomes separately, with exact receipts and
remaining unknowns. A failed sample or invalid observer blocks scaling; preserve
it and fix the convicted instrument or mechanism before a new preregistered run.
Promote only the exact qualified operation/version/posture, not the entire engine.
Live qualification remains pending until the owner's approved canary actually
passes. [ACP profiles](acp-agents.md) describe the existing configurable transport;
this document neither adds a provider nor changes its launch or approval policy.
