# Documentation code copying, October 4, 2026

Mission 651 (`m-b798b96e`). The owner asked why sample code lacked a Copy
button with clicked-state feedback. The existing clipboard helper was wired
only to Gallery/Marketplace dialogs. Eight documentation pages contained
plain pre/code samples without that helper. This convicts a wiring omission,
not a browser permission problem.

## Change and boundaries

Every nonempty main pre/code sample on those pages gets one native Copy
button. The toolbar and pre-existing live status region are outside pre, so
copying preserves exact code.textContent and handbook search excludes feedback.
Copying indicates a pending write; Copied appears only after success and resets
after 1.8 seconds. Copy failed persists until another attempt and announces
manual-copy recovery. A per-button guard prevents concurrent writes and cancels
older feedback timers. Pending uses aria-disabled/aria-busy rather than native
disabled, keeping the control focusable. Errors do not expose browser details.

Original samples remain readable and selectable with JavaScript disabled.
Both palette families use stationary, 44-point-high controls. Source preview
keeps relative script links. Built pages bind shared script and stylesheet
URLs to reviewed byte digests, and the publication check rejects unversioned
or stale controller URLs and missing code-copy wiring.

No example is executed. No app/CLI install, provider invocation, experiment
root mutation, source publication or repository visibility change occurs.
Website publication is scoped to the owner's already approved existing site.

## Verification and retained negatives

- `make site-verify` passes: 39 pages, 25 static/control fixtures and seven
  freshness fixtures. Only reviewed website hashes changed; product contracts
  and their source metadata remain bound to `28f803ae`.
- Focused Go website/CLI e2e checks pass. Their opt-in broad browser tests were
  not enabled; the actual new-control browser suite below supplies UI evidence.
- Real isolated Chrome passes 41 observations with 39 PNG captures: all eight
  pages in dark/light at 1280/390, pending/success/denial/missing API/retry,
  repeated timers, exact text, idempotence, stable geometry, native Space/Enter,
  a real synthetic clipboard roundtrip, uncontaminated Docs search and three
  no-JavaScript/manual-selection checks. Screenshots of both success and failure
  in narrow dark/light layouts were inspected.
- Docs scores 100 in all four measured Lighthouse categories; Guide-first-project
  automated accessibility and SEO both score 100. These
  are automated local checks, not physical-device/screen-reader acceptance.

The first build refused an inherited non-allowlisted registry endpoint. The
corrected build scrubs that environment input rather than broadening the
publication policy. The next gate rejected a source/dist mismatch because its
exact Docs comparator had not yet applied the new reviewed script-version
transformation; correcting that comparator retained exact parity checking.

The first two keyboard checks failed (one copy instead of two). An initial
focus-loss hypothesis was not proven. Instrumentation showed focus intact,
Space delivering a click, but simulated Enter delivering only keydown/keyup.
The verifier omitted character text. A focused RED/GREEN control now records
trusted keydown/keypress/click events for both keys after supplying text and
unmodifiedText. This was a verifier defect, not a convicted product defect.

Local browser evidence: `/tmp/commandem-docs-copy-final.J0HwGq`. Failed broad
checks remain in `/tmp/commandem-docs-copy.MJU9nK` and
`/tmp/commandem-docs-copy-fixed.lRdBdZ`. Keyboard RED/GREEN fixtures remain in
their task-owned temporary directories; no failed evidence was deleted.

## Publication

Pending the verified source landing and exact static asset publication. Live
checks must establish HTTPS clipboard behavior and current script/CSS bytes;
local success alone is not a deployed claim.
