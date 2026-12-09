# Deploying Commandem Server in team mode (PREVIEW)

Commandem Server has two modes in one binary.

- **Local mode** is the default. It is loopback only, for one owner, and is
  described in `docs/plans/website-workflow-gateway.md`. Nothing on this page
  changes it.
- **Team mode** (`--mode team`) is for one organization that runs the server
  in its own cloud account. People sign in with the organization's identity
  provider, hold a role, and review incoming feedback together.

Team mode is a PREVIEW. It has not been independently security reviewed.
Read "Security" at the end before you put it on the internet.

## What the server does and does not do

The server stores signed feedback events, role grants and an audit log. That
is all it holds.

It never runs an agent. It holds no model credentials and no tool
credentials. It decides no policy. Tools, credentials, the work queue and
each person's own Deny and Ask rules stay on that person's Mac. An
"accepted" review is a stored fact that a person's own machine may read
later. Nothing on the server acts on it, and no client reads it yet.

One deployment serves one organization. There is no multi-tenant hosting.

## Roles

Roles are explicit grants per person, keyed by verified email. Each role
includes the ones before it. The first time a person with a role signs in,
the role is bound to that account at the identity provider (its `sub`
claim). A different account that later presents the same email is refused
and the refusal is written to the audit log.

| Role | Can |
|---|---|
| Viewer | List pending reviews and read one review, including its text |
| Collaborator | Add a note to a pending review |
| Approver | Accept or dismiss a pending review |
| Admin | Grant and revoke roles, read the audit log |

A person who can sign in but holds no grant can only see their own identity
at `GET /v1/me`. The emails in `--admins` always hold Admin and can only be
changed in the configuration. A revocation applies to the person's very next
request.

## Endpoints

| Endpoint | Who |
|---|---|
| `GET /healthz` | Anyone (returns `ok`) |
| `POST /v1/events` | The source, with its HMAC signature (same contract as local mode) |
| `GET /auth/login`, `GET /auth/callback` | Sign-in with the identity provider |
| `POST /auth/logout` | Any signed-in person; ends all of that person's sessions |
| `GET /v1/me` | Any signed-in person; returns email, role and the CSRF token |
| `GET /v1/reviews/pending`, `GET /v1/reviews/{id}` | Viewer |
| `POST /v1/reviews/{id}/notes` | Collaborator, body `{"text":"..."}` |
| `POST /v1/reviews/{id}/decision` | Approver, body `{"decision":"accepted"}` or `"dismissed"` |
| `GET /v1/admin/grants`, `PUT /v1/admin/grants/{email}`, `DELETE /v1/admin/grants/{email}` | Admin, PUT body `{"role":"viewer"}` |
| `GET /v1/admin/audit?limit=100&before=<next_before>` | Admin |

Every request that changes something needs the `X-Commandem-CSRF` header set
to the `csrf_token` from `GET /v1/me`, and a JSON content type. There is no
web console yet: this is an API.

The audit endpoint returns the newest lines first, up to 500 per page.
When older lines exist the response carries `next_before`. Pass it back as
`before` to read the page before, and repeat until `next_before` is absent.
Every line in the file can be reached this way.

## Shared boards: devices, keys and boards (PREVIEW)

The shared board lets members of a workspace read each other's live Mission
state. The server stores ciphertext and routing metadata only: random
workspace, slot and device ids, member emails, public keys, envelope
numbers (version, epoch, sequence) and sizes. Names, titles and every board
field are encrypted on the Macs; the server never holds a key.

**Devices.** The browser is used once. The Mac runs `org enroll`, which
posts `{"email": "<who confirms>", "statement": "<signed device statement>"}`
to `POST /v1/enroll` (the statement is signed for this server's origin) and
gets back a code and `confirm_url`, `https://<server>/devices/confirm?code=<code>`.
That person signs in, checks that the code and fingerprint on the page match
the Mac, and presses the page's one confirm button (a same-origin form; this
page alone allows `form-action 'self'`, and its POST must carry this
server's `Origin` and the page's CSRF token). A web client can instead send
`POST /v1/devices` `{"code": "<code>"}` with the CSRF header. A code is for
the person the Mac named, expires after 15 minutes and works once. Ten wrong
codes per person, or per address, in 15 minutes make every attempt wait
(429 with `Retry-After`).

**Signed requests.** After that every org action from the Mac is signed by
the device key, with no cookie or token on disk. Headers:
`Commandem-Device`, `Commandem-Time` (Unix seconds), `Commandem-Nonce`
(base64, at least 16 bytes) and `Commandem-Signature` (base64 Ed25519 from
teamkeys `SignRequest`, over this server's origin, the method, the request
path with its query, the SHA-256 of the body, the time and the nonce). A
request with a body should also send the optional `Commandem-Body-SHA256`
(base64 of that hash). When present, the server verifies the signature
against it before reading the body (a forged request is a 401 that read
nothing), then reads at most the route's limit and checks the body hashes to
it (401 if not). When absent (older clients) the server reads the body under
its limit first, then verifies the signature over it. Bodies
are JSON with `Content-Type: application/json`. The server refuses a time
more than 5 minutes off, a nonce it has seen, a request signed before it
last started, and any `Origin` other than its own. The role is read from the
grants on every request, exactly as for a session; a person outside a
workspace gets the same 404 as a missing one.

