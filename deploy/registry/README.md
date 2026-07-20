# Deploying the commandem registry

The registry (`commandem registry serve`) is a small self-hostable HTTP service
that holds PUBLIC recipes + plugins -- never anyone's private project data. This
directory deploys it as a container behind a TLS-terminating edge, so you can
run a real Phase-2 test **without a custom domain** (you get a free
`*.fly.dev` HTTPS name).

> The canonical public instance runs at `registry.commandem.app`, served by
> the AWS Lightsail box `scarcrux-1` (native `commandem registry serve` under
> systemd) behind a permanent Cloudflare Tunnel. See `AWS.md` for the full
> runbook. (It previously ran on Azure as
> `scarcrux-polaris-registry.azurewebsites.net`; that subscription was disabled
> 2026-07-19 and the origin is dead.) The `fly.toml`/`Dockerfile` here remain
> the tested no-account fallback path.

## What's here

- `Dockerfile` -- builds a Linux `commandem` and runs ONLY `registry serve` in a
  distroless image (no shell, no interpreters; the registry stores plugins, it
  does not execute them).
- `Dockerfile.dockerignore` -- keeps the heavy non-Go trees out of the build
  context. **BuildKit reads this file because it sits next to the Dockerfile.**
- `fly.toml` -- Fly.io config (edit `app` + `primary_region`).

## Build context is the REPO ROOT

The Dockerfile `COPY`s `go.mod` / the Go sources, which live at the repo root,
so **every build command runs from the repo root** with `-f`:

```bash
# from the repo root:
docker build -f deploy/registry/Dockerfile -t commandem-registry .
```

## Deploy to Fly (no domain needed)

```bash
# once, from the repo root:
fly launch --no-deploy --config deploy/registry/fly.toml --dockerfile deploy/registry/Dockerfile
fly volumes create commandem_registry_data --size 1 --config deploy/registry/fly.toml

# the ADMIN token (moderation) -- a platform secret, NOT baked into the image:
fly secrets set POLARIS_REGISTRY_ADMIN_TOKEN="$(openssl rand -hex 32)" --config deploy/registry/fly.toml

fly deploy --config deploy/registry/fly.toml --dockerfile deploy/registry/Dockerfile
```

Your registry is now at `https://<app>.fly.dev`. Point any client at it:

```bash
export POLARIS_RECIPE_REGISTRY=https://<app>.fly.dev
commandem recipe search            # browse
commandem plugins search           # browse plugins
# moderation (keep the admin token in a local file):
echo -n "<the token you set>" > admin.tok && chmod 600 admin.tok
commandem registry queue --token-file admin.tok
```

> The admin token env var stays `POLARIS_REGISTRY_ADMIN_TOKEN` and the client
> env var stays `POLARIS_RECIPE_REGISTRY` for now -- the `POLARIS_*` -> `COMMANDEM_*`
> env rename is deferred (documented in RENAME.md) so live deploys keep working.

## Security notes (read before exposing it)

- **TLS is terminated at the edge.** `force_https = true` in fly.toml means no
  plain-HTTP reach; the registry speaks plain HTTP only on its private
  internal port. Never expose the raw `:8080` to the internet -- the security
  model (docs/plugin-security.md) treats plain-HTTP as MITM-able.
- **Admin token is a secret, off by default.** With no
  `POLARIS_REGISTRY_ADMIN_TOKEN`, moderation endpoints are DISABLED -- a
  tokenless registry accepts submissions to the queue but nobody can approve
  them, so nothing is ever installable (safe, if useless). Set the secret to
  moderate.
- **`--trust-proxy` is ON in the image CMD** so the per-IP rate limiter reads
  the real client IP from Fly's `Fly-Client-IP` header instead of the edge's
  own address (otherwise every request shares one bucket). This is safe ONLY
  behind a SINGLE trusted proxy that terminates TLS and the raw port is not
  publicly reachable. **Do not enable `--trust-proxy` on a directly-exposed
  port** -- the header would then be attacker-controlled and the limiter
  spoofable. commandem logs a warning at startup when it is on.
  - On **Fly** the `Fly-Client-IP` header is authoritative -- nothing to
    configure.
  - On a **generic proxy** (nginx/Caddy/Render/Railway/Azure) there is no
    `Fly-Client-IP`; commandem then reads the **rightmost** `X-Forwarded-For`
    entry -- the IP your proxy observed and APPENDED. So your proxy MUST append
    (nginx `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`, Caddy
    default) and MUST sit as the single hop in front. A proxy that passes a
    client-supplied `X-Forwarded-For` through unchanged makes the limiter
    spoofable -- do not use `--trust-proxy` there.
