# Done-receipt classifier: unwrap wrapped test commands (task 1273.16)

## Trigger and evidence
False Lookout "no test receipt" flags on branch
`agent/codex-xctwaiter-hang-name` (911b6023a). Its slot records ran tests as
`bash -c env ... swift test ...` and `xcrun --toolchain XcodeDefault swift test`,
which `parseCommand` in `internal/donereceipt/donereceipt.go` does not see as
tests.

## Mechanism
`parseCommand` tokenizes the outer command only; `bash`/`sh` `-c` payloads and
the `xcrun` launcher are opaque to it, and `env` prefix handling is partial.

## Change
In `parseCommand` (or a small pre-pass it calls):
- `bash -c`, `sh -c`, `zsh -c` (with `-e`, `-ec`, `-lc` style flag clusters):
  parse the single payload argument as a command, including `&&`/`;` chains.
- `env [-i] [VAR=val ...] cmd ...` and bare `VAR=val cmd` prefixes: skip to cmd.
- `xcrun [--toolchain X | -toolchain X | --sdk X | -sdk X ...] swift test`:
  treat as `swift test`.
- Bound recursion (depth 3) so a pathological record cannot loop.
No change to the ledger format or any `--json` shape.

## Tests (red first)
Table cases in `internal/donereceipt/donereceipt_test.go`, each seen failing on
unchanged main: the two literal records from 911b6023a; `sh -c 'go test ./internal/x'`;
`env A=1 B=2 go test ./...`; `bash -ec "cd menubar && swift test --filter X"`;
plus negatives that must stay non-test (`bash -c 'echo swift test'`,
`xcrun swift build`).

## Rules
Codex writes code and tests. Gates via `commandem slot run` with private dirs
after `--`. Commit in the workbench, verify the commit, READY to
@commandem-coord. No land, no push.
