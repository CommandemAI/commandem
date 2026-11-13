# Mounted News badge controls

Run from the repository root through the shared build slot:

```sh
commandem slot run --label codex-main -- python3 scripts/native-qualification/with-awake-display.py -- python3 menubar/Tests/ActivityRefresh/W0/ActivityRefreshW0PrivateRunner.py
```

The caller creates a fresh private home, support directory and temporary
folder, selects full Xcode, then runs the actual mounted Roadmap controls
with two build jobs. No provider is used. Expect all 12 methods to run and
pass, with no skips; an empty selection is not a valid result. Ordinary
suite runs without this private caller skip these controls.

The injected clock and badge receiver check idle reads, each event, the
120-second visible-page backstop, changed-row coalescing, staggered panes,
distinct-project companions and events arriving during an old read. The
separate visible News reader keeps its existing polling contract.

These tests establish receiver behavior, not measured app spawn rates or
CPU changes. Real-app measurement remains a separate quiet-window check.
