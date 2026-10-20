---
mission_id: m-5289c6cc
---

# Noninteractive key storage for handbook browser checks

The handbook browser gate timed out at its original 30-second
`Page.navigate` boundary before the owned local server received a browser
request. Static site and unit checks did not qualify browser delivery.

A preregistered pair used the same synthetic 157-byte HTTP page, private
environment, fresh profiles, Chrome 155.0.8059.85, navigation deadline and
marker observer. The default arm timed out without a server request. The
arm adding only `--use-mock-keychain` delivered HTTP 200, the complete
response with its expected hash, the installed healthy marker and its
deliberately changed wrong-marker opposite. Both arms closed their owned
resources. The retained private receipt is
`docs-mock-keychain-contrast-r2/run-r1/ROOT_ADMISSION.json`.

The first pair remains unaccepted: its final connection snapshot retained
one connection and failed the zero criterion. A separate Node control
reproduced a counter snapshot preceding the actual close callback; the
matching pair joined real close events within two seconds and met the
original zero-resource criterion. This corrected the diagnostic observer,
not the browser checks.

The two QA launchers now request the flag on macOS for their existing
fresh profiles. Chromium's [same-version test launcher][launcher] uses it
to prevent blocking permission dialogs. Its [OSCrypt key provider][provider]
selects local fake generic-password storage for encryption-key retrieval.
That launcher treatment leaves other browser arguments, auditors,
assertions, control flow and the 30-second CDP deadline unchanged.

This affects test storage in the QA browser. It does not change product
browser permissions, TLS trust, sandboxing or global Security.framework
behavior. The observed argument-associated difference does not prove a
dialog blocked, identify the caller of the logged keychain error, attest
the internal branch, or explain every earlier timeout. The investigation
did not directly inspect, create, unlock, select or modify the owner's
keychain. This does not attest every platform access by baseline Chrome,
whose provider may query the real Security APIs. Environment-omission and
incomplete logging results remain preserved without a repair claim.

The canonical JavaScript gates subsequently passed. `make docs-a11y`
finished in 34.832 seconds, caught its planted defects and passed all 11
task cases, eight keyboard focus checks and nine semantic-page checks.
Reference richness finished in 22.251 seconds with 62 observations across
11 pages. Both owned process groups closed naturally. These are scripted
browser results, not a live assistive-technology or human usability study;
the earlier failures remain retained. The acceptance receipt is
`handbook-keychain-r1/ROOT_ACCEPTANCE.json`.

The existing Go `TestSiteDocsBrowser/docs-1280` baseline separately reached
its 30-second navigation timeout without a PNG. With the qualified
test-only launcher helper, the same leaf passed and delivered a fresh
1280×1100 PNG. That matching run still exited with failure: Launch stopped
at its unchanged 39-page guard against the actual 41-page build. These
results are retained in `goqa-docs1280-baseline/run-r1/GRADE.json` and
`goqa-docs1280-matching/run-r1/GRADE.json`; they do not qualify the full Go
browser group or establish the cause of every earlier timeout.

The authored page inventory explains the count drift: commits `89b236f7f`
and `80b545635` added the conversation guide and completion-integrity
research page after the 39-page guard. The replacement guard validates an
explicit reviewed set of 41 filenames against the actual built-file glob.
Its five controls passed: the actual set, missing page, extra page,
duplicate and equal-count substitution. This preserves identity checks
instead of accepting any 41 files.

The same finite sample then delivered the real
`TestSiteLaunchBrowser/docs.html-320` page and a fresh 320×1100 PNG, but
failed the existing horizontal-overflow assertion. The inventory repair
is qualified; the rendering failure is retained in
`goqa-launch-inventory-sample/run-r1/GRADE.json`.

This batch introduced that regression by expanding the primary notice to
its full 40-character source SHA without allowing its inline code to wrap.
A same-page DOM contrast measured document scroll width 351→320→351 at a
320-pixel viewport when adding, then removing, only
`.notice code{overflow-wrap:anywhere}`. Text and code identity remained
unchanged; the original overflow assertion and its reversal both fired.
The accepted mechanism receipt is
`docs-overflow-dom-diagnostic/run-r1/ROOT_ADMISSION.json`. That scoped rule
and only the affected reviewed-page hash were updated. The rebuilt
matching eight identities passed; root reviewed the fresh narrow-page image
(`goqa-launch-inventory-matching/run-r1/ROOT_ADMISSION.json`).

The subsequent focused Go run failed naturally after 188.735 seconds:
all 151 expected identities ran, with 113 PASS, 38 FAIL and zero SKIP.
The failures include two parents and 36 leaves: 32 narrow-page overflow
observations, three reference count/search predicates and two offline
negative verdicts, with one overlap. Frozen source/dist bytes stayed exact;
the owned root group and observed PIDs were absent afterward; the outer runner sent no signals. These failures remain
in `goqa-final-focused-prep/run-r1/CRITERION_REVIEW.json`.

The batch's expanded source labels also overflowed shared review code.
A guide-accounts DOM contrast measured 341→320→341 when adding/removing
only `.review code{overflow-wrap:anywhere}`, preserving text and code
identity (`content-review-overflow-dom-diagnostic/run-r1/ROOT_ADMISSION.json`).
After that scoped rule and sole CSS review hash changed, ordinary site
verification passed. The original guide-accounts and reference-project
320-pixel cases passed: three Go identities and two fresh images, both
reviewed by root (`goqa-shared-review-matching/run-r1/ROOT_ADMISSION.json`).
This qualifies those representatives, not every earlier overflow failure.

The inherited reference guard expected 525 rows; immutable main already
contained 544, and this batch added one Project-news row. The static
SHA256 gate now binds the exact 545 authored/served row identities, with
missing, extra, duplicate and equal-count substitution controls, while
preserving synchronous browser checks. The matching and full-group results
are recorded below. The earlier offline negative verdicts did not identify
their own cause. Accepted native full-suite evidence is unchanged.

[launcher]: https://raw.githubusercontent.com/chromium/chromium/refs/tags/155.0.8059.85/chrome/test/base/test_launcher_utils.cc
[provider]: https://raw.githubusercontent.com/chromium/chromium/refs/tags/155.0.8059.85/components/os_crypt/async/browser/keychain_key_provider.mm

## Final qualified source

The reference repair passed its 13-case matching group, including the original two offline cases. The complete corrected browser prefix then passed all 157 identities with no failure or skip; all 104 images are bound to their exact logged test IDs. Its first artifact grader overmatched a short filename prefix. The original failure remains retained, and an additive strict mapping with wrong-assignment, missing and duplicate controls passed without rerunning tests or changing images.

Final accessibility assertions passed in 35.988 seconds. The private wrapper's immediate group snapshot failed, while a later scoped read found natural absence; no cleanup mechanism or fix is inferred. Reference richness subsequently passed in its own missing-command phase: 62 observations, four rejected opposites and fresh reviewed images in 23.152 seconds, with immediate group absence. Root separately confirmed both groups absent. The initial closure warning remains explicit; this is not a claim of guaranteed immediate descendant retirement. Go, site, served files and the accepted native set stayed unchanged. Integration and standard no-kill installation remain pending.
