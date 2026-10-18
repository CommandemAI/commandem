---
mission_id: m-29151c24
---

# Read-only agent setup inventory

Trigger: Mission 777 G2/G3 names a single read-only setup inventory, but the
current CLI only exposes disconnected per-provider status commands. The previous
G1 slice supplies safe Codex status and config-only Gemini evidence. This slice
adds the agent-only vertical path; it does not implement the interactive wizard,
cache, infrastructure probes, permission writer, notifications or account edits.

## Criteria frozen before execution

1. `setup --json --only agents` emits an object with `schema_version: 1`,
   `inventory_scope: "agents"`, and `items`. `--check` exits 1 when an included
   profile is not confirmed ready, including unknown. Unsupported selectors,
   positional arguments, and no read mode refuse before any probe. Every output
   discloses omitted kinds; an agent-only success is not whole-system readiness.
2. Real fake child processes receive only the approved free native command:
   `claude auth status --json` or `codex login status`, with the exact selected
   profile environment. Gemini only reads that profile's selected configuration;
   it must never infer authenticated status or launch Gemini. Login, generation,
   networking, and all paid probes are outside this unit.
3. Timeout, command failure, malformed/truncated/oversized output and missing
   executable are unknown, not logged-out or healthy. Fan-out is at most two;
   each subprocess has a three-second default deadline plus bounded pipe cleanup.
   A real slow fake must be observed starting, then reaped on timeout. Healthy
   and explicit logged-out fakes are countercontrols.
4. Native stdout, stderr, credential fragments and emails never enter output.
   Claude projection/policy is extracted from the existing implementation once,
   with old helpers forwarding to it; existing native status semantics must not
   change. Inventory emits authored reason codes and selected billing kinds only.
5. The newest eligible receipt is scoped to both exact agent and explicit
   profile. A newer other-profile auth failure cannot contaminate the target.
   An exact-profile auth failure overrides a healthy free status. A newer exact
   success clears that historical failure; future/zero timestamps and legacy
   unbound accounts never manufacture evidence. Sources are flag/role/stored,
   default only for the actual default, and env only for a known named account;
   unknown future sources are ineligible. Inherited-default rows cannot bind a
   historical default receipt to a potentially different selected home.
   Equal-time contradictory evidence
   is unknown. Raw task/reason/blocked text and receipt paths are not projected.
6. Registry files, receipts, vendor configuration and the compared temporary
   input/support tree remain unchanged across a read (file bytes, modes, paths;
   excluding ONLY the declared fake delivery marker). This is not a promise that
   real vendor CLIs never refresh their own state. Status environment preparation
   shares pure `StatusEnvAt` builders with the
   existing provider helpers, avoiding stashguard shim writes. Existing agent
   launch helpers retain their guards. No cache, quarantine, credential,
   default-account, auth-alert or global environment mutation occurs.

New-feature tests are instrument controls, not claims that absent source was a
semantic RED. A deliberately wrong provider-wide last-use reducer must fail the
opposite-profile assertion while the exact-profile reducer passes. The original
Claude status focused tests provide the before/after extraction compatibility
control. A compiled missing-file refusal is not evidence for either claim.

## Interface and boundary

`internal/setupstate.Inventory` accepts explicit time, selector, registered
profiles, a typed probe function and normalized receipt evidence. It returns the
bounded additive JSON projection. `ProbeRunner` owns the free child deadline,
bounded capture and typed provider decoding. Gemini authentication stays unknown
with `profile_configured` evidence. Registered profile enumeration reuses
`agentaccount.List` and preserves `RuntimeHome` semantics. A bounded, read-only
receipt adapter classifies private text using the existing auth-failure predicate
and discards it before projection. Missing or oversized receipt evidence remains
unknown; it does not erase a real free-probe result.

The command supports `--json`, `--check`, and `--only` selectors (agent/agents,
known vendor, or exact `agent.vendor.profile`). This slice defaults to agents and
states its limited coverage. Unflagged interactive setup is not implemented and
refuses with an explicit suggestion to use `--json`; `--live` and `--refresh` are
not advertised. The broader G2/G3 work remains open.

