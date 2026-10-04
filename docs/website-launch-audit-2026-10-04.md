# Website launch implementation and verification

Mission 645 (`m-95d85e06`). Local source/build only, not a deployment report.

## Implemented

The site now builds 28 explicit pages (including its 404), up from eight:
six detailed workflow guides; provider capabilities; troubleshooting;
release availability and development notes; support and contribution;
a research center and two dated reports; the Journal and four articles.
RSS and sitemap derive deterministically from reviewed publication inputs.
Arbitrary HTML, drafts and future-dated articles do not become build inputs.

Shared navigation is visible at narrow widths. Guides keep semantic headings,
prerequisites, steps, scope, expected outcomes and recovery; native HTML flows
explain account identity, saved panes, gate evidence and research boundaries.
Mobile TOCs initially collapse and remain expandable; all content is available
without JavaScript. Unversioned screenshots no longer use immutable caching.

Catalogs preserve bundled entries while community refresh is unavailable.
Clipboard rejection/absence reports failure, not success. Remote artifact
source is not misrepresented as complete or reviewed. Registry requests use
the same-origin proxy; public hosting configuration is a separate gate.

## Verification and retained negatives

| Check | Observed result and scope |
| --- | --- |
| `make site-verify` | 28 pages, source/build links and fragments, RSS/sitemap equality, 10 link/publication/JS fixtures and 7 freshness fixtures pass. |
| Real Chrome browser gate | 60 default-palette/offline/search captures plus 4 deterministic light-palette captures pass; true 320/390/1280 metrics, DOM focus, TOC behavior, metadata and console diagnostics. |
| Real CLI examples | 19 existing isolated workflows plus verification-help flags pass; no provider sign-in or model turn launched. |
| Mobile Lighthouse | All 27 indexable pages score 100 accessibility and 100 SEO after the corrections below. Six full-category pages score 100 best practices and 99–100 performance. |
| Authored light palettes | Six representative Lighthouse pages score 100 accessibility and SEO. Four browser fixtures prove light CSS delivery; light and dark pixels inspected. |
| Full Go/e2e and vet | Passed locally; mandatory commit gates remain required before landing. |
| Installed CLI | SHA256 remains `5d011b6ffebde7ef4096bbca41570b3872ded3fd6273d16ed596ac2ea2732d12`; no replacement, app install or study mutation. |

The light fixtures suppress only the authored dark media override, rather than
pretending to test actual OS theme switching. Local registry responses are
explicitly empty fixtures; scores are not production registry health evidence.
Automation does not certify full WCAG compliance or human screen-reader/task
finding. Mission 637's human acceptance stays open.

Initial Lighthouse caught two regressions in newly added explanatory links:
homepage accessibility 95 and Playground 96. Both failed `link-in-text-block`:
`main.wrap > section#evidence > p.fine > a` and
`section.block > div.sec-head > p.sub > a`. The links had only color separation
(1.23:1 and 1.32:1 against surrounding text). The correction underlines inline
text links; focused real Lighthouse reruns score 100, with no remaining binary
issues. Initial failure summaries/selectors are retained here; final JSON and
screenshots are local `/tmp/commandem-645-*` evidence, not published artifacts.

Earlier negatives are preserved in the design: inherited external registry
configuration correctly refused the build, premature browser navigation failed
on missing output, and content edits correctly tripped review hashes before
deliberate review updates. No test or stale-review rule was weakened.

## Remaining release decisions

- Owner approval for publication/deployment and the exact public source scope.
- Disable unwanted Cloudflare Insights injection; verify actual live CSP,
  clean URLs, Docs/Journal/RSS, caching and all three registry kinds after deploy.
- Provision and test a private security-reporting route. No mailbox or SLA invented.
- Approve actual public versioned artifacts before enabling downloads, signing
  or notarization claims. Local pre-release builds are not public releases.
- Complete separate human task-finding, screen-reader and provider acceptance.

The research reports are historical snapshots, not live study status. The Codex
pilot's null contrast and scoring audit's unadjudicated rows stay visible;
providers, arms, reset/kept modes and amendments are never pooled for promotion.
