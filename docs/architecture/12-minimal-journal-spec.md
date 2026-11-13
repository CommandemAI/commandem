# 12. Build spec 12: the minimal journal (stage 2b)

Repo `/Users/scarcrux/Code/Commandem`, main `f30ffea7f`, read 2026-11-12 ~19:30. The repo was not edited.
Grades: PROVEN = line read or command run today. INFERRED = follows from a proven line. DESIGN = unbuilt.
`I/` = internal/, `C/` = cmd/commandem/, `S/` = the support dir.

Scope is exactly what 04-red-team narrowed it to: fail-closed locked append, sealed monthly segments, test and
incognito guards, a verify verb. NO per-line hash chain, NO `seq`, NO `run.*` events, NO sync, NO SQLite, NO
cache files, NO machine id. First facts: verification records, and owner seen/dismiss of failed runs. Mission
comments wait for the roadmap split.

## 0. Facts that change the brief (read first)

| # | Fact | Evidence | Grade |
|---|---|---|---|
| JF1 | The fail-open lock the red team cited is `I/agents/filelock_unix.go:24-38` (`withFileLock`: on open or flock error it runs `fn()` unlocked and returns nil). It is NOT `I/filelock/filelock_unix.go`, which is 19 lines and returns the error correctly. | both files read | PROVEN |
| JF2 | `I/agents/filelock_unix.go` is in the reserved set (`internal/agents/*`). This lane cannot fix it and does not need to. | brief | PROVEN |
| JF3 | `store.WithLock` fails open the same way, with a log line (`store.go:98-111`). `store.AppendLineCapped` uses it. 65 call sites use one of the two fail-open forms. | grep count | PROVEN |
| JF4 | A fail-closed lock already exists: `store.Lock` returns the error (`store.go:80-96`). But it blocks without limit, and `kill` must never block. `store.TryLock` reports a lock ERROR as "held" (`store.go:65-68`: `err != nil \|\| !ok` both return `false, nil`). Neither is usable as is. | lines read | PROVEN |
| JF5 | `store.AppendLine` does not fsync and its own comment says it is not safe for concurrent appenders (`store.go:244-249`). | lines read | PROVEN |
| JF6 | `support.GuardTestWrite` exists and refuses writes under the real support dir from a `go test` binary (`testguard.go:234-247`). It does nothing for a real `commandem` binary spawned by a Swift test or a harness: `testing.Testing()` is false there. | lines read | PROVEN |
| JF7 | The inbox drops a failed run after 48 hours (`C/inbox.go:708-711`, cutoff from `rules.KilledAttentionMaxAge`). The live store holds 11 failed runs today, all older than 48 hours. If "stays until opened or dismissed" shipped with no cut-over rule, 11 old rows would appear at once. | python read of `S/agents.json` today | PROVEN |
| JF8 | The inbox lists the live run store only (`store.ListRuns()`, `inbox.go:664`). Terminal runs past 200 move to the archive (`agents/runs.go:700`). So "stays until opened" silently ends at eviction. 19 runs live today, so this is far off, but it is a real limit. | lines read | PROVEN |
| JF9 | `InboxItem` is `contract.InboxItem` with a generated schema (`C/inbox.go:107-114`). Adding a field means regenerating client types for web, Kotlin and Swift. | lines read | PROVEN |
| JF10 | A new top-level verb needs four shared edits: `subcommands()` and `verbGroupID` in `C/cobracmd.go`, one line in `CLAUDE.md` (`TestEveryVerbDocumented`), and a golden help file (`TestEveryVerbHelpRenders`, `TestTopLevelVerbsAreGrouped`). | tests read | PROVEN |
| JF11 | Incognito is signalled by environment: `COMMANDEM_CHAT_INCOGNITO=1`, or `COMMANDEM_PRIVACY_MODE` = `incognito` or `strict` (`C/chat_checks.go:20`). | line read | PROVEN |
| JF12 | No journal, no `journal` verb and no `I/journal` package exist. `I/interactionevents` has an unexported type named `journal`; `I/matrixrefreshjournal` is unrelated. | ls, grep | PROVEN |

Consequence of JF1 to JF4: the fix is a small fail-closed, time-bounded lock inside the new package, built on
`I/filelock`. The agents lock stays as it is until the links lane frees those files; this spec records the
finding for them (section 9) and does not touch it.

## 1. What goes in at first

| Family | Types | Written by | When |
|---|---|---|---|
| journal (housekeeping) | `journal.segment_opened`, `journal.torn_tail` | the append path itself | JN1 |
| check | `check.run_completed` (payload = the verifier Record without output excerpts) | Commandem, through spec 11 slice VR6 | JN3 defines the reader; VR6 writes |
| owner | `owner.seen`, `owner.dismissed` on a run | the `journal mark` verb | JN4 |

Reserved names. `Append` REFUSES them until their stage ships: `owner.accepted`, `check.accepted`,
`mission.comment`. Everything else is an unknown type and is refused. Readers skip unknown types and count them.

Not in, and not to be added by this lane: `run.*`, `mission.*`, `budget.*`, `crew.*`, `experiment.*`,
`signal.*`, `verdict.*`, `judge.*`, `import.*`.

