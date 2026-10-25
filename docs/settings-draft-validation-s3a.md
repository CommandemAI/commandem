---
mission_id: m-a3dbd555
---

# Validate exact settings and manifest drafts before publication

S3a is the Go-only validation prerequisite for settings autosave. Its owner
request is to save and apply ordinary preferences immediately, coalescing text
rather than writing on every keystroke. This slice does not yet change a Swift
editor, remove its Save button, publish a draft or apply runtime preferences.
Task t-7e435b30 and the parent remain pending until the bounded unit is accepted.

## Trigger and named mechanism

Two current editor paths cannot safely become autosave as written:

- `menubar/Sources/CommandemMenuBar/SettingsWindow.swift:1338` atomically publishes
  the raw settings text, then `:1346` runs `prefs --json` to validate bytes that
  are already on disk. A refusal arrives after publication.
- `menubar/Sources/CommandemMenuBar/CommandemPanes.swift:736` writes a temporary
  manifest draft, but `:742` invokes `add --dry-run` on `workingDir`, not that
  temporary input, and ignores its result before publishing the draft. The
  adjacent `:1309` and `:1324` editors also offer different Save-and-register
  versus Save-only effects.

The missing primitive is exact-input validation independent of saved state.
`support.LoadPreferences` (`internal/support/prefs.go:409`) is unsuitable: it
reads the saved file and can migrate legacy JSON by writing settings.toml.
`registry.LoadManifest` (`internal/registry/manifest.go:105`) reads project
state and can normalize an old path using filesystem observations. Neither is
a pure draft validator.

## Candidate behavior

The additive `prefs --validate-stdin [--json]` and
`manifest --validate-stdin [base-directory] [--json]` modes read exact stdin.
The optional manifest operand is a lexical directory base, not a registry
project lookup. There is no new base-directory flag. Omitted base means the
command's current directory; `draft_validation.go:125` resolves it at the CLI
boundary. The helper does not inspect whether the resulting path exists.

`cmd/commandem/draft_validation.go:112` reads at most 16 MiB plus one byte.
Oversize input refuses before decoding. Invalid arguments, including mixed
write/edit/clear/primary flags, refuse before consuming stdin. Bool ordering
and `--` operand semantics are retained. Ordinary commands and an explicitly
false validation selector keep their existing path.

Both `main.go:21` and `cobracmd.go:2171` dispatch selected validation before
normal recovery, logging, dotenv or preference loading. The ordinary prefs and
manifest handlers also check the mode before disk or registry lookup. This
is necessary both for the real executable and direct Cobra consumers.

`internal/support/prefs_validate_toml.go:18` and
`internal/registry/manifest_validate_toml.go:23` use the existing BurntSushi TOML
decoders, including the established nested-role decoding. They separate raw
syntax decoding from typed decoding and call the existing semantic validators.
No new broad validity or protection rules are invented. Unknown-field read
compatibility remains unchanged. The manifest helper projects exactly the
fields currently consumed by `registry.Validate` (name, working directory,
mode fields and privacy); its comment and regression controls require that
projection to follow future validator changes. Lexical working-directory
normalization does not expand HOME, stat paths, self-heal, migrate or register.

Only fixed syntax/value error sentinels leave the helpers. Raw decoder errors,
keys and values are not retained or wrapped. JSON is a top-level object with
`schema_version: 1` and a named `validation` object containing `valid` and a
closed `code`: valid, invalid_toml, invalid_values, invalid_arguments,
read_failed or draft_too_large. Optional parser positions are intentionally
omitted in this slice. Human diagnostics use fixed categorical sentences.
A successful validation certifies neither persistence nor runtime application.

## Qualification and limits

Criteria and input pins preceded the unchanged-source baseline. Existing
private read/snapshot admissions passed six exact terminal identities first,
naturally in 44.191 seconds. The unchanged production baseline then completed
19 exact terminal identities: 14 FAIL and five PASS. Twelve failed leaves and
two failed parent aggregates exposed disk-versus-draft authority, legacy
migration, missing validator shape and the unregistered flag. The healthy read
and snapshot opposites remained healthy. There was no compile, setup or fixture
failure. Direct-handler semantic controls explicitly added only a test-local
flag when it did not exist; the published-root control never injected one.

Focused matching completed naturally in 49.017 seconds: 105 unique terminal
identities PASS, zero FAIL/SKIP, including all original 19 identities. Independent
raw grading checks run-to-terminal identity completeness, receipt hashes and
fourteen current source/test pins. The separate actual-binary phase completed
naturally in 27.442 seconds: its four arms and parent all PASS. It covers valid
prefs, an invalid manifest and malformed/mixed-write refusals, secret/path
non-echo, unchanged private state, then ordinary legacy migration and abandoned
incognito recovery as positive opposites. Dotenv bypass is source-reviewed;
the binary fixture does not separately read back the child's environment.
Both phases report exact source/HEAD, joined groups and no signals. Matching
used GOMAXPROCS=2 and Go -p=2, a 120-second Go-test timeout and a 600-second
producer bound. Each real-binary arm has a 15-second context and one-second
WaitDelay. Both completed before their deadlines. These are normal focused results,
not race, full-suite, UI or delivery acceptance.

All fixtures use owned temporary HOME/support/stdin state. No owner settings
or owner registry are touched. No provider, browser, native app, installation
or main mutation is part of these tests. Pure-helper tests use native absolute temporary paths and
nonexistent targets; they make no path-existence or registration claim.
Preregistration, original raw RED, matching raw output and independent grades
are retained under orchestration
`codex-browser-b2-finish-20261025/s3-validator-source-proposal-r1/`, especially
`union-baseline-r1/{healthy-admission,unchanged-source-red,matching-library-cli-r1,matching-real-binary-r1}`.

## The remaining UI slice

S3's editors still need validation-before-publication, the S1 coalesced writer,
400 ms text debounce plus blur/close flush, stale-result/conflict protection,
inline Saved/error/Retry, and truthful application of supported settings. This
unit does not make those promises on their behalf.

The owner's final protection mapping belongs to that later UI slice, not a new
validator gate: ordinary direct UI controls also autosave in the raw editor,
with a named nonblocking Saved notice. That includes chat_allow_override,
autonomy, default_mode and power_mode where raw-editable. Elevated and privacy
mode are currently app-defaults keys, not corresponding Preferences TOML fields.
Retain explicit Apply only where the ordinary path already confirms, such as
an actual `[policy].unsafe_allow` floor lift; a mixed draft waits whole, with
no partial publication. Existing global floor-disable, persona application and
outward propagation confirmations remain operations. No broad new detector or
extra confirmation is introduced here.
