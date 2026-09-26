---
mission_id: m-c1a010a3
---
# Mission 567: Browser-driven UI verification

## Trigger and evidence

`autopilot --verify` can prove a shell command passed, but it cannot prove that a
running web application answers successfully or renders without browser-side
JavaScript failures. `internal/webshot` already renders a URL through the Chrome
installed on the machine, so the missing piece is a verification contract rather
than a second browser stack.

A live Chrome probe on 2026-09-25 established one important boundary. Chrome's
command-line logging reports `console.log`, `console.warn`, and `console.error`
with the same `INFO:CONSOLE` prefix. Parsing stderr therefore cannot honestly
distinguish an error from ordinary diagnostic output. The verifier must use the
Chrome DevTools Protocol for severity and exception events, or state a narrower
claim.

## Product contract

Add an opt-in `autopilot --verify-url URL` gate. It composes with `--verify`: both
must pass before `AUTOPILOT_DONE` is accepted. A URL gate:

1. requires an absolute loopback `http` or `https` URL before the agent starts;
2. performs a bounded HTTP request, refuses redirects, and requires a 2xx response;
3. opens that URL in a fresh headless Chrome profile with non-loopback DNS
   disabled;
4. waits for the page load event and a short deterministic settle interval;
5. fails on DevTools `Runtime.exceptionThrown`, `console.error`, or a page with
   no meaningful rendered content;
6. writes a bounded PNG evidence artifact under Commandem's support directory;
7. returns a compact, content-bounded diagnostic to the agent so a failed gate
   can be repaired on the next turn.

Remote URLs require the explicit `--allow-remote-verify-url` opt-in, which is
shown before spawn and preserved in the receipt. Browser verification is
refused with `--sandbox`: the browser runs as a parent verifier rather than
inside the worker's Seatbelt profile, and silently composing those boundaries
would overstate the sandbox.

The gate verifies one page load. It does not claim that workflows were clicked,
that every route works, or that visual appearance matches a design. Those require
a later interaction/script contract rather than hidden heuristics.

## Architecture

Keep browser mechanics in `internal/webverify`. The package owns HTTP liveness,
the fresh browser process, DevTools event classification, evidence bounds, and a
structured result. `cmd/commandem/autopilot.go` only validates the flag, composes
the URL check with the existing shell verifier hook, and renders the result.

Use Chrome's local `--remote-debugging-pipe` transport so the check adds no
Playwright/Puppeteer service, listening port, or browser automation dependency.
The pipe is private to the child process. Continue using `webshot.ChromePath()`
for browser discovery so `COMMANDEM_CHROME` and the existing install guidance
stay canonical.

## Safety and failure semantics

- The URL is operator-authored verification input, never model-selected during
  the run.
- Timeouts, missing Chrome, non-2xx status, malformed DevTools messages, browser
  exit, JavaScript exceptions, and `console.error` all fail closed.
- Redirects are refused because they transfer navigation authority to a second
  origin. Diagnostics and console values are clipped before they reach prompts
  or receipts.
- Query and fragment values are used for navigation but stripped from logs,
  prompts, screenshots' receipt metadata, and durable evidence references.
- Browser verification never weakens `--verify`, pristine-test restoration, or
  verify-guard. When both gates exist they run in a fixed shell-then-browser order.
- The browser receives an isolated temporary profile and no user's cookies.
- Chrome's macOS process sandbox remains enabled; its helper process group is
  killed as one unit on completion or timeout.
- Browser evidence is capped at 50 PNGs in the dedicated support directory.

## Verification plan

- Pure tests pin URL validation, 2xx/non-2xx behavior, result formatting, error
  clipping, and shell/browser gate composition.
- Protocol-level tests pin `console.error`, warnings, exceptions, malformed
  events, cancellation/backpressure, and timeout behavior without launching a
  browser in the normal suite.
- A local hermetic server plus installed Chrome proves one success page and one
  JavaScript-failure page end to end. It uses no external network or model quota.
- CLI help/golden tests pin discoverability and the fail-closed contract.

## Completion boundary

This Mission closes when the one-page gate, evidence artifact, tests, and a live
local-browser proof land. Multi-page clicks, form interaction, authentication,
and design comparison remain separate future work because they require an
explicit script and credential model.

## 2026-09-26 audit correction

The first implementation accepted remote hosts by default and followed HTTP
redirects before launching a parent-process Chrome with `--no-sandbox`. That
made `--verify-url` an undisclosed egress path outside the unattended worker's
tool floor and OS sandbox. The corrected contract above is deliberately
fail-closed: loopback by default, no redirects, no browser verifier under
`--sandbox`, explicit remote opt-in, network scope and verdict in receipts, and
bounded/cancellable browser evidence. This correction narrows the original
claim; it does not assert that Chrome flags alone form a general network
sandbox for opted-in remote pages.
