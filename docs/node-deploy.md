# Deploying an Outpost node

The **Outpost** is the same `commandem` binary run headless on hardware *you*
own — a $5 VPS, a home server, a Mac mini in the closet — so agents keep working
with your laptop closed, **without** handing your code or chats to a cloud
relay. Git remotes are the sync layer; your Claude subscription does the work;
your metal holds the state.

This is the sovereign answer to "I want Cursor's mobile experience." You get
retrieve / resume / review / dispatch from your phone, but the runs happen on a
box you control.

> **v1 is standalone.** The node owns its runs — it does *not* yet sync agent
> state back to your Mac fleet. Work lands on git branches you review from
> anywhere. Fleet-state merge is a later phase.

---

## What you need

- A Linux host with Docker (or OrbStack). A 1-core / 1 GB VPS is enough for one
  or two repos; give it more if you host several or run big agent tasks.
- A **Claude subscription** (Max recommended). The node draws *your* quota via a
  long-lived token — not a metered API key.
- **[Tailscale](https://tailscale.com)** (phones require it: Android refuses
  plain HTTP to LAN addresses) so the phone reaches the node privately, with
  no ports open to the public internet.
- A **GitHub token** only if any repo you host is private.

---

## 1. Get a subscription token

On any machine with a browser (your Mac is fine), run:

```bash
claude setup-token
```

It opens an OAuth flow and prints a long-lived token (`sk-ant-oat01-…`, valid
~1 year). This is what lets the headless node use your subscription. Copy it —
it goes in the node's env as `CLAUDE_CODE_OAUTH_TOKEN`.

> The token has no readable expiry and dies silently ~1 year out. The node
> tracks its age and warns — at startup and on `/api/health` (so your phone sees
> it) — starting ~11 months in. Override the threshold with
> `COMMANDEM_TOKEN_MAX_AGE_DAYS`. Renew by re-running `claude setup-token` and
> updating the env.

## 2. Configure

```bash
cd deploy/node
cp .env.example .env
$EDITOR .env
```

Fill in four values (two more are optional, see the table):

| Variable | What |
|---|---|
| `COMMANDEM_WEB_TOKEN` | The phone's bearer token. **≥ 32 chars.** `openssl rand -hex 32`. |
| `COMMANDEM_NODE_REPOS` | Repos to host. `owner/repo`, `name=url`, or full git URLs; comma/space/newline separated. |
| `CLAUDE_CODE_OAUTH_TOKEN` | The token from step 1. |
| `GITHUB_TOKEN` | Only for private repos (a PAT / fine-grained token with `contents:read`). |
| `COMMANDEM_NODE_PORT` | Optional. The host port (default `7375`); also passed to the node so its startup message names the right port. |
| `COMMANDEM_NODE_BIND` | Optional. The host address the port is published on. Default `127.0.0.1` (this host only). Set the host's address to reach it from another device, then pair with an `https://` URL. |
| `COMMANDEM_NODE_PUBLIC_URL` | Optional. The address phones use, for example `https://node.example.com:7375`. `commandem pair` on a node needs `--url` or this, and the node's certificate covers its host name. |
| `COMMANDEM_NODE_ACME_DOMAIN`, `COMMANDEM_NODE_ACME_EMAIL` | Optional. An automatic certificate for a public name (see step 4). |
| `COMMANDEM_NODE_TRUSTED_PROXIES` | Optional. Proxy addresses or networks whose plain HTTP is served. None by default. Name the proxy's address, not the whole Docker range; prefixes wider than /8 (IPv4) or /32 (IPv6) are refused. |
| `COMMANDEM_NODE_LISTEN` | Optional, advanced. The listen address inside the container, default `0.0.0.0:7375`. Leave it; widen the host side with `COMMANDEM_NODE_BIND`. |

## 3. Bring it up

```bash
docker compose up -d --build
```

The node clones each repo into its `/data` volume, registers them, then serves
the web dashboard on `:7375` and supervises a `runner --auto-execute` child.

Check it:

```bash
docker compose logs -f node          # watch bootstrap + serve
curl -sf -H "Authorization: Bearer $COMMANDEM_WEB_TOKEN" \
  http://localhost:7375/api/health | jq
```

