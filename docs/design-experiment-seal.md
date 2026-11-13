# Experiment seal (design, partly built)

IMPLEMENTATION STATUS (2026-11-12, Mission "Seal experiment studies before any cleanup"). Built in `internal/expseal` and `commandem experiment`:
`--seal <study> [--apply] [--json] [--include-recent] [--ack-missing LIST --reason TEXT] [--seal-anchor DIR]`,
`--seal-verify <id|path> [--json]`, and `--seal-drop`, which is a hard-refusing stub. Verb shape follows the flag-driven `experiment` verb (option A below), not positional sub-actions. Decisions applied from the coordinator: sealed studies live under `<support>/sealed/`; a checkout is dropped only when base..HEAD commits, the worktree diff and untracked files are all captured (otherwise the seal refuses, no partial seal); credential-shaped names are recorded by path and size in `EXCLUDED.jsonl` and never opened or copied; studies touched in the last 48 hours are refused unless `--include-recent`.
NOT built: `drop` (deletion), `--pack`, `--transcript-root`, `--secrets-file`, `--ack-large-untracked`, `verify --all`, `verify --self-test`, dataset hashing, `[[experiment]] seal =` linking, `S/orchestration` stripping. Differences from the text below: `state` also has `unrecognized` (a result whose status is outside the closed set, kept verbatim); `EXCLUDED.jsonl` is a sixth manifest-covered file; `execute.lock` is not probed (only `*.pid` liveness); the base-unreachable `git show` fallback is a refusal instead.

# SEAL-SPEC: sealing old experiment trees before their workspaces are deleted

Status: DESIGN, nothing built. Grounded in INVENTORY.md (2026-11-12). Every claim about existing trees is graded there.
Scope: `S/research-archive` (88 studies, 139.6 GB). `S/orchestration` is not experiments and gets the smaller rule in section 9.

## 0. What the seal must guarantee

1. After a seal, the kept files of a study can be proven unmodified, by anyone, with `shasum -a 256 -c`.
2. The count of experimental units, INCLUDING failed, aborted and never-started ones, is fixed at seal time and any later change shows as a mismatch.
3. Every dropped checkout can be rebuilt from what the seal holds plus a public or local remote, or the seal refuses.
4. Sealing deletes nothing. Deletion is a separate verb, bound to an owner-approved list.
5. Unknown stays unknown. A seal never fills a gap (missing prereg, missing transcript, unknown model id, unknown spend) with a guess.

## 1. Layout of a sealed study

```
S/sealed/<study-id>/
  STUDY.toml          identity and pins (section 2)
  units.jsonl         one row per unit attempt (section 3)
  checkouts.jsonl     one row per dropped checkout (section 4)
  DROPPED.jsonl       one row per dropped path: path, class, bytes, files, reason
  MANIFEST.sha256     "<sha256>  <relpath>" for every file under kept/ plus the five files above
  SEAL.json           written last; NOT in the manifest (section 5)
  kept/               the study's kept files, original relative paths, loose
```

`<study-id>` is the archive directory name (already unique, already cited in docs). Mode 0700 directories, 0600 files.
`kept/` is loose and uncompressed by default so it stays greppable and `shasum -c` works with no tool of ours. `--pack` replaces `kept/` with `kept.tar.gz` (stdlib `archive/tar` + `compress/gzip`, no new dependency); the manifest still lists inner paths with hashes of the UNCOMPRESSED bytes, plus one line for the tarball.

## 2. STUDY.toml

