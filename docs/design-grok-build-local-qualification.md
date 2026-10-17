---
mission_id: m-0dbd288f
---

# Grok Build local qualification

The owner asked whether native Grok agent support was ready to test on
2026-10-17. Commandem now has an [inactive offline adapter](design-grok-build-offline-adapter.md).
The installed CLI has also completed a synthetic local ACP session;
[native fixture qualification](design-grok-build-native-fixture-qualification.md)
records the subsequent stopped permission sample. Production activation and
native tool permissions remain unqualified. This is separate from using a
Grok model through an API Profile.

## Observed installed executable

The installed ARM64 executable reports `grok 1.0.62 (1474f9cbdd91)` and has
SHA256 `ec434e831afdcfce87780f2815fd732b1df8a4a8de96a491716ad75d13605a4e`.
Strict code-sign verification passes, with identifier `xai-grok-pager` and
an X.AI Corporation application signing authority. This establishes the
observed signed bytes, not installer provenance or a matching public revision.

Four isolated help/version commands exited naturally with status zero.
They ran with fresh empty HOME, GROK_HOME and working directories, an
allowlisted credential-free environment, and a sandbox policy denying
networking and access to the real home except the executable. Help output
establishes advertised flags, not their runtime enforcement.

Installed help advertises `grok agent stdio`, `--no-leader`, permission modes
and structured output. It describes `--session-id` as a new unused UUID;
existing sessions use `--resume`. Do not substitute an older create-or-resume
interpretation. Active-turn steering, actual permissions, retention, usage,
resume isolation and private modes remain unqualified.

## Integration prerequisites

Commandem's current ACP engine checks the protocol version but does not
perform an authentication handshake or admit session loading from the
advertised capabilities. Gemini's command flags, credential roots, trust
policy and egress rules are provider-specific. A Grok wrapper must not inherit
them as safety claims.

Before activation, a provider-owned adapter needs delivered fake-peer
controls for authentication, approvals and denial, cancellation, correlation,
bounded failures, diagnostics without credential material, and unsupported
actions. Positive and negative controls must exercise the actual adapter
boundary. A synthetic peer passing is local conformance evidence, not proof
that the installed vendor executable behaves identically.

The smallest proposed slice permits one fresh standard-privacy text turn.
Resume, private modes, active steering and other unavailable actions must
refuse explicitly until separately qualified. A fresh turn must not silently
replace a requested resume. No picker or capability label should advertise
an inactive adapter.

## Initialize-only sample

The exact installed binary returned a correlated protocol-version-1 result
after receiving one initialize request. It advertised session loading,
listing, resuming and closing, embedded context, and no image/audio input.
The credential-free response advertised only the `grok.com` authentication
method; do not copy API-key method names from another version's examples.
These are advertised capabilities, not exercised session behavior.

The sandbox sample discriminated before the probe: the denied arm could
neither read an owned real-home canary nor connect to an owned loopback
listener; the healthy opposite could do both. The probe used fresh empty
HOME, GROK_HOME and working directories, an allowlisted environment, and
the network-denied policy. No authentication, session creation/loading,
prompt or provider call was sent. Raw initialization includes host/device
metadata and stays private; only a redacted capability artifact is suitable
for sharing.

Initialization created configuration, logs, a session index and bundled
documentation under the fresh GROK_HOME. This is not a zero-retention route.
The process did not exit within the two-second stdin-EOF observation bound;
the exact owned child was terminated and joined. No graceful EOF shutdown
claim follows from this sample.

A paid smoke test remains a separate owner decision with an exact
account/model, synthetic inputs, budget and stop criteria.

Private raw receipts and the preregistered offline conformance proposal are
retained under `orchestration/evidence/codex-grok-qualification-20261017/` in
the local support directory. Mission `m-0dbd288f` and its implementation,
protocol and live-acceptance tasks remain open.
