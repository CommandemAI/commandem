---
mission_id: m-29151c24
---

# Profile-bound runtime authentication alerts (bounded G7)

## Trigger, evidence, and scope

M777 G7 asks for auth-failure alerts across Claude, Codex, and Gemini, with
the remedy naming the affected profile. Source inventory at `ce43d80b`
finds `OnAuthFailure` called only by headless `claudeRunFailure`; the watched
Codex/Gemini owner, Gemini ACP errors, and persistent Claude exit path do
not call it. `authalert.go` deduplicates by provider alone. `ChatOpts` has
an account name but no selection provenance. These are source observations;
the runtime failure mechanism was not yet qualified at that inventory.

This unit changes only the Go runtime final-failure projection, safe account
attribution, and the notification adapter. It does not add a status banner,
`setup_state.json`, Swift work, login/logout, a probe, retry, transport, spawn,
approval, or credential-routing change. Unknown identities remain unknown.
The existing free inventory remains read-only. No per-refresh subprocess is
added to status, stream, or any UI.

## Criteria frozen before execution

1. **Real delivery and genuine failure.** A pinned local executable receives
   the actual request through production Codex exec/app-server, Gemini
   exec/ACP, or Claude headless/persistent transport. It records its
   executable, argv, selected provider home, and received fixture prompt in
   a private fixture witness. An authoritative final authentication failure
   fires exactly one callback. The fake uses recorded protocol shapes, not
   a helper that directly invokes the callback. Zero-exit terminal errors
   are failures even when the adapter's Go return error is nil.
2. **Discrimination.** A successful model/tool message containing auth words,
   a nonterminal error superseded by a successful result, ordinary network
   failure, quota/capacity refusal, cancellation, missing completion, and
   timeout do not produce an authentication alert. A recovered retry's
   earlier diagnostic cannot become the final failure. Unsupported Gemini
   consumer OAuth must not claim that repeating sign-in fixes a rejected
   OAuth client. Only provider-final diagnostics are classifier input.
3. **Identity and remedy.** A resolved named profile gets a remedy selecting
   that exact profile. Profile B never gets profile A's remedy. An unbound
   legacy caller, literal `env`, inherited home with unknown ownership,
   unsupported or future source, or ambiguous default receives an explicit
   unknown-account remedy, not an invented `--account default`. The
   node-only Claude setup-token remedy stays intact. Selection provenance
   is additive and must not change the actual home or credential selection.
4. **One sink and compatibility.** New typed notices contain only a supported
   provider, admitted nonsecret profile/source, and fixed reason code.
   They never contain raw native errors, task/model output, keys, email,
   provider homes, or session IDs. The old callback signature and
   `SignInFix` remain compatible. If both old and new sinks are installed,
   exactly one sink owns delivery; existing Claude callbacks cannot be
   doubled by a wrapper. Existing returned diagnostics retain their cause.
5. **Profile-scoped dedupe.** Within 30 minutes repeated failures of the same
   provider/profile suppress a duplicate. Another known profile and the
   unknown bucket remain independent; another provider remains independent.
   Marker filenames use a bounded hash, never raw profile/path content.
   Private clock/notification sinks and exact fixture trees prove behavior;
   tests never deliver an OS notification or touch the owner's support tree.
6. **Bounds and invariants.** Every fake subprocess is explicit, local,
   deadline-bounded, waited, and owned by the fixture group. No fallback to
   a real provider binary is possible. Normal and race focused tests retain
   existing auth, quota, retry, native home, Claude-node, and profile controls.
   An instrument/compile/selector/timeout failure is INVALID, not a semantic
   RED. No full Go or native suite, provider call, or spend is in this unit.

## Causal qualification plan

First add baseline tests against existing entry points: watched Codex exec
and Gemini exec/ACP failure callbacks (currently absent), a successful
auth-word lookalike, and profile-bound headless failure remedies. The
baseline must prove fake delivery and ordinary closure before its missing
alert/remedy assertions count as RED. Keep healthy controls and failures in
the saved receipt. A missing symbol/command is not a mechanism RED.

Only after those results are reviewed, add typed final-failure notices and
one sink dispatch; retain legacy entry points as wrappers. Observe watched
failures in the current owner completion after retries and interrupted-turn
replacement, not per stream line or per low-level attempt. Headless turns
and persistent Claude use their own authoritative final boundary.

