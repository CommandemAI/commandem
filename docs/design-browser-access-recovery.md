# Browser access ownership and approval expiry recovery

Mission: `m-607916b1`. Initial source: `2d234f68`. Status: current-source
RED and matching GREEN independently accepted; narrow correction landed and installed at 55655b77. Browser ownership remains open.

The owner reports repeated browser access prompts and projects getting stuck.
The prompt's owning layer is still unconfirmed. This design records the observed
boundaries and a separate approval-expiry defect; it does not attribute the
reported browser behavior to that defect.

## Evidence and mechanism

`internal/agents/chatperm.go` installs a Claude hook matching
`Bash|Edit|Write|NotebookEdit|MultiEdit` (plus `WebFetch` with elevated approval).
General browser MCP tools are outside that matcher. If an unknown tool did reach
the bridge, `sharedActions` in `sharedpermissions.go` recognizes only Bash,
Write and Edit. No reusable action means an empty pattern and an approval card
offering Once only. That conditional behavior does not establish delivery of
the owner's browser request to this bridge.

`internal/policy/grants.go` owns existing conversation/project/global grants,
currently validating command and file.write actions. Provider metadata is not a
grant-matching boundary. `codexapproval.go` accepts only commandExecution and
fileChange requestApproval methods; an unknown RPC gets an unsupported-interaction
response. Neither bridge currently establishes a general reusable browser grant.

A distinct source gap is concrete: after presenting a Claude gate request, the
ordinary deny-on-timeout branch records expired/timeout, emits a system denial,
replies deny to the hook, and removes the registry entry. Unlike the normal
human-decision branch, it emits no matching `confirm_resolved`. The Swift model
clears a card on that matching event or a later provider terminal/clear event.
Thus an expired request can leave a stale card pending another such event.
The source establishes this mechanism, but a current-source failing test is
required before changing it. Its contribution to the reported browser stall is
unknown.

## Bounded expiry correction

The candidate change is one matching `confirm_resolved` emission in the ordinary
deny-on-timeout branch. It retires an expired presentation while keeping its
decision deny. Preserve the existing timeout reason, system message,
audit/lifecycle outcome, five-minute production default, nonce authentication,
policy precedence and bypass-tier behavior. Human-decision handling retains its
existing emission. Cancellation and bypass-timeout presentation behavior require
separate evidence and are outside this correction.

The regression in `chatperm_expiry_resolution_test.go` uses a real private Unix
socket and the actual serve/handle loop. Its callback holds the real confirm
briefly to inspect the pending registry before the handler starts waiting. Only
the gate instance's existing `approvalTimeout` seam becomes 20 milliseconds; no
production timer or new timer seam changes. All input is synthetic Bash data;
no provider, browser, shell command or OS prompt runs. `COMMANDEM_HOME` points to
a test-owned temporary directory. The gate has no project policy root, so it
does not load live project/global policy or grants.

Criteria, written before this candidate's execution:

1. Compilation/setup/timeout failures invalidate the run. They are not RED.
2. Both cases must present the exact confirm ID and a real registry entry.
   The human-deny control must return deny, emit one matching retirement, record
   requested/presented/resolved with deny from desktop_chat, and emit no timeout
   message.
3. The unanswered case must return deny with its existing timeout reason,
   emit exactly one timeout message, and record requested/presented/expired
   with timeout outcome/source. This proves the real treatment was delivered.
4. The current-source RED is valid only if the unanswered case fails solely
   because it emits zero matching retirements while the human-deny control
   passes. After the narrow change both must emit exactly one retirement.
5. Each case must remove its exact registry/pending/shared-pending entry and
   leave the grant store absent. The accepted connection's final Close and the
   serve loop are joined, then the approval journal is flushed before restoring
   environment or removing test state. A cleanup failure invalidates the run.

Run only the focused Go package/test in the coordinator's admitted Go slot,
with nice 10, two Go execution threads and package parallelism two. No full Go
or native build is part of this sample. The Go check proves gate output and
cleanup; it does not measure a mounted Swift card. Existing matching-ID Swift
event handling is unchanged.

