# Journal: current source proposal, not released

The journal is a content-free record of check metadata and unconfirmed run marks.
It is not owner proof or authority to execute anything. No provider, turn, approval,
policy change, install or network operation belongs to this verb.

**Production writes are not enabled in this draft.** The authoritative run-privacy
producer has not been released by its coordinator. Normal `mark`, `enable` and
repair requests return nonzero with an explicit unavailable reason. There is no
environment variable, CLI flag or generic test-mode bypass that enables them.
Positive command tests use a test-only fake dependency; they do not qualify the
producer, an installed app, or real journal persistence.

## Reads

```sh
commandem journal show --json
commandem journal show --type owner.seen --run harbor-run -n 25 --json
commandem journal show --mission 'Harbor Desk@m-00000001' --since 24h --json
commandem journal marks --json
commandem journal verify --json
```

Bare `journal` means `show`. Show retains the newest N matching events in file
order (default 100, maximum 1000); `--run` repeats. Each item has `ref`, `event` and
an optional `newer` flag. Unknown newer envelope fields remain under `event`.
Show/marks return exit zero after a completed partial read, with readable data
plus named `sources`, `stats` and `error`. Partial empty data is not proof of no
record. A severe verify finding returns exit one; parser errors return exit two.

JSON retains the existing named keys `journal`, `marks`, `journal_mark` and
`journal_verify`; proposed explicit administration uses `journal_enable` and
`journal_repair`, each with schema 1. Source errors are never silently empty.
Verification projections say **recorded (not confirmed)** unless separate evidence
corroboration exists; a raw payload's claimed outcome is not a verified verdict.

Reads never create a journal, a birth stamp, checkpoint or quarantine directory.
They never enable, repair, seal, quarantine or rewrite the journal. Ordinary CLI
startup still runs before this handler: existing support migration, incognito
cleanup, logging and preference initialization may occur. There is no special
early dispatcher or alternate main/execute path. The guards cover journal writes,
not those pre-existing global startup effects.

## Explicit administration, after release

The following are proposed entry points, currently unavailable behind the nil
write binding. They must not be advertised as usable persistence today.

```sh
commandem journal enable --yes --json
commandem journal verify --repair --dry-run --json
commandem journal verify --repair --yes --json
commandem journal verify --restore-birth --dry-run --json
commandem journal verify --restore-birth --yes --json
```

Enable creates the immutable birth cut-over explicitly; mark never enables it.
An initializing intent is written outside the journal before the first header;
the header and directory entry are synced before the active checkpoint is
published, and the original birth stamp is then published. Enable cannot reset
an existing/unknown cut-over or recreate a deleted active history as new.

Repair is explicit: preserve unpublished/orphan source bytes and deterministic
manifests privately before changing source. It cannot bless a corrupt committed
prefix by recalculating a digest. Birth restoration recreates only an absent
original stamp from an intact active checkpoint and original header, never a new
timestamp, missing history, malformed stamp or newer metadata shape. `--repair`
and `--restore-birth` are mutually exclusive. Dry-run has no writes; mutation
requires `--yes`. A may-have-applied error remains uncertain and requires inspection.

## Marking, after privacy release

```sh
commandem journal mark --run harbor-run --seen --json
commandem journal mark --run harbor-run --dismiss --reason 'superseded by retry'
commandem journal mark --run harbor-run --run harbor-second --seen --json
```

Exactly one of seen/dismiss is required. Every requested run must resolve from
bounded live/archive headers before a single deduplicated batch is submitted.
The package independently rechecks the run's authoritative privacy on append:
only explicit `standard` admits; missing, legacy, unknown or unrecognized values
refuse, and incognito/strict refuse. The current process's standard environment
does not establish the SUBJECT run's privacy. One private subject refuses the
whole batch before any writer is constructed. All subjects must have existing
project mappings; reason is at most 200 characters and always redacted.

Unattended runs and plugins refuse. Private process modes refuse. Harness writes
to real/default/native/startup support roots refuse even with an explicit override
pointing there. The required side-effect-free consumer guard runs before run
lookup; the package's own complete guard then runs again before writes. A missing
consumer guard is an incomplete binding and refuses.

Actor remains unknown, basis none, proof null and label ends `(not confirmed)`.
Missing markers are not owner proof. There is no proof flag. A forged proof stays
unconfirmed and makes verify severe. No journal write is made by kill, debrief,
show, marks or ordinary verify. Nothing clears a failed row here; JN5 is separate.
The owner selected indefinite folded post-cut-over rows waiting for confirmed
acknowledgment, not the original spec's unconfirmed 48-hour expiry.

## Storage and integrity limits

Files are `<support>/journal.birth.json` (immutable) and `journal.commit.json`
(initializing/active checkpoint), plus private `<support>/journal/` with permanent
lock sentinel, monthly JSONL segments and seals. Missing all state means disabled.
Known external metadata plus missing journal data is a source error and severe,
never `never_written`. Missing stamp plus active checkpoint preserves the original
cut-over but needs explicit restoration. Same-user deletion of all metadata AND
data is outside detection; this is not tamper proof.

A committed checkpoint publishes a whole batch, not partial bytes. Unpublished
tails require explicit repair; readers never silently repair them and ordinary
append refuses. SIGKILL tests show process-death visibility, not power-loss safety.
Data Sync invocation is verified separately by a seam; no SIGKILL test proves Sync.

Readers name malformed committed metadata/payload syntax and missing segment
links while retaining good rows. Logical idempotency is per type/key; confirmed
acts outrank unconfirmed acts when proof verification is later implemented. It
currently always returns false. Verify inspects physical proof/origin fields
independently of explained-invalid or duplicate logical records.

This CLI adds no run events, per-line hash chain, sequence, machine id, service,
socket, sync inclusion or SQLite. The original in-memory reader failed its growth
performance gate. A separately authorized derived disk projection is being prepared;
it is a cache, never a fact source, and JN5 stays held until its fresh-process
present-cache and rebuild paths meet the unchanged measured gates.
Backup restoration and manual excision need separately reviewed procedures; this
CLI does not offer arbitrary content removal or rewrite seals to make edits pass.