Account attribution is resolved at the command boundary using the existing
profile registry/home rules. It is not reconstructed from error text or from
a last-use receipt. Additional pure and fake-runtime controls qualify
profile-specific dispatch, unknowns, secret exclusion, and adapter dedupe.
If required source clearance or a protocol discriminator cannot establish a
boundary, retain that transport as OPEN instead of claiming all-agent
coverage from a helper-only test.

## Deferred work and confidence

The broad G7 status banner remains OPEN: no setup-state writer/cache is
shipped, so the original design's `setup_state.json` fixture is not an
existing product contract. A later bounded receipt/cache projection can
count distinct known affected accounts and disclose unknown attribution
without adding probes to status refresh. Real OS notification display,
live credential expiry, native login repair, and all paid/provider behavior
remain UNQUALIFIED by this fake-only unit.

## Actual results

Unchanged production was sampled with twelve arms (six transports, each an
auth failure and a healthy auth-word model response). Final qualified
baseline: five genuine missing-callback REDs (Codex exec/app-server, Gemini
exec/ACP, persistent Claude), one registry-and-home-proven named-Claude
remedy RED, and all six healthy counterparts PASS. Gemini exec's zero-exit
terminal error was delivered, not mistaken for a successful Go return.

The receipts retain three instrument limitations. Initial interactive arms
used EOF, which correctly means Stop and canceled the turn before launch:
INVALID, not missing-alert evidence. A held input corrected that. Gemini
ACP's first witness was outside its sandbox's existing writable roots;
placing only the fixture witness under the already-permitted `.gemini`
state tree enabled delivery without changing confinement. The initial
Claude remedy assertion used an unregistered raw label, so its attribution
claim was NOT PROVEN; the replacement control created a genuine private
registered work profile and witnessed its actual selected child home before
asserting the remedy. No production changes were made during these controls.

Saved receipts: `/private/var/tmp/cm-runtime-auth777-lqnrqg7t/`, including
`BASELINE_RESULT.json` (10.590s), `INTERACTIVE_RESULT.json` (6.354s),
`INTERACTIVE2_RESULT.json` (11.445s), and `ATTRIBUTION_RESULT.json` (13.105s),
their frozen source/test pins, and per-arm JSON logs. Every wrapper completed
naturally with outer exit 0, Go exit 1 for the expected semantic/instrument
assertions, no deadline/signals, and an absent owned process group. No live
provider, login, OS notification, or paid request was used. Treatment was not
yet authored at those baseline timestamps; its later qualification follows.

## First treatment snapshot (withdrawn after candidate review)

The bounded treatment adds a content-free `AuthFailureNotice` and one sink
choice: the typed callback owns delivery when installed, otherwise the old
callback remains compatible. Its fixed fields do not include native text,
homes, session IDs, credentials, or model/tool output. Existing returned
errors still retain their diagnostic cause.

Watched Codex/Gemini emit only from the current owner's post-retry completion,
before canceling that owner context. Cancellation and a superseded completion
are not auth failures. Persistent Claude observes the final process outcome,
including an error result followed by a zero exit; an error superseded by a
successful terminal result does not become the final outcome. Headless Claude
keeps its existing callback boundary with registry/home-bound remediation;
headless non-Claude turns observe their final outcome separately. No admission,
spawn, protocol parser, retry, permission, login, or credential-home selection
was changed.

Profile proof and selector provenance are separate. `binding=registry_home`
requires an exact registered home string (not `filepath.Clean` equivalence).
A proven headless named profile can have `source=unknown`; a raw legacy label
without admitted provenance remains unknown. An inherited root is attributed
to a named profile only if exactly one registered home string matches. Failed,
different, ambiguous, future-source, literal-env, and inherited-default
attribution remains unknown. This is selected-profile metadata, not evidence
of the native account's email or the credential the provider ultimately used.
The CLI's provenance field does not change its existing account or home.
The node-specific Claude setup-token wording is retained.

The new CLI adapter uses a bounded hash of provider plus admitted profile,
with the provider's unknown-profile bucket separate. Selector changes do not
invent a second account. Like the existing adapter, this is a best-effort
mtime marker: two concurrent processes can both notify. Root source review
rejected an unqualified lock/atomic-store expansion, which was removed before
the final adapter gates. There is no strict cross-process or exactly-once
claim. Marker admission precedes the send attempt; a successful process-level
send is not proof that the OS displayed anything.

The first treatment snapshot qualified these focused controls (fake providers and private support trees only). It was NOT accepted after the later own-regression review below:

