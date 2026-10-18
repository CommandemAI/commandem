---
mission_id: m-29151c24
---
# Mission 777: narrow static handbook CLI target reconciliation

## Trigger and source-only inventory

Task `t-2d1a654c` follows the setup inventory's generated CLI declaration.
At pre-setup source `89581046`, the JSON declares 166 verbs while the authored
CLI page and search index each contain 163 command targets: acp, codescan and
op are already absent. At source `9ad87bc0`, JSON declares 167 and the same
HTML still has 163 targets: setup is the one newly introduced omission.
These are source inventories, not passed browser or runtime-command tests.

`docs-review.json` still names source `57d34783`, reviewed 2026-10-11, with
186 bound files. Raw-byte inventory finds 51 changed bound files both before
and after setup (the same path set); the claimed-source Cobra contract pin
also differs. This unit does not resolve that broader review debt or renew a
review date. The existing full handbook/freshness checks may remain failed.

## Criteria before checks or HTML changes

1. Freeze `reference-cli.json`, both authored HTML files, `docs-review.json` and
   `reference-coverage.json`. Check all declared verb names against their CLI
   heading and actual search-result row. Require exactly one CLI row per declared
   verb, no duplicate CLI headings or rows, and no undeclared CLI rows/headings;
   unrelated navigation links do not count. The current source must fail for the
   four named omissions. The visible CLI group count must equal the declared
   verb count; its existing 163 versus 167 is a separate current-source RED
   before HTML treatment. Five other exact completeness claims (CLI description,
   Open Graph description, visible lede, index chapter tile and coverage sentence)
   must show the same count; freeze and run their separate 163-versus-167 control
   before changing those numerals. Keep unrelated preference item-163 and the
   320 app-surface count unchanged. Invalid parsing/source drift is INVALID, not
   RED.
2. For acp, codescan, op and setup only, the first rendered summary paragraph
   in each CLI section and search row must exactly equal its existing JSON
   declaration. Use existing HTML parser helpers, not a second runtime CLI
   generator. Do not execute commands merely to illustrate them.
3. After the actual static RED, add only those four headings and four search
   rows, using the existing markup convention and current declaration text.
   Keep every existing command summary/target, provider claim, article,
   metadata date/source and reviewed contract unchanged. Explicit scope notes
   disclose that this is a four-command declaration/target addendum, not a
   whole-handbook review or installed/runtime capability certification.
4. Run authored counter-controls that remove each added heading, misroute each
   search target and alter each of the eight summary copies. Every mutation
   must cause its named assertion to fail. Duplicate-owned-row and undeclared
   command-row controls must also fail; a same-ID nonheading element must not
   substitute for an actual h1..h6 command heading. An unrelated-heading opposite
   remains healthy. If added after HTML treatment, this is a checker-instrument
   qualification, not a new historical documentation failure. The same unmutated checked-in documents must pass.
5. Capture the existing full reference verifier's error identities before and
   after the narrow repair. Require owned CLI missing-target/summary errors
   to disappear while all unowned errors remain disclosed. Capture the
   freshness checker result separately; no global PASS, no error suppression,
   no blanket hash/date/source restamp or manifest-format expansion.
6. Existing pure reference-quality fixture tests and pure Node search tests
   may run after root's bounded grant. No owner browser, private Chrome,
   LaunchServices, native build, network, site publication or screenshot claim.
   Scripted static target/text checks qualify this copied markup's scope;
   layout, focus and dynamic browser behavior are not newly certified.
7. Exact source scope: `gallery/reference-cli.html`, `gallery/reference.html`,
   new `scripts/test_777_reference_cli_coverage.py` and this document. Do not
   regenerate JSON/man/CLI help or rewrite `docs-review.json` or
   `reference-coverage.json`. Root owns the roadmap and integration.

## Actual discriminator, narrow change and matching evidence

The original checker method actually observed eight missing-target errors:
one heading and one typed CLI row for each of acp, codescan, op and setup.
The separate visible group-count assertion failed on 163 versus 167 before
HTML treatment. After the four targets were added, five other frozen numerical
copy assertions failed on the still-existing 163 description/lede/tile/coverage
claims, before those numerals were changed. These are distinct staged controls,
not one invented all-at-once historical run.