## 2. Record format (envelope v1)

One JSON object per line, UTF-8, `\n` ended, at most 64 KiB including the newline. Content-free: ids, hashes,
outcome words and short reasons. No prompt, diff, output or session id.

```json
{"v":1,"id":"e-9f3c2a1b7d4e5f60","ts":"2026-11-12T19:31:04.123456Z","type":"owner.dismissed",
 "origin":{"binary":"v1.1.0-5867-g91b0edc1c","pid":4411,"test":false},
 "subject":{"project":"Commandem","run":"1762975864-ab12cd34ef56","mission":"","check":"","verification":""},
 "actor":{"kind":"unknown","basis":"none","proof":null},
 "idem":"owner.dismissed:1762975864-ab12cd34ef56",
 "payload":{"reason":"superseded by a retry"}}
```

- `id`: `e-` + 16 hex from `crypto/rand`. No ULID. Order is file order: (segment name, byte offset).
- No `seq`, no `prev`, no `origin.machine`.
- `subject`: project NAME (no `p-` id exists; 04 finding 6 is unresolved, so do not invent one), plus whichever
  of run / mission ref / check `id@revision` / verification id apply. There is deliberately no session field.
- `actor.kind`: `commandem` | `agent` | `owner` | `unknown`. **This lane never writes `owner`.** A `journal mark`
  call with no agent marker is `unknown` with basis `none`. Absence of a marker is not proof of the owner.
- `idem`: natural key. Readers keep the FIRST event per key and count the rest as duplicates.

### Decision 4 as a field, now

`actor.proof` is the place the later proof goes. Shape, reserved now:
`{"method":"app_launch_secret|touchid","key_id":"...","sig":"..."}` or `null`.

Rules this lane builds:
1. Writers can only write `proof: null`. `Append` rejects any event with a non-null proof (`ErrProofNotSupported`).
   There is no `--proof` flag anywhere.
2. Readers expose `Confirmed(e Event) bool`. In this build it returns false for EVERY event, including a line
   someone hand-edited to say `"method":"touchid"`. A proof counts only when a later stage adds a verifier for
   its `sig`. A test pins this.
3. Every projection that shows an owner act carries a `confirmed` boolean and a ready label. With
   `confirmed = false` the label ends in "(not confirmed)". When `owner.accepted` is unlocked later it reads
   "accepted (not confirmed)" until the proof stage; "accepted by you" requires `confirmed = true`.

## 3. File layout

```
S/journal/
  journal.lck            lock sentinel. Empty, permanent, never removed.
  2026-11.jsonl          the open segment (UTC month), mode 0600
  2026-10.jsonl          a sealed segment, mode 0400
  2026-10.seal.json      {"segment","bytes","lines","invalid_lines","sha256","sealed_at","sealed_by"}
```

- The first line of every segment is `journal.segment_opened`, payload
  `{"prev":{"segment":"2026-10","sha256":"...","bytes":N}}` or `{"prev":null}` for the first ever.
  That is the only link between segments. A study or a report cites a SEALED segment by name and sha256.
- Sealing happens inside the lock, on the first append of a new month: for each older segment with no seal
  file, hash it, write the seal with `store.WriteAtomic`, chmod the segment 0400. A crash between the seal and
  the new header is repaired by the next append (a segment with a seal file is sealed; a missing header is
  written).
- Clock set backwards: append to the newest unsealed segment. Never create a segment older than an existing
  one. If the newest segment is sealed and the clock is behind it, `Append` fails (`ErrClockBehindSeal`).
- Not synced. `support.StateSyncEntries()` must not gain `journal` (a test pins it).
- `backup` walks the whole support dir today, so the journal is included with no change. What a restore of an
  older journal means is undefined and stated as such (section 8).

## 4. Append, exactly

`Append` and `AppendBatch` do this, in this order. Any error means nothing was written and the caller gets the
error. There is no "proceed unlocked" branch.

1. Validate: known type, not reserved, proof null, required subject fields for the type, encoded size <= 64 KiB.
2. Incognito guard: if JF11's environment is set, return `ErrSuppressedIncognito`. Do not create the directory.
3. Test guard: `support.GuardTestWrite(segmentPath)`. Then the harness guard: if the support dir is the default
   one (no `COMMANDEM_HOME`/`POLARIS_HOME` override) and any of `XCTestConfigurationFilePath`,
   `COMMANDEM_SOAK`, `COMMANDEM_LIVE_SNAPSHOT`, `COMMANDEM_SNAPSHOT`, `POLARIS_SNAPSHOT` is set, return
   `ErrTestOrigin`. Stamp `origin.test = true` whenever `testing.Testing()` or one of those variables is set.
4. Lock: open `journal.lck` (0600). Open error -> `ErrLockUnavailable`. Then `filelock.TryLock` in a loop with
   jittered 5 to 25 ms sleeps until the budget ends (default 5 s, `COMMANDEM_JOURNAL_LOCK_BUDGET`). A TryLock
   ERROR -> `ErrLockUnavailable` at once. Budget spent -> `ErrLockBusy` naming attempts and elapsed time.
