# Commandem Server: planned shared workspaces and runners

Status: PLANNED future work. Nothing in this document is built or shipped.
The only part of Commandem Server that exists is the single-owner PREVIEW
intake described in `website-workflow-gateway.md`. It has no roles, no shared
workspaces, no runners and no organization support.

## What is planned

A later stage may let one small team share a workspace and let an owner choose
where work runs. The design rule that already holds today stays: the owner's
machine keeps tool execution, provider credentials and the approval decision.
A server may carry a person's answer to an approval; it never computes or
lifts a rule.

## Shared workspace in Bridge (planned)

- Invite a person by an expiring link that opens one workspace after
  sign-in. A copied link alone would grant no access.
- Roles would be Viewer, Collaborator and Approver. Each would be granted
  explicitly and every change logged with its actor. An owner Deny could not be
  lifted by any role.
- One ordered prompt inbox per session, with a cursor so a reconnect never
  delivers a prompt twice.
- Presence would be transient. Revoking a person would close their live
  stream at once.

## Runners (planned)

A runner would be a machine the owner controls that pulls work outbound. A
versioned registration, lease, pulse, cancellation and receipt contract would
let an independently written runner join without Commandem's internal
packages. A hosted runner is not planned for the preview and is not committed
to at all.

## Proof required before any of it ships

Two fixture collaborators and two fixture organizations. A viewer cannot send
or approve; a forwarded link grants nothing; a reconnect delivers zero
prompts; revocation closes a live stream; a second implementation completes
and cancels a synthetic run; a stale lease is refused. Before it is
advertised: a written threat model and an external-style security review.
Until then, host Commandem Server only for yourself.