| Endpoint | Way in | Who | Stores |
|---|---|---|---|
| `POST /v1/enroll` | none | anyone | a pending statement in memory, 15 minutes |
| `GET /devices/confirm?code=` | session | Viewer, the named person | nothing (HTML page with one confirm button; JSON on request) |
| `POST /devices/confirm` | session, form | Viewer, the named person | device record, as `POST /v1/devices` |
| `POST /v1/devices` | session | Viewer, the named person | device record: public keys, email, statement |
| `DELETE /v1/devices/{device}` | session | Admin | device revoked; its boards frozen |
| `POST /v1/workspaces` | session or device | Admin | workspace record |
| `GET /v1/workspaces`, `GET /v1/workspaces/{ws}` | session or device | Viewer, members | nothing |
| `PUT`, `DELETE /v1/workspaces/{ws}/members/{email}` | session or device | Admin, members | member list; removal freezes that member's boards |
| `POST /v1/workspaces/{ws}/slots` | session or device | Admin, members | a random slot id |
| `GET /v1/workspaces/{ws}/devices` | session or device | Viewer, members | nothing |
| `PUT /v1/workspaces/{ws}/root` | device | Admin, members | the root public key, pinned once |
| `GET /v1/workspaces/{ws}/root` | session or device | Viewer, members | nothing |
| `PUT /v1/workspaces/{ws}/roster` | device | Collaborator, members | the root-signed roster, exact bytes |
| `GET /v1/workspaces/{ws}/roster` | session or device | Viewer, members | nothing |
| `PUT /v1/workspaces/{ws}/keypackets` | device | Collaborator, members | the root-signed key packet, latest per epoch |
| `GET /v1/workspaces/{ws}/keypackets`, `.../keypackets/{epoch}` | session or device | Viewer, members | nothing |
| `PUT /v1/workspaces/{ws}/rewraps/{device}` | device | Collaborator, members, roster-active wrapper | a member's re-wrap of the current key for a roster device with no wrap |
| `GET /v1/workspaces/{ws}/rewraps` | device | Viewer, members | nothing (the calling device's re-wraps, current epoch) |
| `PUT /v1/workspaces/{ws}/recovery-kit` | device | Admin, members | the sealed recovery kit |
| `GET /v1/workspaces/{ws}/recovery-kit` | session or device | Admin, members | nothing |
| `GET /v1/workspaces/{ws}/boards` | session or device | Viewer, members | nothing (carries an `ETag`) |
| `GET /v1/workspaces/{ws}/boards/{slot}/{device}` | session or device | Viewer, members | nothing |
| `PUT`, `DELETE /v1/workspaces/{ws}/boards/{slot}/{device}` | device | Collaborator, members, own board | the device-signed board, exact bytes |
| `PUT /v1/workspaces/{ws}/freezes/{slot}/{device}` | device | Collaborator, members | the root-signed freeze record |
| `GET /v1/workspaces/{ws}/freezes/{slot}/{device}` | session or device | Viewer, members | nothing |
| `GET /v1/workspaces/{ws}/freezes/{slot}/{device}/pending` | device | Collaborator, members, root holders | nothing |

The rules the server enforces without a key:

- **Root pin.** An Admin's device pins the workspace root public key once.
  Every roster, key packet and freeze record must verify under it, so a
  member device cannot lock the owner out with a forged roster. A new root
  needs a new workspace.
- **Forward only.** A roster's version must go up and its epoch never down
  (409 otherwise). A key packet must belong to the current roster; the
  latest packet per epoch is kept and older epochs keep theirs.
- **Boards.** One per slot and device, written only by that device, signed
  by its roster key, at the roster's epoch, with a sequence above the stored
  one. Over 1 MiB is refused with 413 and nothing is written. Sections the
  server does not know are kept and returned unchanged.
- **Removal freezes, never deletes.** Removing a member or revoking a device
  freezes its boards: kept, never written or deleted again. A frozen board
  is served only after a root-signed freeze record that matches its exact
  bytes is stored. A root holder fetches those bytes and their digest from
  the `.../pending` route to sign that record.
- **Re-wrap on request.** A member device may wrap the current workspace
  key for a device the roster admitted while the owner's Mac was away. The
  server checks the re-wrap is signed by its sender, who is active in the
  roster, for an active roster device with no wrap in the current packet,
  at the current epoch. The recipient checks the key against the root's
  commitment.
- **Audit.** Removing a member and revoking a device each write their own
  line, then one `board.freeze` line per board they froze. Storing the
  owner's freeze record is `freeze.record.put`. Board publishes and reads
  are coalesced to one line per person, board and hour.
- `/v1/workspaces/{ws}/audiences/...` is reserved and answers 404.

## Required configuration

Team mode refuses to start if any required setting is missing. Every flag
can also be given as an environment variable, which is how container
platforms pass settings. A flag on the command line wins.

| Flag | Environment variable | Required | Meaning |
|---|---|---|---|
| `--mode team` | `COMMANDEM_SERVER_MODE` | Yes | Selects team mode |
| `--listen` | `COMMANDEM_SERVER_LISTEN` | Yes | Address to listen on, for example `0.0.0.0:8080` |
| `--data-dir` | `COMMANDEM_SERVER_DATA_DIR` | Yes | Directory for all state. Mount a volume here |
| `--public-url` | `COMMANDEM_SERVER_PUBLIC_URL` | Yes | The https origin people use, for example `https://commandem.example.org` |
| `--tls-cert`, `--tls-key` | `COMMANDEM_SERVER_TLS_CERT`, `COMMANDEM_SERVER_TLS_KEY` | One of TLS or proxy | The server ends TLS itself (TLS 1.2 or later) |
| `--behind-proxy` | `COMMANDEM_SERVER_BEHIND_PROXY` | One of TLS or proxy | One reverse proxy ends TLS in front of the server |
| `--proxy-ip-header` | `COMMANDEM_SERVER_PROXY_IP_HEADER` | With `--behind-proxy` | The one header that proxy sets with the client address |
| `--trusted-proxies` | `COMMANDEM_SERVER_TRUSTED_PROXIES` | With `--behind-proxy`, when the proxy is on another host | Comma-separated addresses or networks of that proxy, for example `10.0.0.0/16`. Loopback is always trusted, so a tunnel on the same host needs none |
| `--allow-insecure-network` | `COMMANDEM_SERVER_ALLOW_INSECURE_NETWORK` | No | With `--behind-proxy`, start on a non-loopback `--listen` address without `--trusted-proxies`. Prints a warning; use it only to read your proxy's address from the log |
| `--oidc-issuer` | `COMMANDEM_SERVER_OIDC_ISSUER` | Yes | Issuer URL, exactly as the provider publishes it |
| `--oidc-client-id` | `COMMANDEM_SERVER_OIDC_CLIENT_ID` | Yes | Client ID registered with the provider |
| `--oidc-client-secret-file` | `COMMANDEM_SERVER_OIDC_CLIENT_SECRET_FILE` or the value in `COMMANDEM_SERVER_OIDC_CLIENT_SECRET` | No | Omit for a public client that relies on PKCE alone |
| `--oidc-scopes` | `COMMANDEM_SERVER_OIDC_SCOPES` | No | Default `openid email` |
| `--session-key-file` | `COMMANDEM_SERVER_SESSION_KEY_FILE` or the value in `COMMANDEM_SERVER_SESSION_KEY` | Yes | At least 32 random bytes. Signs session cookies |
| `--session-ttl` | `COMMANDEM_SERVER_SESSION_TTL` | No | Default `8h`, at most `24h` |
| `--allowed-email-domains` | `COMMANDEM_SERVER_ALLOWED_EMAIL_DOMAINS` | One of domains, emails or groups | Comma-separated domains allowed to sign in |
| `--allowed-emails` | `COMMANDEM_SERVER_ALLOWED_EMAILS` | One of domains, emails or groups | Comma-separated exact email addresses allowed to sign in. Alone it admits only those addresses, not their domain. Combined with domains or groups it narrows them: a person must be on the list and pass the others. The sign-in must still come back with a verified email. Every `--admins` address must be on the list too, or that admin cannot sign in |
| `--allowed-groups` | `COMMANDEM_SERVER_ALLOWED_GROUPS` | One of domains, emails or groups | Comma-separated groups allowed to sign in |
| `--groups-claim` | `COMMANDEM_SERVER_GROUPS_CLAIM` | No | ID token claim that lists groups. Default `groups` |
| `--required-claim` | `COMMANDEM_SERVER_REQUIRED_CLAIM` | With the Google issuer and a domain list | `name=value`: an ID token claim that must be a string equal to the value, for example `hd=example.org`. Repeat the flag, or separate pairs with commas |
| `--admins` | `COMMANDEM_SERVER_ADMINS` | Yes | Comma-separated emails that always hold Admin |
| `--secret-file` | `COMMANDEM_SERVER_SECRET_FILE` or the value in `COMMANDEM_SERVER_SOURCE_KEY` | Yes | The source HMAC key, at least 32 bytes |
| `--source`, `--project`, `--workflow` | `COMMANDEM_SERVER_SOURCE`, `COMMANDEM_SERVER_PROJECT`, `COMMANDEM_SERVER_WORKFLOW` | Yes | The one source, project and workflow this deployment accepts |
| `--rate-limit`, `--max-records` | `COMMANDEM_SERVER_RATE_LIMIT`, `COMMANDEM_SERVER_MAX_RECORDS` | No | Intake limits, as in local mode |
| `--user-rate-limit` | `COMMANDEM_SERVER_USER_RATE_LIMIT` | No | Requests per minute per signed-in person. Default 120 |
| `--ip-rate-limit` | `COMMANDEM_SERVER_IP_RATE_LIMIT` | No | Requests per minute per client address. Default 300 |

When both a domain list and a group list are set, a person must satisfy
both. A secret file must be a regular file with mode 0600. Giving a secret
both as a file and as a variable is refused. The session key and the source
key must be different.

Make keys with:

```bash
openssl rand -base64 48
```

### TLS or one trusted proxy

The server never serves plain HTTP to people. Pick one.

- **TLS in the server.** Give `--tls-cert` and `--tls-key`. Proxy headers are
  ignored.
- **One proxy in front.** Give `--behind-proxy` and `--proxy-ip-header`. The
  server then listens in plain HTTP for that proxy only. It refuses any
  request that does not carry `X-Forwarded-Proto: https`, except
  `GET /healthz`. It believes the one header you named only when the
  request comes from a trusted proxy: a loopback address (a tunnel such as
  `cloudflared` on the same host), or an address in `--trusted-proxies` (a
  platform proxy on another host). The header must hold exactly one
  address; a list is refused. A request from any other peer, or without one
  usable address, is refused with 403, so no client can choose the address
  its rate limits are counted against. No other forwarding header is read.
  This is the same rule as the account service (`internal/proxyaddr`).

Behind a tunnel on the same host (the usual setup), every request comes from
loopback. Set `--behind-proxy` with `--proxy-ip-header CF-Connecting-IP`, or
every per-address limit (requests, wrong device codes) is shared by everyone.
The server warns at startup when it listens only on loopback without
`--behind-proxy`, and again on the first loopback request. When a request
from an untrusted peer is refused, it logs that peer once, so a missing
`--trusted-proxies` entry shows up in the log.

```sh
# cloudflared on the same host, forwarding to http://127.0.0.1:8080
COMMANDEM_SERVER_LISTEN=127.0.0.1:8080
COMMANDEM_SERVER_BEHIND_PROXY=true
COMMANDEM_SERVER_PROXY_IP_HEADER=CF-Connecting-IP
```

`cmd/commandem-server/deploy/team/team.env.example` starts from these
values. `CF-Connecting-IP` holds exactly one address; a header carrying a
list of addresses is refused with 403.

With a proxy, the server's port must be reachable only from the proxy.
Anything that can reach the port directly can write those headers itself.
In a container, the proxy on the host reaches the server from the Docker
bridge gateway, not loopback: add that address (often `172.17.0.1`) to
`--trusted-proxies`.

With `--behind-proxy`, a `--listen` address that is not loopback (such as
`0.0.0.0:8080`) is refused at startup unless `--trusted-proxies` is set,
because the server would otherwise speak plain HTTP on a network interface
with no proxy declared. Not sure of your proxy's address? Start once with
`--allow-insecure-network`: the server warns at startup, refuses every
request from a peer other than loopback, and logs the refused peer so you
can copy it into `--trusted-proxies`. Then remove the flag.

### Identity provider

Register a web application with your provider and set its redirect URI to
`<public-url>/auth/callback`. The server uses the authorization code flow
with PKCE (S256).

The server requires `email` and `email_verified: true` in the ID token. A
provider that does not send `email_verified` cannot be used in this preview.
Microsoft Entra ID does not send it by default, so sign-in is refused there
rather than trusting an email the person could have typed themselves.

For a group restriction the provider must put groups in the ID token. Many
need an extra scope (often `groups`, set with `--oidc-scopes "openid email
groups"`) and a setting on the provider side.

**Google.** An email-domain list does not prove that a Google account
belongs to your organization. Google also signs in personal accounts that
were registered on a company address, and it reports that address as
verified. Only the `hd` claim says the account is a member of a Google
Workspace domain. With the issuer `https://accounts.google.com` and
`--allowed-email-domains`, the server refuses to start unless you also give
`--required-claim hd=<your Workspace domain>`. If your organization's mail
is not on Google Workspace, do not use Google sign-in with a domain list:
use your own identity provider.

**Brokers that offer Google.** The `hd` check applies only to Google's own
issuer host, `accounts.google.com`. If you sign in through a broker (Auth0,
Firebase or Identity Platform, Cognito, Okta, or similar) that has "Sign in
with Google" or another social login turned on, the server cannot see that
the account came from Google, and a personal Google account on a company
address arrives as a verified email. Restrict at the broker: turn off social
connections for this application, or require a group or a claim that only
your organization's accounts carry, and set `--allowed-groups` or
`--required-claim` to match. The server prints a warning at startup when a
domain list is the only restriction on a non-Google issuer.

**Rebinding a person.** A role is bound to the first account that signs in
with its email. If a person legitimately gets a new account at the provider,
an Admin revokes the grant and grants it again; the next sign-in binds the
new account. For an email in `--admins`, remove it from `--admins`, restart,
add it back and restart again.

Group, domain and required-claim checks happen at sign-in. Roles are checked on
every request. To remove someone at once, revoke their grant.

## Storage, backup and restore

All state is under the data directory:

| Path | Holds |
|---|---|
| `records/` | One JSON file per event, as in local mode. Includes the feedback text |
| `team/grants.json` | Role grants |
| `workspaces/<id>/workspace.json` | Routing records only: random ids and member emails. No names and no content. Same quarantine and schema rules as the grants file; a file with a newer schema is left untouched and not served |
| `devices/<id>.json` | One confirmed device: public keys, email, state and its statement |
| `workspaces/<id>/root.json`, `roster.json`, `keypackets/<epoch>.json`, `recovery-kit.json` | The pinned root public key and the exact signed or sealed blobs clients sent. Ciphertext and public envelopes only |
| `workspaces/<id>/boards/<slot>/<device>.json`, `freezes/<slot>/<device>.json` | Boards (ciphertext, a frozen flag) and freeze records. A file that does not parse is quarantined and the rest still list |
| `audit/audit.jsonl` | The audit log: one JSON line per action, append-only, mode 0600, synced to disk per line |

A record or grants file whose content cannot be parsed is renamed to
`<name>.corrupt` and treated as absent. It is never overwritten. If the
grants file is quarantined, every granted role is gone until an Admin from
`--admins` grants again or you restore a backup. People lose rights; nobody
gains any.

Wrong permissions are handled differently. If `team/grants.json` or
`audit/audit.jsonl` is readable or writable by group or others, the server
refuses to start and prints the file's mode and the fix (`chmod 600` on the
file, `chmod 700` on its directory). It does not quarantine a file for its
permissions, because that would drop every role and every sign-out without
anyone noticing. Do not widen the modes to work around a volume owned by
another user; fix the ownership instead.

