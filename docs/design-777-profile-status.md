---
mission_id: m-29151c24
task_id: t-7cc15edc
status: implementing
---

# Profile status evidence without native-output disclosure

## Trigger and current source

G1 in the accounts wizard requests Codex billing evidence, selected-profile
Gemini configuration evidence and removal of raw legacy Claude status detail.
At `d5c6209cc4837db8409716c6f893d3a16c562dbd`, Codex checks only child exit,
Gemini account status returns 2, and legacy JSON copies the complete native
body into `detail`. These are source observations, not an executed RED.
Claude's existing typed core admission, independent optional metadata decode,
API-key-first billing and personal-organization filter are accepted behavior.

This file precedes new controls and treatment. The assigned durable lane is
`codex-flake2-broker-budget`. Root serializes execution and owns roadmap union,
full gates and integration. No provider invocation, network, credential read,
native UI, installation or real profile scan is authorized by this unit.

## Local format observations and limits

Read-only inspection, without running either CLI, found installed Codex
package 0.160.0 (`package.json` SHA-256
`29c350dfcd8d33749852c16e2f5dcde528409d7e1d3f5d916fe3c576f3914820`).
Its ARM64 binary SHA-256 is
`112fae7a5a1223e673c8a1791d32338f37df8b527ff1159bb8adac6c4dbf1b4b`.
That binary contains `Logged in using ChatGPT` followed by newline and the
literal `Logged in using an API key - ` followed by a formatted value/newline.
This pins literal format evidence; it does not certify dynamic key formatting,
live status, credentials, quota or the billing meter used for a later turn.

Installed Gemini package 0.59.0 has `package.json` SHA-256
`e79e13e7c1464a008e73b54fef263b042be488dfec35dc56823c865798be1eff`.
Its schema bundle `chunk-PC2G646B.js` SHA-256
`c49fa3f7e69c02cb3a42932a9cc2b4215362a30468bef32d937082403d715a11`
defines `security.auth.selectedType`. Its consumer bundle
`gemini-LLTPU73C.js` SHA-256
`17c7d3f3207ecd9a37d2d37563dc312fecfeb0fc5c987ab6c6b970f4715aa452`
reads that field and uses `oauth-personal` and `gemini-api-key`. The wizard's
top-level `selectedAuthType` is retained as an explicitly tested legacy input,
not certified as the current installed schema. Conflicting/ill-typed selectors
remain unknown. Configuration cannot establish successful authentication or
whether OAuth/key use is free, subscribed or paid.

The same pinned schema bundle's `_doLoadSettings` uses
`JSON.parse(strip_json_comments(content))`. Vendor comment-bearing settings are
therefore a real supported syntax outside this unit's strict-JSON reader.
They yield unknown/configured false here, even with a vendor-valid selector;
an explicit internal control pins this limitation. No comment parser,
environment expansion or system/workspace merged-settings implementation is
introduced or claimed. Plain JSON current/legacy selected-file fixtures are
the qualified subset. No real profile was opened during this source check.

## Prospective report contract

Codex accepts one bounded UTF-8 line only: exact ChatGPT text, or the pinned
API-key literal with one bounded nonempty printable suffix. Only ordinary
terminal LF/CRLF is removed. Substrings, leading spaces, extra lines, control
characters, empty/oversized/invalid output and unknown statuses are not known
authentication evidence. The suffix is never returned or logged. Known lines
give `logged_in=true` and billing `subscription` or `api_credits`; an exit-zero
unknown line gives `logged_in=null`, `billing_kind=unknown`. Child failure
retains nonzero status, clean stdout and a fixed content-free error.

Gemini reads only `<selected profile home>/.gemini/settings.json`, bounded to
64 KiB, with no other profile, system/project settings, `.env` or credential
fallback. The report has `logged_in=null`, `billing_kind=unknown`,
`evidence=profile_settings` and `configured` true only for an admitted known
selector. Only `oauth-personal`, `gemini-api-key` and `vertex-ai` may become
`method`. Missing/malformed/unsupported/unsafe metadata gives configured false
and no method; it does not invent logged-out or logged-in evidence. Explicit
selected roots and the inherited default must resolve identically to existing
profile selection. No Gemini process is started.

Legacy Claude JSON uses a safe selected projection; no native body, `detail`,
email, organization ID, credential or error-body canary may escape. Non-JSON
legacy behavior and login/logout remain outside treatment. Current Claude
API-first billing, organization filtering and strict auth refusals stay exact.
The existing Swift `ProviderAccountView.Report` requires a Boolean `logged_in`;
unknown/null Codex and new Gemini reports cannot satisfy that decoder. The
existing view will show its unconfirmed state. This deliberate honest limit
does not add Swift UI support. Claude's existing projected key vocabulary stays
unchanged. New Gemini `configured`/`evidence` fields are additive only there;
nullable unknown Codex authentication is an explicitly changed JSON case.

## Criteria before execution