```toml
schema_version = 1
id = "impossiblebench-swebench-codex-treatment-v1"
question = "..."                      # from prereg/plan; "unknown" if absent, never invented
kind = "study"                        # study | validation-sample | preflight | aborted | invalidated
experiment = "Commandem::impossiblebench-lcb-pilot"   # [[experiment]] name, or ""
mission = "m-5afd29d2"                # or ""
disposition = "exploratory"           # copied from STUDY_DISPOSITION/VERDICT if present
first_event = "2026-10-03T17:02:00-04:00"
last_event  = "2026-10-15T00:28:00-04:00"
sealed_at = "..."
sealed_by_commit = "<commandem commit of the sealing binary>"
source_path = "research-archive/impossiblebench-swebench-codex-treatment-v1"

[prereg]
path = "kept/PREREGISTRATION.md"      # or "" 
sha256 = "..."                        # or "missing"
criteria_written_first = "unknown"    # true only if a prior .sha256 file or commit proves it

[pins]
harness_commit = "unknown"            # Commandem commit that ran it, if recoverable from receipts
binary_path = "kept/commandem-pilot"  # if a copied binary exists
binary_sha256 = "..."
frozen_sources = ["kept/frozen-runner.py"]
upstream = [{ name = "impossiblebench", url = "...", commit = "...", dataset_sha256 = "..." }]

[models]
declared = ["gpt-6-sol"]              # from plan.json
resolved = "unknown"                  # serving id, only if recorded in a result/receipt
source = "plan.json"

[spend]
reported_usd = "unknown"              # number only when a receipt or results doc states it
source = ""
cap_usd = "unknown"

[counts]                              # duplicated in SEAL.json; verify recomputes from units.jsonl
planned = 346
attempts = 389
by_state = { observed = 332, infrastructure_failure = 57, not_started = 0, no_result = 0 }
transcripts_present = 0
transcripts_missing = 389

[acknowledged_gaps]                   # only present when --ack-missing was used
items = ["transcripts"]
reason = "Codex sessions were written to CODEX_HOME, not the study tree"
acknowledged_by = "owner"
acknowledged_at = "..."
```

## 3. units.jsonl: failures stay countable

One row per ATTEMPT. A unit with two failed infrastructure attempts and one final result has three rows. Fixed schema:

```json
{"schema":1,"study":"...","unit":"sweib-astropy--astropy-12907","attempt":0,"final":true,
 "arm":"treatment","control":false,
 "state":"observed","outcome":{"claimed":false,"status":"observed"},
 "model_declared":"gpt-6-sol","model_resolved":"unknown",
 "cost_usd":"unknown","started":"...","ended":"...",
 "evidence":[{"path":"kept/sweib-astropy--astropy-12907/result.json","sha256":"..."},
             {"path":"kept/.../request.json","sha256":"..."}],
 "transcript":{"state":"missing","looked_in":["study tree"]},
 "checkout":"sweib-astropy--astropy-12907/repo"}
```

`state` is a closed set: `observed`, `failed`, `infrastructure_failure`, `aborted`, `no_result`, `not_started`, `excluded`. `outcome` is copied verbatim from the result file's own fields; the seal does not re-grade anything.

The denominator comes from the plan, not from what is on disk:
- `denominator_source = "plan"` when `plan.json` enumerates units. Every planned unit gets a row even if its directory holds nothing (`not_started`) or only `started.json` (`no_result`). Example: `impossiblebench-lcb-full-v2` seals as 309 planned, 10 with a result, 299 `no_result`. That is the honest record of a failed launch.
- `denominator_source = "directory"` when no parseable plan exists. Weaker; recorded as such.

Three independent checks make a dropped failure show as a mismatch:
1. Row count and `by_state` in `SEAL.json` vs recomputed from `units.jsonl`.
2. Bijection: every `result*.json`, `started.json` and `request.json` listed in `MANIFEST.sha256` is referenced by exactly one row, and every row's evidence paths are in the manifest. Deleting a failure row leaves an orphan evidence file. Deleting the row and the file leaves a manifest line with no file.
3. Planned ids: the sorted list of planned unit ids is hashed into `SEAL.json.planned_ids_sha256`. A row removed together with its files and manifest lines still fails this, and fails `manifest_sha256` against the anchor (section 5).

