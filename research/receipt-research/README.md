# Receipt research: fault coverage

## Question

Do run receipts and every surface that reads them stay honest (no false success,
named gaps instead of silence) under 30 faults: provider errors, lost results,
torn or corrupt records, missing or zero cost, disk and permission failures,
crash gaps, gate faults, clock skew, hook faults and more?

## Design

30 faults across 11 surfaces (debrief, queue, queue-receipts, Overview, Usage,
Run Reports, Inbox, attention, notifications, `op integrate`, exit codes) is a
330-cell index. Each cell is run against a privately built real CLI with fixed
local fake providers; an instrument must first show it can detect a planted
acquittal (a source-overlay mutant) before a result counts. Criteria are written
before each treatment. Unpaid, no real provider.

## Files

- `docs/receipt-research-status.md` (verdicts per criterion)
- `docs/receipt-research-matrix.csv` (the 330-cell index with evidence digests)
- `scripts/receipt_research/` and `scripts/research/` (instruments and their README)
- `internal/agents` `TestReceiptResearch*` tests (guarded; skip unless opted in)

Raw evidence lives in an owner-held study root and is not shipped.

## Regenerate

```
python3 scripts/receipt_research/status_table.py   # status counts from the shipped index
python3 -m unittest scripts/research/test_research_tables.py
```

The full runs need a local build and `COMMANDEM_RECEIPT_RESEARCH=1`; see
`scripts/receipt_research/README.md`.

## Results as recorded (2026-11-09)

Readiness failed; the full study is not complete. Of 330 cells: 33 narrowly
scoped passes, 11 named-gap observations, 18 silent disclosures, 14 failed
criteria, 1 contradictory projection, 2 information-loss observations, 54 raw
payload observations, 20 limited controls and 177 unrun. These categories are
not a success rate. Recorded failures include: an explicit zero cost becoming an
omitted receipt cost; a missing receipt shown as an empty history in Usage; a
stale check outcome contradicting a "verified" reason; a 2099 receipt staying
passed with its age clamped; and a writer failure (ENOSPC or permission refusal)
exiting 0 with no receipt.

## Limitations

- Per-surface verdicts do not generalize to native-provider hook behavior.
- No whole-disk filling, no power-loss or filesystem durability claim.
- 177 coordinates have no qualified control; no universal failsafe claim.

## Provenance and license

Original; fixed fake providers and synthetic fixtures; no third-party data.
