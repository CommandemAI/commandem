# Receipt research instruments

These scripts are engineering-validation instruments, not model experiments or
product fixes. They drive a locally built Commandem binary with temporary HOME
and COMMANDEM_HOME roots. They never need credentials, a real provider, installed
app changes, or a push. The owner-approved external study root holds the design,
preregistrations, raw evidence, invalid pilots, reports, and current STATUS.md.
No study evidence containing real project data belongs in this repository.

- `gate_provenance_audit.py`: read-only registry/gate census and representative
  git field history. `--registry`, `--owner-home`, and `--output` are explicit;
  run with a temporary HOME. Unknown writer identity stays unknown. It does not
  recover or authenticate human review events.
- `failure_audit.py`: real CLI, fake-provider fault sample. Requires `--binary`
  and `--output`; optional `--cases` selects named cases. Every case uses fresh
  roots, logs task delivery, and stores every reader's output.
- `receipt_reader_audit.py`: independent per-reader copies of a healthy case's
  support state. Requires `--binary`, `--baseline` (healthy case JSON), and
  `--output`. A saved `support_snapshot` takes precedence over temporary state.
- `gate_failure_audit.py`: gate preflight control/fault sample. Requires
  `--binary` and `--output`. Its always-true negative control must be rejected
  before the remaining gate fault results count.
- `receipt_tamper_audit.py`: deterministic attacks against an explicit private
  `--snapshot` JSONL copy, using `--binary` and `--output`. Healthy failed and
  passed controls must discriminate on both qualified readers. Replay and GUI
  are not measured by this qualified instrument.

Exit 0 means the instrument's declared acceptance checks passed; exit 1 reports
observed product acceptance/disclosure failures; exit 2 means qualification was
invalid. Do not turn an infrastructure error into a passing behavior result.
Reader classifications are bounded to their named faults and surfaces. The broad
silent-fault count includes missing diagnostics, not only forged pass verdicts.

Before extending or scaling, read the external preregistration, validate delivery
and both controls on a sample, report each criterion, and check fleet quota.
Real provider phases and paid scaling require the owner's separate sample
approval. Do not install, land, push, or repair product code from this lane.