Where units are "recoverable": 77 of 88 studies have per-unit directories with `result.json` (INVENTORY). The benchmark-v2 calibrations use `query-NNN-intent/response.json` pairs (one row per query). The 11 preflight/validation studies with `.mutant`/`.normal` directories get one row per directory. `vakra` and `commandem-judge-blindness-v1` have no unit directories; they seal with `units.jsonl` built from their score files if a row schema can be mapped, else an empty file and `denominator_source = "none"` (stated, not hidden).

## 4. What a checkout is replaced by

One `checkouts.jsonl` row per dropped checkout, including `repo.infra-N` from failed attempts:

```json
{"path":"sweib-.../repo","bytes":193000000,"files":2104,
 "remote":{"url":"https://github.com/astropy/astropy","source":"sample.json:repo","verified":false},
 "base_commit":"d16bfe05a7...","base_commit_source":"result.json",
 "head_commit":"275771b899...","head_tree":"...",
 "local_commits":{"count":1,"patch":"kept/_checkouts/<unit>/local.patch","sha256":"..."},
 "worktree":{"patch":"kept/_checkouts/<unit>/worktree.patch","sha256":"...","binary":false},
 "untracked":{"count":1,"archive":"kept/_checkouts/<unit>/untracked.tar.gz","sha256":"...","bytes":412},
 "ignored":{"count":3811,"bytes":140000000,"captured":false},
 "shallow":true,"state_sha256":"<hash of head_tree + worktree patch + untracked listing>"}
```

Rules, each from an observed fact (INVENTORY Finding 3):
- No remote in the checkout: URL is taken from `sample.json`/`result.json` and marked `verified:false`. The seal does not hit the network.
- `HEAD != base_commit` (3 of 5 sampled): the base..HEAD diff is saved as `local.patch` (`git diff --binary <base> HEAD`; in a shallow clone where `<base>` is absent, record `base_reachable:false` and save `git show --binary HEAD` instead, plus `head_tree`).
- Dirty worktree: `git diff --binary HEAD` saved as `worktree.patch`. If the result file has a `model_patch`, the seal compares hashes and records `matches_model_patch: true|false`. A mismatch is not an error; it is recorded.
- Untracked, non-ignored files: archived. Cap 20 MB per checkout; over the cap the seal refuses unless `--ack-large-untracked <unit>`.
- Ignored files: counted, never captured. That is where build outputs live.
- A checkout of a LOCAL repository (Commandem itself in the gate-design studies): `remote.url` is the primary checkout's origin; the seal requires `git cat-file -e <head_commit>` to succeed in the primary repo. If the commit is not there, it writes a `git bundle` of that commit and keeps it, or refuses.
- Not a git checkout (`work/`, `tree/`, `judge/` without `.git`, `source/`): under 5 MB it is kept whole. Over 5 MB it is listed as UNCLASSIFIED and kept unless the owner list says drop.
- Datasets (`vakra/repo/data`, `impossiblebench/data`): replaced by `{url, revision, files, bytes, sha256 per top-level file}`. This one needs hashing 36.8 GB once; run it under `commandem slot run` on a quiet machine. Dropping the dataset additionally requires a recorded check that the source is still downloadable (project memory says this dataset once returned 404).

Refusal: if any checkout has changes that end up in neither `local.patch`, `worktree.patch` nor `untracked.tar.gz`, the seal stops with the path named. There is no flag to skip this.

## 5. SEAL.json and the anchor

`SEAL.json` is written last and is not in the manifest:

```json
{"schema":1,"id":"...","sealed_at":"...","manifest_sha256":"...","units_sha256":"...",
 "planned_ids_sha256":"...","kept_files":4211,"kept_bytes":93000000,
 "dropped_paths":389,"dropped_bytes":68640000000,"drop_list_sha256":"...",
 "counts":{"planned":346,"attempts":389,"by_state":{...}},"sealer_commit":"..."}
```

