# Website visual polish audit

Mission 648 responds to the owner's criticism of the deployed link styling.
The inspected desktop Journal and mobile Docs screenshots show permanent
underlines in primary navigation, article titles, breadcrumbs and outlines.
The mechanism is explicit in `site.css` and `content.css`: broad link rules
failed to distinguish structural navigation from links embedded in prose.

## Changes

Both page families now use spaced navigation controls with a bordered current
section. Journal and reference cards use foreground titles, directional cues,
expanded hit areas and focus feedback. Page outlines use a quiet vertical rule;
breadcrumbs and footer links have no permanent underline. Sentence-level links
keep a thin, subdued underline that strengthens on hover. The implementation
uses the existing palettes and system fonts, respects reduced motion, and adds
no remote assets, storage, telemetry or dependency.

The initial 320-pixel capture wrapped navigation onto three rows. A tighter
mobile type/spacing rule keeps every link visible within a two-row layout,
with 40-pixel-high targets. A browser height assertion guards this regression.

## Retained negative results

The first real-browser control failed on the deployed-style navigation, before
the CSS changes. The initial revised run caught an actual specificity error on
Docs' breadcrumb and a missed `aria-current="location"` case on reference
chapters. Both were corrected in the stylesheets. The first negative-control
assertion wrongly treated an expected browser diagnostic error as a test
failure; it now requires HTTP 200, a failed result and the exact intended cause.

Immediate focus checks intermittently failed while pages were settling. The
test now waits 150 ms and requests visible focus explicitly; three repeated
focused runs pass. Diagnostic output retains document/element focus and the
computed outline rather than obscuring any recurrence. This is not a claim
that a visual redesign fixed a proven application focus bug.

## Verification scope

`make site-verify` passes: 39 pages with intact local references, 17 site and
coverage fixtures, shared JavaScript controls and seven freshness fixtures.
Only the two reviewed stylesheet digests changed; product contract dates and
source identity were not blindly refreshed.

Desktop Journal, mobile Journal, desktop Docs and the light Reference index
were inspected as actual Chrome PNGs. Final browser and accessibility evidence
is recorded below after completion. Automated checks do not close Mission
637's human task-finding or screen-reader acceptance.

The work stays in the website workbench. No installed app/CLI, agent accounts,
model, experiment root, scorer or container is changed. The study CLI remains
at its recorded SHA256. Website publication does not make the repository public.
