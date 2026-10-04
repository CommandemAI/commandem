---
mission_id: m-2e9eae98
---

# Website interaction system

The owner rejected the live mouseover effects after the contextual link polish.
The source still contains independent interaction systems: homepage buttons
translate without a transition, Playground buttons translate and fade, catalog
cards instantly recolor every border (including their kind indicator), and
editorial cards add an accent-colored shadow. These are confirmed rules, not
proof that one rule alone explains the owner's judgment.

Keep targets stationary. Use short, explicit color transitions, neutral card
surfaces, a modest border change and a restrained current-navigation state.
Keep card titles readable, kind rails intact and primary actions distinct.
Hover must not underline a whole card or paragraph. Preserve the subtle prose
underline, visible keyboard focus, selected filters and disabled controls.
Apply pointer hover only to devices that support hover. Reduced motion removes
transitions without removing state feedback. Do not animate layout, opacity,
position or accent glows. No new dependencies or generated imagery are needed.

The two existing stylesheet families receive the same interaction policy;
their different page layouts and palettes remain intact. This is visual work,
not new product claims, app installation or experiment activity.

## Acceptance

Use real Chrome pointer events to measure before/after geometry, decoration,
background, border, shadow and transition properties on navigation, homepage
actions, Docs tiles, Journal cards, catalog cards and Playground controls.
Inspect screenshots in both palettes and narrow viewports. Verify keyboard
focus, reduced motion, selected and disabled controls. A deliberate movement
regression must fail the same browser check. Run publication/freshness checks
and representative accessibility audits. Publish only the reviewed static
assets with content-versioned styles and confirm their live behavior.

Automated checks establish these contracts, not a human usability grade.

Reproduce the pointer checks after `make site-verify` with
`node scripts/check_site_interactions.cjs /tmp/<owned-evidence-dir>`.
The optional `--live` checks the existing public domain; `--observe` captures
the old behavior without treating its failures as success. Local mode includes
deliberate movement and category-rail regressions that must be rejected.