`/api/health` reports `allow_dispatch: true` and a `claude_auth` block (whether
agent runs are possible + the token's age).

## 4. Reach it from your phone

The node serves HTTPS on its port (KI-040). By default it listens on this
machine only (`127.0.0.1:7375`; compose publishes it on the host's loopback
too). To reach it from another device, widen it on purpose: pass
`commandem node --listen <address>`, or for compose set
`COMMANDEM_NODE_BIND=<this host's address>` in `.env`.

> **Upgrading from an earlier compose file (Docker over Tailscale).** Earlier
> versions trusted the whole Docker bridge range (`172.16.0.0/12`) as a proxy
> while the host side was loopback, so a client reaching the node through a
> host-side forwarder (for example `tailscale serve` to `127.0.0.1:7375`) got
> plain HTTP. That default sent the bearer token in the clear to any container
> on the host, so it is gone. After upgrading, plain HTTP through that path is
> refused with `426`: point clients at the node's `https://` address (re-add
> with `commandem fleet add <name> https://... --pin <pin>`), or, when a proxy
> you run ends TLS in front of the node, declare exactly that proxy with
> `COMMANDEM_NODE_TRUSTED_PROXIES=<its address>` in `.env`.

Which certificate it presents is your choice, one of:

- **Its own pinned certificate (default).** A self-signed key kept in the
  support directory (`/data/tls` in compose, so it survives restarts). Phones
  pin that key at pairing and trust nothing else. Browsers cannot pin, so they
  show a warning, and the service worker and web push will not register. Use
  one of the next two for browsers.
- **Your certificate.** `--tls-cert <file> --tls-key <file>`. The key file must
  be mode 0600 or the node refuses to start.
- **An automatic certificate.** `--acme-domain node.example.com` (with
  `--acme-email you@example.com`; the cache defaults to `<support dir>/acme`,
  mode 0700, or set `--acme-cache`). The node answers the TLS-ALPN-01
  challenge on its own port, so the public name must reach the node as port
  **443** (`--listen 0.0.0.0:443`, or compose with
  `COMMANDEM_NODE_PORT=443`). Port 80 (HTTP-01) is not served. The node
  accepts the certificate authority's terms of service for you by running
  this. The default authority is Let's Encrypt. This path has been tested
  against a stub authority only, never a real one.

**Plain HTTP stays gated.** The node accepts plain HTTP only from this machine,
from Tailscale peers arriving on the host's Tailscale address, and from proxies
you declare (`--behind-proxy --trusted-proxies <addresses or networks>`). Every
other plain request gets `426` with the HTTPS address to use.

> **Pending Linux verification.** The Tailscale rule depends on Go flagging
> `tailscale0` as a point-to-point interface on Linux. That has been checked on
> macOS only, so until the Linux run confirms it, treat plain HTTP over
> Tailscale on a Linux node as unverified and prefer `https://`. The compose
> default, `commandem pair` from inside the container, and the other Linux
> checks are in the same state. Tailscale in userspace mode has no interface to
> match and is refused. Known issue KI-040 stays open until then.

**Behind a proxy.** If Caddy, nginx or `tailscale serve` ends TLS in front of
the node, run it with `--behind-proxy --trusted-proxies <proxy address>`, or
`--no-tls` as well to skip the node's own certificate. `--no-tls` on a wide
bind without `--behind-proxy` is refused (exit 2).

```bash
tailscale serve --bg --https=443 http://127.0.0.1:7375
```

> **Warning: `tailscale serve` to loopback.** The node sees every forwarded
> request as arriving from this machine's loopback, and loopback plain HTTP is
> served without a proxy declaration. Anything that treats loopback as local
> and trusted, including loopback-scoped tokens and `commandem pair`, is
> therefore reachable by every device on your tailnet through that forward.
> Prefer the node's own HTTPS, or forward to a non-loopback address and declare
> that exact proxy with `--trusted-proxies`.

The phone then uses `https://<node-name>.<tailnet>.ts.net` (no port). This
command is from Tailscale's documentation and was not run for this guide;
check `tailscale serve --help` on your version.

Nothing is exposed publicly unless you publish the port; only your devices can
reach it. Do **not** expose `:7375` on the raw public internet over plain HTTP.

## 5. Pair the phone

