# Matrix training-corpus validation

## Question

Does existing local data satisfy the approved corpus contract for training a
Matrix link scorer? Labels must stay operator judgments; features or a model
cannot fill in missing ones.

## Design

An offline, content-free sample reads only the saved Matrix index and feedback
ledger: no CLI graph refresh, provider process, network, training or feedback
writes. Criteria were frozen before the controls and the actual sample, and the
controls must produce NO-GO from a row count alone. The design note is kept
in the maintainer's private notes, not in this tree.

## Files

- `scripts/studies/matrix_corpus_sample.py` and its test (the validator)
- `scripts/studies/matrix-weak-sample/` (offline weak-label extraction, Go)
- `scripts/studies/comparative_corpus_gate.py` and its test (structural admission)

## Regenerate

```
python3 -m unittest scripts/studies/test_matrix_corpus_sample.py scripts/studies/test_comparative_corpus_gate.py
```

The actual sample is not re-runnable from shipped data: it reads the owner's
private index.

## Results as recorded

Bounded offline sample complete (2026-10-09): NO-GO for training and full
collection. The one actual invocation exited 1 as specified for a scientific
NO-GO.

## Limitations

Candidate pairs are not human judgments; structural eligibility never
authorizes training or a full study. The validation write-up and matrix design
docs are not shipped yet (a prose review for private project names is pending).

## Provenance and license

Original; metadata only; no third-party dataset.
