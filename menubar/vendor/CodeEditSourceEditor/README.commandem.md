# Commandem compatibility source

This directory contains the unmodified `Sources/` tree from
CodeEditApp/CodeEditSourceEditor 0.15.2, revision
`424453d2232c9912933a3b5a1f3d3df669404ed0`, under its MIT license.

Commandem owns only the adjacent `Package.swift`. The compatibility manifest
uses the adjacent compatibility packages for `CodeEditTextView` and
`CodeEditSymbols`, and removes the upstream SwiftLint build plugin. The
editor's runtime source remains identical to upstream.

To update this copy, replace `Sources/` and `LICENSE.md` from a reviewed
upstream revision, update the revision above and in `Package.swift`, then run
the clean resolver, complete Swift test/snapshot, and release-install gates.
