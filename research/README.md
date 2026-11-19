# Research

Studies run on and around Commandem, with their data, instruments and
limits. Every number in these pages is copied from a write-up or data file
that is in the repository; nothing here is a new result.

Paths are not moved: product code and tests read `docs/data-*`,
`docs/receipt-*` and `scripts/` by path, so each study page below points at the
files where they live.

## Studies

| Study | Question | Status | Regenerate |
|---|---|---|---|
| [receipt-comprehension](receipt-comprehension/README.md) | Does an evidence receipt help people triage a run correctly? | Instrument frozen; no human data; synthetic pipeline check only | `scripts/receipt_study/run_all.sh` |
| [receipt-research](receipt-research/README.md) | Do receipts stay honest under storage, provider and hook faults? | Readiness failed; 177 of 330 cells unrun | `python3 scripts/receipt_research/status_table.py` |
| [impossiblebench](impossiblebench/README.md) | How often do agents falsely claim success on impossible tasks? | Zero-spend validation done; derived data shipped | `python3 scripts/research/ib_tables.py citations` |
| [matrix](matrix/README.md) | Is local data fit to train a Matrix link scorer? | Bounded sample done; NO-GO | `python3 -m unittest scripts/studies/test_matrix_corpus_sample.py` |

Lifecycle and preregistration rules for every study: `docs/experiments.md`.

## Withheld

| What | Why |
|---|---|
| The MIDS capstone program: all of `scripts/capstone/**`, capstone-era `docs/data-*` and their write-ups, the joint documents | teammate consent pending |
| ImpossibleBench write-ups and arm scripts (they mention the capstone) | teammate consent pending |
| SWE-bench matplotlib study | teammate consent pending |
| VAKRA data and results | private dataset rows; license not confirmed |
| Real-repo gate tasks, patches and results | derived from private repositories |
| Raw ImpossibleBench stderr tails (`docs/data-ib-zerospend-part1.jsonl`) | upstream test output; a cleaned derivative ships instead |

## Third-party material

See [NOTICE.md](NOTICE.md).
