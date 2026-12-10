# Node HTTPS (KI-040)

Status: design, 2026-12-10. Tested commit: 9894b7777. No tests were run for
this design (load gate refused go test); grades rest on code reading.
Grades: PROVEN (by what), SUGGESTIVE, UNKNOWN.

## Trigger, evidence, mechanism

- Trigger: owner, 2026-12-10. KI-040 blocks the public preview (bar c in
  docs/evidence/server-linux-2026-12-10.md:33).
- Evidence: the node serves its listener with plain `srv.Serve(ln)`.
  PROVEN by cmd/commandem/node.go:119 and node.go:240.
- Mechanism: `commandem web` and the daemon serve through
  `serveWebTransportBinds` (cmd/commandem/web.go:167, daemon.go:300), which
  adds the pinned certificate and the plain-HTTP gate. The node never calls
  it. PROVEN by grep: no tlscert or webtransport reference in node.go.
- So the work is wiring plus four gaps, not a new transport.

## What already exists (reuse, do not rebuild)

| Piece | Where | Grade |
|---|---|---|
| Loopback default bind | node.go:54, cobracmd.go:1321 | PROVEN by code; test node_test.go:113 not re-run |
| Self-signed P-256 identity, SPKI pin, same-key reissue | internal/tlscert/tlscert.go:84-272 | PROVEN by code |
| HTTPS and plain HTTP on one port, plain gated | internal/webtransport/webtransport.go:154,234 | PROVEN by code |
| Pin in the pairing payload | cmd/commandem/pair.go:195-203 | PROVEN by code |
| Foreign HTTPS front detected, pin omitted | pair.go:252-263 | PROVEN by code |
| iOS pin check | ios/Sources/MobileTransport.swift:216 | PROVEN by code; never run against a node |
| Android pin, cleartext gate | android/.../data/Transport.kt | SUGGESTIVE (config comment read, code not) |
| All of the above on Linux | none | UNKNOWN: every test ran on macOS |

## (a) Default bind

Unchanged: 127.0.0.1:7375 unless --listen or COMMANDEM_NODE_BIND. Add one
rule: a bind beyond loopback with HTTPS disabled is refused at startup, not
warned (today it only warns, node.go:88).

## (b) HTTPS options

1. Self-signed with pin (default). Call serveWebTransportOn in runNodeServe.
   Identity in <support>/tls, which is /data in compose, so it survives
   restarts. SUGGESTIVE: path derived from web_transport.go:36, not run.
2. User certificate: --tls-cert and --tls-key, refusing a key readable by
   others. Copy the rule from cmd/commandem-server/team.go:165-175. Needed
   because a browser cannot pin (see c).
3. Tailscale serve or a reverse proxy in front: --behind-proxy with
   --trusted-proxies <cidr>, mirroring team.go:200-213. Plain HTTP is then
   accepted only from those peers.
4. ACME: follow-up. golang.org/x/crypto is already in go.mod:21, but autocert
   needs ports 80/443 and a public name, and adds a failure mode nobody has
   tested. Caddy in front covers it for the preview.

Raise MinVersion to TLS 1.3 for the node if clients allow. UNKNOWN whether
the iOS and Android clients negotiate 1.3 with this server; test first.

## (c) Pairing and trust

- Phones: `commandem pair --url https://<address>:7375` on the node prints
  the QR with `pin=sha256/...`. The phone trusts that key only.
- `pair` with no --url is wrong on a node: detectWebURLScheme falls back to
  <hostname>.local (pair.go:406-409), which is a container name under
  Docker. PROVEN by code. Fix: on Linux with no Tailscale name, require
  --url, or read COMMANDEM_NODE_PUBLIC_URL.
- UNKNOWN: whether pair's preflight (pair.go:247) can reach the node's own
  public address from inside the container (hairpin).