5. Under the lock: seal older segments if due; open the segment `O_APPEND|O_CREATE|O_WRONLY`; stat; if the last
   byte is not `\n`, the tail is torn: the bytes to write become `"\n"` + a `journal.torn_tail` event
   (`{"offset":N,"bytes":M}`) + the records. If the segment is new, the header line goes first.
6. ONE `write` call for all the bytes. A short write or error: truncate back to the stat size, return the error.
7. `f.Sync()`. An error is returned; the bytes may be on disk (said in the error text).
8. Unlock, close. Return `[]Ref{segment, offset}`.

A batch is one write and one sync. Opening a list of N failed runs must be one batch, not N appends.

Callers and failure: `journal mark` exits non-zero and prints the cause. `commandem kill` never calls the
journal. No verb outside this lane's files calls `Append` this week except spec 11's sink (VR6), which reports a
sink failure and carries on.

## 5. Read side and the projection API

Readers take no lock. They read whole lines only, skip a final line with no newline, skip and count lines that
do not parse, keep lines with `v` greater than 1 as raw and flagged, and never rewrite a file. A missing
`S/journal` is an empty journal, not an error.

```go
package journal // internal/journal

type Journal struct{ Dir string }
func Default() *Journal // support.Path("journal")

type Subject struct{ Project, Run, Mission, Check, Verification string }
type Proof struct{ Method, KeyID, Sig string }
type Actor struct{ Kind, Basis string; Proof *Proof }
type Event struct {
    V int; ID string; TS time.Time; Type string; Origin Origin
    Subject Subject; Actor Actor; Idem string; Payload json.RawMessage
}
type Ref struct{ Segment string; Offset int64 }
type Cursor = Ref

func (j *Journal) Append(ctx context.Context, e Event) (Ref, error)
func (j *Journal) AppendBatch(ctx context.Context, es []Event) ([]Ref, error)
func (j *Journal) Scan(from Cursor, fn func(Ref, Event) bool) (Cursor, ScanStats, error)
func (j *Journal) Verify() Report
func Confirmed(e Event) bool // always false in this build

type ScanStats struct{ Segments, Events, Invalid, TornExplained, UnknownType, Newer, Duplicates int
                       Sources []SourceStatus } // one per segment: name, ok, error
// projections: pure in-memory folds over Scan. No cache file, no index.
type RunMark struct{ RunID string; SeenAt, DismissedAt *time.Time; Reason string; Confirmed bool; Label string }
func (j *Journal) RunMarks() (marks map[string]RunMark, birth time.Time, st ScanStats, err error)
type VerificationRef struct{ Ref Ref; ID, RunID, MissionRef, Outcome, Reason string; At time.Time; Payload json.RawMessage }
func (j *Journal) VerificationsForRun(runID string) ([]VerificationRef, ScanStats, error)
func (j *Journal) VerificationsForMission(ref string) ([]VerificationRef, ScanStats, error)
```
`birth` is the timestamp of the first header ever written: the cut-over time used in section 6.

What a CLI or Swift reader calls. A shell never opens a journal file.
- `commandem journal show [--type T] [--run ID] [--mission REF] [--since 24h] [-n N] --json`
  -> `{"journal":{"schema":1,"events":[...],"cursor":{...},"sources":[...],"stats":{...}}}`. Exit 0 when it ran,
  even with a bad segment; the bad segment is named in `sources` (the board bug is the template, 03 section 4).
- `commandem journal marks --json` -> `{"marks":{"birth":"...","runs":[{run_id, seen_at, dismissed_at, reason,
  confirmed, label}],"sources":[...]}}`.
- `commandem journal mark --run <id> --seen | --dismiss [--reason "..."] [--json]`. Several `--run` allowed;
  one batch. Refused (exit 1, nothing written) when `COMMANDEM_AGENT_RUN=1` or `COMMANDEM_PLUGIN=1`, checked
  inside the verb. A run id that is not in the live store or the archive is refused. `--dismiss` requires nothing
  else; `--reason` is optional, 200 characters, redacted through `I/secrets`.
- `commandem journal verify [--json]` -> `{"journal_verify":{...}}`, section 7.
- The app's contract: call `journal mark --seen` when the owner opens a failed run's Debrief, `--dismiss` on the
  dismiss action. No Swift work is in this spec.

## 6. The owner-facing rule: a failed run stays until opened or dismissed

Owner decision, as given. Implemented in `C/inbox_marks.go` (new) and called from the `agents.Failed` case in
`inboxRunsErr` (`C/inbox.go:708-711`, the only edit to that file). `InboxItem` is not changed (JF9).

| Failed run | Mark | Shown |
|---|---|---|
| ended before `birth` (before the journal existed) | any | old rule: 48 hours, then gone (JF7: avoids 11 old rows appearing at once) |
| ended after `birth` | none | stays, at any age |
| ended after `birth` | seen or dismissed, `confirmed = false` | folded into ONE row per project: "3 failed runs seen or dismissed (not confirmed)". The fold ages out on the old 48-hour rule |
| ended after `birth` | `confirmed = true` | gone at once (cannot happen until the proof stage) |

