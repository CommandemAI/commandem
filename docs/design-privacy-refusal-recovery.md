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

The proposed global owner-settings key is `privacy_gate_override` (`off` default
or `interactive`). `privacy_gate_project_overrides` holds retained-project
exceptions (`inherit`, `off`, `interactive`); a project exception wins over the
global default. Authority never comes from an agent-writable repository manifest.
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

The owner is choosing the default scope and whether Confidential/Restricted
classification blocks can be lifted at all. Both questions were sent as tappable
options. Credential findings, Strict mode and operational errors require explicit
category policy, not an accidental consequence of a catch-all error branch.
Those decisions and all preference/UI implementation remain outside this first
unit. The independent first-request admission task remains design-only HOLD.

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
The CLI build also passed (22.29 s). Normal hooks remain pending at this source
record; final receipts will accompany the candidate SHA.