## Grading

Focused qualification completed on 2026-10-17, source base `b4c792ab`:

| Criterion | Verdict | Evidence |
| --- | --- | --- |
| CLI shape, refusal and check scope | PASS | Two focused CLI tests and one real-binary E2E; agent-only scope and omitted kinds retained; unsupported modes refuse before fake delivery. |
| Exact free-command delivery | PASS (fakes) | Real fake executables received exact argv and named profile environment; Gemini config-only control launched no child. No vendor/live schema certification. |
| Bounds and process closure | PASS (fakes) | Same-test-binary helper published its startup marker; the slow arm timed out and was waited; malformed/oversized/failing arms stayed unknown; healthy and explicit signed-out opposites passed. |
| Content/privacy and compatibility | PASS (fixtures) | Synthetic credential/email canaries absent; original Claude projection passed the same 62 named nodes before and after shared extraction, no dropped/changed statuses; two new CLI tests also passed. |
| Profile-bound last use | PASS | Intentional provider-only counter-instrument produced exactly one semantic failure; exact-profile reducer passed. Account-source, env/default ambiguity, opposite profile, future/zero time, and tied-opposite controls passed. |
| Read-only input/support state | PASS (fakes) | Stashguard enabled; complete compared fixture tree (paths/modes/file bytes) unchanged except the declared fake delivery marker. Registry/receipt bytes retained; no cache or helper state created. |

Complete affected package runs (`setupstate`, `agentaccount`, `claudebin`,
`codexbin`) each passed 152 test nodes with zero failures/skips in normal and
race modes. Focused cmd passed 64 nodes, including all 62 original Claude nodes.
The strengthened native tree control and selected setup E2E each passed once on
the final fixture bytes. This is focused acceptance, not `go test ./...`.

Two nonaccepting harness attempts remain retained: the first offline launcher
refused toolchain verification before compilation (zero controls); the first
new CLI fixture bypassed Cobra Execute's context initialization and panicked
before its probe (the 62 legacy nodes had passed). Pinning the cached toolchain
and setting the direct test command's context corrected those fixtures. Neither
is called a semantic product RED. The provider-only counter-instrument is a
new-feature discrimination control, not evidence of a previously shipped setup
bug.

Private receipts: `/private/var/tmp/cm-setup777-tp8roy8d/` records exact args,
022 umask, private HOME/support/TMP, offline settings, JSON test logs, legacy
model preimage/restoration hashes, and 62/62 matching legacy IDs/statuses. All
owned test/compiler children closed before the next lane's handoff.

No real provider invocation, paid request, permission prompt, operating-system
grant, UI, cache, notification, all-infrastructure inventory or interactive
setup was qualified. Broad G2/G3 remain open. Actual vendor CLI side effects
remain outside the fake read-only qualification; this implementation does not
claim an OS sandbox around a vendor executable.


## Subsequent privacy seam-registry reconciliation

The later cache-contract unit's complete privacygate run found our earlier
setup probe missing from the source-owned provider-spawn registry. Both normal
and race affected runs retained 94 passing nodes and one
`TestPrivacyGateSeamCoverage` failure; an exact-ID clean-main source-reader
control failed on the same missing `internal/setupstate/probe.go` entry. This
was an omission in this setup unit, not a cache-key regression. Earlier focused
CLI/E2E qualification did not execute this complete static registry guard.

Source review confirms the production factory admits only fixed
`claude auth status --json` and `codex login status` commands, with no project
payload or prompt and pure status environments. Gemini reads configuration and
creates no provider process here. The registry now records precisely that
reason, alongside the existing doctor/account/model fixed-status entries.
The detector and its missing-seam failure remain unchanged; no provider query
or project-content path is exempted. Vendor internals and real network/account
behavior remain unqualified. Matching complete affected checks are recorded at
integration, with the original failing runs retained.

Matching integration now passes all 134 nodes across privacy, privacygate and
agentreminders, plus 190 selected CLI nodes and 27 public E2E nodes, with no
failures/skips. Affected vet/build pass and generated CLI references are exact.
This is focused affected-package acceptance, not a full repository test run.