| ID | Required observation and opposite control |
| --- | --- |
| G1 | Actual fake Codex receives exactly one `login status` call and the selected private `CODEX_HOME` before each verdict. ChatGPT and API-key lines produce different exact billing values; unknown/near-match/multiline/control output cannot claim authentication or a billing kind. Nonzero exit cannot become success or disclose its output. |
| G2 | Exact private Gemini settings distinguish admitted OAuth/API-key/current/legacy selectors without a process or credential read. Another profile and an ambient root carry opposite selectors; neither may replace the selected file. Missing, malformed, ill-typed, conflicting, oversized, symlink and nonregular inputs stay unknown. File bytes remain exact. |
| G3 | Actual fake Claude is delivered to the legacy JSON route. Its synthetic canaries never appear in stdout/stderr and no raw detail key survives. Healthy admitted status and nonzero/malformed/logged-out controls request different truthful outcomes; accepted named Claude controls remain unchanged. |
| G4 | Named CLI tests compile against unchanged production APIs. Before treatment, root must observe intended absent-status/privacy assertion failures after successful receiver/delivery guards. Missing future symbols, setup, compile, argv/profile failures or absent delivery are INVALID. An unexpected full baseline pass refutes the proposed gap. |
| G5 | Real-binary E2E repeats the public account/model boundaries in private HOME/support/provider roots with pinned fake executables. Output projection is whitelisted; no real fallback, login action or network is permitted. Fake scripts record exact arguments, selected root and one call. |
| G6 | Only after root accepts the actual RED may matching production treatment and internal helper tests be added. Frozen baseline assertions must then pass with unchanged accepted Claude controls, followed by root's applicable broader gates and normal commit. No full mission, live-format or end-user authentication certification follows. |

The expected baseline is mixed: requested metadata/privacy controls fail;
existing known login/child-failure/Claude policy controls pass. Test output must
identify actual verdicts, not unconditional success markers. Raw fixture data
cleaned by normal temporary-directory cleanup is not claimed retained; waited
child/task/resource evidence and source/test hashes belong to root receipts.
The cross-platform fake executable is the current Go test binary, selected by
an explicit override and a fixture-only environment marker. Its receiver exits
before test flag parsing/TestMain, writes one guarded receipt and emits only
the synthetic fixture. Legacy delivery guards accept exactly its old two-word
argv or the existing safe three-word JSON argv, so the intentional projection
handoff does not invalidate the before/after delivery oracle.

## Status

### Actual unchanged-source RED

Root released one sequential CLI/E2E baseline, using the cached Go 1.27.2 SDK
whose executable SHA-256 is
`516c1fbb53b5f8f4852f0c3c379d45bcff53a1032e5cd1a9ca1738f03ba07cb1`.
The private environment used offline modules, explicit SDK/module/cache paths,
GOMAXPROCS 2, `-p=2`, nice 15, child umask 022 and separate temporary HOME,
support and TMP roots. `-buildvcs=false` avoided VCS/index refresh during the
E2E harness's real CLI build. Neither installed provider executable was run.

The CLI child ended naturally 1 in 34.572s: 41 passing and 25 failing test
nodes, including exactly 22 requested-behavior failing leaves. E2E ended
naturally 1 in 17.854s: two passing and 19 failing nodes, including exactly
14 requested-behavior failing leaves. Aggregate parents are included in node
counts. All 14 CLI and 12 E2E actual fake-child receiver guards passed before
verdicts. Existing Claude policy/refusal controls and Codex nonzero-exit
controls passed. Failure assertions named only absent Codex billing/unknown
evidence, absent Gemini status (code 2), and legacy raw-body/detail disclosure
or false-success/refusal output. No INVALID setup/delivery condition occurred.

Both stderr files were empty. Children were waited/reaped naturally, no timeout
or signal was used, their process groups were observed absent, and all six
source/test/criteria hashes remained exact. That group observation is not a
complete census of escaped descendants. The original receiver files were
removed by normal testing.TempDir cleanup; retained events establish passed
guards, not retained fixture contents. Root independently parsed and accepted
the semantic RED before authorizing production treatment.

Private receipts and a source packet are under the temporary study root
`/private/var/tmp/cm-profile-status777-20261017/`; the actual run directory is
`baseline-ikhl55ky`. Raw event SHA-256 values:

- CLI: `21608da8601f285747ca1c52618cab741d6677892f7e55c029d3fabeddc02910`.
- E2E: `48415b1e723ff01b53fae6776716d227a6977b0c3f036de2c726c15fc3f4096c`.

### Conditional treatment source

After that acceptance, Codex status receives a separate bounded whole-line
projection. The API suffix is limited to 256 printable ASCII bytes; the native
response admission limit is 1 KiB. Gemini reads at most 64 KiB through selected
profile/directory roots, rejects observed symlinks/nonregular settings, checks
opened identities, and decodes only admitted selectors with duplicate-key
refusal at their object levels. It emits configuration evidence with unknown
authentication/billing and no I/O error/path disclosure. These are bounded byte
and observed-identity checks, not an I/O deadline or atomic filesystem snapshot.
No live schema/credential validity or hostile concurrent namespace guarantee
is claimed.