Why the third row is built this way: 04 finding 4 showed that one `owner.dismissed` event, which any agent with
a shell can produce, would hide a failure for good, which is WORSE than today. With this table an unconfirmed
mark can never remove a failure sooner than today's 48 hours. It can only stop it staying longer.

Also: an explicit `--since` keeps its meaning. `Notify` and `Episode` are untouched, so a row that stays does
not notify again. Remote Outpost runs keep the 48-hour rule. A journal read error means "no marks": rows stay.
Limit, stated on purpose: JF8. A run evicted from the live store leaves the inbox. Not fixed here.

## 7. `journal verify`

Read-only. Checks, each a named finding with a count:
1. `seal_mismatch`: a sealed segment's bytes or sha256 differ from its seal. SEVERE.
2. `link_mismatch`: a segment header's `prev` does not match the previous seal. SEVERE.
3. `invalid_unexplained`: a line that does not parse and is not covered by a following `journal.torn_tail`. SEVERE.
4. `test_origin`: an event with `origin.test = true` in the default support dir. SEVERE.
5. `proof_present`: an event with a non-null proof (nothing in this build can write one). SEVERE.
6. `torn_explained`, `duplicates`, `unknown_type`, `newer_version`, `unsealed_past_month`: reported, not severe.
7. `writable`: the directory and lock file can be opened for write (no write is made; a missing directory
   reads "never written", not an error).
Exit 0 with no severe finding, 1 otherwise. This is the instrument for "is the record intact"; it is not a
tamper proof. A same-user process can rewrite a segment and its seal together. Say that in the help text.

## 8. Retention

- Never pruned automatically. Sealed segments are never rewritten.
- Size: an owner mark is about 350 bytes; a verification record a few KiB. Volume is unmeasured; at 5,000
  events a day a month is under 100 MB. Not a concern this year.
- Evidence files under `S/verify/` belong to spec 11 and are not pruned this week.
- Excision (removing lines, for example after a leak): a defined manual procedure in `docs/journal.md`, NOT a
  verb this week: stop writers, copy the segment without the lines, replace it, re-seal, and append a
  `journal.excised` note. That type stays reserved until someone needs it.
- Restore from backup: undefined. `docs/journal.md` says so in one sentence.

## 9. Slices

Each lands alone from a workbench. Red-first means: write the test, see it fail for the stated reason, then
implement. Where seeing it fail would be dangerous, the spec says how to do it safely.

### JN1. Envelope, guards, fail-closed append, torn tails

New files: `I/journal/doc.go`, `event.go`, `append.go`, `lock.go`, `guards.go`, `fsops.go` (an unexported struct
of the file operations, so tests can swap it), `export_test.go`, `append_test.go`, `guards_test.go`,
`lock_test.go`, `helper_test.go` (`TestMain` that re-executes the test binary as a writer child).

| Test | Proves | How red is shown |
|---|---|---|
| `TestAppendRefusesUnknownAndReservedTypes` | closed type list | before validation exists |
| `TestAppendRejectsAnyProof` | decision 4 rule 1 | before validation exists |
| `TestLockOpenFailureWritesNothing` | fail closed: lock file unopenable (directory in its place) -> error, segment bytes identical | against a first draft that calls `store.WithLock`; it writes |
| `TestLockErrorIsNotTreatedAsHeld` | a TryLock error returns `ErrLockUnavailable` at once, not after the budget | swap the lock op for one that errors |
| `TestLockBusyTimesOutAndWritesNothing` | holder in another process past the budget -> `ErrLockBusy`, no bytes, returns within budget + 1 s | child holds the lock |
| `TestNoFailOpenLockInPackage` | source scan: no non-test file in `I/journal` names `store.WithLock`, `AppendLineCapped` or `AppendLine` | add the call, see it fail, remove it |
| `TestIncognitoWritesNothing` | JF11 env -> `ErrSuppressedIncognito`, directory not created | before the guard exists |
| `TestTestGuardRefusesRealSupportDir` | the guard runs before any file operation | **SAFE RED ONLY**: the test swaps `fsops` for one that calls `t.Fatal` on any use, then points the journal at the real support path. A missing guard fails the test without touching disk. Never show this red by removing the guard and running for real |
| `TestHarnessEnvRefusedOnDefaultDir` | `ErrTestOrigin`; allowed with `COMMANDEM_HOME` set to a temp dir, and then `origin.test = true` | before the guard exists |
| `TestCrashMidAppend` | **crash test.** Child appends 50 events, printing each id only after `Append` returns; a test seam makes it write the first k bytes of event 51 and `SIGKILL` itself. Parent asserts: all 50 printed ids present; one torn line; the next `Append` succeeds and writes a `journal.torn_tail`; `Scan` returns 51 events; `Verify` reports `torn_explained = 1`, `invalid_unexplained = 0`. Repeated for k = 1, half a line, line minus newline | before torn-tail handling: the next record is glued to the fragment and lost |
| `TestKillNineLosesNoAcknowledgedEvent` | 20 rounds: `SIGKILL` a writing child at a random moment; every id it printed is present | control: a child that prints BEFORE appending must show a missing id in at least one round, or the harness cannot see loss |
| `TestTwoProcessContention` | **contention test.** 2 children, then 8, each 1,000 appends to one directory. Assert: 2,000 (8,000) events, 0 invalid lines, all ids unique, each child's own counter in increasing file order | **control that must fail:** the same children with the test-only no-lock seam and each line split into two writes must produce at least one invalid line. If the control passes, the test proves nothing and the slice is not done |
| `TestOversizeRefused` | 64 KiB limit | before validation |

