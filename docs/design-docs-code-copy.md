---
mission_id: m-b798b96e
---

# Documentation code-sample copying

The owner could not copy documentation examples with visible acknowledgment.
Source inspection confirms plain pre/code samples on eight pages; only the
Marketplace and Gallery load the existing clipboard/status helper. This is a
wiring omission, not evidence that a browser clipboard permission failed.

Enhance each nonempty main pre/code sample with one native Copy button outside
the original pre. Use the existing shared helper, not a second clipboard path.
Copy exact code.textContent, preserving whitespace and excluding controls.
Never execute examples, contact an agent or persist clipboard content.

Show Copying while the write is pending and Copied only after it resolves.
Show Copy failed on rejection or a missing API, with manual-copy instructions
announced in a polite live region. Keep failures visible until another attempt.
Successful feedback returns to Copy after 1.8 seconds. Cancel the old reset
before another attempt, retain the original button label and prevent concurrent
writes. Native controls remain keyboard accessible, stationary and touch-sized.

Both stylesheet families retain their palettes and existing focus policy.
Controls are progressive enhancement: original snippets remain selectable
without JavaScript or clipboard access. Toolbar/status text must not contaminate
the handbook search. Source and built file previews keep relative links.

## Acceptance

Run hermetic success, missing/denied clipboard, pending, repeated-click and
failure-to-success controls against the actual shared helper. The publication
check rejects code samples without the shared script in source or dist.
Use real isolated Chrome to prove one button per sample, exact snippet copying,
idempotence, keyboard access, manual selection without JavaScript, both palettes
and narrow layouts. Inspect rendered screenshots and retain failed checks.

Website publication stays scoped to the previously approved static website.
No installed app/CLI change, repository visibility change, provider turn or
experiment intervention is part of this work. Automated browser checks are
not physical-device or screen-reader usability certification.