The audit log names who did what to which object and when. It holds no
feedback text and no note text. A line is written before the action runs.
If the line cannot be written, the action is refused. Refused attempts are
logged too, at most five lines per person in ten minutes; that person's next
line after the ten minutes carries `suppressed`, the number left out.

Run one instance per data directory. The server enforces this: it takes an
exclusive lock on `.lock` in the data directory for as long as it runs, and
a second server on the same directory refuses to start and says so. Each
process keeps its own copy of the role grants and writes the whole copy
back, so without the lock a second instance could put back a role the first
had revoked. As a second guard, a server never overwrites a grants file that
changed on disk since it read it.

A deploy must therefore stop the old instance before the new one starts.
Platforms that start the new instance first (a rolling deploy) will see the
new one fail until the old one is gone; each platform example says what to
set. The lock needs a volume that supports `flock`.

Back up and restore with the same binary:

```bash
commandem-server backup  --data-dir /data --out /backups/commandem-2026-11-24.tar.gz
commandem-server restore --in /backups/commandem-2026-11-24.tar.gz --data-dir /data
```

- A backup can be taken while the server runs. Each file is copied whole. It
  is a copy file by file, not one instant across all files.
- The archive is created with mode 0600 and never overwrites a file. It
  contains feedback text and member emails and is not encrypted. Store it
  as you would the volume.