Independent review found that the first checker accepted a nonheading element
carrying the expected ID and summary. Four authored same-ID div substitutions
on the already treated source actually defeated that weak checker. Its heading
predicate now requires an actual h1..h6 element, and the same four controls pass.
This is a checker-instrument qualification; no historical HTML is claimed to
have used those invented divs.

The change adds four CLI h3 sections, four typed search rows and two explicitly
scoped addendum notes. It changes only six existing numerical copies: the CLI
group count plus the three CLI description/lede copies, index chapter tile and
index coverage sentence. Subtracting the additions and reversing those exact
six count edits restores both original HTML files byte-for-byte. Existing
sections/rows, the unrelated preference item-163 and 320-surface count remain
intact. JSON declarations, docs-review.json, reference-coverage.json and every
review date/source field are unchanged.

Final matching passed 10 methods, zero failures/errors/skips, including 25
authored negative mutation cases (four missing headings, four search misroutes,
eight summary-copy mutations, four nonheading substitutes, four duplicate rows
and one undeclared row). The unrelated-heading opposite stays healthy. The
existing pure reference-quality fixture suite passed 15 methods; the existing
pure Node search checks passed. These are scripted static lookup/text checks,
not newly observed browser layout, command execution or installed behavior.

The first Python 3.14 unittest failure reporter itself crashed while rendering
an intended AssertionError; a minimal stock unittest negative reproduced that
reporter failure without repository imports. That invocation remains INVALID.
A private result class then changed exception text formatting only (type and
message, no traceback), calibrated one failing and one passing stock case, and
reported the identical source method as one FAIL/zero errors with the eight
missing targets. A first private runpy attempt with an absent scripts import
path also remains INVALID (zero tests); the corrected private import path did
not change the shipped checker. Matching used the calibrated formatter without
changing assertions, result counts or exit semantics. No interpreter or system
file was modified.

## Global checks remain nonaccepting

The full reference verifier's error list decreased from 36 to 23: precisely
the eight owned missing-summary copies, four missing targets and command-set
mismatch disappeared. The following **unowned error identities remain exact**:

- `reference-cli.html: rendered CLI summary changed for ack`
- `reference.html: rendered CLI summary changed for ack`
- `reference-cli.html: rendered CLI summary changed for agents`
- `reference.html: rendered CLI summary changed for agents`
- `reference-cli.html: rendered CLI summary changed for approve`
- `reference.html: rendered CLI summary changed for approve`
- `reference-cli.html: rendered CLI summary changed for fleet`
- `reference.html: rendered CLI summary changed for fleet`
- `reference-cli.html: rendered CLI summary changed for mcp`
- `reference.html: rendered CLI summary changed for mcp`
- `reference-cli.html: rendered CLI summary changed for reminders`
- `reference.html: rendered CLI summary changed for reminders`
- `reference-cli.html: rendered CLI summary changed for skills`
- `reference.html: rendered CLI summary changed for skills`
- `reference-cli.html: rendered CLI summary changed for workbench`
- `reference.html: rendered CLI summary changed for workbench`
- `undocumented app surface: control:RolesSettings:Picker:When a chat turn would demote`
- `undocumented app surface: control:SettingsWindow:Button:Import projects from a folder…`
- `undocumented app surface: control:SettingsWindow:Button:Preview selected Cursor files…`
- `undocumented app surface: control:SettingsWindow:Button:Read an imported archive…`
- `undocumented app surface: control:SettingsWindow:Picker:Toolbar style`
- `undocumented app surface: control:SpeechPlaybackSettings:Button:Refresh voice list`
- `undocumented app surface: preference:SettingsWindow:toolbarStyleRaw`

The full freshness evidence remains 51 changed-file diagnostics plus one
claimed-source contract mismatch for cmd/commandem/cobracmd.go, all with the
same before/after identities. Capture processes exited zero because they
successfully serialized error lists; that is not a successful global gate.
The broader handbook is neither freshly re-reviewed nor certified by this unit.

No browser, Chrome, native build, provider request, publication, runtime command
or generated-CLI regeneration was performed. All bounded checker processes
terminated naturally with owned groups absent and no timeout or signals.
