---
mission_id: m-cbf4e861
---

# Preserve privacy decisions when audit recording fails

The owner asked for privacy-gate errors to offer useful recovery and an explicit
preference override. Current per-turn failures enter the generic error surface,
whose Reconnect action cannot resolve project policy. Before changing override
policy, source review found an independent loss of decision information:
`privacygate.Check` calls `Decide`, hashes findings and records its mandatory
receipt, and only then constructs `Refusal`. A recording failure can hide a known
block or unacknowledged review behind a generic operational error. This is not
evidence of provider egress: the original path still returns an error.

The first unit preserves the effective baseline refusal, including existing
interactive acknowledgement and unattended semantics, while attaching a bounded,
content-free audit failure cause. Otherwise admitted requests must still fail
operationally if required auditing fails. Mandatory auditing remains mandatory;
no result is converted into permission by this change. An append error means
recording was incomplete or failed, not proof that zero bytes were recorded.

Synthetic controls, criteria and exact receipts live in the Commandem support
directory under `orchestration/evidence/codex-privacy-refusal-recovery-20261021/`.
The instrument checks the actual `Decide` result before poisoning a private salt
or receipt path with a directory. Allow/block/acknowledgement/unattended opposites
prevent a blanket error-wrapper fix from passing. The actual current-source and matching outcomes are recorded below. No provider, owner settings, live receipts, captures or release are used.

## Subsequent preference and UI design — not implemented here

The initial global-enable proposal is superseded by the owner's 2026-10-21
decision, relayed verbatim: "Per project, allow a separate explicit override for
confidential/restricted." Enabling is per exact retained project identity and
defaults off; there is no global switch that enables every project. An ordinary
project override and a separate Confidential/Restricted project override are
distinct owner settings. Enabling the ordinary one must not lift a classified
block. The separate override's disclosure and visible indication name the
classification actually lifted. A non-enabling global inherit default may
exist; it is not an authorization. Final key/encoding details belong to the
subsequent implementation design. Authority never comes from a repository manifest.
Resolve and freeze it at interactive authorization, bound to the resolved project
identity/root and selected route; later edits cannot widen that session. Unknown
policy, invalid preferences and failed audit never become an allow. Unattended,
agent and plugin use cannot lift the gate. These are best-effort cooperating-run
boundaries, not authentication against hostile software sharing the owner's UID.

Every actual override requires content-free durable evidence before sending,
a fixed stderr disclosure, a typed app event and a visible indication. Startup
must be covered as well as later turns. Keep the original decision and cause;
do not emit prompt text, matches or raw filesystem diagnostics. The inline
surface should offer the applicable retry/settings/review path and retain the
draft rather than offering generic Reconnect or silently retrying.

The owner has not approved lifting detected credentials or Strict-mode
requirements: neither preference can lift those, and refusal text must explain
that limit. Unknown policy, invalid settings and failed audit also remain
errors, never permission. Required RED controls include ordinary override failing
to lift Confidential, separate explicit classification override succeeding,
credentials remaining blocked under both, and an agent-written setting mid-run
never widening the frozen authorization. Unattended/agent/plugin refusals and
per-use stderr, app indication and durable-audit-before-send controls remain
required. Build the preference only after the graceful-UI slice lands. The
independent first-request admission task remains design-only HOLD.

The coordinator's subsequent design review fixes the eligibility table:
ordinary authority covers sensitive-content review causes only; classified
authority covers classification-derived posture blocks only. Explicit
`commandem.toml` `[privacy].minimum_posture` and restricted-path/context
requirements remain binding. Refusals name their category, the declaration or
privacy setting that can be changed, and why a preference cannot lift it.
Credential and unsatisfied Strict constraints are checked independently even
when another cause is primary; no eligibility comes from parsing `Reason` or
catching a generic refusal.

The accepted project identity is its exact retained name plus canonical root.
Renaming or moving resets enabling to off, with an explicit stale-binding
explanation rather than silent disregard of a configured override. The frozen
grant also binds actual provider/profile home, mode and policy revision; any
change requires fresh authorization. A profile-switch-mid-session RED control
is required. The first follow-up is typed decision causes plus pure eligibility,
without enabling egress, and begins only after graceful UI lands.

## Actual qualification

The initial fixture attempt compiled zero tests because its named return values
were redeclared; it is INVALID and retained. After assignment-only correction
and restoration of the preregistered malformed-policy opposite, the unchanged
source run failed naturally in 14.44 s: five healthy arms and the malformed-policy
control passed; ten audit-failure arms failed (plus the matrix parent). Six lost
the existing refusal type, all ten lacked the categorical audit cause, and all
ten exposed the private audit path in display text. Actual decisions and findings
were witnessed before poisoning; no INVALID fixture markers occurred. The three
relevant production files matched current main `0e468bd4` byte-for-byte.

With the exact same test-file hash, matching completed naturally in 12.51 s:
all 17 nodes (16 leaves plus matrix parent) passed. The error now retains the
baseline refusal and original I/O cause through multi-error unwrapping, while its
outer message uses only a fixed audit-stage category. Otherwise admitted audit
failures remain operational errors, with no fabricated refusal or permission.
Existing acknowledgement and unattended rules, receipt fields, scanning and
policy evaluation are unchanged.

The affected privacy-gate and receipt packages passed the same 75 test identities
normally and under the race detector, with no failures or skips. Independent raw
and source reviews confirmed the semantic RED, matching GREEN and same assertions.
These are library error-contract checks, not live provider-launch, UI recovery,
preference, physical input or release acceptance. Go dependency downloads occurred;
no whole-command network-silence claim is made. Natural command receipts report
no remaining owned-group processes or signals, not whole-machine quiet.
The CLI build also passed (22.29 s). The source record initially left normal
hooks pending; they subsequently passed unbypassed (39.594 s), producing
`5fc25ba1`. The coordinator cherry-picked that unit alone as `17802bb5` and
accepted focused gate/agent checks plus privacy-gate race coverage. That backend
unit is landed; the later inline UI and preference work are separate slices.