- Restore only writes into an empty directory, so it cannot mix two
  histories. Stop the server, restore into a fresh volume, then start the
  server on it.
- Restore reads the archive to its end and checks its checksum. While it
  runs, and if it fails, the directory holds a file named
  `RESTORE_INCOMPLETE`. The server refuses to start on a directory with that
  file. Empty the directory and restore again from a good archive.
- Quarantined `.corrupt` files are included as evidence.

`backup` and `restore` also work on a local-mode `--state` directory.

## Container image

`cmd/commandem-server/Dockerfile` builds a static binary into a distroless
image with no shell. Both base images are pinned by digest. It runs as the
non-root user 65532, and `/data` is the only path it writes. Build from the repository root:

```bash
docker build -f cmd/commandem-server/Dockerfile -t commandem-server .
```

Run it with a read-only root filesystem:

```bash
docker run --read-only --cap-drop ALL --security-opt no-new-privileges \
  -v commandem-data:/data -p 127.0.0.1:8080:8080 --env-file docker.env commandem-server
```

Start `docker.env` from `cmd/commandem-server/deploy/team/docker.env.example`
(mode 0600), and add the session key and source key to that file. Do not use
`team.env.example` here: it sets a host data path and a loopback listen
address for a process on the host, and an env-file overrides the image's own
values, so the container exits at once or cannot be reached.