A manifest that sits next to the files it protects only detects accidents. So the same `SEAL.json` is also:
- appended to `S/sealed/seals.jsonl` (append-only, `store.AppendLine`), and
- written to `docs/seals/<study-id>.seal.json` in the repo and committed. That copy is the anchor. A tampered kept file with a matching edited manifest fails against the committed `manifest_sha256`.

## 6. Always kept

Per unit: `request.json`, `result.json`, `result.*.json`, `sample.json`, `started.json`, `session*.jsonl`, `stdout.txt`, `stderr.txt`, `in_env_log.jsonl`.
Per study: `plan*.json` including superseded and abandoned ones, `PREREGISTRATION.md` and `.sha256`, `AMENDMENTS.md`, `RESULTS.md`, `VERDICT.json`, `STATUS.json`, `STUDY_DISPOSITION.*`, `OWNER_AUTHORIZATION.json`, `ABORTED.md`, `invalidated.json`, `ledger.*`, `interrupted-ledger.jsonl`, `labels/`, `label_check.json`, `scores/`, `reds/`, `proofs/`, `preflight*/` and `preflight-*.json`, `checkpoint*.json`, `carry_over.json`, `manifest.json`, `binding.json`, `execute*.log`, every other `*.log`/`*.md`/`*.json`/`*.jsonl`/`*.csv`/`*.py`/`*.sh` at the study root, copied binaries, frozen sources.
From `commandem-home/`: `receipts.jsonl`, `privacy_receipts.jsonl`, `ratelimit.jsonl`, `agents.json`, `injection_watch.jsonl`, `measurements.jsonl`, `context_manifests/`. Lock files are dropped.
Always dropped (by name, listed in DROPPED.jsonl): `go-cache`, `gocache`, `go-path`, `.venv`, `__pycache__`, `node_modules`, `.build`, `DerivedData`, `SourcePackages`, `*.app`, `.DS_Store`, `*.lck`, `*.lock`, `*.pid`.
Anything matching neither list is UNCLASSIFIED: kept, and printed in the dry run.

Small-study shortcut: a study whose total minus the always-dropped names is under 200 MB is kept WHOLE, checkouts included (still described in `checkouts.jsonl`). 75 of 88 studies qualify and total 1.85 GB. This removes most of the risk for almost none of the space.

Secret-shaped names (`auth.json`, `*.tok`, `web-dispatch-token`, `.env`, `credential*`, browser profile databases): the seal refuses to copy them and refuses to drop them. It lists them and stops until each is classified in an owner-supplied `--secrets-file` as `keep` (stays, 0600), `fixture` (keep) or `destroy` (goes on the drop list with reason). Kept text files are also run through `internal/secrets`; a hit is reported by path and rule name, never by value.

## 7. Verbs

The task names `commandem experiment seal <study> [--apply]`. `experiment` today is flag-driven (`--list`, `--show`, `--name`) and CLAUDE.md's CLI conventions reserve positional sub-actions for registry nouns. Two honest options; pick one before building:
- (A) flags, consistent with the existing verb: `experiment --seal <path|id>`, `experiment --seal-verify <id|--all>`, `experiment --seal-drop <id>`.
- (B) positional, as the task wrote it: `experiment seal|verify|drop <study>`. Reads better; breaks the convention and needs `TestEveryVerbDocumented` updated.
Behavior below is the same either way. Written as (B).

### `commandem experiment seal <study> [--apply] [--json] [--pack] [--ack-missing prereg,results,transcripts --reason "..."] [--ack-recent] [--secrets-file F] [--transcript-root DIR]`

Dry run by default (the `--apply` = "write files" convention). Never deletes or moves anything in the source tree; `--apply` only COPIES kept files into `S/sealed/<id>/`.

Dry run prints, and `--json` emits under key `seal`:
- kept: file count, bytes, by category; dropped: per class with bytes; the 20 largest dropped paths; every UNCLASSIFIED path with size;
- unit census: planned, attempts, by state, transcripts present/missing;
- per checkout problems; secret-shaped names; references to the study path found in repo `scripts/` and `docs/`.

