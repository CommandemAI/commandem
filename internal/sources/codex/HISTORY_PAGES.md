# Source-current Codex pages

`ReadHistoryPageAt(home, workingDir, session, request)` is additive. Existing
`ReadHistoryAt` callers retain their120-row tail, text limits and grouping.
No transcript copy, provider request, cache, index or model context is involved.

An empty request representation probes at most64KiB of complete tail records,
preferring modern response messages over event mirrors. Observed event-only
tails choose legacy mode; no eligible complete record selects a disclosed
unverified modern default. This bounded discovery cannot classify unseen bytes.
The selected mode stays in the cursor. Modern mode discloses excluded event
representations; legacy mode encountering modern messages refuses rather than
silently changing mode. Thus mixed modern/legacy history has an explicit coverage
limit; no universal duplicate-representation inference is claimed.

Pages contain chronological source records. Each stable source ID binds the
resolved session/file incarnation, byte offset and part ordinal; revisions hash
the raw record separately. Repeated identical text at distinct offsets remains
distinct. Adoption keyed by source ID is a no-op for the same revision and an
upsert for a newly observed revision.

The cursor is versioned bookkeeping, not authorization. Each request independently
resolves exact project/session/Profile metadata, then verifies the opened file.
Identity, witnessed size, LF-complete exclusive boundary and a256-byte witness
allow ordinary suffix appends, while observed shrink, replacement or changed
boundary refuses with `HistoryPageError.Code == "refresh_required"`. Existing
UI rows should remain in place on refusal. A same-size edit outside the witness,
or an undetectable truncate-and-regrow, is not universally detected. This API
observes current bytes and promises no immutable snapshot.

The defaults are40 rows and1MiB source bytes, clamped to120 rows and8MiB source
bytes. The page decodes at most4096 records. Discovery counts toward source bytes;
metadata (at most1MiB) and bounded witness reads have separate actual-byte
counters. Exact-session discovery elapsed time is separate and includes the
existing recursive metadata-verifying directory lookup; its candidate count and
aggregate IO are uncapped. Each matching filename can cause a metadata read of
up to1MiB. Those file reads are not included in page source bytes, and the
accounting explicitly reports `lookup_unbounded=true`. This bounds the selected
file's page scan, not the total directory-resolution workload. The lookup is not
replaced with a new cache.

`has_more` means earlier source bytes remain, even if they hold only metadata.
Only `next_cursor` permits automatic forward progress in a backward traversal.
A page may have zero display rows and a strictly earlier complete-record cursor.
`scan_budget_exhausted` returns an earlier complete-record cursor only if at
least one whole record was consumed; a blocked record returns no cursor and
must not be retried automatically.
`record_budget_exhausted` can return an earlier complete cursor. Oversized
records are never decoded as fragments. Body previews are8000 runes; title and
correlation metadata are bounded too. `body_truncated` is independent of older
availability and does not advertise a functioning body-continuation endpoint.

## Display wire and version compatibility

Initial Codex replay uses the paged display wire only when the caller supplies
`ChatOpts.PagedHistoryDisplay=true`. Its zero value preserves the shipped
`ReadHistoryAt` message replay: the120-row tail, generated-seed display
projection, text limits and truncation notice. Direct library callers do not
inherit this option from the environment.

The existing `chat` CLI translates only the exact environment value
`COMMANDEM_CHAT_HISTORY_DISPLAY=pages-v1` into that typed option. An absent key,
`1`, an unknown version, changed case or surrounding whitespace stays on legacy
replay. No new CLI flag, preference or permission is involved. This declares
support for a display protocol; it grants no session access, tool approval,
privacy exception or provider authority.

The desktop declares that literal only for a non-ephemeral Codex launch and
removes an inherited value for other providers or ephemeral launches. Its direct
process and a newly created transport host receive the same environment. An
older CLI ignores the unfamiliar environment key; the new desktop remains on
legacy display unless actual typed source metadata and its exact source binding
qualify. Existing transport adoptions are not killed or restarted to change the
wire. A future ordinary launch can negotiate the supported version.

On the paged wire, `kind == "message"` maps to a persisted message retaining
`source_id` and `record_revision`. `thinking`, `tool_call` and `tool_output` map
to independent `history_activity` parts with the same source identities. Initial
replay emits those rows once, followed by row-free `history_page` metadata with
`rows: []`; it does not duplicate the rows in the metadata event. These parts
must not be guessed onto the nearest assistant message or presented as completed
tool steps. Native correlation IDs are source data, not proof that a full
call/output lifecycle is available. Missing or truncated detail stays partial.
Body previews still do not imply a working full-body continuation endpoint.

The desktop source includes one-in-flight reads, source/scope and stale-callback
guards, bounded resident windows and a native storage/reading-anchor boundary.
Source/wire controls and injected-reader controller controls verify their scoped
contracts. They do not establish a fully hosted pane, automatic continuous
near-top preload, actual mouse/trackpad delivery, composited pixels, large-history
performance or shipping. Those claims require separate admitted native/hosted
checks on the same source; a page API or a focused compile alone proves none of
them. No provider call or model-context rewrite is required to browse these
local source records.
