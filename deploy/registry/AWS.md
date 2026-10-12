# AWS deployment (the post-Azure home)

This is a runbook TEMPLATE: real account numbers, usernames, instance/tunnel
names, and local key/token file paths are replaced below with placeholders
(matching the existing `<ELASTIC-IP>` style) so the committed doc never names
real infrastructure. The owner's own real values live in the gitignored
`deploy/registry/AWS.local.md` (never committed) alongside this file.

**Decision (2026-07-19):** Azure free credits expired and the subscription was
disabled (registry 403, `registry.commandem.app` dead; Azure retains data
until **2026-10-17**). New home: **AWS via Activate Founders credits**,
with **Cloudflare as the permanent front door**. Fly (`fly.toml` here)
remains the tested no-account-needed fallback.

## The discipline rules (why the Azure cliff won't repeat)

The Azure outage wasn't caused by credits — it was caused by what gets built
during a credit period. Three rules, non-negotiable:

1. **AWS is a dumb VPS, nothing more.** One Lightsail instance (micro_3_0,
   $7/mo 1GB/2vCPU/40GB — the "$5/1GB" bundle no longer exists: $5 buys
   512MB (nano) or IPv6-only 1GB, and this box needs IPv4 for Twitch)
   running the SAME distroless containers as this directory builds.
   No ALB (~$16/mo), no NAT gateway (~$32/mo), no RDS (~$15/mo), no managed
   anything. Credit expiry is then a non-event: keep paying ~$5/mo, or move
   the identical containers to a Hetzner VPS in an afternoon.
2. **Cloudflare owns the edge, permanently.** DNS + Tunnel (cloudflared
   sidecar container) + Pages. `registry.commandem.app` points at Cloudflare;
   Cloudflare tunnels to whatever the origin is. Swapping origins later is
   invisible — no DNS surgery, no TLS churn, and the instance never needs an
   open inbound port.
3. **Day-one guardrails** (AWS has NO hard spending cap — budgets alert, they
   don't stop the meter):
   - Billing alarm at $10.
   - An AWS Budget **action** that stops the instance at the threshold — the
     closest thing to a cap that exists.
   - A calendar entry on the credit expiry date (the thing Azure didn't give).

## Bring-up status (2026-07-19)

**Account correction:** the original `<OLD-AWS-ACCOUNT-ID>` turned out to be
the existing account of record (production SES + primary admin + AWS Org).
The migration home is a NEW account: **`<AWS-ACCOUNT-ID>`** (Paid plan), IAM
user `<IAM-USERNAME>`, region us-east-1, CLI profile `<AWS-CLI-PROFILE>`.
Done there: $10/mo budget (email alerts 80/100/forecast); key pair
`~/.ssh/<KEY-PAIR-NAME>.pem`; instance **`<INSTANCE-NAME>`** = **<ELASTIC-IP>**
(Ubuntu 24.04, micro_3_0), ports 22/80/443 open. berkeleybot is LIVE on it
(migrated off DigitalOcean); the registry is LIVE too (see next section).

### Registry deploy: NATIVE, not Docker (shipped 2026-07-19)

Deliberate deviation from the Dockerfile path: the box is a 1GB instance
already running berkeleybot, so a full Go build + Docker there risks OOM.
Instead the `commandem` binary is **cross-compiled on the Mac**
(`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ... ./cmd/commandem`),
scp'd to the instance, and run **native under systemd** — lighter, and it
matches how berkeleybot itself is deployed. Concrete setup:

- systemd unit `commandem-registry.service` runs
  `commandem registry serve --listen 127.0.0.1:8090 --dir
  /var/lib/commandem-registry --rate 30 --trust-proxy` as a `commandem`
  system user. Port **8090** (berkeleybot owns 8080).
- Admin token in `/etc/commandem-registry/env` (0600) as
  `COMMANDEM_REGISTRY_ADMIN_TOKEN`; a copy is on the Mac at
  `~/.commandem-registry-admin-token` for moderation
  (`commandem registry queue/approve/reject --registry
  https://registry.commandem.app --token-file ...`).
- Edge: a **remotely-managed Cloudflare Tunnel** `<TUNNEL-NAME>`
  (id `<TUNNEL-ID>`) via `cloudflared` (systemd),
  ingress `registry.commandem.app -> http://localhost:8090`, DNS a proxied
  CNAME to `<id>.cfargotunnel.com`. No inbound port opened for it — the
  tunnel dials out. `--trust-proxy` reads the real client IP from
  `CF-Connecting-IP`.
- Verified live: `https://registry.commandem.app/v1/recipes` -> 200
  `{"count":0,"recipes":[]}`, and a `[[check]]` in this repo's
  `commandem.toml` now monitors it.

The old Azure index started fresh here (empty). If the Azure registry held
anything real (likely only phase-2 test submissions), it's recoverable from
Azure storage until 2026-10-17.

### Original (superseded) plan below

## Bring-up checklist (once the AWS account + credits exist)

```bash
# 1. Lightsail instance (Amazon Linux or Ubuntu, $5/1GB), install docker.
# 2. Build + ship the registry image (from the repo root):
docker build -f deploy/registry/Dockerfile -t commandem-registry .
# 3. Run it + a cloudflared sidecar (tunnel token from the CF dashboard):
docker run -d --restart=always -v /srv/registry:/data commandem-registry
docker run -d --restart=always cloudflare/cloudflared:latest tunnel run --token $CF_TUNNEL_TOKEN
# 4. CF dashboard: route registry.commandem.app -> the tunnel -> localhost:8080.
# 5. Verify:  curl https://registry.commandem.app/v1/recipes
# 6. Wire commandem monitoring (a [[check]] on the registry URL) so COMMANDEM
#    reports the next outage, not a vendor email:
#      commandem monitor  # after adding the check to this repo's manifest
```

the research repo's services consolidate onto the same instance (that's the
point of the dumb-VPS shape — one box, N containers).

## Azure wind-down

- Before **2026-10-17**: decide whether the Azure registry `index.json` held
  anything beyond phase-2 test submissions. If yes, reactivate briefly
  (pay-as-you-go, ~$0) and export; if no, let it delete.
- After cut-over: delete the Azure resources outright so nothing lingers.
