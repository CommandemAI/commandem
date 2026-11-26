# Commandem Server: planned website intake

Status: the single-owner intake described below is a PREVIEW. The design
section describes future work, including shared workspaces and runners.

## Goal

A website or project portal should be able to submit a product event, such as
feedback, to the owner's own machine without holding any agent credential or
implementing orchestration. The owner reviews each event before any agent
acts on it.

## Product names

**Commandem Server** is the self-hosted intake service. **Bridge** is the
operator screen in the Commandem app. A developer SDK for site backends
(`sdk/workflow`) exists as a preview; connectors and runners are planned.

## Planned design

- **Signed intake.** A versioned HTTP event contract. Each credential binds
  one source to one project and workflow. Submitted text is untrusted task
  data; server-owned configuration picks the actual project, workflow and
  action.
- **Receipts.** The accepted event and its original outcome are stored
  together, and an exact retry returns the same receipt.
- **Review first.** A later step may stage a work item in the owner's queue
  after the owner reviews the destination and effect. The server holds no
  model credentials and the browser holds no server secret.
- **Planned, not built.** An operator screen in Bridge, an opaque status link
  for the submitter, deployment instructions, backup and restore, and an
  acceptance run with two fixture sites.

## Run Commandem Server (PREVIEW)

Commandem Server is a PREVIEW. It is loopback only, for one owner, one
source, one project and one workflow, and it never dispatches an agent. It is
for trying the intake contract on your own machine, not for production.

Build with `make build` (or `go build ./cmd/commandem-server`). Give the
executable a private state directory and a mode-0600 secret file containing a
source key of at least 32 bytes. Configure `-source`, `-project`, and
`-workflow` to bind the endpoint to one review destination. The default
address is `127.0.0.1:7380`; any non-loopback address is refused at startup.
To reach it from elsewhere, put a tailnet front in front of it.

Post JSON to `/v1/events`. Set `X-Commandem-Signature` to `sha256=` followed
by the hex HMAC-SHA256 of the exact request bytes.

```json
{"schema_version":1,"id":"example-1","source":"feedback-site","type":"feedback","payload":{"message":"Example feedback"}}
```

A valid submission returns HTTP 202 and an opaque `receipt_id` with
`status: pending_review`. An identical byte-for-byte retry returns the same
receipt. Reusing the ID with changed bytes returns HTTP 409.

Limits: events past `-rate-limit` per minute (default 60) return 429 with
`Retry-After`; once `-max-records` records are stored (default 5000) new
events return 507 and nothing is written. Each record carries `received_at`.
A malformed record is quarantined to `<name>.corrupt`. The list still
returns its other records. A later submission can stage that event ID again
because the unreadable record could not establish a prior receipt.

With `-operator-token-file` (a separate key from the source key), the owner can
list pending-review metadata at `GET /v1/reviews/pending`. The list never
includes message text.

The single-owner preview covers intake and a metadata list. Organization
deployments, shared workspaces, runners, and public status links are future
work. See [the shared workspace and runner plan](server-shared-workspaces-and-runners.md).