The no-lock seam and the crash seam live in `export_test.go` and the child branch of `helper_test.go` only.
They must not exist in a non-test file or behind an environment variable in the shipped binary.

### JN2. Segments, sealing, scan, verify (package only)

New files: `segment.go`, `seal.go`, `scan.go`, `verify.go`, and tests.
Red-first: `TestMonthRolloverSealsAndLinks` (injected clock); `TestCrashBetweenSealAndHeader` (seal written,
header missing; next append repairs, verify clean); `TestSealedSegmentIsNeverAppended`;
`TestClockBehindSealFailsClosed`; `TestScanSkipsUnterminatedTail`; `TestScanKeepsNewerVersionRaw` (a `v:2` line
is returned flagged and the file is byte-identical afterwards); `TestVerifyFlagsEditedSealedSegment` (flip one
byte: `seal_mismatch`); `TestVerifyFlagsUnexplainedInvalidLine`; `TestVerifyFlagsTestOriginInDefaultDir`
(with an injected "is default dir" answer); `TestVerifyFlagsForgedProof`; `TestMissingDirIsEmptyNotError`;
`TestJournalNotInSyncAllowlist`.
After JN2 lands, post on the Commandem board that spec 11 slice VR6 may start.

### JN3. Projections

New files: `marks.go`, `verifications.go`, tests.
Red-first: `TestConfirmedIsAlwaysFalse` (including the forged line); `TestRunMarksFirstWinsAndCountsDuplicates`;
`TestRunMarksLabelSaysNotConfirmed`; `TestVerificationsForRunOrderAndOutcome` (fixture payloads in the shape
of spec 11's `Record.JournalPayload`, copied as bytes into `testdata/`; do not import `I/verifier`);
`TestProjectionSurvivesOneBadSegment` (one unreadable segment: data from the others, the bad one in `Sources`).
A benchmark `BenchmarkRunMarks100k` is report-only; no timing gate (the machine is rarely quiet).

### JN4. The verb

New files: `C/journal.go`, `C/journal_test.go`, `C/testdata/golden/help_journal.txt`, `docs/journal.md`.
Shared edits, the ONLY ones this lane makes outside its own files: one `leafCobra` entry and one `verbGroupID`
entry in `C/cobracmd.go`; one verb-index bullet in `CLAUDE.md`.
Red-first: `TestJournalMarkRefusedForUnattendedRun`; `TestJournalMarkRefusedForPlugin`;
`TestJournalMarkWithoutMarkerIsUnknownNotOwner` (asserts `actor.kind == "unknown"`, `proof == null`);
`TestJournalMarkUnknownRunRefused`; `TestJournalMarkBatchIsOneWrite` (3 runs -> one header-plus-3 write,
checked by counting syncs through `fsops`); `TestJournalShowExitsZeroWithBadSegment`;
`TestJournalVerifyExitCodes`; plus the surface tests already in the repo (JF10) which will fail until the
group, help text and doc line exist.

### JN5. The inbox rule

New files: `C/inbox_marks.go`, `C/inbox_marks_test.go`. Edit: the `agents.Failed` case in `C/inbox.go` only.
Red-first: `TestFailedRunAfterBirthStaysPast48h` (red on main: it is dropped today);
`TestFailedRunBeforeBirthKeepsOldRule`; `TestUnconfirmedMarkFoldsAndStillAgesOut` (the fold is visible inside
48 hours and gone after, never sooner than an unmarked run would have gone under the old rule);
`TestUnconfirmedMarkNeverRemovesWithin48h`; `TestStickyRowDoesNotRenotify` (same `Episode`);
`TestJournalReadErrorMeansRowsStay`; `TestExplicitSinceUnchanged`; `TestInboxItemSchemaUnchanged`.
Before landing JN5: run the built binary against a COPY of the real support dir
(`COMMANDEM_HOME=<copy>`) and paste `inbox --json --no-prs` before and after into the commit body. The owner
must not open the app to 11 new rows; the expected difference on today's data is none.

Order: JN1, JN2, JN3, JN4, JN5. JN1 to JN3 touch no shared file.

## 10. File ownership

The journal lane may create or edit ONLY:
- `internal/journal/**` (new)
- `cmd/commandem/journal.go`, `journal_test.go`, `inbox_marks.go`, `inbox_marks_test.go` (new)
- `cmd/commandem/testdata/golden/help_journal.txt`, `docs/journal.md`, `test/e2e/journal_test.go` (new)
- `cmd/commandem/cobracmd.go`: two entries (JN4). `CLAUDE.md`: one bullet (JN4).
  `cmd/commandem/inbox.go`: the `agents.Failed` case (JN5).
- one roadmap entry, from the workbench's own project name

The journal lane must NOT:
- edit `cmd/commandem/agentq.go`, `runner.go`, `autopilot.go`, `orchestrate.go`, or anything in
  `internal/agents/` (so: do not fix `withFileLock`, do not add a `run.*` emit, do not add a receipt field)
- edit `internal/store/**`, `internal/filelock/**`, `internal/support/**`, `internal/contract/**`,
  `contract/**`, `cmd/commandem/plugin.go`, `cmd/commandem/debrief.go`, `internal/debrief/**`,
  `internal/verifier/**`, `internal/operationintegrate/**`, `internal/chatchecks/**`
- import `internal/verifier` (the journal knows payloads as bytes; spec 11 imports the journal, never the reverse)
- add `seq`, `prev`, a per-line hash, a machine id, a `p-` id, a session field, a cache or index file, SQLite,
  a daemon, a subscription, or any entry in the sync allowlist
- write `actor.kind = "owner"`, accept a proof, or add a flag or variable that claims one
- let any decision read the journal as authority. This week it changes exactly one thing: how long a failed
  row is shown, and only ever in the direction of showing it longer
- call `Append` from `kill`, from a read-only verb, or from `debrief`
- touch the menubar or run a Swift build

The three shared edits (cobracmd.go, CLAUDE.md, inbox.go) are the only places another lane can collide.
Known overlap, from the links spec (`10-stage1-links-spec.md`): its slices 0, 4 and 5 edit `C/cobracmd.go`
(flags on existing verbs) and its slice 7 edits the `CLAUDE.md` verb index. Different lines, same files. Its
slice table does not name `C/inbox.go`. So: make each shared edit one small contiguous block, land it alone in
its own commit, rebase immediately before, and post on the board before and after. The links spec also calls
its lanes "A" and "B"; this spec says "the journal lane" and slices JN1 to JN5.

## 11. e2e cases (`test/e2e/journal_test.go`)

Hermetic HOME, minimal env, real binary.
1. `mark --seen` then `marks --json`: one run, `confirmed:false`, label ends "(not confirmed)"; the segment's
   first line is `journal.segment_opened`.
2. `mark` with `COMMANDEM_AGENT_RUN=1`: exit 1; `S/journal` does not exist afterwards. Same for `COMMANDEM_PLUGIN=1`.
3. `mark` with `COMMANDEM_CHAT_INCOGNITO=1`: exit non-zero, nothing created.
4. Two `mark` processes started together on different runs: both exit 0, `verify` clean, two events.
5. Append a half line to the segment by hand, then `mark`: exit 0; `verify --json` shows `torn_explained:1`, exit 0.
6. Flip a byte in a hand-made sealed segment: `verify` exit 1, `seal_mismatch`.
7. Hand-write an event with `"proof":{"method":"touchid"}`: `marks --json` still `confirmed:false`;
   `verify` exit 1, `proof_present`.
8. Seeded store with one failed run ended 72 hours ago and a journal born 96 hours ago: `inbox --json --no-prs`
   lists it. Same with the journal born 24 hours ago: not listed. After `mark --dismiss` on a run ended 2 hours
   ago: one folded row, still present.
9. `journal show --json` with one unreadable segment: exit 0, the segment named in `sources`.
10. Make `journal.lck` a directory: `mark` exits non-zero, the segment is byte-identical.

## 12. What I could not verify

- Nothing here was built or run. Every behaviour in sections 3 to 9 is DESIGN.
- fsync cost per append on this Mac (Go's `Sync` is a full flush on macOS). Unmeasured. The batch call exists
  because of it. If one `mark` takes long enough to feel, that is the first thing to measure, on a quiet machine.
- Power loss. `SIGKILL` leaves the page cache intact, so the crash tests prove "acknowledged means present after
  a process death", not after a power cut. No test here covers that.
- Whether a `commandem` child of the Swift test suite inherits `XCTestConfigurationFilePath`, and whether the
  app passes `COMMANDEM_HOME` to its CLI children under `make soak` / snapshots (I found
  `COMMANDEM_SUPPORT_DIR` read Swift-side only). If neither holds, the harness guard is blind and only
  `verify`'s `test_origin` check, which relies on the same variables, is left. Someone should check with one
  Swift test before JN4 lands.
- flock behaviour on a support dir that lives on a network or iCloud-backed volume.
- Windows: `I/filelock` has a real implementation and chmod 0400 maps to read-only, but none of this was run there.
- The links spec (10) appeared while this was being written. I read its slice table only: it edits
  `C/cobracmd.go` and `CLAUDE.md` (overlap noted in section 10) and does not name `C/inbox.go`. I did not read
  the rest of it.
- Whether the menubar counts failed runs from `inbox --json` only, or also from its own read of `agents.json`
  (02 found Swift files reading stores directly). If it reads its own, JN5 changes the CLI and not the app.
- How the app will call `journal mark`; no Swift was read for this spec.

## 13. Notes for other lanes (not this lane's work)

- Links lane: `agents.withFileLock` runs its closure unlocked on any lock error and returns nil, and `mutate`
  discards even that (`I/agents/filelock_unix.go:24-38`; 04 finding 1). While you hold those files, at least
  return the error to `PutRun` callers.
- Verifier lane: your journal payload must stay under 48 KiB so the envelope fits in 64 KiB. Wait for the JN2
  board post before starting VR6.

## 14. Questions for the owner

1. **A failed run you (or possibly an agent) marked seen or dismissed, with no proof it was you: fold and age
   out, or keep forever?**
   - Recommended: fold into one row per project and let the fold age out on today's 48-hour rule. An
     unconfirmed mark then can never hide a failure sooner than today, and the list still drains.
   - Alternative, the red team's literal wording: the folded row never leaves until the proof stage. Safer
     against a forged mark, but every project you ever dismiss a failure on keeps a permanent row for weeks.
   - Alternative: an unconfirmed mark removes the row at once. Simplest; any agent with a shell can then hide
     its own failure.
2. **Old failures.** 11 failed runs older than 48 hours are in the store today. Recommended: they keep the old
   rule and stay hidden; the new rule applies only to runs that fail after the journal exists. The alternative
   shows all 11 the first time you open the app after the update.


## Batch19 safety addendum: explicit birth and committed publication

This addendum supersedes the original spec's implicit first-append birth,
automatic torn-tail treatment, global first-idempotency winner and unqualified
verification projection. It records the causal mechanism and package contract;
runtime pass counts belong to the unit's actual receipts, not this design text.

The audit found that a deletable first header could reset cut-over, a killed
multi-event write could expose only part of an unacknowledged batch, and unlocked
verification could miss deletion or observe a racing append. Keeping a single
Write plus Sync was insufficient to establish the readable publication boundary.

For support root `S`, the package keeps monthly data in `S/journal/`, ONE immutable
`S/journal.birth.json` and ONE replaceable `S/journal.commit.json`. Both metadata
files are outside the deletable data directory. They are content-free activation
and committed-prefix metadata, not event stores or projection indexes. There is
no per-line hash chain, SQLite, machine/session identity, sync or automatic prune.
The existing `journal.torn_tail` envelope remains readable for compatibility;
public writers cannot manufacture housekeeping facts.

Activation is explicit through the package's `Enable(ctx)`, not an incidental
read or first business event. It freezes original enabled-at time, first-segment
name, header ID/hash and exact first header. The outside checkpoint records an
`initializing` intent BEFORE header IO; retry can complete only a prefix of that
exact header, preserving the original cut-over. After header Sync and a data-
directory entry Sync, activation publishes an `active` checkpoint then the
immutable stamp. Unknown prior bytes refuse unchanged. Missing/lost active data
cannot be recreated or re-dated by Enable. A future owner-facing enable command
must provide administrative confirmation and unattended/plugin/privacy gates;
that CLI is not implemented by this package-only unit.

A missing data tree with either outside metadata file present is incomplete
source and a severe Verify result, not `never_written`. Missing stamp with an
active checkpoint retains the original known birth but refuses writes. Explicit
`RestoreBirth` may restore only the exact original stamp corroborated by the
active checkpoint and intact physical history. Neither it nor Enable resets
birth. Deleting BOTH outside files and ALL data under the same UID remains
indistinguishable from never enabled; the package is not tamper proof.

Business append validates event shape, process guards and trusted subject privacy
before journal IO. Nil, missing, legacy, unknown, private, resolver failure and
cancellation refuse. The default sink emits only fixed operation/reason codes;
a caller may supply the existing content-free refusal sink. Synthetic tests
inject owned Harbor classification. The package does not import agents or trust
an event's own claimed privacy. Its adapter can accept only found explicit
`standard` from a supplied RunPrivacyReader; the producer's standard stamp remains
PROVISIONAL pending its launch-path audit. NO production writer is connected.
The privacy producer branch is not implicitly adopted by this API.

Under the bounded fail-closed lock, append validates the exact committed pointer,
physical prefix hash/line count and inode/mode. One DATA Write plus DATA Sync is
followed by atomic outside checkpoint publication. References are returned only
for the whole published batch. Short-write rollback targets the prior committed
boundary. Data Sync and metadata publisher operations are separate; a publisher
callback count is not proof of each metadata fsync. A process killed after data
Sync can leave complete unpublished lines: readers return only the earlier prefix
plus a named `ErrUnpublishedBatch`; append refuses without changing either source
or checkpoint. A crash after checkpoint publication but before ACK can leave a
whole visible batch with no received ACK. This is atomic publication, not exactly-
once delivery, and does not establish power-loss safety.

Rollover seals only the committed prefix with bytes, SHA256 and line count, then
creates and syncs the linked next header before publishing its pointer. An exact
header-only crash state can finish; an arbitrary empty, unknown or future segment
cannot capture the destination or become manufactured acknowledged history.
Existing seals are never silently recomputed to bless altered history.

`Repair(ctx,dryRun)` is an explicit administrative API, never invoked by Scan,
Verify or ordinary Append. It refuses unattended/plugin/private contexts. It
copies the ENTIRE unpublished suffix or unreferenced orphan into an exclusive
private quarantine artifact with exact range/digest and manifest, syncs that
preservation before truncation/removal, rechecks source identity and reports
partial-application uncertainty. Corrupted committed bytes require manual restore;
repair cannot rehash them into a new baseline. Known initializing intent belongs
to exact Enable retry, not arbitrary repair truncation. A future CLI supplies the
owner confirmation; no repair verb or automatic owner workflow is claimed here.

Public Scan takes the existing lock for a bounded snapshot and releases it before
user callbacks. Verify takes the same lock once and uses internal `scanLocked`,
then checks physical committed records independently of type filtering and
idempotency. Unknown/duplicate/explained records cannot hide proof or test-origin
fields; malformed unrelated metadata cannot mask independent fields. Refused
lock admission is named unavailable/busy, not a finding that data was evaluated
and corrupt. Read errors remain named partial sources; read-only operations
create no journal paths and perform no repair.

The reader does have a bounded PROCESS-MEMORY cache: at most 64 segment entries
and a 64 MiB estimated entry budget, plus at most 64 birth-validation entries.
It keys the source on private path/scope, exact activation/checkpoint fingerprint,
segment inode/mtime/size/mode and committed limits/digest/line count; cache data is
not written to disk. Warm hits still inspect metadata and inventory/link closure.
Cold scans are bounded to 1024 segments, 512 MiB input, 256 MiB per segment and
200,000 / 64 MiB candidate rows. Bound exhaustion is incomplete, not empty/healthy.
These are admission bounds, not latency/RSS results. A process cache does not
solve fresh-CLI-per-poll cost; a COPY of realistic support and the preregistered
cold/warm timing/memory budget are mandatory before JN5 poll integration.

JN3 typed projections must bind `(project, run, ended-at)` before selecting a mark
winner, ignoring marks older than the failure. Typed idempotency is `(type,key)`;
a later genuinely verified proof would outrank an unconfirmed record, but
`Confirmed(Event)` is FALSE for every event in this build. No raw proof field can
create authorization. Verification projections expose `Outcome=recorded`, retain
the untrusted payload claim separately as `RecordedOutcome`, and label it
`recorded (not confirmed)` until evidence corroboration exists; a consumer must
not promote that raw claim to bare verified. No verifier import is introduced.

JN2 provides this package and coherent generic reader; JN3 adds typed projections;
JN4 adds the guarded CLI; JN5 separately integrates Inbox after budget gates.
JN2/JN3 alone change neither production recording nor row retention. The owner
rule for JN5 remains: only failures after explicit activation get the new rule;
unconfirmed marks never clear or age out their folded per-project row, and
incomplete source keeps rows. Exact failure context must precede mark eligibility,
and a fresh failure must retain its first notification and episode. Legacy
pre-birth failures keep the 48-hour rule. Startup legacy-directory migration is
pre-existing behavior of all verbs; journal guards cover journal writes, not a
special alternate global startup path.

SIGKILL fixtures prove bounded process-death behavior and acknowledgment presence
in the OS page cache. Separate seams prove requested Sync calls. Power loss,
network filesystems, Windows ACL behavior, proof authenticity, producer privacy
launch coverage and installed UI behavior are not established by source inspection.

### Measured contention cost and the stress fixture

A local eight-writer diagnostic retained every data and metadata Sync, including
the stress fixture's one-millisecond split-write delay. It completed 737 of 800 requests in 16.6 seconds, with one writer refused at the
unchanged five-second lock budget. Median hold was 19.731 ms, p99 43.715 ms;
the longest successful wait was 4.656 seconds, and the refused wait 5.000 seconds.
Observed throughput was 44.40 appends/second; the sum of holds implies an
approximately 45.32/second serial ceiling under that measured load. Data Sync and
checkpoint publication consumed 82.7 percent of cumulative hold time. This is a
measurement of the original unfair polling implementation, not a passing stress
or a quiet-machine throughput guarantee.

The original 2/8-writer, 1,000-appends-each package run is retained as failed:
133 methods passed, one failed, no skips. Its eight-writer arm exceeded both the
five-second acquisition budget and the 90-second fixture bound. At the measured
cost, 8,000 durable appends cannot fit the fixture bound. The coordinator approved
50 appends per writer in both the two- and eight-writer stress arms, preserving
the budgets, exact counts, uniqueness, per-writer order and no-partial-line checks.
The harmful no-lock arm must witness every writer entering its first Write and
writing its first half before release, then observe complete malformed lines;
an early prefix refusal is not delivery of the harmful control.

The lock fairness repair must separately gate eight real writers on bounded
wait and eventual acquisition. No Sync or publication is removed for speed.
Callers with several events must use one AppendBatch rather than separately
syncing each event. The three existing prefix passes have different positions:
selection validates the old committed pointer before rollover; append rechecks
it after selection/possible rollover; publication computes the new prefix hash
and line count. This unit currently retains all three rather than attributing
the measured sync cost to hashing or silently dropping an integrity check.

### Consumer lookup preflight

`Journal.CheckWriteContext(ctx)` exposes the same complete package context guard
before a CLI consumer looks up subjects. It checks cancellation before and after
the guard and creates no journal paths. This is not business admission: success
does not classify a run, enable recording, authenticate the owner or authorize a
later write. The writer must still repeat its ordinary guards and trusted subject
classification. The future JN4 binding must use this shared check before lookup,
not copy an override-based approximation. Production write bindings remain absent
until producer privacy is explicitly released.
