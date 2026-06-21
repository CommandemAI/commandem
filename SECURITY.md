# Security policy

## Reporting a vulnerability

Please report security issues **privately**, not via a public issue.

- Use GitHub's [private vulnerability reporting](https://docs.github.com/en/code-security/security-advisories/guidance-on-reporting-and-writing-information-about-vulnerabilities/privately-reporting-a-security-vulnerability)
  ("Report a vulnerability" under the repository's **Security** tab), or
- email the maintainer.

Please include reproduction steps and the affected version (`polaris version`).
You'll get an acknowledgement; fixes ship on `master` and are noted in
`CHANGELOG.md`.

## Scope and threat model

Polaris is a **local-first, single-user** CLI + macOS app. Most of it runs
with your own privileges on your own machine. The areas worth scrutiny:

- **`polaris web`** serves a dashboard over the LAN. It is **status-only by
  default**; mutating dispatch requires the opt-in `--allow-dispatch` and a
  bearer token (length-enforced). It is plaintext HTTP — front it with a
  Tailscale-serve HTTPS / TLS reverse proxy; never expose it to an untrusted
  network. The `polaris control` surface is loopback-only.
- **The agent runtime** (`runner`, `autopilot`) can run `claude` with tools
  auto-approved. A non-overridable `RiskyToolDenylist` blocks the egress +
  history category (push/reset/curl/gh/rsync/ssh/publishers/cloud/WebFetch).
  This is an **honest best-effort deny-by-name floor**, not a sandbox: a
  determined agent in bypass mode could still wrap a denied command. For
  fully-unattended runs where that matters, run the agent network-isolated.
- **Bearer tokens / API keys** are read from files / the environment and are
  never logged or committed. Keep your `.env` gitignored (it is by default).

## Supported versions

This is a trunk-based project; security fixes land on `master` and the latest
tag. There are no long-term support branches.
