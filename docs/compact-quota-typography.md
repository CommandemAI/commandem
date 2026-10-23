---
mission_id: m-534c131b
---

# Consistent compact quota numbers

The owner reported that the 5-hour and weekly quota numbers looked different.
On main `12ca46ac`, compact quota-chip percentages explicitly use 10pt semibold
and monospaced digits, while the separate composer weekly-meter percentage
inherits its parent's 9pt semibold font. Both numbers appear in the compact
composer family. This is a source-confirmed cross-surface difference. Within
one pair of chips, or one pair of expanded detail rows, both windows already
share their font; a tag-specific styling defect is not claimed.

The coordinator approved one shared compact numeric style. `Typography` now
names the existing 10pt semibold monospaced font. Both actual compact bodies
use small `Text` builders with that font. The meter's 7d tag keeps its existing
9pt label scale. Expanded detail rows, reset captions, tones, rounding, absent
percentage dots, unknown values and data selection stay unchanged. The tab
hover's existing caption-scale quota line gains monospaced digits.

Four new candidate tests compare the actual compact `Text` builders with the
shared font, including matched 55/55 and swapped 42/68 values. Same-glyph 9pt
and proportional-digit alternatives must compare unequal, proving the font
comparison discriminates. Rounding, unknown and overflow-label controls remain.
These APIs are new: their absence on the old tree is not a semantic red test.
Native compilation and test execution are delegated to the host.

The named `55a-compact-quota-type` snapshot uses the actual chip and weekly
meter controls with synthetic reports. Matched digits isolate font differences
from glyph shape; swapped windows and a missing weekly percentage check that
data differences do not become a font or availability claim. Its fixture can
be applied alone before treatment for a source-bound baseline capture. The
fixture never starts its chat, refreshes usage or calls a provider. New snapshot
expectation is additive; existing privacy and resizable cases must be preserved
when composing the host's Snapshot union.

Host acceptance requires the four candidate methods, existing quota/meter/hover
and smoke tests, and original matched/swapped/unavailable renders at native
size. Check the 76pt meter for clipping or overlap. Missing discovery, compile,
fixture or cleanup failures are invalid rather than a product result. The local
packet records source and patch checks only. Native acceptance, normal hooks,
integration and the owner's one combined app/CLI install remain host-owned.

## Source review after integration

Reviewed against `ef581497` on October 23, 2026: the later usage-clarity change
`911395fb` replaced the original `7d` tag with `Weekly`. Its label retains 9pt
semibold text; the percentage still shares the compact 10pt semibold monospaced
numeric style. The earlier tag description above records this unit's original
implementation, not the current label. This review makes no installed-runtime
or new native-test claim.