- Browsers: no pinning exists. A self-signed certificate gives an
  interstitial, and SUGGESTIVE (browser behavior, not tested here) the
  service worker and Web Push will not register. Browser users need option
  2 or 3. State this in the install doc; do not claim the pin protects them.
- Mac fleet client: internal/fleet/fleet.go:524 uses a plain http.Client, so
  `fleet add box https://...` against a self-signed node fails. PROVEN by
  code. Add an additive `pin` field to the fleet node record and build the
  client with tlscert.ClientConfig (tlscert.go:125).

## (d) Migration

| Existing setup | After the change | Grade |
|---|---|---|
| Bare binary, loopback | works, plain and HTTPS | PROVEN (webtransport.go:156) |
| Bare binary, --listen <tailnet address> | plain still accepted from tailnet peers | SUGGESTIVE: needs tailscale0 flagged point-to-point in Go on Linux (webtransport.go:92), untested |
| Bare binary behind `tailscale serve` to 127.0.0.1 | works | PROVEN by gate logic |
| Compose default (host loopback publish) | BREAKS: the container sees the bridge peer, the gate answers 426 | PROVEN by gate logic (webtransport.go:159); Docker source address SUGGESTIVE |
| Compose with COMMANDEM_NODE_BIND=<tailnet> | BREAKS: local address is the container's, not a Tailscale one (webtransport.go:166-171) | same |
| Tailscale in userspace mode | plain refused, no interface to match | SUGGESTIVE |

Rules:
- Compose sets --behind-proxy with the bridge range by default ONLY while the
  host side publishes on loopback; a wider COMMANDEM_NODE_BIND drops it, so
  remote plain HTTP is refused and clients move to https://.
- The 426 body says "this Mac" (webtransport.go:201-204). Reword for a node.
- Existing paired phones on plain Tailscale keep working on bare metal. No
  state file changes shape; the fleet `pin` field is additive.
- Update KI-040 and nodeListenNotice (node.go:76-91) in the same change.

## (e) Smallest version for the preview

Ship:
1. runNodeServe serves through serveWebTransportOn (about ten lines).
2. --tls-cert/--tls-key and --behind-proxy/--trusted-proxies on the node.
3. Refuse a wide bind with no TLS path.
4. Compose and docs/node-deploy.md updated; `pair` requires --url on a node.
5. Fleet client pin.
6. One Linux run (local and AWS) of the checks in (f), output committed.

Follow-ups: ACME; TLS 1.3 floor; `node --rotate-cert`; a scripted browser
check in a VM; real amd64 host (the evidence run was emulated).

Not preview-ready until item 6 passes. Items 1-5 compile-ready is not done.

## (f) Tests

Must fail on today's code (see each red first):
- TestNodeServesHTTPSWithThePersistedPin: start runNodeServe, dial with
  tlscert.ClientConfig(pin). Red today: handshake fails on a plain listener.
- TestNodeRefusesPlainHTTPFromNonLoopback: fake Lister, non-loopback peer,
  expect 426. Red today: 200 or 401.
- TestNodeRefusesWideBindWithoutTLS: --listen 0.0.0.0:7375, TLS off, expect
  exit 2. Red today: starts and warns.
- TestNodeBehindProxyAcceptsOnlyTrustedPeers: bridge peer allowed, other
  peer 426. Red today: flag does not exist.
- TestFleetClientPinsNode: self-signed node, right pin passes, wrong pin
  returns ErrPinMismatch. Red today: x509 unknown authority.
- TestPairOnNodeNeedsURL: Linux, no Tailscale name, no --url, expect exit 2.
- e2e: `commandem node` then `commandem pair --url https://127.0.0.1:port
  --json` carries a `pin` equal to the served key.

Planted-bug controls: serve with a second identity and confirm the pin test
goes red; set the gate to allow-all and confirm the refusal test goes red.

Stay green: node_test.go:113, :127 (after notice rewording), :211, :231.
Linux-only checks in the evidence run: tailscale0 point-to-point flag,
compose default reachable from the host, pair preflight from the container.