Check it: `curl -H 'X-Forwarded-Proto: https' -H 'CF-Connecting-IP: 203.0.113.9' http://127.0.0.1:8080/v1/me`
answers 401 once the proxy's address is in `COMMANDEM_SERVER_TRUSTED_PROXIES`.
The image listens on `0.0.0.0`, so it will not start without
`COMMANDEM_SERVER_TRUSTED_PROXIES`. To find the address, start once with
`COMMANDEM_SERVER_ALLOW_INSECURE_NETWORK=true`: requests then answer 403 and
the container log names the peer address to add.

Publish the port on `127.0.0.1` only, with the proxy on the same host. The
image listens in plain HTTP and trusts the proxy's forwarded headers, so
anything that can reach the published port directly can claim to be HTTPS and
to come from any address. Never publish it on all interfaces (`-p 8080:8080`).
If the proxy runs in another container, put both on a user-defined Docker
network and publish nothing.

The image sets `COMMANDEM_SERVER_MODE=team`, `COMMANDEM_SERVER_DATA_DIR=/data`,
`COMMANDEM_SERVER_LISTEN=0.0.0.0:8080` and `COMMANDEM_SERVER_BEHIND_PROXY=true`.
You must still supply the rest, including `COMMANDEM_SERVER_PROXY_IP_HEADER`.

