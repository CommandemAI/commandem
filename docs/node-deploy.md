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
- **[Tailscale](https://tailscale.com)** (strongly recommended) so the phone
  reaches the node privately, with no ports open to the public internet.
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

Fill in four values:

| Variable | What |
|---|---|
| `COMMANDEM_WEB_TOKEN` | The phone's bearer token. **≥ 32 chars.** `openssl rand -hex 32`. |
| `COMMANDEM_NODE_REPOS` | Repos to host. `owner/repo`, `name=url`, or full git URLs; comma/space/newline separated. |
| `CLAUDE_CODE_OAUTH_TOKEN` | The token from step 1. |
| `GITHUB_TOKEN` | Only for private repos (a PAT / fine-grained token with `contents:read`). |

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

**With Tailscale (recommended):** install Tailscale on the host and your phone,
join the same tailnet, and use the host's MagicDNS name:

```
https://<node-name>.<tailnet>.ts.net:7375
```

Nothing is exposed publicly; only your devices can reach it.

**Without Tailscale:** put the node behind a TLS reverse proxy (Caddy is one
line). Do **not** expose `:7375` on the raw public internet — the token is the
only wall, and TLS keeps it off the wire.

## 5. Pair the phone

On the node (or via `docker compose exec node commandem pair`):

```bash
commandem pair
```

It prints a QR + one-time code. Scan it in the iOS app's **Scan to pair**. The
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
commandem node --repos "me/api me/web" --token-file <(printf %s "$COMMANDEM_WEB_TOKEN")
```

Wrap it in a systemd unit for restart-on-boot (the Docker image uses `tini` +
`restart: unless-stopped` to the same end).

`commandem node --bootstrap-only …` clones + registers the repos and exits —
useful to pre-seed the workspace or test config without serving.
