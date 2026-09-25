---
mission_id: m-5fbbff1a
---
# Phase 533 design: Settings information architecture

Status: implemented and verified

## Trigger and evidence

The Settings sidebar was a flat list whose first destination was Chat. Provider
accounts, agent/model catalogs, global and project routing, and rate-limit
fallbacks were launched from a card inside Chat even though they configure the
execution fleet. Conversation visuals were also mixed into Chat, and roadmap
companion density was presented as chat appearance.

That structure made ownership unpredictable: users had to remember where a
control happened to be implemented rather than look under the object it changes.

## Ownership rule

Every setting belongs to the most stable object it changes:

- **Agents** owns provider identities, account profiles, models, routing, and
  unattended-run defaults.
- **Security** owns policy, permissions, autonomy, hard-floor overrides,
  approval posture, and standing directives.
- **Loadouts** owns reusable cross-cutting execution configurations.
- **Chat** owns conversation behavior, reusable prompts, message wording, and
  transcript rendering behavior.
- **Audio** owns input and playback.
- **Appearance** owns app and conversation visuals.
- **Layout** owns panes, sidebars, tabs, files, and companion geometry.
- **Projects**, **Mobile**, **Keyboard**, and **System** retain their literal
  scopes.

The sidebar groups those destinations as Agents & Work, Workspace, and App &
Devices. Search keywords follow the new owners, while stable raw destination
IDs remain unchanged so existing contextual and persisted routes survive.

## Routing corrections

Agent, account, model, effort, and permission controls in chat route to Agents.
Session controls continue to route to Chat, and appearance controls continue to
route to Appearance. The Agents page exposes the combined account/model manager
directly and names account management in its visible button.

## Acceptance

- Account/profile/model controls are visible on Agents without opening Chat.
- Security is a first-class destination rather than a subsection of Agents.
- Chat contains no provider identity, account, model, fallback, or visual-style
  configuration.
- Appearance contains conversation visuals; Layout contains companion geometry.
- Sidebar groups and destinations fit at the normal 640-by-560 Settings size.
- Explicit Agents, Chat, Appearance, and Layout snapshots render without
  clipping, and contextual route plus full Swift tests pass.