The volume must be writable by user 65532. A new Docker named volume takes
that ownership from the image. A platform volume may be mounted owned by
root, and then the server stops at startup with a permission error. Each
example below says what to check.

## Platform examples

These examples show the shape of a deployment. They were written from each
platform's documented behavior and have not been run end to end. Check each
against the platform's current documentation, and test sign-in, a restart
and a restore before you rely on one.

Every example uses one instance, one volume, a health check on `/healthz`,
and secrets from the platform's secret store. Each uses Google sign-in for a
Google Workspace organization, so each sets the required `hd` claim to the
Workspace domain. With another provider, set its issuer and drop that line.

### Fly.io

```toml
# fly.toml
app = "commandem-example"
primary_region = "iad"

[build]
  dockerfile = "cmd/commandem-server/Dockerfile"

[env]
  COMMANDEM_SERVER_PUBLIC_URL = "https://commandem-example.fly.dev"
  # Fly-Client-IP is one address, the client as Fly's proxy saw it
  # (https://docs.fly.io/networking/request-headers); unverified until a real
  # deploy. Do not use X-Forwarded-For here: on Fly it is a list, and a
  # header carrying a list of addresses is refused with 403.
  COMMANDEM_SERVER_PROXY_IP_HEADER = "Fly-Client-IP"
  # Fly's docs do not name the network its proxy connects from. Use the peer
  # the server logs on its first refused request; do not guess wider.
  COMMANDEM_SERVER_TRUSTED_PROXIES = "<fly proxy network>"
  COMMANDEM_SERVER_OIDC_ISSUER = "https://accounts.google.com"
  COMMANDEM_SERVER_OIDC_CLIENT_ID = "your-client-id"
  COMMANDEM_SERVER_ALLOWED_EMAIL_DOMAINS = "example.org"
  # Google only: proves the account is in your Workspace domain.
  COMMANDEM_SERVER_REQUIRED_CLAIM = "hd=example.org"
  COMMANDEM_SERVER_ADMINS = "you@example.org"
  COMMANDEM_SERVER_SOURCE = "website"
  COMMANDEM_SERVER_PROJECT = "your-project"
  COMMANDEM_SERVER_WORKFLOW = "intake@1"

[mounts]
  source = "commandem_data"
  destination = "/data"

[http_service]
  internal_port = 8080
  force_https = true
  auto_stop_machines = "off"
  min_machines_running = 1

  [[http_service.checks]]
    method = "GET"
    path = "/healthz"
    interval = "30s"
    timeout = "5s"
```

```bash
fly volumes create commandem_data --size 1 --region iad
fly secrets set \
  COMMANDEM_SERVER_SOURCE_KEY="$(openssl rand -base64 48)" \
  COMMANDEM_SERVER_SESSION_KEY="$(openssl rand -base64 48)" \
  COMMANDEM_SERVER_OIDC_CLIENT_SECRET="your-client-secret"
fly deploy
fly scale count 1
```

Check: Fly mounts a new volume owned by root. If the server stops with a
permission error on `/data`, the volume needs its ownership set to 65532
once before the image can use it. Do not make the files group-writable
instead. Keep the machine count at one. Confirm that a deploy updates the
one machine in place, so the old server has stopped before the new one
starts; a second machine on the same volume would refuse to start.

### Render

