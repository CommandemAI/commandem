# Commandem compatibility source

This directory contains the unmodified `Sources/` tree from
CodeEditApp/CodeEditTextView 0.12.1, revision
`d7ac3f11f22ec2e820187acce8f3a3fb7aa8ddec`, under its MIT license.

Commandem owns only the adjacent `Package.swift`, which removes the upstream
SwiftLint build plugin. Linting an upstream dependency is not part of building
Commandem, and removing it avoids a large binary artifact plus a build-time
plugin without changing runtime behavior.

To update this copy, replace `Sources/` and `LICENSE.md` from a reviewed
upstream revision, update the revision above and in `Package.swift`, then run
the clean resolver, complete Swift test/snapshot, and release-install gates.