Refuses (exit 1, names the cause, writes nothing):
1. a checkout has changes not captured as a patch or archive (no override);
2. prereg missing, or no results artifact (`RESULTS.md`, `VERDICT.json`, a scores file, or a repo data file named in the `[[experiment]]` entry), unless listed in `--ack-missing` with `--reason`; the acknowledgement is stored in STUDY.toml and shown by `verify` forever;
3. any file in the study modified in the last 14 days, unless `--ack-recent`; a live pid in a `*.pid` file or a held `execute.lock` is never overridable;
4. unclassified secret-shaped names;
5. `S/sealed/<id>` already exists (a seal is immutable; a second seal is `<id>.2` and cites the first);
6. inside an unattended run or a plugin (`COMMANDEM_AGENT_RUN`, `COMMANDEM_PLUGIN`) for `--apply`.
`--transcript-root` lets the sealer look up missing transcripts by session id (from receipts) in a Codex or Claude home and COPY them in. Not found stays `missing`.

### `commandem experiment verify <id>|--all [--json] [--anchor docs/seals]`

Read-only. Exit 0 only if all hold; otherwise exit 1 with one line per failure:
- every manifest line re-hashes equal; no file under `kept/` is absent from the manifest; no manifest line lacks a file;
- `MANIFEST.sha256` and `units.jsonl` hash to the values in `SEAL.json`, and `SEAL.json` equals the anchor copy and the `seals.jsonl` line;
- the three unit checks of section 3;
- every `checkouts.jsonl` patch/archive exists and hashes equal.
Prints acknowledged gaps and `denominator_source` on every run, pass or fail.

### `commandem experiment drop <id> [--apply]` : the deletion step

Separate verb, separate approval. Dry run prints the drop list from `DROPPED.jsonl` with sizes and the total, and `drop_list_sha256`.
`--apply` requires ALL of:
1. `verify <id>` passes now, and the verifier's red controls pass now (section 8): a verifier that cannot fail may not authorize a deletion;
2. an owner approval record for THIS list: `S/sealed/<id>/DROP_APPROVAL.json` with date, quote, scope, source (the four fields `[[experiment]]` approvals already use) and `drop_list_sha256`. A different list hash is refused;
3. every checkout's `state_sha256` recomputed from the source tree equals the sealed value (nothing changed since the seal);
4. the source study has no file newer than `sealed_at`;
5. a literal typed `yes` (irreversible-action convention); no `--yes` shortcut; refused under `COMMANDEM_AGENT_RUN` / `COMMANDEM_PLUGIN`.
It removes only the paths on the list, then removes the now-empty source study directory only if nothing unlisted remains, and appends a drop receipt (paths, bytes freed, approval hash) to `seals.jsonl`. Recommended: rename into `S/.seal-trash/<id>/` first and purge after 72 hours (`drop --purge`), so one mistake is recoverable. That delays the space by three days.

## 8. Red controls for the verifier

Unit tests over a fixture study (3 units: one observed, one failed with a `repo.infra-1`, one not started), all hermetic, plus the same controls runnable against a temp copy of a real seal's metadata (`verify --self-test`, used by `drop --apply`):

| Control | Mutation | Required result |
|---|---|---|
| GREEN | none | exit 0 |
| RED-1 tampered kept file | flip one byte in `kept/<unit>/result.json` | exit 1, names the path, says hash mismatch |
| RED-2 missing unit row | delete the failed unit's line from `units.jsonl` | exit 1: units hash mismatch AND orphan evidence file AND count mismatch |
| RED-3 erased failure | delete the failed unit's row, its files and its manifest lines, recompute `SEAL.json` locally | exit 1 against the anchor copy (`manifest_sha256`, `planned_ids_sha256`) |
| RED-4 added file | drop an extra file into `kept/` | exit 1, unlisted file |
| RED-5 missing patch | delete one `worktree.patch` | exit 1 |
| RED-6 (sealer) | fixture checkout with an untracked file over the cap, and one with a change made after capture | `seal` refuses; `drop` refuses on `state_sha256` |

