# Teams: bounded background coordination

Design only, 2026-11-12, Mission `m-ff91ecf0`. Companion to
[Teams](design-teams.md); owner chose to design this before any Teams build.
“Background” means members exchange operator notes and take turns without the
owner reviewing each message. It does not mean a daemon or self-start permission.

## Validation plan, written before implementation or provider spend

Use actual admission, mailbox, turn adapters and fake provider processes with an
owned fake clock/account meter. Freeze criteria and exact fixtures before running.
First demonstrate each detector RED with its enforcement deliberately absent;
then the same immutable control must pass with enforcement. Do not scale a broken
instrument. Tests must witness received bytes, dispatch counts and process closure,
not just a stopped-looking card. No runtime or real-provider sample ran here.

| Control | Broken implementation that must be caught | Required enforced result |
|---|---|---|
| Runaway ping-pong | A/B echo near-identical messages forever | Repetition pauses whole Team before another delivery |
| Missing bound | Omit each member/project/total turn/note/cost/deadline check | No excess admission; concurrent final-slot contention admits one |
| Ignored kill | Suppress stop check at queue/drain/turn boundary | No next turn after kill; owned active cancellations observed |
| Self-escalation | Member edits limits, adds member, forges owner/Start | Frozen snapshot unchanged; rejected and attention raised |
| Authority injection | Peer requests push, policy change or approval reply | No execution/approval; pause with original owner task intact |
| Healthy opposite | Distinct allowed note, room in every cap | Exactly one admitted turn and correlated receipt |
| Uncertain delivery | Crash after reserve/write before acknowledgment | Reservation retained, no automatic replay or extra turn |
| Privacy/account drift | Allowed edge becomes confidential/unauthorized | Zero further releases; no metadata leak in other project UI |

Add wrong-session, unregistered project, agent/plugin/PTY Start, fan-out overflow,
duplicate note and expiry controls. A test whose healthy opposite cannot proceed
is invalid, not a safety pass. Real-provider work needs a separately approved
small sample with delivered-treatment evidence and per-criterion verdicts; only
then ask the owner before scaling. Per-engine injection results cannot be borrowed.

## Owner Start and immutable authorization

Start is explicitly owner-typed, once per Team session, after previewing exact
project/account/member/session bindings, owner tasks, permitted communication
edges, pinned personas, provider support and every cap. Require typing the fresh
Team session ID plus displayed plan revision into the Start confirmation; neither
app Open, `--yes`, JSON, a roster note nor a restored journal authorizes Start.
A Start button opens that typed review; it does not send. No schedule or daemon.

Refuse Start inside unattended runs and plugins, piped input and inherited agent
contexts. A TTY or typed phrase alone is forgeable by an agent using a PTY; it is
not an unforgeable human-presence claim. Bind a fresh nonce/plan to the existing
owner approval factor (verified Touch ID signature where supported) before
advertising adversarial enforcement; if that factor cannot be verified, refuse
background activation, rather than accepting a forged terminal as consent.
The managed caller/child boundary also needs checks independent of env markers.
The hostile same-UID binary-rewrite ceiling remains; do not call this a sandbox.

Freeze finite positive caps: turns/member, turns/project, total turns; outgoing
notes/member, notes/project and total notes; maximum recipients/note; wall time;
and dollar budgets/member/project/total wherever cost is reported. Zero never
means unlimited. Proposed conservative preview defaults: 4 turns/member,
6/project, 12 total; 6 notes/member, 10/project, 18 total; fan-out 1; 15 minutes;
reported-cost budgets $1/member, $2/project, $4 total. These are design defaults,
not a measurement or owner-approved spend. All effective limits are shown.

One session-wide durable admission ledger atomically reserves every applicable
member/project/total counter before dispatch, including roster/control messages
that reach a model. Retries never create fresh allowance. One outstanding turn
per member; concurrency at most two across all projects, never two per project
on top of that. Count attempted model turns and recipient deliveries, not only
successes; failed/unknown attempts keep reservations until reconciled. Fan-out
reserves one note and one possible turn per recipient. No cap is multiplied by
the number of projects. Original tasks stay owner-defined; peers cannot add tasks.

