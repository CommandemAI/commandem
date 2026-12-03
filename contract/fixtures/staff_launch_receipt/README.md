Shared fixture for the staff launch receipt (DRAFT contract, schema 1).

- `intent.json`: the launch intent the Go verb writes at
  `<support>/orchestration/staff/launch-intents/<intent_id>.json` (0600, schema 1; expires when now >= expires_at).
- `valid.json`: the exact bytes the Mac writes for the row in `ledger_row.json`.
- `ledger_row.json`: the chat_processes.json row the receipt was written for.
- `mismatch_pid.json`, `mismatch_birth.json`: receipts a Go reader must refuse
  against `ledger_row.json` (pid or process_birth differs from the row).

Path in production: `<support>/orchestration/staff/launch-receipts/<intent_id>.json`,
file 0600, directory 0700, atomic rename. The receipt copies `role` and
`authorizing_lane_key` from the intent; it never confers authority, Go compares
them to the trusted intent.