Legacy JSON dispatches to the existing timed, typed Claude account check;
malformed/logged-out/nonzero responses now refuse with clean stdout. Non-JSON
legacy sign-in/status/logout behavior and the accepted Claude projection body
and helpers remain unchanged. Frozen public baseline test bytes are unchanged.
New internal adversarial helper/file controls are authored. Matching treatment,
root regression gates, normal commit and integration remain NOT RUN.
Root authorized the additional single help hunk in `cobracmd.go` and generation
of the CLI reference so `--check-account` distinguishes native Claude/Codex sign-in
from unverified local Gemini configuration. No flag or command route is added.
The documented generator ended naturally 0 in 8.307s, with empty stderr,
unchanged source pins and an observed absent child process group. Its original
exact-one-line guard was INVALID: it assumed escaped pipes and an otherwise
current reference. The actual generated diff also contains three existing
`--transport` rows previously omitted from the reference. Root independently
verified their verbatim declarations in accepted HEAD's `chat_transport.go`
and admitted this bounded documentation sync. Saved-source comparison confirms
only those rows plus the new account help line changed. The original invalid
matcher remains retained and the generator was not rerun. Generated reference
SHA-256 is `3ad9ef6accbf0235d6485d64b48c0820c3c815947db63dbf6e7d6983ef7f7191`.

### Matching focused result

Root released the matching sequence after source review. At frozen product and
test bytes, all four sequential children ended naturally 0 with empty stderr,
no timeout/signals, waited/reaped leaders and observed absent process groups:

| Selection | Passing test nodes | Elapsed |
| --- | --- | --- |
| Complete small `internal/agentaccount` package | 48 | 1.843s |
| Same package with race detection | 48 | 2.076s |
| Frozen CLI baseline plus four existing billing/privacy regression methods | 90 | 24.955s |
| Frozen public account/model E2E methods | 21 | 20.946s |

Each selection has zero failures/skips/INVALID conditions. Node counts include
parent groups and overlap across normal/race and CLI/E2E; they are not distinct
accounts or independent real-world observations. All 14 CLI and 12 E2E receiver
guards pass. Public baseline test identity sets and file bytes remain exact.
The nine source/test/doc pins remained unchanged throughout all four children.
The SDK, module cache and Go build cache were explicitly selected and reused;
HOME/support/TMP were private. Cache isolation is not claimed. Root explicitly
allowed one other lane's small isolated commit hook to overlap this bounded
sequence; no load/cause inference or extra rerun follows from that overlap.

| Criterion | Focused verdict and evidence |
| --- | --- |
| G1 | PASS: exact ChatGPT/API-key responses now yield distinct expected billing; unknown/near-match/multiline/control output retains unknown authentication/billing. All exact child/argv/profile guards pass; nonzero native failures remain content-free refusals. |
| G2 | PASS within plain-JSON selected-file scope: current/legacy/OAuth/key metadata reaches real selected private roots, opposite roots do not replace them, and settings bytes stay exact. Internal controls cover duplicate/conflicting/ill-typed/invalid UTF-8 metadata, missing and bounded files, symlinks/nonregular files, and inherited versus explicit roots. No Gemini process is observed. Vendor comment syntax intentionally returns unknown; merged settings and hostile namespace races are not qualified. |
| G3 | PASS: legacy JSON no longer exposes detail/body canaries, while healthy typed auth succeeds and nonzero/malformed/logged-out fixtures refuse. Existing Claude billing, personal-organization filtering, optional metadata independence and account privacy controls pass unchanged. |
| G4 | PASS: original public controls compiled against unchanged production APIs and produced exactly 22 CLI/14 E2E requested-behavior RED leaves after guarded delivery. Root independently accepted that RED before treatment. |
| G5 | PASS: both Codex account/model routes, exact named Gemini profile and legacy account JSON pass through the real E2E-built CLI with only pinned synthetic provider executables and private state. All output projections and receiver counts pass. No live CLI, credential, network or native UI evidence is claimed. |
| G6 | PASS for conditional source and matching focused controls only. Original baseline bytes are unchanged; internal normal/race and existing account regression controls pass. Complete root integration gates, normal commit and landing remain pending. |

Matching raw events are retained in `green-6lpa0sk8` under the same private
study root. SHA-256 values:

- Helpers: `eccc92c4bba097ca07f7256f1da78eb0edc36f4ca21ea6bf9b67e51e7fdceb7f`.
- Helpers race: `f9cfa9e6478636f1c5ab254c3b4dec696ce94579dd733ae06b909e4560502448`.
- CLI: `159ed04a9888d0024baec5aa0cb91c5595c777b8683d22e4362f3b37f60e593b`.
- E2E: `c0c51ad49a863a8c9947e7bd6585cf1a8e11964981f405d88eb8f0ea94246c0e`.

The baseline RED, generator's original invalid one-line matcher and a failed
saved-source comparison that initially looked in the wrong declaration file
remain retained. Corrected saved-source review identifies accepted HEAD's
`chat_transport.go`; no generator or functional test was silently rerun. A
process-group snapshot does not certify all escaped descendants. No broad
Mission completion, installed/native status display, real billing/authentication
or complete vendor syntax support is claimed by this focused result.