On 2026-10-18 the coordinator admitted one focused current-source run with
`go test -p 2 -count=1 -v -timeout=120s -run
'^TestPermGateTerminalRetiresPresentedConfirm$' ./internal/agents` under
nice 10/GOMAXPROCS=2. It compiled and executed successfully, then exited 1 for
the expected assertion: human-deny passed with one matching retirement;
expired-deny failed solely with zero matching retirements. Both produced the
expected deny, exact lifecycle stages/outcome/source, and successful
registry/pending/store-absence checks. The timeout reason and system-message
checks passed. The runner confirmed its process group closed. This is RED
evidence for the gate's missing expiry event, independently accepted before the
correction. The drafted correction emits matching retirement only in the
ordinary timeout-deny branch. No GREEN, mounted-card result or browser-cause
claim follows from the RED run.

The matching focused run after that four-line change passed both cases, with
exactly one matching retirement each and unchanged deny decisions. It also
passed the expected distinct terminal journal outcomes/sources, timeout reason
and message, registry/pending cleanup and absent grant-store assertions. It
used fresh isolated state with the same reviewed test and warmed private cache;
Go exited 0 and the runner confirmed its process group closed. Independent
runtime review accepted that result. No full Go/native suite or mounted desktop/iOS
card check ran; this result establishes gate emission and cleanup only. The
owning layer of the reported browser prompt and reusable browser authority
remain unresolved.

The subsequent focused regression selection passed all seven `TestPermGate`
tests, including existing allow/deny, registry/socket, cancellation, shutdown
and malformed-input cases. The new real-socket pair also passed under the race
detector. `go vet` and `go build` for `./internal/agents` passed. These checks
ran serially under the same resource and isolation limits; each process group
closed. No broader test suite ran.

## Browser reuse after ownership is established

Correlate an actual redacted request to its Commandem confirm ID, provider
method, tool identity and owning surface using existing content-free approval
evidence. Do not infer ownership from a browser-related name. The applicable
handoff depends on that result:

- A supported Commandem tool gate can save a human-selected scope through the
  existing policy grant store.
- A provider-native question or unsupported RPC needs its provider-owned
  interaction/handoff with the actual method identified.
- Extension connection, site login/site permission and OS consent each belong
  to their external owner; a Commandem grant cannot substitute for them.

If an observed owned browser operation supports reuse, extend the existing
`GrantAction`/`AddGrant`/`GrantsAllow`/list/revoke path. Use one exact recognized
operation with trusted adapter/server identity, exact tool ID, version/schema
identity and canonical authority/resource-bearing argument constraints. Same
tool names across servers do not establish equal authority. Different providers
may share a grant only when their trusted adapters demonstrably normalize to
the same operation and authority. Retain all fields that determine authority;
invalid/missing/unknown or credential-bearing arguments do not become wildcard
or empty persistent grants. Show the exact operation constraints before saving.

Origin-scoped navigation would require a known adapter operation and an explicit
disclosed origin constraint. Dropping URL arguments does not create such a
scope. No browser-name substring, tool prefix, all-tools wildcard or inferred
read-only equivalence qualifies reuse. Current `sharedDenied` evaluates command
actions only, so a new browser action needs explicit deny semantics. Preserve
native restrictions, deny/floor precedence, privacy and fail-closed behavior for
an unreadable grant store. Do not introduce a second permission store, manager
or authority.

Future validation uses isolated synthetic stores and real-shaped protocol
fixtures: positive exact-operation reuse in intended scopes/adapters; revoke;
server/tool/schema/origin/argument mismatches; explicit deny; malformed and
unsupported shapes; timeout/cancel; and external-owner handoff. At least one
mismatch must remain ungranted through the real matcher. No live grant, browser,
provider, policy, TCC or site-setting change is part of this design or sample.

## Narrow release result

The timeout retirement correction landed at 55655b77 and is installed in
the verified universal CLI. Post-integration permission regressions and the
matching real-socket race pair passed, as did affected vet/build. An earlier
race selector matched no tests; that attempt is retained as invalid coverage
and replaced by the exact matching test. Both installed CLI architecture
slices report the qualified clean source revision. Existing running proxies
retain their executable until their normal lifecycle ends; none was restarted.
This establishes the shipped expiry emission, not a browser cause, mounted
card result, retrospective clearing of old cards or reusable browser grant.
