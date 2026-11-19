# Security

This repository distributes Commandem builds. It contains no source code and no
secrets.

## Verify what you download

- Releases are signed with a Developer ID certificate and notarized by Apple.
- Each zip has a `.sha256` file beside it. Compare it before opening.
- Updates are verified with an EdDSA signature against a public key inside the
  app. The key is public by design; the private key never leaves the owner's
  Mac.

If a download fails any of these checks, do not open it. Report it.

## Reporting a vulnerability

Do not open a public issue for a security problem. Use GitHub's private
"Report a vulnerability" option on this repository, or contact the person who
invited you directly. Include the version, steps to reproduce, and impact. You
will get an acknowledgement; this is a small beta, so please allow a few days.

Never include credentials, tokens or private code in a report.

## What Commandem does and does not promise

Commandem never needs root and keeps its state on your Mac. Its tool deny list
for agents is best effort: a wrapped command can slip past it. The real
boundary for unattended work is `autopilot --sandbox` or an agent's own
sandbox. Hosted model providers still receive the context their work needs.
