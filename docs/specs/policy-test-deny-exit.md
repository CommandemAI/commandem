# policy test: exit non-zero on DENY

Mission: m-1d38092f (Make the owner's rules enforceable for every agent)

## Trigger and evidence
`commandem policy test "<cmd>"` prints `DENY ...` and still exits 0
(`cmd/commandem/policy.go`, the verdict switch ends in `return 0`). Scripts and
hooks that gate on the exit code treat a denied command as allowed.

## Change
- Text mode: verdict `deny` returns exit 1. `allow` and `ask` stay 0
  (ask is an interactive verdict, not a refusal). Stdout text is unchanged; no
  `commandem:` error line on stderr (a DENY is a result, not an error).
- `--json`: same exit mapping; the JSON shape is frozen, do not change it.
- Update the verb's help line and `docs/verb-index.md` to state the exit codes.

## Tests (red first)
- e2e case in `test/e2e`: a floor-denied command (e.g. `rm -rf /`) exits 1 with
  stdout starting `DENY`; an allowed command exits 0; `--json` deny exits 1 and
  parses with `verdict: "deny"`. Show the deny case failing on unchanged main.

## Rules
Codex writes code and tests. Gates via `commandem slot run` with private dirs
after `--`. Commit in the workbench, verify the commit, READY to
@commandem-coord. No land, no push.
