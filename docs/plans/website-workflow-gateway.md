# Commandem Server

Paseo Hub hosts trigger definitions and connects events to agents on a linked
daemon. Built-in sources include GitHub, Linear, Slack, Discord, schedules,
manual API requests, and authenticated webhooks. Trigger configuration pins a
target and can grant scoped messaging tools. See the [Hub trigger
reference](https://paseo.sh/docs/hub/triggers).

Commandem already has a GitHub webhook receiver for cache invalidation,
triggers and schedules, a queue, scoped MCP config, and reviewed outbound
comments. Extend those pieces through a versioned website contract. A
marketing site, project portal, or private dashboard should submit a product
event without owning agent credentials or implementing orchestration.

## Product names

**Commandem Server** is the self-hosted orchestration service. **Bridge**
is the operator surface for reviewing work and managing it across projects,
including shared workspaces served by Commandem Server. **Commandem SDK**
is the developer-facing interface for websites, connectors, and runners.

The current workflow gateway is the local intake pilot for Commandem Server.
Shared Bridge access and SDK packages are planned capabilities.

## Interoperability goal

Make Commandem a reference implementation for an open orchestration standard.
Specify workflow definitions, event and job lifecycles, approval and identity
boundaries, and evidence receipts. Publish a compatibility policy and a
conformance suite so an independent client, connector, and runner can join
the same workflow without importing Commandem internals. Put equivalent runs
through both implementations and test version negotiation, failure recovery,
and refusal at the same policy boundaries. Claim compatibility only for
verified contract versions and operations.

## Organization deployment

Ship a supported self-hosted deployment with an example container setup, a
persistent event store, HTTPS proxy instructions, health checks, and
documented backup, restore and upgrade. Start with one organization per
deployment. The organization owns the website endpoint, event data, policy,
and the machines or runners that execute work.

- **Ingress and connectors.** Expose a versioned HTTP event contract for a
  website backend or internal system. Map provider events into that contract
  using checked connector configuration. MCP serves as an optional tool
  interface for an approved workflow step.
- **Bridge.** Review events, configured workflows and linked work.
  Separate administrators who manage connections and policies from reviewers
  who approve actions and viewers who read status. Use the organization's
  identity provider for shared deployments. Machine identities can submit only
  the event types and project bindings assigned to them.
- **Execution boundary.** Keep provider credentials and execution on owned
  runners. The gateway stages or routes a named workflow revision. Public
  clients receive only status and outputs explicitly configured for them.
- **Deployable workflows.** Store versioned, reviewable workflow definitions
  in the organization's repo. Bind each revision to a source, allowed event,
  project, approval rule and output. Start with feedback intake and issue
  triage templates. Operators should be able to validate a change and roll
  back to a known revision.

## First vertical slice

1. A site backend sends an authenticated event for a configured feedback
   form. Require a source, event ID, and schema version. Bind each credential
   to one tenant and configured project and workflow. The website may show
   an approved, coarse result through an opaque submission status link.
2. Verify source authentication, bounded request size, and replay identity.
   Persist the accepted event and its original outcome together. A retry
   returns the same receipt. Treat submitted text as untrusted task data.
   Server-owned configuration chooses the actual project, workflow, and action.
3. Stage a work item in the existing queue. The owner reviews the destination,
   actor and proposed effect before starting an agent or posting externally.
   The gateway holds no model credentials. The browser holds no gateway
   secret. Use a small server-side endpoint for forms.
4. Provide one private operator screen with accepted events, linked queue
   items, and failures that need attention. Preserve the audit history.
   Install on a disposable local fixture site first. Keep existing receiver
   and scheduling behavior for current callers.

## Acceptance

Prove a clean install from the deployment kit. Bring up two separate fixture
organizations with distinct identities and configuration. A credential
issued to one must never accept an event or reveal a receipt for the other.
Recreate one instance from backup and retry an earlier event. The original
receipt survives and no second item is staged. Verify upgrades preserve
workflow revision links and operator decisions. Validate organization sign-in
and role boundaries before advertising the shared operator console.


Exercise a feedback submission from a real fixture page and independently
read back the staged item. Two identical deliveries produce one work item.
A changed payload under the same event ID conflicts. An invalid signature,
wrong tenant, cross-project target, oversized request, and forged action
stage no work. A visitor-visible status link exposes only that submission's
coarse result. Neither receipt nor browser output contains credentials,
private comments, full event payloads, or internal paths.

Start with documentation plus an authenticated HTTP contract that can be
called from any website stack. A small site-side helper and GitHub or Linear
event adapters can follow the proven slice. Reuse the collaboration pilot
for live connector validation. Add any automated launch or external write
only as a separate workflow with explicit authority, limits and audit
evidence. A general-purpose visual site builder is outside this slice.

## Run the local intake pilot

Build with `go build ./cmd/commandem-workflow-gateway`. Give the executable
a private state directory and a mode-0600 secret file containing a source
key of at least 32 bytes. Configure `-source`, `-project`, and `-workflow`
to bind the endpoint to one review destination. The default address is
`127.0.0.1:7380`.

Post JSON to `/v1/events`. Set `X-Commandem-Signature` to `sha256=` followed
by the hex HMAC-SHA256 of the exact request bytes.

```json
{"schema_version":1,"id":"example-1","source":"feedback-site","type":"feedback","payload":{"message":"Example feedback"}}
```

A valid submission returns HTTP 202 and an opaque `receipt_id` with
`status: pending_review`. An identical byte-for-byte retry returns the
same receipt. Reusing the ID with changed bytes returns HTTP 409. The
pilot creates a private review record and never dispatches an agent.
The shared console, runner release, and public status lookup remain
future integration work.