- **The registry holds PUBLIC artifacts only.** No user project data ever
  reaches it; local-first is intact.
- **Data lives on the `/data` volume.** Without the volume, submissions are
  ephemeral (fine for a throwaway test).

## Cloudflare Tunnel -> your own subdomain (no container host needed)

Run the registry wherever (your Mac, a box) and let Cloudflare front it with
TLS on a hostname on YOUR domain. Nothing runs "in" Cloudflare (Workers/Pages
can't host a stateful Go server); the tunnel just routes the edge to your local
port. Verified end-to-end over a public tunnel.

Instant, no domain (ephemeral URL):

```bash
commandem registry serve --listen 127.0.0.1:7378 \
  --token-file admin.tok           # (no --trust-proxy for a throwaway test)
cloudflared tunnel --url http://127.0.0.1:7378
# -> https://<random>.trycloudflare.com  (TLS by Cloudflare)
```

Your subdomain (one-time login; `commandem.app` must be on Cloudflare):

```bash
cloudflared tunnel login                              # browser: pick the zone
cloudflared tunnel create commandem-registry
cloudflared tunnel route dns commandem-registry registry.commandem.app
# ~/.cloudflared/config.yml:
#   tunnel: commandem-registry
#   credentials-file: ~/.cloudflared/<UUID>.json
#   ingress:
#     - hostname: registry.commandem.app
#       service: http://127.0.0.1:7378
#     - service: http_status:404
commandem registry serve --listen 127.0.0.1:7378 --token-file admin.tok --trust-proxy
cloudflared tunnel run commandem-registry
```

Now clients use `POLARIS_RECIPE_REGISTRY=https://registry.commandem.app`. With
`--trust-proxy`, the rate limiter reads Cloudflare's authoritative
`CF-Connecting-IP` header (Cloudflare overwrites it, so it's not client-
forgeable through the edge) -- correct out of the box, nothing to configure.

## Other hosts

Any platform that terminates TLS and runs a container works the same way
(Render, Railway, Azure App Service, a VPS behind Caddy/nginx). The invariants:
(1) the edge does TLS and forwards to the container's plain-HTTP port; (2) the
admin token arrives as `POLARIS_REGISTRY_ADMIN_TOKEN` (or `--token-file`); (3)
if you keep `--trust-proxy` on, the proxy must be a SINGLE hop that APPENDS the
real client to `X-Forwarded-For` (see the trust-proxy note above) -- otherwise
drop `--trust-proxy` (override the CMD) and accept a coarser limiter.

## Verified submitter identity (GitHub, optional)

By default a recipe submission's `submitter` is a self-claimed string. To make
it a **verified GitHub login**, the server calls GitHub's `/user` with the token
the publisher's `recipe publish` sends -- no server-side GitHub credential is
needed (the server only validates the token). Two ways a publisher gets a token:

**Simplest -- the `gh` CLI (no OAuth app):** if the publisher has `gh`
authenticated, `commandem recipe publish x.md` just uses `gh auth token`
automatically and the entry records their verified login. Nothing to configure.
(That token is broad, so it's the right choice for a registry you *own*; for an
untrusted third-party registry, prefer the scoped device flow below.)

**Device flow (for publishers without `gh`, or a scoped token):** set up an
OAuth app so `recipe publish` runs GitHub's device flow. The one operator step:

1. Register a **GitHub OAuth App** (Settings -> Developer settings -> OAuth Apps),
   and enable **"Device Flow"** on it. The callback URL is unused for device
   flow; any placeholder is fine.
2. Give the **client id** (public, no secret) to publishers:
   `export POLARIS_GITHUB_CLIENT_ID=<client-id>`.

Then `commandem recipe publish x.md` signs the user in (a code + `github.com/login/device`
prompt), and the entry records `submitter_verified: true` with their real login.
Without the env set, publishing falls back to `--anonymous --submitter <handle>`
(unverified). There is no default client id -- GitHub identity is off until you
configure it.

## Staged hardening (not needed for a test)

- Run as nonroot (needs a volume-ownership init step; distroless-static has no
  shell to chown the mount).
- SSHSIG submitter signatures + a transparency log (see docs/plugin-security.md).
