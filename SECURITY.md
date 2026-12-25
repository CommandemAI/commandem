# Security policy

## Reporting a vulnerability

Please report security issues **privately**, not via a public issue.

- If the repository's **Security** tab offers **Report a vulnerability**, use
  that private reporting route.
- Otherwise email **security@commandem.ai** without posting vulnerability
  details, credentials or private diagnostics in any public place. This
  pre-release policy does not promise a response SLA.

Include reproduction steps and the affected version (`commandem version`)
only through the established private route. Fixes land on `main` and are noted in
`CHANGELOG.md`.

## Scope and threat model

Commandem is a **local-first, user-owned** CLI + macOS app. Most of it runs
with your own privileges on your own machine. The areas worth scrutiny:

- **`commandem web`** serves a dashboard to this Mac and, if you use Tailscale,
  to your tailnet. Devices on your local network can reach it only after you
  start it with `--listen-lan` or an address of your own (`--listen`), and then
  only over HTTPS with this Mac's own certificate. Plain HTTP is accepted only on
  this Mac and over Tailscale. It is **status-only by default**: actions and chat
  need `--allow-dispatch` and a longer bearer token. Do not put a proxy such as
  `tailscale serve` on the same Mac in front of it: every remote request would
  then look as if it came from this Mac. Never expose it to an untrusted network.
  The `commandem control` surface is loopback-only.
- **The agent runtime** (`runner`, `autopilot`) can run `claude` with tools
  auto-approved. Runtime deny-by-name rules and the chosen global policy posture
  restrict risky actions; explicitly disclosed overrides/grants must not be
  described as an immutable blanket prohibition. This is a best-effort control,
  not an airtight sandbox: a determined agent can wrap a denied command.
  Commandem's optional OS confinement is macOS-specific; provider-native
  isolation differs by transport. Consult the [platform matrix](docs/overview-reference.md#platform-support)
  and [known limitations](docs/known-limitations.md) before unattended execution.
- **CapBroker presence** is not equally strong on every platform. Touch ID needs
  the enrolled Secure Enclave helper and a live fingerprint; terminal/passphrase
  presence is not an equivalent unforgeable factor. These do not protect against
  a hostile same-user process that can rewrite the program.
- **Bearer tokens / API keys** are read from files / the environment and are
  sensitive inputs. Do not log or commit them; keep `.env` gitignored and local
  secret state access-restricted. A passing heuristic export scan, especially
  with disclosed fixture exclusions, is not proof that all sensitive data is absent.

## Supported versions

This is a trunk-based pre-release project; security fixes land on `main`.
Published supported artifacts/tags must be identified at release. There are no
long-term support branches, and an internal tag is not a public support promise.
