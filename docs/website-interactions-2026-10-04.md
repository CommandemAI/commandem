# Website interaction audit, October 4, 2026

## Trigger, evidence and mechanism

The owner rejected the live mouseover treatment. A real-Chrome baseline sampled
seven interaction targets at 1280 and 390 pixels in both actual browser themes.
It reproduced moving homepage buttons, moving/fading Playground buttons and
category rails recolored on Marketplace and Recipes cards: 16 target cases
across those four pages. Journal hover pixels also show an accent border,
colored title and accent shadow competing with the reading hierarchy.

The mechanism is not a browser defect. Independent legacy hover rules translate
buttons, fade them, recolor the entire catalog border and add an editorial card
glow. The preceding contextual-link work did not replace those interactions.
These observations justify this bounded fix; they do not establish which effect
alone prompted the owner's judgment.

## Change

Both stylesheet families now use the same stationary interaction policy:
160-millisecond, explicit color transitions; neutral card tint and border;
stable category rails and title colors; no button translation, fading or accent
shadow; and a small current-page marker. Primary, secondary and destructive
actions retain distinct hover and pressed states. Editorial keyboard focus uses
one card boundary instead of two competing outlines. Selected and disabled
controls retain their states. Reduced motion removes transitions. Pointer hover
effects are gated to a fine pointer that supports hover.

The authored page layouts, palettes, offline links, subtle prose cues and content
remain. Built stylesheet URLs still derive from their contents, so this change
does not rely on purging the custom domain's old mutable CSS cache.

## Verification and limits

Evidence is local under an owned `commandem-site-interactions-*` directory.
The reproducible checker is `scripts/check_site_interactions.cjs`.

The final local pass succeeds on 28 page/theme/viewport cases, each measuring
navigation and a representative target, keyboard focus and reduced motion.
It also verifies stationary pressed feedback on homepage actions and unchanged
disabled/selected Playground controls. All cases have zero browser errors.
Deliberate moving-button and category-rail regressions are rejected for their
specific causes. Both stylesheet families contain the exact same policy.

The existing hierarchy suite passes 25 cases, including 320-pixel layouts,
plus four deliberate underline/focus/card-hit regressions. All 39 static pages,
21 publication fixtures and seven freshness fixtures pass. Representative
Lighthouse audits on Home, Docs, Journal and Marketplace score 100 for
accessibility, SEO and best practices; measured performance is 100 except
Marketplace at 99. These are local, empty-community-registry fixtures.
Desktop/mobile hover screenshots in both palettes were inspected.

Published to the existing Cloudflare Pages site as deployment `5142cf79`,
bound to landed source `e5fbdee824ad7900e2226775222f9c20dda7f0a9`.
The landing rewrote the original `676bbee4` commit identity without changing
the website tree. The first deployment (`6480c07d`) used the original identity;
it was reissued with the landed identity, uploading zero additional assets.

All 39 public HTML bodies and both content-versioned stylesheet digests match
the reviewed build on `commandem.app`. The complete 28-case pointer/theme/
viewport suite also passes live with zero browser errors, including focus,
reduced motion, pressed actions and protected Playground states. Live desktop
and narrow screenshots were inspected. The installed study CLI's SHA256
remains unchanged. No private-origin push or app installation was performed.

The first pointer checker aimed at the center of a wrapped inline link's union
rectangle on narrow screens, missing its actual line boxes. That was an
instrument failure, not evidence of a product defect. The revised checker uses
the first client rectangle. No website change was made to explain that miss.

Automated accessibility scores and browser contracts are not a professional
human usability grade. Mission 637's human acceptance and Mission 647's broader
hosting/screenshot-cache work remain open. No app build, installed CLI refresh,
account change, experiment edit or public source publication is part of this
website-only slice.