```yaml
# render.yaml
services:
  - type: web
    name: commandem-server
    runtime: docker
    dockerfilePath: ./cmd/commandem-server/Dockerfile
    dockerContext: .
    numInstances: 1
    healthCheckPath: /healthz
    disk:
      name: commandem-data
      mountPath: /data
      sizeGB: 1
    envVars:
      - key: COMMANDEM_SERVER_PUBLIC_URL
        value: https://commandem-example.onrender.com
      # Render's own guide names CF-Connecting-IP for public web services
      # (https://render.com/articles/host-pocketbase-on-render), and
      # Cloudflare documents it as one address
      # (https://developers.cloudflare.com/fundamentals/reference/http-headers/).
      # Unverified until a real deploy. Render appends to X-Forwarded-For, and
      # a header carrying a list of addresses is refused with 403.
      - key: COMMANDEM_SERVER_PROXY_IP_HEADER
        value: CF-Connecting-IP
      # The network Render's public proxy connects from (Render's docs do not
      # name it; use the peer the server logs). Never Render's private
      # network: private-network callers bypass Cloudflare and can set
      # CF-Connecting-IP to anything.
      - key: COMMANDEM_SERVER_TRUSTED_PROXIES
        value: <render proxy network>
      - key: COMMANDEM_SERVER_OIDC_ISSUER
        value: https://accounts.google.com
      - key: COMMANDEM_SERVER_OIDC_CLIENT_ID
        value: your-client-id
      - key: COMMANDEM_SERVER_ALLOWED_EMAIL_DOMAINS
        value: example.org
      # Google only: proves the account is in your Workspace domain.
      - key: COMMANDEM_SERVER_REQUIRED_CLAIM
        value: hd=example.org
      - key: COMMANDEM_SERVER_ADMINS
        value: you@example.org
      - key: COMMANDEM_SERVER_SOURCE
        value: website
      - key: COMMANDEM_SERVER_PROJECT
        value: your-project
      - key: COMMANDEM_SERVER_WORKFLOW
        value: intake@1
      - key: COMMANDEM_SERVER_SOURCE_KEY
        sync: false
      - key: COMMANDEM_SERVER_SESSION_KEY
        sync: false
      - key: COMMANDEM_SERVER_OIDC_CLIENT_SECRET
        sync: false
```

Check: confirm which address Render's edge puts last in `X-Forwarded-For`.
If more than one proxy adds to it, the last value is an edge address rather
than the person's, and the per-address limit then groups people together.
That is the safe direction, but it is coarser. Also confirm the disk is
writable by user 65532, and that a deploy stops the old instance before it
starts the new one. If it does not, the new instance refuses to start.

### AWS (ECS on Fargate)

Use ECS on Fargate with an Application Load Balancer and an EFS volume. App
Runner is not suitable: it has no persistent volume, so records, grants and
the audit log would be lost on every deploy.

- **Load balancer.** An HTTPS listener with an ACM certificate, forwarding to
  a target group on port 8080 with health check path `/healthz`. By default
  the load balancer appends the client address to any `X-Forwarded-For` the
  client sent, and the server refuses a list. Set the load balancer
  attribute `routing.http.xff_header_processing.mode` to `replace`, so the
  header holds only the client address: a header carrying a list of
  addresses is refused with 403. Put the VPC CIDR the load balancer runs in
  into `COMMANDEM_SERVER_TRUSTED_PROXIES`. Unverified until a real deploy.
- **Network.** The task's security group accepts port 8080 only from the
  load balancer's security group.
- **Volume.** An EFS file system with encryption at rest, and an access point
  with POSIX user 65532:65532 and a root directory created with owner
  65532:65532 and permissions 0700.
- **Service.** Desired count 1, with deployment `minimumHealthyPercent` 0 and
  `maximumPercent` 100. The ECS default starts the new task before it stops
  the old one. The new task would then find the data directory locked and
  refuse to start, and the deploy would not finish.

```json
{
  "family": "commandem-server",
  "requiresCompatibilities": ["FARGATE"],
  "networkMode": "awsvpc",
  "cpu": "256",
  "memory": "512",
  "containerDefinitions": [{
    "name": "commandem-server",
    "image": "<account>.dkr.ecr.<region>.amazonaws.com/commandem-server:<tag>",
    "user": "65532:65532",
    "readonlyRootFilesystem": true,
    "portMappings": [{"containerPort": 8080}],
    "mountPoints": [{"sourceVolume": "data", "containerPath": "/data"}],
    "environment": [
      {"name": "COMMANDEM_SERVER_PUBLIC_URL", "value": "https://commandem.example.org"},
      {"name": "COMMANDEM_SERVER_PROXY_IP_HEADER", "value": "X-Forwarded-For"},
      {"name": "COMMANDEM_SERVER_TRUSTED_PROXIES", "value": "<your VPC CIDR, for example 10.0.0.0/16>"},
      {"name": "COMMANDEM_SERVER_OIDC_ISSUER", "value": "https://accounts.google.com"},
      {"name": "COMMANDEM_SERVER_OIDC_CLIENT_ID", "value": "your-client-id"},
      {"name": "COMMANDEM_SERVER_ALLOWED_EMAIL_DOMAINS", "value": "example.org"},
      {"name": "COMMANDEM_SERVER_REQUIRED_CLAIM", "value": "hd=example.org"},
      {"name": "COMMANDEM_SERVER_ADMINS", "value": "you@example.org"},
      {"name": "COMMANDEM_SERVER_SOURCE", "value": "website"},
      {"name": "COMMANDEM_SERVER_PROJECT", "value": "your-project"},
      {"name": "COMMANDEM_SERVER_WORKFLOW", "value": "intake@1"}
    ],
    "secrets": [
      {"name": "COMMANDEM_SERVER_SOURCE_KEY", "valueFrom": "<secrets-manager-arn>"},
      {"name": "COMMANDEM_SERVER_SESSION_KEY", "valueFrom": "<secrets-manager-arn>"},
      {"name": "COMMANDEM_SERVER_OIDC_CLIENT_SECRET", "valueFrom": "<secrets-manager-arn>"}
    ]
  }],
  "volumes": [{
    "name": "data",
    "efsVolumeConfiguration": {
      "fileSystemId": "<fs-id>",
      "transitEncryption": "ENABLED",
      "authorizationConfig": {"accessPointId": "<access-point-id>", "iam": "ENABLED"}
    }
  }]
}
```