| Criterion | Verdict and evidence |
| --- | --- |
| Final delivery/failure | PASS for the six baseline transport arms: the five missing callbacks and the named-Claude remedy mismatch now match their criteria; all six original healthy arms pass. Additional typed Codex named/unbound runs, Gemini ACP `unsupported_client`, persistent-Claude zero-exit error, and final headless Codex/Gemini boundaries pass with actual request/home witnesses. |
| Discrimination | PASS for sampled controls: successful auth-word model/tool text, an exec error superseded by a successful terminal result, an actual rejected Codex RPC capacity retry that later succeeds, network/quota/capacity, missing completion, parent cancellation, and a real context deadline with stale auth diagnostic. The redundant Gemini `recovered-error` label (which actually sent healthy output) was removed; no Gemini retry claim is made. |
| Attribution/remedy | PASS: registered profiles B/C remain separate; wrong-home, same-clean/different-string, unknown/future source, literal env and inherited-default opposites remain unknown. Headless selector source stays unknown even when its named home proof is admitted. Unsupported Gemini OAuth-client notices explicitly do not claim repeated sign-in repairs the client. |
| One sink/compatibility | PASS: typed-plus-legacy installation emits one sink; old callback, `SignInFix`, and node remedy controls retain compatibility. A synthetic secret/error canary is absent from typed notice JSON. |
| Profile dedupe | PASS for sequential profile/unknown/provider separation and 30-minute expiry; direct adapter proof retains a registry-proven profile even with unknown selector source. Two private-overlay NEW instrument controls deliberately collapse the marker to provider-only or erase unknown-source proof and each fail at the intended semantic assertion. They are not a claim that the legacy OS-notification function was executed. Concurrent marker serialization is NOT QUALIFIED and remains the legacy best-effort limit. |
| Bounds/invariants | PASS: final agent selection 98 normal and 98 race nodes; final adapter selection 5 normal and 5 race nodes; no unexpected failures/skips. Each bounded launcher exited naturally, with no timeout/signals and absent owned wrapper group. Actual delivery, argv and selected-home witnesses are in the private JSONL evidence. Existing quota/capacity/retry, headless/profile, auth and node controls are included. |

Evidence: `/private/var/tmp/cm-runtime-auth777-lqnrqg7t/final-edge/`
(agent and compatibility normal/race, frozen source pins), and `adapter-final/`
(final best-effort adapter normal/race and two semantic instrument mutants).
Earlier intermediate successful gates remain saved and are not substituted
for the final source. Explicit child umask was 022; HOME/support/TMP were
private. The cached Go 1.27.2 toolchain, GOCACHE and GOMODCACHE were shared and
disclosed; vendor execution was pinned to local test executables. No full Go,
paid/provider request, OS notifier, or native application was executed.

At that first snapshot broad G7 stayed OPEN; persistent live-turn errors were
not yet qualified. A status banner/cache writer was not part of that unit.
Native credential
expiry and authentication mode, OS display, real login repair, all unrecorded
protocol variants, and live account identity remain UNQUALIFIED. Callback
qualification here is at the named final-owner/final-process boundaries;
it does not certify arbitrary still-running stream diagnostics as final.


## Candidate review reopening (before further production change)

Independent root review found two candidate omissions after the first source
READY: arbitrary local completion errors can include `authentication_error`
in an account/project label, despite zero provider starts; and persistent
Claude's authoritative failed result can stay alive for another turn, so an
EOF-only notification can be erased by that healthy turn. The first is an OWN
candidate regression, not one of the original missing-callback REDs. Freeze
four real privacy/busy refusal arms (watched/headless), plus one held-open
failed result and a healthy/model/system-retry opposite. Require zero provider
witness for refusals. For held-open Claude, require exactly one callback by the
owner's processed native terminal/waiting-input event before the controller
sends the second turn or EOF; no timing counter snapshot decides this. A
protocol/deadline failure is INVALID. Only private native-origin proof metadata
may change after actual semantic RED; no guard, spawn, wire, parser decision,
retry or return/control behavior may be weakened.


### Fallback multiplicity instrument

