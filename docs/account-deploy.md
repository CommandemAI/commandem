# Deploy the account service preview

`commandem-server account` supplies optional sign-in with Google, GitHub,
and Apple. It stores identity and session records. It does not receive
project code, prompts, or approvals. The account launch configuration leaves
team mode disabled. Run one server per state directory.

## Install on the origin

Use the native Linux binary matching the host architecture. Install it at
`/usr/local/bin/commandem-server`. Create a dedicated system user and group
named `commandem-account` with no login shell. Keep the origin's inbound
security group empty. Use Systems Manager for maintenance.

The files in [deploy/account](../cmd/commandem-server/deploy/account/) are
the account-mode systemd configuration.

1. Install the unit under `/etc/systemd/system/`. Copy `account.env.example`
   to `/etc/commandem-account/env` with owner root and mode 0600. Set the
   public HTTPS origin and provider identifiers. Configure provider callbacks
   at that origin under `/auth/callback/google`, `/auth/callback/github`,
   and `/auth/callback/apple`.
2. Store the session key (at least 32 bytes) and the three provider secrets
   as encrypted Systems Manager parameters. The helper uses
   `/commandem/account/{session-key,google-client-secret,github-client-secret,apple-key}`.
   Give the instance role read and decrypt access only to the parameters and key it needs.
   Install the root-owned helper at `/usr/local/sbin/commandem-account-secrets`
   with mode 0700. It installs mode-0600 files into the service's tmpfs
   runtime directory before startup. The environment file holds paths and
   public identifiers. Keep secret values out of unit files, argv, and logs.
3. Start the service with `systemctl daemon-reload` and
   `systemctl enable --now commandem-account.service`. Inspect the journal
   for a successful bind at `127.0.0.1:8443`. Only the data directory
   is writable by the running server outside its private temporary directory.
4. Point a separately supervised Cloudflare Tunnel at
   `http://127.0.0.1:8443`, with the intended public hostname as its only
   ingress rule and a final 404 rule. Keep tunnel credentials under its
   own service user in tmpfs. The adjacent proxy must overwrite
   `CF-Connecting-IP` with one IP address and forward HTTPS with one
   `X-Forwarded-Proto: https` value. Missing or invalid metadata is refused,
   including on health checks. Avoid running untrusted workloads on the origin.

If Apple requests a domain association file, install the exact file at
`/etc/commandem-account/apple-developer-domain-association.txt` and set
`COMMANDEM_ACCOUNT_APPLE_DOMAIN_ASSOCIATION_FILE`. The service exposes it at
`/.well-known/apple-developer-domain-association.txt`. With no readable
configured file, the route returns 404. Use `commandem-server account --help`
for all flags and their environment names.

## Check and back up

Check `https://account.example.org/healthz` through the tunnel to verify both
readiness and forwarding. From the origin itself, use
`curl -fsS -H 'CF-Connecting-IP: 127.0.0.1' -H 'X-Forwarded-Proto: https' http://127.0.0.1:8443/healthz`.
A successful probe returns `ok`. A 503 names the failed readiness check.
The `Commandem-Signups-Paused` response header reports `hourly` or `total`
when a cap is reached. A refused signup logs `signups paused`. Existing
accounts can still sign in.

Schedule an off-peak backup as the account service user to a separate
mode-0700 directory.

```sh
commandem-server backup --data-dir /var/lib/commandem-account --out /var/lib/commandem-account-backups/account-YYYYMMDD.tar.gz
```

The backup reads a running service's files while it holds the data lock.
Protect archives as private account data, keep a bounded rotation, and copy
them to encrypted storage. Rehearse restoration into an empty isolated
directory with `commandem-server restore --in ARCHIVE --data-dir EMPTY_DIR`.
Keep the signing secrets backed up separately. Reusing the session key is
required to preserve existing sessions. For a rollback, stop the service
before replacing state and retain the failed deployment's data separately.