Check: record files and the one-instance lock use `flock`. Confirm locking
works on your EFS mount before relying on it (start a second task by hand
and see it refuse), and keep the desired count at one.

## Security

Team mode is a PREVIEW and has not been independently security reviewed.
Until it has been, run it for your own organization, keep the people who
can sign in few, and do not treat the audit log as evidence that would
stand up against someone who controls the volume.

Report a vulnerability privately, as `SECURITY.md` describes.

### What it defends against

- **Someone on the internet without an account.** Every review and admin
  endpoint needs a signed session. Sign-in checks the ID token's signature
  against the issuer's published keys (RS256 and ES256 only) and its issuer,
  audience, expiry and nonce. A completed sign-in cannot be replayed.
- **Someone at the identity provider but outside the organization.** A
  verified email in an allowed domain, or an allowed group, is required to
  sign in, plus every `--required-claim`. With Google the `hd` claim is
  required, because a domain match alone admits personal accounts. A role
  still has to be granted before they can read anything, and a role is
  bound to the first account that signs in with its email.
- **A member doing more than their role.** The role is read on every request.
  Every grant, revocation, note and decision is written to the audit log
  first, and refused attempts are logged too. One person's refused attempts
  are limited to a few lines per ten minutes, so they cannot push other
  lines out of reach, and the audit endpoint pages back to the first line.
- **Two servers on one data directory.** The second refuses to start.
- **A hostile web page in a member's browser.** Cookies are HttpOnly, Secure,
  SameSite and bound to the host. Changes need a per-session token and a
  matching Origin. Responses carry a Content-Security-Policy that loads
  nothing and forbids framing, plus HSTS.
- **Flooding.** Requests are limited per client address before sign-in and
  per person after it. Intake is limited per source key, and the number of
  records still waiting for a decision is capped (`--max-records`). Decided
  records do not count against the cap.
- **Submitted text.** Feedback text is untrusted. It is stored and returned
  as JSON only, and never reaches an agent from here.

### What it does not defend against, and known limits

- **Anyone with the volume or a backup** can read all feedback text and
  member emails, and can edit grants and the audit log. Nothing is encrypted
  by the server and the audit log is not tamper-evident. Use the platform's
  volume encryption and access controls.
- **Anyone with the session key** can forge a session for any email. Changing
  the key signs everyone out. There is no key rotation with overlap.
- **Anyone who can reach the port behind the proxy** can claim any client
  address and claim the request was https.
- **A compromised or misconfigured identity provider.** The server trusts
  the issuer's statement that an email is verified, and its `sub` and other
  claims. A role is bound to the first account that signs in with its email
  after the grant. If the wrong account gets there first, it holds the role
  until an Admin notices and revokes it. An email that holds no role is not
  bound to any account.
- **A required claim** is compared as an exact string. A claim the provider
  sends as a list or a boolean cannot be required in this preview.
- **Decided records are kept.** They no longer count against the intake cap,
  and nothing deletes them, so the volume grows with every decision.
- **Someone with many sign-in-capable accounts** can still add audit lines
  (one sign-in line each, a few refused lines per account per ten minutes).
  The lines stay readable through `next_before`; they are not hidden.
- **Signing keys** cached from the provider are used for up to 24 hours when
  its key endpoint cannot be read. After that sign-in fails until it can.
- **Emails in `--admins`** hold Admin until the configuration changes and
  the server restarts.
- **Sessions** last until `--session-ttl` unless the person signs out.
  Removing someone from the identity provider does not end a live session.
  Revoking their grant removes their access at once.
- **The source key** is one shared HMAC key with no rotation and no signed
  timestamp. A captured event can be sent again; the server returns the
  original receipt and stores nothing new.
- **Rate limits and replay memory** are in memory. They reset on restart and
  are not shared between instances. Run one instance.
- **Secrets in environment variables** are visible to anything that can read
  the process environment. Prefer secret files where the platform has them.
- There is no web console, and no Commandem app reads team decisions yet.
