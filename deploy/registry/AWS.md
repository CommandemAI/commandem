# AWS deployment (the post-Azure home)

**Decision (2026-07-19):** Azure free credits expired and the subscription was
disabled (registry 403, `registry.commandem.app` dead; Azure retains data
until **2026-10-17**). New home: **AWS via Activate Founders credits**
(Scarcrux LLC — being formed for the iOS publish anyway), with **Cloudflare
as the permanent front door**. Fly (`fly.toml` here) remains the tested
no-account-needed fallback.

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

Account live: **000000000000** (Paid plan — full catalog, credits apply to
the bill, no auto-stop; our guardrails replace the Free plan's hard cap),
IAM user `Scarcrux`, region us-east-1. Done: $10/mo budget with email
alerts at 80%/100%/forecast (also one of the new-account credit
activities); key pair `~/.ssh/scarcrux-lightsail.pem`; instance
**scarcrux-1** = 18.204.214.133 (Ubuntu 24.04, micro_3_0), ports
22/80/443 open. berkeleybot is prepped on it (see its
deploy/MIGRATE-LIGHTSAIL.md); the registry container + CF Tunnel are the
remaining items below.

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

stellar-research's services consolidate onto the same instance (that's the
point of the dumb-VPS shape — one box, N containers).

## Azure wind-down

- Before **2026-10-17**: decide whether the Azure registry `index.json` held
  anything beyond phase-2 test submissions. If yes, reactivate briefly
  (pay-as-you-go, ~$0) and export; if no, let it delete.
- After cut-over: delete the Azure resources outright so nothing lingers.
