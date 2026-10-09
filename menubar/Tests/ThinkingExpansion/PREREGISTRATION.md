# Thinking-message expansion regression

Trigger: the owner cannot expand truncated Codex thinking updates.

Observed source chain: settled thinking previews at 280 characters and emits a
`tool` link, but the production `TranscriptDocView.Coordinator` consumes that
link without invoking a handler. The view supplies only body-fold state, with
an empty tool-expansion set. The alternate expanded branch also slices thinking
at 6,000 characters, so it still cannot show the entire stored update.

Criteria written before the regression run:

1. Build the actual thinking fragment, extract its real link, and invoke the
   production NSTextView delegate. A long update must toggle its own body-fold
   state once. The unchanged renderer must fail this criterion.
2. Render using the state delivered by that click: both the first text and a
   marker beyond 6,000 characters must be present, with no named elision. A
   second click must collapse it and remove the tail again. Stored text is
   unchanged throughout.
3. A short update has no expansion link and renders in full. Expanding one
   update does not expand a different update. Existing tool output remains
   capped and its action vocabulary remains `tool`.
4. An actual NSTextView with the built attributed document must accept the
   delegate-driven toggle and show the changed text-storage content. This is a
   native renderer check, not a physical mouse/TCC or installed-app claim.

Keep default thinking previews and the live token-rate cap. Only an explicit
settled-message expansion opts into rendering the full stored text; no provider
data, summaries, accounts, sessions, or user privacy settings change.

## Baseline result

The unchanged renderer ran all four controls: two passed and two failed, with
ten assertion failures. The actual native delegate returned false for the
thinking `tool` link and delivered zero fold callbacks. This corrects the
initial source wording above: the link was unhandled, not consumed. Short
thinking and bounded tool output passed. The raw baseline log is retained at
`/private/tmp/commandem-thinking-expansion-baseline.log`.

## Corrected focused result

The corrected renderer passed all 29 selected tests: the four new native
delegate/document controls and the unchanged transcript action/tool-run suites.
The native NSTextView shows both markers of the full update beyond the old cap,
then hides the tail again after a second delegate click. Only the selected
message expands; short updates and capped tool output retain their contracts.
Raw result: `/private/tmp/commandem-thinking-expansion-corrected.log`, exit 0.

The default live streaming budget remains unchanged. These controls do not
claim physical mouse/TCC delivery or that the owner's running binary is already
updated. Normal full commit gates and installation are separate acceptance steps.
