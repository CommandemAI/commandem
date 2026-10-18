---
mission_id: m-3f312136
---

# Composer and Roadmap surface parity

The owner reported that the rounded composer looked good but its color differed from Roadmap. The toolbar/composer redesign had reused the toolbar native-glass backing for the whole composer. That selected the toolbar surface role and then mixed it through native material. Roadmap health cards instead paint the elevated role directly, falling back to secondary at six-percent opacity over the pane base.

The composer contains metadata, editor and actions, so its whole container now uses that same raised-card role and fallback over the pane base. Toolbars retain the surface role. A valid authored toolbar ground paints directly instead of being mixed through glass; System Default toolbars retain native glass. The composer retains its radius, contrast border and live focus outline. Input, draft, IME, layout and press behavior are unchanged by this unit.

Before treatment, all five existing palette checks passed. A new actual-native-track check failed twelve assertions for authored ground opacity and material visibility, while native reset and explicit accessibility controls passed. The valid two-case production-component pixel baseline failed all six interior comparisons: maximum-channel differences were about 3.20 RGB8 for System Default light and 28.21 for a synthetic theme with deliberately different surface roles. The same checks after treatment measured zero at every patch in both cases.

Three earlier observer attempts are retained as INVALID, not product failures: the full lazy Roadmap did not publish the health-card AX group, and a later static fixture incorrectly required the editor not to be its own window responder. The repaired comparison mounts the exact production healthStrip method beside the exact composerBox, over the real detail-pane ground, using actual WindowServer captures. It does not claim to verify full Roadmap navigation or live chat lifecycle. Geometry, uniformity and capture-source failures remain separate from semantic color failures.

`ComposerRoadmapColorTests` is opt-in with an explicitly isolated HOME/support/TMP launcher and captures only synthetic owned windows. It compares three fixed interior patches per component at a three-level RGB8 tolerance. `ChromePaletteAndTrackTests` covers actual native paint, authored fallback and reset, intended appearance and accessibility opposites. Live controls then found a second mechanism: a surface-only theme change refreshed the project track but left the same chat track on its old ground (three failed comparisons; forty-five healthy controls passed). The chat host read the generation, but its representable received unchanged accent/style/dark inputs. Carrying generation explicitly across that boundary now repaints the track without rebuilding its native chips. The repaired same-host sequence passed all 48 comparisons with exact native identities and fixed patch positions. Default dark also matches at zero delta.

An annotation-writer defect was retained separately: named/custom color-space writes produced unchanged images. The final necessary focused run uses guarded RGB8 pixel annotations, requires different annotated bytes, and retains raw captures independently. Earlier numeric samples and native-ground graphs are not relabeled as successful annotation delivery.

Existing composer snapshot 21p remains the canonical fixture for the changed view.

Evidence lives in the local orchestration evidence directory named codex-toolbar-composer-theme-parity-20261018. Source and process receipts, invalid attempts, baseline, candidate captures and independent committee reviews are retained there. No provider calls or owner-window capture were used. Further integration and installation evidence is recorded separately; a source-level or fixture result does not claim that an already-running app has loaded new code.

Final release qualification: the unfiltered native run retained the exact prior test inventory plus four new methods: 3,653 passed and 51 expected skips, with no failures. All 1,145 native source pins survived whole-main adoption; 22 smoke checks passed on the adopted candidate. Normal integration and the standard signed installation completed at 66fd3da3 with full package equality, ARM64 and persistent identity checks. The existing app process remained alive; this verifies installation, not activation in its already-running UI.
