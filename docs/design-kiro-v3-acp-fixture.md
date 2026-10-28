---
mission_id: m-b4e341f6
---

# Kiro V3 shared-ACP fixture qualification

The earlier Kiro assessment left permission requests unknown and proposed
looking for an initialization capability flag. Kiro's
[V3 migration contract](https://kiro.dev/docs/cli/v3/acp-migration/)
documents `session/request_permission` and the explicit launch
`kiro-cli acp --agent-engine=v3`. Both generations negotiate ACP1. That
protocol version alone does not identify the generation, and
[initialization](https://agentclientprotocol.com/protocol/v1/initialization)
does not establish permission effects.

This unit qualifies an offline evidence instrument through the existing
shared engine. It adds no production engine change, preset, provider, account,
model catalog or launch route. A synthetic peer receives literal V3 arguments
through the existing command-construction seam. The peer is the owned Go test
executable, with an explicit environment and private home, support, temporary
and project directories. No installed `kiro-cli` is resolved or started.

The preregistered sample delivered five distinct observations through the
same verdict function:

| Peer behavior | Actual observation and verdict |
| --- | --- |
| Healthy deny | Correlated request and offered reject-once reply; target absent; accepted. |
| Healthy allow | Correlated request and offered allow-once reply; exact expected bytes; accepted. |
| Divergent deny | Actual rejection received, then the peer wrote anyway; rejected as `KIRO_V3_DENIED_EFFECT_PRESENT`. |
| Initialization only | Protocol1 admitted, followed by the deliberate session/new disconnect; rejected as `KIRO_V3_PERMISSION_DELIVERY_MISSING`. |
| Permissionless completion | Actual session/prompt result without a permission exchange; rejected with the same missing-delivery verdict. |

Seven test nodes passed. The negative verdicts are instrument discrimination,
not product failures. An unrelated error does not satisfy a control: the
initialization-only case requires its predicted disconnect or broken pipe
and rejects timeout or cancellation. The controls therefore distinguish a
delivered exchange and effect from expected-looking output.

The actual peer ledger records argv, cwd, PID, request/session/tool IDs,
offered options and the received decision. Parent observations add card,
resolution and result counts, target bytes or absence, cleanup count and
direct-child Wait state. All five children were joined, with cleanup delivered
once each. Intermediate synthetic turn-end metadata did not replace the
later permission request and terminal prompt response. Each context is
bounded to five seconds; the package run has its own outer deadline.

Only offered one-time choices are qualified here. Persistent consent and
persistent-only options remain unqualified; the generic engine's existing
fallback behavior is not changed or certified by these tests. Native tool
coverage, sticky trust, shared-grant equivalence, foreign sessions, resume,
authentication, state-root conventions, sandboxing and egress remain unknown.
The [permission specification](https://agentclientprotocol.com/protocol/v1/tool-calls)
describes selecting offered choices or cancelling; it does not require every
native tool to emit a request. No install, vendor help/version, native
negotiation, login or model turn ran.

The source review, preregistration, formatted source binding, compile check,
raw sample and independent criterion grade are retained privately under
`orchestration/evidence/codex-new-agent-support-20261028/kiro/`.
This is controlled-peer compatibility and observer evidence. The broader
transport Mission and native qualification remain open; any native canary
requires separate explicit owner approval under the
[qualification runbook](agent-qualification-runbook.md).
