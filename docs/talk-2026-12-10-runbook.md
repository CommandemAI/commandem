# Capstone talk runbook, 2026-12-10, 5 pm ET

The final screenshot set is locked at 3 pm ET. This runbook covers the live
demo, its setup, the fallbacks and the two known issues to avoid on stage. It
is operational only; it claims nothing the code or capture docs do not show.

## Demo order

Total live time target: about 8 minutes, then questions. Say the one-line
purpose of each screen before touching it.

1. **Bridge.** The live screen: running work and health, fixed in place.
   Point at what needs the owner. Say: "One screen across every registered
   project."
2. **Admiral and the Admiral's Guard row.** Open the Admiral panel. The Guard
   row (compact role icons under the "Admiral's Guard: N active" line) shows
   only when a standing squadron is open, so check this in setup. Say: "One
   orchestrator above the work; the Guard is its standing squadron."
3. **Chat.** Open one project chat tab. Send one short prompt, or show a saved
   conversation if the provider is slow. Say: "Chat is the main function; it
   gets checks and receipts like queued work."
4. **Plan, then a Mission.** Open Plan, then one Mission page (spec, tasks,
   work, issues, evidence). Say: "Done always says how it is known."

Keep the fleet words exact: Bridge, Admiral, Plan, Mission, Review. Do not say
Team, Swarm, Runs or Monitor, and never call the Admiral "Commander".

## Exact commands

Run these in a terminal before the talk, not on stage, unless noted.

```bash
commandem workbench ls Commandem          # confirm no lane is mid-merge
commandem status                           # what needs you across projects
commandem archive --list                   # confirm personal projects are hidden
commandem theme show                       # active custom theme, if any
commandem prefs --json | head -40          # effective preferences
commandem squadron ls Commandem            # an open standing squadron for the Guard row
```

Capture a window on demand (also the fallback proof, see below):

```bash
open -g 'commandem://diagnostics/capture-window'
ls -t ~/Library/Application\ Support/Commandem/diagnostics | head
```

The capture route writes into the app's diagnostics directory (a
`window-latest` image there). If any command above prints an error, note it and
move on; none is needed for the live flow itself.

## Setup

- **Midnight theme.** Owner decision 2026-11-17: Midnight is the demo theme.
  In the app, open the theme picker and choose Midnight (a dark preset with
  the indigo accent). Do not rely on a saved theme from earlier; look at the
  window and confirm lavender and indigo chrome.
- **Hide personal projects.** Archive them so they leave the status views:
  `commandem archive <pattern>` for each, and restore afterward with
  `commandem archive --restore <pattern>`. Then confirm the Bridge and the
  project switcher show only demo-safe projects. If you prefer a fully
  fictional fleet, use the Harbor example workspace
  (`scripts/demo_workspace.py`, see `docs/design-seeded-demo-workspace.md`);
  it is a separate local instance with no real data, and it is what the
  screenshot gallery set was captured from.
- **Close private tabs.** Close every chat tab, terminal tab and editor tab that
  names a personal project, an account, a token or a private repo. Check the
  tab strip, the Admiral panel history and any open Settings page.
- **Cost and account figures.** Hide or avoid the usage and spend views on
  stage; do not open Settings accounts.
- **Do not take the desktop mid-talk.** Close other apps, turn on Do Not
  Disturb, and keep the display mirrored at the projector resolution.

## Fallbacks if something fails live

The locked screenshot set lives in `gallery/shots/` (files `cw-bridge`,
`cw-chat`, `cw-plan`, `cw-review`, `cw-overview`, plus `-expanded` and `-dual`
variants and `cw-state-*` states) and in the capture output directory named in
`orchestration/beta-screenshot-refresh.md` (`orchestration/beta-screenshots/`).
Keep a folder with these open in Preview, in demo order, before the talk.

| Failure | Do this | Say |
|---|---|---|
| App frozen or beachballing | Switch to the screenshot for that step, then relaunch from the app's "Relaunch to update" or the Dock | "The app is a thin shell over a Go binary, so a relaunch loses nothing. Here is the same screen from this morning." |
| Admiral panel empty or no Guard row | Show the Admiral shot from the capture directory | "The Guard row only appears with an open standing squadron; here it is populated." |
| Chat provider slow or errors | Open a saved conversation, or show `cw-chat` | "A live provider turn can take a while, so I will show a recorded one." |
| Plan or Mission blank | Show `cw-plan` and the Mission shot | "Plan holds each agent to its Mission; this is the same page." |
| Wrong theme or personal data visible | Stop, switch to the screenshots, fix after | Say nothing about the cause; move on |
| Network or provider outage | Everything runs local; narrate over the screenshots | "Orchestration state stays on hardware the owner controls." |

Never say "verified" about a demo state unless the Mission shows a verifier
result. The Harbor data has no fabricated passed receipts, spend or live
agents; say "example data" when it is on screen.

## Known issues to avoid on stage

- **Screenshot paste in the Admiral chat.** Pasting a screenshot into the
  Admiral chat is unreliable today. Use drag and drop of the image file onto
  the composer instead, or skip the image entirely.
- **The hide button.** The pane hide button has been changed and redone
  several times today (the hide-arrow and pane-visibility lanes are still
  open). Do not click it on stage; leave the project pane as set up. If the
  pane is hidden by accident, relaunch rather than fight it.
- Do not run `make live-snapshots`, a Swift test batch or any UI test on the
  presentation machine: they take focus. UI checks run in the Tart VM only.
- Do not install or relaunch a new build after 3 pm. The locked set and the
  running app must match.

## Checklist: T-60 minutes (4:00 pm ET)

- [ ] Running app start time is later than the installed bundle time (a build
      never restarts the app); relaunch once if not.
- [ ] Midnight theme is on; window looks right at projector size.
- [ ] Personal projects archived; private tabs closed; no account or spend
      view open.
- [ ] An open standing squadron exists so the Guard row shows in the Admiral
      panel.
- [ ] Walk the four demo steps once end to end; note anything slow.
- [ ] Screenshot folder open in Preview in demo order (locked set from 3 pm).
- [ ] `commandem status` and `commandem workbench ls Commandem` are quiet; no
      lane landing or installing during the talk.
- [ ] Laptop on power, notifications off, display mirror tested, spare
      adapter at hand.

## Checklist: T-10 minutes (4:50 pm ET)

- [ ] Open the Bridge on the Midnight theme; nothing personal visible.
- [ ] Admiral panel closed and ready; Guard row confirmed once, then close.
- [ ] One chat tab ready with a short prompt typed, not sent.
- [ ] Plan open on the demo Mission.
- [ ] Do Not Disturb on; other apps quit; no pending update prompt.
- [ ] Screenshots reachable with one keystroke (Preview window behind the app).
- [ ] Remember: drag and drop for images, do not touch the hide button.
- [ ] Deep breath; first sentence is the Bridge line.
