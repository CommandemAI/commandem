# Spec: count refusals and bounces (2026-12-01)
Squadron: sq-0b11c6d5. Mission: m-e1c2f028.
## Trigger
Git shim refusals, hook-bypass refusals and build-slot refusals are visible only in chat text, so they cannot be counted; coordinator bounces of READY branches are chat-only too.
## Change
1. One append-only, content-free JSONL log (store.AppendLine, schema_version field, additive-only) under the support dir, e.g. `refusals.jsonl`, rows: ts, source (git_shim|hook_bypass|build_slot), rule id, executable basename, project, lane/session if known. NO argv beyond the executable basename (earlier redaction rule). Writers: the git shim refusal path, internal/policy/hookbypass.go refusal, the build-slot refusal path. Logging failure never changes the refusal outcome.
2. Bounces: record coordinator bounces of READY branches structurally: `commandem announce --kind bounce` (or a bounce field on the announce record) with branch, reason class, and the receiving lane. Additive to announce JSON; existing --json shapes frozen. Add an e2e case.
3. A reader to count them (e.g. `commandem refusals --json` or extend an existing verb if one fits; check docs/verb-index.md first). New verb = e2e case + verb-index line.
## Tests
Red-first per writer (row appears, contains no args, write failure does not alter exit). Tests use private HOME/COMMANDEM_HOME, never the real support dir.
## Out of scope
Reserved files (cmd/commandem/agentq.go, runner.go, autopilot.go, orchestrate.go, internal/agents/*). If the shim refusal lives in one, stop and ask @commandem-coord.
