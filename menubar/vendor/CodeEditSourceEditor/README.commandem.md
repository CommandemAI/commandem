# Commandem compatibility source

This directory contains the `Sources/` tree from
CodeEditApp/CodeEditSourceEditor 0.15.2, revision
`424453d2232c9912933a3b5a1f3d3df669404ed0`, under its MIT license.

Commandem owns the adjacent `Package.swift` and three deviations from upstream
(2026-11-16; the language package they replace has no licence):

- The language-package import is `import CommandemLanguages` in 14 files. That
  module (`menubar/LanguageSupport`) provides the same small type surface
  (`CodeLanguage`, `TreeSitterLanguage`, `TreeSitterModel`) backed by
  SwiftTreeSitter and licensed grammar packages.
- An unused icon-package import is removed from `FindPanelView.swift`.
- `SourceEditor.swift` `updateControllerWithState` (and a `lastCursorPositions` field on the
  coordinator): upstream compared the cursor state with itself, so a position set after mount
  was never applied. It now applies a requested position once and scrolls it into view.
- The two `Documentation.md` sentences about the old package are reworded.

The manifest also removes the upstream SwiftLint build plugin.

To update this copy, replace `Sources/` and `LICENSE.md` from a reviewed
upstream revision, update the revision above and in `Package.swift`, then run
the clean resolver, complete Swift test/snapshot, and release-install gates.
