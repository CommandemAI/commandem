---
mission_id: m-7738e018
---
# Phase 535 design: Configuration access

Status: implemented and verified

## Trigger and evidence

After Profiles, Loadouts, and Security gained coherent ownership, the owner
noted that they still needed to be easier to access and configure. The current
surface confirmed the gap: the window toolbar exposed only a generic gear; the
tray still presented a single-provider **Claude account** menu; its Settings
submenu contained quick toggles but no route to the full Settings view; and the
macOS menu bar had no configuration-oriented menu.

The mechanism is entry-point drift. The underlying editors exist, but each host
advertises a different subset and vocabulary. A user must remember which host
contains which editor instead of choosing the object they intend to configure.

## Change

- Establish four stable configuration destinations: **Profiles**,
  **Loadouts**, **Security**, and **All Settings**.
- Open the full Profile and Loadout managers directly from high-traffic menus.
- Turn the window-toolbar gear into a compact configuration menu.
- Replace the tray's single-provider account label with **Profiles & Loadouts**,
  while retaining default-Claude sign-in and logout in a clearly scoped submenu.
- Put **Open All Settings** at the top of the tray Settings menu and label the
  remaining inline preferences as quick controls.
- Add a native macOS **Configure** menu and command-palette entries using the
  same names and routes.
- Rename the Settings destination and manager copy from generic Accounts &
  Models to Profile-oriented language without changing stored route IDs.

## Compatibility and acceptance

Existing `agents`, `work-modes`, and `security` Settings route IDs and all
preference keys remain unchanged. The configuration routes are additive window
commands; they do not alter account, model, or Loadout data.

- Profiles and Loadouts open their full editors directly from the toolbar,
  tray, macOS Configure menu, and command palette.
- Security opens the Security Settings destination; All Settings preserves the
  last selected destination.
- The tray no longer implies that Claude is the only account identity.
- Eager menu content adds no symbol-resolution or picker render debt.
- Focused routing/render guards, snapshots, full tests, and a release build pass.
