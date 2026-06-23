# Polaris — live test checklist

Things that can't be verified headlessly (interactive PTYs, real chat
streams, theme rendering) and need a human at the running app. Build +
install is already done (`./menubar/build.sh release install` →
`/Applications/Polaris.app`); **quit and reopen Polaris** before testing so
the new binary is live.

> Working checklist, not a committed doc. Delete or gitignore when done.

---

## Themes + Accessibility  (commits 3b74766, ea38b9c)
- [ ] Menubar → **Settings → Appearance**: flip **Mode** (Auto / Light / Dark) → whole window re-themes live.
- [ ] **Accent** picker → buttons, selections, cursor change color app-wide.
- [ ] **Theme presets** (Midnight / Forest / Sunset / Rose / Graphite) apply mode + accent + bubble in one click.
- [ ] **Settings → Accessibility**: High Contrast presets + color-blind presets apply.
- [ ] **"Color-blind-safe status colors"** toggle → pass/fail, monitor up/down, agent done/failed flip green/red → blue/vermilion (check a failing project's ✗).

## Chat parity  (283ae77, 7d39032, 1663aa7, e678f23, 0406c31, 485987a)
- [ ] **Interrupt**: while the agent is generating, hit Stop → it halts near-instantly (not after the turn finishes).
- [ ] **Edit & rewind**: right-click one of YOUR messages → "Edit & rewind to here" → edit → send → conversation branches from that point (lands at the right message).
- [ ] **Fork conversation** (/ menu) → continues in a new branched session.
- [ ] **Message queue**: send a 2nd message while the 1st is generating → they batch/queue correctly, no long blocking delay.
- [ ] **Compaction indicator**: in a long chat, auto-compaction shows an inline "Conversation compacted: …" system note.
- [ ] **Slash commands** (/ menu → "Slash commands") → lists claude's discovered commands.
- [ ] **Regenerate** (right-click Claude's last answer → "Regenerate") → rewinds + resends the last prompt → a fresh answer (replaces, doesn't append).
- [ ] **Export conversation** (/ menu → "Export conversation…") → save panel → writes a readable Markdown transcript.
- [ ] **Find full transcript**: in a long chat, find (⌘F) a word that's only in old/collapsed history → it jumps there (auto-expands history), not just the visible window.
- [ ] **@-file mention** (NEEDS FEEL-TEST): type `@` in the composer → a list of the project's git-tracked files pops; keep typing to filter; pick one (↑↓ + Tab/Enter or click) → inserts the file path. (Watch for flicker / does it filter smoothly / does picking insert cleanly.)
- [ ] **Inline /-command** (NEEDS FEEL-TEST): type `/` at the START of an empty composer line → claude's slash commands pop, filter as you type, insert on pick. (The / *menu* button still works as the fallback.)

## Terminal  (f914f36, b650749, 165c1b3)
- [ ] **Real terminal**: a project → **Shell tab → Terminal** → real prompt in the project dir; run `vim` / `htop` / `claude` → they work (the quick-command runner couldn't).
- [ ] **cd-persistence**: `cd /tmp` → stays there (the old runner reset each command).
- [ ] **Theme-following**: change appearance/accent → terminal bg/fg/cursor follow; color-blind toggle → terminal's red/green ANSI (git diff, test output) swaps to CB-safe.
- [ ] **Multiple sessions**: the **+** in the session bar opens a 2nd terminal; the numbered pills switch between them; **×** closes one. Run different things in each (e.g. a server in 1, a shell in 2).
- [ ] **Persistence across switches**: run `htop` in project A's terminal 1 → switch to B → switch back to A → SAME session(s) still running, same selected tab (not a fresh shell).
- [ ] **Live-terminal glyph**: with a terminal running in A, the sidebar row for A shows a small terminal icon (visible from other projects).
- [ ] **Restart (↻)**: kills + respawns a fresh shell.
- [ ] **Teardown**: close the window → terminal sessions end (reopen = fresh), no orphan shell processes left running.

<!-- New items appended below as features land this session. -->
