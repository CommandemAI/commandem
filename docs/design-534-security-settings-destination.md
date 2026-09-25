---
mission_id: m-1f8064c3
---
# Phase 534 design: First-class Security settings

Status: implemented and verified

## Trigger and evidence

The Settings reorganization moved account and model ownership out of Chat, but
left policy, elevated access, hard-floor overrides, autonomy, restart posture,
and standing directives inside Agents. The owner immediately identified the
missing category: a first-class trust boundary was still represented only as a
subsection.

The mechanism is the same information-architecture failure at a smaller scale:
an Agent is an execution resource; Security governs what every execution
resource may do. Conflating them makes policy harder to discover and makes an
agent-specific control look fleet-wide when it is not.

## Change

- Add **Security** as a stable Settings destination with a shield icon.
- Move fleet policy, elevated-tool approval, hard-floor overrides, guarded-auto
  autonomy, restart posture, and standing directives from Agents to Security.
- Route the chat permission-mode control to Security on secondary click.
- Move security, permission, privacy, secret, directive, floor, and approval
  search terms to Security.
- Keep provider identities, accounts, models, routing, and unattended-run
  defaults under Agents.

## Compatibility and acceptance

Existing Settings route IDs remain unchanged; Security adds the new `security`
ID. No stored preference keys or values move.

- Security appears visibly in the grouped sidebar.
- Agents no longer renders policy or permission sections.
- Permission-mode shortcuts open Security; account/model shortcuts open Agents.
- Security renders at normal Settings dimensions without clipping.
- Focused and full Swift tests, all snapshots, and a release build pass.