On the node (or via `docker compose exec node commandem pair`):

```bash
commandem pair --url https://<node address>:7375
```

A node has no Mac-style name to guess, so `--url` (or
`COMMANDEM_NODE_PUBLIC_URL`) is required when there is no Tailscale name. It
prints a QR + one-time code. Scan it in the iOS app's **Scan to pair**. The
phone gets its **own revocable** device token — revoke a lost phone with
`commandem pair --revoke <name>`, the others keep working.

Now close your MacBook. From the phone: browse status, open a session, resume a
chat, or **enqueue** a task — the node's runner executes it and the work lands
on a branch you review.

---

## Guardrails still apply

An always-on host makes the safety floor *more* important, and it's all
inherited unchanged:

- The non-overridable **RiskyToolDenylist** floor (no push / publish / ssh /
  cloud CLIs from unattended runs).
- Worktree isolation, per-run turn + budget caps, quota-gating.
- `commandem kill --all` (or the phone's kill action) is the hard brake.

The runner is **plan-only unless you configured `--auto-execute`** — the node
does opt into auto-execute so queued work runs, but the denylist confines it.

---

## Rehearse on your Mac first (OrbStack)

Before touching a real box, you can run the whole node on your Mac under
[OrbStack](https://orbstack.dev) (or any Docker engine) to check your config.
Two things differ from a real remote node:

- **Port.** The Commandem app already serves its own dashboard on `:7375`, so
  `localhost:7375` reaches the Mac's server, not the node. Either set
  `COMMANDEM_NODE_PORT=7376` in the env file, or use OrbStack's per-container
  hostname, which needs no host port at all:
  `http://node.<compose-project>.orb.local:7375`.
- **It is not the field test.** A node on your Mac stops when the Mac sleeps,
  so it proves the software path (bootstrap, auth, dispatch, fleet view), not
  "close the laptop and it keeps working". Do that on a second machine or a
  cloud VM.

Keep the env file outside the repo (`--env-file ~/somewhere/outpost.env`,
mode 0600) and register it from the Mac with
`commandem fleet add <name> <url> --token-file <file>`.

## Running without Docker

The node is just a verb. On any Linux box with `git`, the `claude` CLI, and the
binary on `PATH`:

```bash
export CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-…
export COMMANDEM_WEB_TOKEN=$(openssl rand -hex 32)
export COMMANDEM_HOME=/var/lib/commandem      # where state + clones live
commandem node --listen 127.0.0.1:7375 --repos "me/api me/web" --token-file <(printf %s "$COMMANDEM_WEB_TOKEN")
```

`--listen 127.0.0.1:7375` is the default and keeps the node on this box. An
older unit that relied on the old all-interfaces default must now pass
`--listen <tailnet ip>:7375`, or use `tailscale serve` as above.

Wrap it in a systemd unit for restart-on-boot (the Docker image uses `tini` +
`restart: unless-stopped` to the same end).

`commandem node --bootstrap-only …` clones + registers the repos and exits —
useful to pre-seed the workspace or test config without serving.

---

## Running operations on the Outpost

`commandem op` (Mission 850, "the weekly planner") plans, authorizes, and
dispatches a quota-sized, dependency-ordered Operation across projects. The
node bootstraps the SAME registered repos your Mac does (`commandem node`'s
own repo-registration step), so once a repo is present on the node it has
the SAME `commandem.toml` `[[campaign]]`/Theater declarations — `op plan
--theater X` and `op start --execute` already work on the node with **zero
new code**, the same way every other verb does.

Two ways to trigger that dispatch, by how far the command travels:

### A. Stage and run directly on the node (recommended default)

SSH in (or `docker compose exec node sh`) and run `op` exactly as you would
on your Mac:

```bash
docker compose exec node commandem op plan --theater my-theater --stage --json
docker compose exec node commandem op start <op-id> --execute --yes
```

The node dispatches its stages under its own guardrails (the
RiskyToolDenylist floor, per-run turn/budget caps, quota-gating, the node's
own `commandem kill`), integrates each stage locally (the integrator always
operates on its OWN `repoDir` — there is no remote-integrator RPC, by
design), and the resulting `AgentRun`s + receipts show up on the Mac for
free through the EXISTING queue/fleet fold-in (`commandem queue`,
`commandem fleet`, `commandem status`'s fleet-attention section) — the same
visibility a node's autopilot/enqueue runs already get. Only the TRIGGER
stays local to the node; nothing else changes.

This path needs no `commandem fleet add` registration at all (though you'll
want one anyway for queue visibility) and is the one to prefer when you
don't need to kick off an operation from your laptop specifically.

### B. Trigger it from the Mac (owner decision 2026-10-29)

As of owner decision 2026-10-29, the Mac can ALSO trigger dispatch of an
operation already staged on a registered node, without SSHing in — the one
place commandem deliberately crosses the line this doc used to hold (see
CLAUDE.md's "How Outpost fleet aggregation works" and its scope-evolution
entry for the full record of that decision). This is a narrow, guardrailed
exception, not a general remote-execution feature:

1. Register the node, same as any other fleet node. This URL assumes the
   `tailscale serve` setup from section 4, which this guide has not run; with a
   plain tailnet bind use `http://<tailnet ip>:7375` instead:

   ```bash
   commandem fleet add box https://box.<tailnet>.ts.net --token-file <file>
   ```

2. Stage the operation **on the node itself** (step A above — the Mac never
   authors, edits, or resolves the operation record; it only ever learns
   the id):

   ```bash
   docker compose exec node commandem op plan --theater my-theater --stage --json
   ```

   Note the `"id": "op-..."` it prints.

3. From the Mac, dispatch it remotely:

   ```bash
   commandem op start op-1700000000-abcdef012345 --node box --execute
   ```

   This requires `--execute` (there is nothing to authorize-only remotely —
   the node already holds the staged plan) and confirms once unless `--yes`.
   It POSTs `{"action":"op-start","flags":{"op":"<id>"}}` to the node's
   OWN gated `/api/dispatch` — the same endpoint `enqueue <node>:<project>`
   and `kill --run <node>:<id>` already use — which the node maps to
   `commandem op start <id> --execute --yes --detach` (always forcing
   `--detach` server-side, since a multi-stage operation's real
   dispatch+integrate loop runs far longer than the dispatch endpoint's
   bounded 30s HTTP timeout). The node dispatches it exactly as it would a
   locally-typed `op start --execute` — same denylist floor, same quota
   gating, same kill switch.

4. Watch and stop it from the Mac exactly like any other fleet work:

   ```bash
   commandem queue             # the node's lanes fold in, namespaced <node>:<run-id>
   commandem fleet             # reachability + run counts
   commandem kill --run box:<run-id>   # stop one lane
   ```

**Guardrails retained** (every one inherited, none invented new for this
path):

- Explicit, owner-typed authorization only — `--execute`, confirmed once
  unless `--yes`. There is no schedule, no daemon, and no way to trigger
  this from inside an unattended run.
- Refused outright inside an unattended agent run (`COMMANDEM_AGENT_RUN=1`)
  or a plugin-invoked commandem (`COMMANDEM_PLUGIN=1`) — `op start` is
  already self-gated for every action, and `--node` doesn't carve out an
  exception.
- Rides the node's own `--allow-dispatch` gate and bearer token — a node
  started without `--allow-dispatch`, or an invalid/missing token, refuses
  the call the same way it refuses every other dispatch action.
- Plan-bound, like `conduct --execute`: this request carries ONLY an
  operation id, never a goal or task string — a "bare goal" has nothing to
  attach to on this surface, because the plan was already reviewed and
  staged in step 2, on the node, before the Mac ever sends anything.
- The node's own RiskyToolDenylist floor, quota-gating, and `commandem
  kill` stop sentinel apply to the resulting dispatch unchanged.
- The Mac can SEE the run (the existing queue/fleet fold-in) and STOP it
  (`commandem kill --run <node>:<id>`) exactly as it already can for any
  other node-hosted work.

**Honest status: this is UNVERIFIED end to end.** No real Outpost node is
deployed from this installation today — the dispatch path above is proven
against a FAKE node (an `httptest` server standing in for the node's web
API) in `internal/fleet`'s and `cmd/commandem`'s test suites, never against
real hardware. Treat this section as the documented, guardrail-complete
design until it has actually been run end to end against a box you own.
