# Commandem Server shared workspaces and runners

Organizations should be able to share a running workspace with teammates
and choose where it executes. Commandem Server is the authority for
workspace membership, run routing and review receipts. The first slice
extends the review-only gateway without changing existing device pairing.

## Shared workspace in Bridge

- Invite an organization member by link. The link opens a specific workspace
  after sign-in and expires. Store the workspace and invited identity on the
  server. A copied link alone grants no access.
- Start with Viewer, Collaborator and Approver. Viewers can inspect the
  permitted workspace and evidence. Collaborators can propose a prompt.
  Approvers can approve a named effect under the workspace's existing policy.
  Grant each role explicitly and log the actor for every change.
- Use one ordered prompt inbox per session. During an active turn, show a
  proposed prompt as waiting until accepted as a new turn. Persist the
  submission ID, author and delivery outcome. Resume subscriptions at their
  last event cursor. Never replay a prompt based solely on reconnect.
- Show who is viewing and who sent each prompt. Presence is transient.
  Revocation immediately closes the live stream and blocks future access.
  The browser and scoped API apply the same access rules.

## Runner portability

Start with organization-owned runners, on premises or in the organization's
cloud. Each run declares repository revision, workspace identity, limits and
required runner capabilities. The runner receives only the credentials it
needs for that run. Versioned registration, lease, heartbeat, cancellation and
receipt contracts let an independent runner join without loading Commandem's
internal packages.

Then add a managed cloud runner adapter. Use an isolated workspace per run,
a pinned base image, scoped credentials, explicit egress and compute limits,
and auditable teardown. Keep git and artifact handoffs portable so moving a
workflow between runner types preserves its identity and review trail.

## Proof before release

Use two fixture collaborators and two fixture organizations. Verify invited
and denied roles, forwarded and revoked links, simultaneous prompt ordering,
duplicate submission, interrupted delivery, reconnect, and audit attribution.
A viewer cannot send or approve. A different organization cannot read the
stream or copy a receipt. Run the same fixture through the browser and
independent API client.

For runners, first prove one owned runner can complete and cancel a synthetic
run, then repeat through a separately implemented runner. Include a stale
lease and cancelled-run control. Before running real workloads on a managed
provider, independently verify teardown, isolation and measured limits.
