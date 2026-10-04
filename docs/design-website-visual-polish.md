---
mission_id: m-028227a0
---

# Website link hierarchy and visual polish

The owner found the newly deployed website visually unfinished, particularly
its underlined navigation. Desktop Journal and mobile Docs screenshots show
that primary navigation, card titles, breadcrumbs and page outlines compete
with prose links. Both stylesheet families apply broad underline rules.

## Link treatment

Use restrained navigation pills with a visible current-page state. Card titles
use normal foreground text, clear hover treatment and generous spacing. Page
outlines, breadcrumbs and footer navigation are structural links, not prose;
they should not have permanent underlines. Links embedded in sentences retain
a subtle underline, with stronger hover and keyboard-focus feedback.

Keep the authored light and dark palettes, existing content, offline links and
search behavior. Respect reduced motion. Do not change product claims, app
binaries, experiment resources or the site's hosting/security configuration.

## Acceptance checks

Real-browser checks must distinguish structural and inline links, preserve
visible keyboard focus, and reject restored blanket underlines or hidden prose
link cues. Inspect desktop and narrow mobile screenshots in both palettes.
Run the static publication/freshness gates and automated accessibility checks.
These checks establish implementation behavior, not human usability acceptance.