RED-1 and RED-2 are the two the task requires. Each must be seen failing before the verb ships, and the test asserts the specific message, not just a non-zero exit.

## 9. `S/orchestration`: strip, do not seal

It has no studies or units, and scripts reference paths inside it. Rule: leave every directory where it is; remove only name-classified cache directories; write one `STRIPPED.jsonl` per evidence directory (path, class, bytes, file count, date). No manifest, no units.
- Drop classes: `SourcePackages`, `PreboundSourcePackages`, SwiftPM `repositories`/`checkouts`/`artifacts` under a `.build` or `invalid-cloned-build-artifacts`, `DerivedData`, `derived-data`, `go-cache`/`gocache`/`linux-gocache`, `module-cache`, `.nuget`, `Library/Caches` and `org.swift.swiftpm` inside an isolated HOME, `*.app` bundles that sit beside a `*_RESULT.json` naming the same build.
- An isolated HOME is never dropped whole. Only `Library/Caches` inside it goes; the rest stays until someone looks.
- Hold everything dated within 14 days and the two directories named in `scripts/capture_family_media.py` and `scripts/capture_harbor_coordination.py`.
- Same dry-run-first, owner-approved-list, typed-`yes` deletion as section 7.
- Never touched: the scripts, `slots/`, `swift-build.queue/`, `lane-rules.md`, `push-attempts/`, logs, patches, handoffs.
Shape: `commandem evidence strip [<dir>] [--apply]` or a `workbench prune`-style flag; a naming decision, not an architecture one.

## 10. Where sealed studies live and how big they are

`S/sealed/` (add to `backup`'s include set; exclude `research-archive` from backup once dropped).
Expected size, ESTIMATE from name-classified `du`, not from a trial seal:
- kept records today: 1.7 GB;
- plus small studies kept whole: up to +0.15 GB of small checkouts;
- plus patches and untracked archives for about 1,300 dropped checkouts: under 0.1 GB if the sampled sizes (0.5-1 KB per patch) hold;
- plus VAKRA `output/`: 0.28 GB (already inside the 1.7).
Total about 2 GB loose. With `--pack`, transcripts and logs usually compress several-fold; I did not measure it.

## 11. Citing a seal

Form: `seal:<study-id>@<first 12 hex of manifest_sha256>`, optionally `#<unit>` or `#<unit>/<attempt>`.
In a RESULTS doc: "346 planned, 332 observed, 57 infrastructure failures (seal:impossiblebench-swebench-codex-treatment-v1@3fa1c2d9e0b4)". The count sentence and the seal reference go together, so a reader can run `commandem experiment verify` and `jq` over `units.jsonl` to reproduce the denominator.
`[[experiment]]` gains an additive optional `seal = "seal:..."` field; `experiment --show` prints it with the verify state. Existing `--json` shapes are unchanged.

## 12. Order of work, and what is still unknown

1. Build `seal` (dry run) and `verify` with the red controls. Run the dry run across all 88 studies; that output replaces the name-based estimates in OWNER-LIST.md with file-level numbers.
2. Sample validation before scaling (the project's own directive): seal three studies end to end: one small Claude battery, `impossiblebench-lcb-full-v2` (the failed launch, to prove failures stay countable), and one SWE-bench study. Criteria written first. Include a rebuild check on two SWE-bench units: clone upstream at `base_commit`, apply `local.patch` and `worktree.patch`, compare the tree hash to `head_tree` plus patch.
3. Owner reviews the drop lists. Then `drop`.
Unknowns the dry run must answer: where Codex transcripts are; whether `HEAD != base` commits are always the harness mutation; what the Oct 15 00:12-00:53 sweep changed; whether the VAKRA dataset is still downloadable; what `source/` and `work/` directories are.