Before another production change, qualify a duplicate native failed-result
frame followed by EOF, two genuinely accepted failed turns in the same process
with the identical diagnostic, and a before-first-turn stderr authentication
failure. The duplicate is a defensive instrument, not an observed real Claude
behavior. It must not reacquire owner proof or cause a second fallback notice;
two legitimate accepted turns must each retain one notice, and the real
started-provider startup failure must remain visible. Do not dedupe by message.
The intermediate origin suite's added Start fixture used the wrong headless
working directory and an invalid pre-ready path; those arms are INVALID and
retained. Correct the fixture with a real executable whose shebang interpreter
is nonexistent, in a valid workspace: Start fails before provider code runs.


Before final source grading, the independent review also requires a native
exec stderr ordering control: earlier auth-looking stderr followed by final
network failure must not page; the reversed order must page once. Existing
persistent Claude already uses ChatFailureClassificationText's final-line
rule. Preserve returned diagnostic text; only native classification metadata
may use that same final diagnostic selector. This has not been observed on a
live provider. The first duplicate baseline's double-auth opposite had an
incorrect first-boundary expected count (0 instead of 1); its assertion was
INVALID, not a product failure. Correct that harness expectation and retain
the genuine duplicate-to-EOF two-notice RED independently.


## Matching origin and terminal-owner repairs

The original candidate emitted four false auth notices from local privacy/
busy refusals before any provider started. Those OWN regressions were retained,
then matched GREEN by positive native-origin proof: no classification of an
arbitrary wrapper error. Existing Codex RPC rejection/admission types expose
only the final native cause. A private wrapper marks Gemini matched native
RPC errors and generic exec's post-successful-Start native terminal/stderr
failures. Start, scanner, receipt, preflight and admission failures remain
unmarked. Error strings and causes remain available; the existing generic
exec error display remains bounded by its prior oneLineTrunc(200), not a new
claim that full stderr is displayed. A pure instrument confirms that earlier
outer capacity wording cannot suppress a final admitted/rejected native auth
cause. It does not claim a new live capacity/auth observation.

Persistent Claude now marks an accepted native failed-result terminal using
private JSON-invisible metadata and the existing pending-owner model. Its one
sink runs at the processed terminal boundary while the same native process
can still receive the next turn. Model/tool/system-retry text cannot acquire
that proof. The before-first-turn, actually-started-provider stderr failure
still has its final-process fallback. No public JSON field, parser decision,
existing pending counter operation, or spawn/admission behavior was changed.

The precise duplicate-frame instrument then went RED (two notices for one
accepted failed turn). A separate mixed-stderr control also went RED: earlier
auth text overrode a final network diagnostic. After both real source-level
failures were sampled, the minimal repair resets fallback admission only for
an accepted terminal (not an unowned duplicate), and uses the existing final
stderr diagnostic selector for generic-exec classification only. Two genuine
accepted turns with identical auth diagnostics still produce two notices;
there is no message-only dedupe. Source review was independent and read-only.

Exact final-origin matching run: natural exit 0 in 13.769s, owned wrapper group
absent. Six local privacy/busy/Start opposites produce zero notices and no
provider-code witness. Held auth then healthy produces one notice by the
processed terminal/waiting-input event, not by a timing snapshot. Two accepted
auth turns produce two notices; adjacent unowned duplicate plus EOF produces
one. Startup auth before the first turn still produces one. Final network
stderr produces zero, reversed final auth stderr one. The duplicate and mixed
stderr baseline was natural exit 1 in 14.996s with exactly two failing leaves,
all other controls passing, no INVALID.

This finite contract uses the existing pending-owner model, not proof for
arbitrary reordered/malformed multi-turn frames. All marker behavior remains
best-effort, without a lock/atomic-store expansion or strict cross-process
claim. Native account identity, all unrecorded error/CLI variants, OS notifier
display, login repair, real provider behavior, and the broad G7 status banner
remain unqualified/open. The final expanded receipt is `qualified-final/FINAL_RESULT.json`: 167 agent
nodes normal and 167 race, plus 5 command nodes normal and 5 race; all PASS,
zero failures/skips. The selections include map/reconnect, quota, capacity,
profile and node compatibility, all runtime/auth controls, private-wire and
cause preservation, and the final-cause-over-outer-capacity instrument. All
four launchers exited naturally; no timeout/signals and owned wrapper groups
absent. Frozen implementation/test pins remained exact. This paragraph was
appended after those gates; no Go source/test byte changed afterward. Earlier
successful or INVALID snapshots are retained, never substituted for this
final receipt. The best-effort adapter's two deliberate instrument mutants
remain exact source-matched in `adapter-final/RESULT.json`.
