# Fleet and persistent project terminals

Owner request: preserve the themed project terminals, add a fleet terminal
starting in the home directory, and preserve shells and scrollback across an
app relaunch. This is a private implementation, not an installed rollout.

## Mechanism and design before implementation

The existing TerminalRegistry owns SwiftTerm's child PTYs. stopAll terminates
those children on window close or quit, so retaining its NSViews cannot
preserve a shell across a process exit. Use the macOS-provided /usr/bin/screen
as the user-level holder, with no root, new daemon binary, installer or signing
identity. No tmux download or custom PTY emulator is needed. Its local manual
documents detached sessions, explicit reattach and an in-memory scrollback.
Validate the actual supplied binary before adopting this design.

The Go core owns private session references and exact project/root association,
creates a random named holder, probes its owned socket, supplies exact attach
arguments, and closes it only on an explicit owner action. Persist metadata
under the normal support directory, mode0600; keep sockets in a short owned
0700 directory to fit Unix socket limits. Refuse foreign/symlinked namespaces.
Use a fixed empty screen configuration and a bounded scrollback. Do not log
terminal contents or write transcript hardcopies in production. Secrets typed
into a shell retain the usual terminal risks; no claim of a security sandbox.

Use additive actions on the existing open verb: --shell-session list/create/
attach/close, --session-id for a specific epoch, --fleet for the app-level
scope. Other project open operations remain unchanged. Attach selects an
existing exact holder and never creates one; a missing socket is Gone, not a
successful restore. Creating a replacement is a separate button. References
survive reboot but a holder does not; report that distinction. Concurrent
attach clients are allowed without killing another viewer. Closing explicitly
ends that holder and shell, while app/window close detaches only its client.

The shell UI renders core references and returns to the same selected slot
when revisiting a project. Restore in a Task, never from a body or menu builder.
Retain existing theming and the quick-command mode. Fleet is a routed work
pane plus palette action, with no fake registered project. No shell starts
under fixture snapshots. The holder retains its screen and scrollback;
Ctrl-A then [ enters that history after reattach. SwiftTerm's old client-only
buffer is not copied to disk or represented as a new shell's history.

## Criteria recorded before sample

Use only an owned scratch namespace and a fixed fake shell, never an owner
terminal. A real detached holder must retain a canary variable and more than
one screen of history when two separately created PTY clients attach/detach.
An absent/closed holder must refuse reattach without replacement. A wrong
project/root reference and foreign namespace must refuse. Explicit close must
remove only the exact owned holder. Production must not write terminal text.
No paid turn, install, root or owner window is involved. If screen cannot
satisfy these controls, stop the implementation rather than claiming that
client state survives a relaunch.

## Actual focused verdict

The first PTY instrument used openpty without creating a controlling child
session and failed to detach. That result is invalid, not continuity proof.
The repaired forkpty sample passed: two distinct clients saw the same variable
and history; terminating the first client with SIGTERM (SwiftTerm's own
termination behavior) left the holder alive; its successor reattached. A
synthetic-only hardcopy proved the oldest and newest of 80 history lines were
retained. Production never requests a hardcopy. Explicit close removed the
holder, and missing reattach exited1 without starting another shell.

The first Go probe expected a Unix socket. Actual lsof established that this
Darwin screen build uses a FIFO. A separate fixed-fixture read established
that screen -ls exits1 with one healthy session, so an exit-zero-only oracle
was also wrong. Both failed runs and their exact fake-holder cleanup remain
recorded. The final core admits an owned FIFO/socket plus an exact live listing;
unresolved listing stays Unknown, and close refuses to discard that reference.
Three focused Go cases pass: real holder reconstruction/close, unknown-live and
cross-scope opposites, and the explicit fleet CLI list. The fleet route first
failed its actual XCTest before source treatment. An initial anchored filter
selected zero tests and was rejected; it is not counted as the RED result.

All 52 selected native methods pass, including the fleet route, exact attach
arguments, gone-reference decoding, existing transient sign-in terminal
behavior and work-pane routing. The inspected fixture image shows the fleet
empty state without creating a shell. Actual app relaunch/physical shortcut
use, full suites, other screen versions and installation remain unverified.
The real separate-PTY sample validates the holder mechanism on this machine.

Use the palette's Fleet terminal entry or Option-Command-T. Project Shell tabs
keep their separate scopes and quick-command mode. Opening a pane does not
silently create a replacement. Choose New Terminal to create a shell in that
scope's root. Explicit Close ends the holder; Forget ended sessions retires
only references whose absence is established. App close detaches clients.
References survive a reboot, but screen processes/history do not; missing
holders are disclosed. Transient provider sign-in terminals remain transient.
