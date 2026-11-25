# Windows ARM64 MSIX lifecycle check

Run on the dedicated Windows VM using the VM serialization and Git bundle
procedure in [the Windows guide](../../README.md). This check uses an existing
trusted, self-signed development certificate. It makes no certificate or Store
changes.

1. Put the checkout in a fresh disposable Git worktree named
   `commandem-a8-<12 lowercase hex digits>`. The suffix scopes the package
   families, settings filename, and synthetic Locker resource.
2. From the signed-in desktop user's PowerShell session, run
   `windows/packaging/tests/lifecycle.ps1 -Root <worktree>`. A Task Scheduler
   interactive-token task can run the same command remotely. Keep any existing
   script execution policy in place.
3. Retain `matrix.json` before removing the worktree. Inspect the individual
   probes even if the top-level result fails.

The test builds and signs beta.1, beta.2 with a different package family, and
beta.2 with the original fixture family. The fixture temporarily substitutes
the application entry point and calls the production `ConnectionStore` and
`Locker`. It stores a synthetic token with a reserved `.invalid` URL and makes
no network requests. The fixture omits the production startup and notification
registration.

The wrong Locker resource in the alternate N+1 package must fail retention
while the ordinary lookup still finds the original synthetic token. Check
the same-family upgrade for preserved settings and token. Record settings and
Locker presence separately after uninstall and same-family reinstall. The
test explicitly clears its synthetic state and removes the test packages.