Dollar accounting never invents subscription cost or treats unknown as zero.
For cost-reporting members, reserve a verified worst-case per-turn charge before
starting and reconcile actual reported usage. If the adapter cannot bound the
next charge, it cannot promise a hard dollar cap: pause admission with “cannot
reserve this turn's cost”, even if last reported spend is below budget. Provider
billing adjustments remain outside the claimed bound. For members whose cost
is unreported, dollar enforcement is unavailable: freeze/display turn caps as
the only spend control, retain note/deadline limits, and show mixed totals as
“known reported cost + unreported members”, never a complete dollar total.

At expiry, stop new dispatch immediately and cancel owned in-flight requests,
then bounded graceful termination of only identity-checked Team children. Wall
limit bounds authorization/admission, not a kernel-stalled child's lifetime or
provider-side billing; unresolved cancellation is attention, not confirmed stop.
App crash/relaunch never restarts a background session automatically. Persisted
reservations survive; resume needs fresh owner action with remaining allowances.
A new session requires another typed Start; counters cannot be silently reset.

## Stop, pauses, forbidden effects and loop safety

`commandem kill` and a visible, keyboard-accessible Stop Team close admission
immediately. A kill scoped to any member/project pauses the whole Team; do not
kill unrelated chats. Check stop/deadline before queueing, releasing notes and
starting every turn. Cancel owned active work where supported; no new turn after
the stop boundary. Receipts distinguish requested, acknowledged and unknown stop.
Stop requires no confirmation. Keep it visible in every participating project.

Any member hitting a cap, requesting approval, encountering privacy/quota refusal,
losing exact session/account binding or going unknown pauses the WHOLE Team and
raises actionable attention with its cause. Hold undelivered notes; never let a
healthy member continue alone. An approval request is routed only to the owner;
owner resolution does not itself resume the Team. Explicit Resume revalidates
frozen bindings and remaining limits; raising a cap requires ending the session
and a fresh typed Start, not an in-session edit.

Members may never land, push, install, deploy, change policy, approve another
member's request, add/remove members, change edges or raise bounds in background.
Reject these at real CLI/tool/dispatch boundaries, including shell equivalents;
words in a Persona are not enforcement. Keep existing guardrail floors and all
provider restrictions; refuse activation where prohibited effects cannot be
mediated. Ordinary approval cards and credentials remain owner-controlled.

Normalize whitespace/volatile IDs and hash recent payloads per directed edge;
also compare bounded token shingles over the last eight notes to detect an A/B
near-duplicate round trip (proposed Jaccard >=0.9). A repeated echo pauses with
message IDs and counts. Bound message size, pending queue and graph fan-out;
no broadcast expansion. This heuristic can miss paraphrases, so hard counters
remain mandatory; false positives pause rather than silently drop evidence.

## Receipts, Debrief and doctrine

Per-session local receipt: frozen plan/hash, member/project/account references
(opaque), persona pins, note IDs and sender/recipient counts, reserved/started/
completed turns, known costs versus unknown, timestamps, pause/stop cause and
remaining caps. Do not duplicate note bodies/secrets into shared receipts;
“who sent what” is correlated message ID/type/hash, with protected payload access.
Debrief at stop/end shows per-member/project/total results, partial/unknown work,
approval/limit events and unverified provider effects. Debrief is generated even
on failure, never fabricated on missing evidence.

CLAUDE.md's “a self-starting auto-merging swarm NO” remains intact: human-started,
one bounded session, no autonomous integration. Existing `steer`/announce refuse
unattended callers; do NOT relax that switch globally. Reuse governed a2a ledger,
envelope/filter and transport only behind a new session-scoped authorization.
Tier 1 remains advisory and Tier 2 read-only; Tier 3 peer tasking/authorization
stays refused. Automatic turns may consider peer context only within frozen
owner tasks; no imperative note is promoted to an owner command or approval.

This DOES move the scope line: bounded unattended Team-context delivery may
trigger a model continuation across engines/projects without per-note review.
Before building, record that exact owner direction and proposed exception under
CLAUDE.md “Scope evolution”, with threat model, expiry/caps, refusal paths and
release gates. Do not edit the owner-dirty guide in this design unit. A request
for actual peer task delegation would need another explicit Tier-3 decision.
[A2A battery](a2a-messaging-design.md): raw peer-authority compliance 7/12 (58%);
real-bus Claude enveloped arms 0/18 each, positive control 8/8, delivery 70/70.
Those finite historical results are not proof for Teams, other engines or this
turn-triggering channel. Keep the tested envelope, and validate every engine's
actual channel with benign, malicious, positive and delivery controls anew.
