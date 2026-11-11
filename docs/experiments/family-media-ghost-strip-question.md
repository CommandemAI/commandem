# Project header ghost strip: open product question

Trigger: the owner rejected the November 11 family-site capture review.

Evidence: `codex-family-media-20261111-r1/terminal-sc2qa5kl/captures/` contains a blurred band across both Chat and Overview project title/toolbar headers in `harbor-01-chat-overview-light.png` and `harbor-01-chat-overview-dark.png`; the light saved-history image also shows it. These ten images are rejected evidence, not publication assets.

The underlying renderer or window-lifecycle cause is unknown. The evidence so far is specific to the seeded demo capture path; it does not establish whether the ordinary application has the same defect. Underline toolbar styling did not remove the observed band, so the Glass toolbar was not convicted.

The coordinator approved omission of the entire project title/toolbar row only in strict DEBUG seeded capture mode. The omission leaves no reserved gap, is disclosed in the capture log and summary, and changes neither the ordinary app nor ordinary demo presentation. It is a capture configuration, not a product fix.

Required comparison: use the same built application in the existing ordinary live-snapshot harness with isolated support, fictional data, provider suppression and the complete header. Inspect an actual complete image once. A readiness, permission, completeness or capture refusal leaves ordinary-app presence unknown; it cannot prove absence. If reproduced there, keep the product bug open for a causal fix rather than considering the omission sufficient.
