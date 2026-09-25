---
mission_id: m-c2b82e02
---
# Phase 532 design: Account profiles as execution hubs

Status: implemented and verified

## Trigger and evidence

Account profiles already isolate provider-owned credentials and session
history, but the profile sheet presented mostly sign-in controls. The reusable
execution bundles formerly labeled Missions could select an account by name,
yet the account profile did not reveal those dependencies. Forgetting a profile
cleared default and project routing while leaving custom bundles pointed at an
account that could no longer be selected.

The product nouns also overlapped: a Profile is an identity, while the bundle
of agent, model, effort, permissions, tools, and behavior is equipment for work.
That bundle is a Loadout. Mission remains available for a bounded roadmap phase.

## Ownership boundary

- The provider owns credentials, authentication state, and provider history.
- Commandem stores the provider name, non-secret profile name, and routing
  references.
- A Loadout references an account profile by name. It never copies a token or
  changes provider-owned files.
- Forget removes the profile from Commandem. It preserves provider files and
  resets Commandem-owned references so they cannot silently become stale.

## Profile surface

The account profile is the inspection and routing hub for one provider identity:

1. Select, add, sign into, or forget the profile.
2. See whether it is the provider default and make it the default.
3. See explicit project overrides routed through it.
4. See linked Loadouts with their model and effort, then open the Loadout
   manager directly.
5. Retain the existing connection, model-catalog, and usage context in the same
   surface.
6. Before forgetting, explain exactly which Loadouts and project overrides will
   be reset and that provider-owned credentials stay on disk.

## Compatibility

The user-facing surface changes from Missions to Loadouts. The existing
`WorkMode` Codable type, preference keys, and settings route identifier stay
unchanged so saved configurations and deep links survive the rename.

## Acceptance

- Linked Loadouts match both provider and normalized account name.
- Forgetting a profile resets only matching custom Loadouts and existing
  account-routing references.
- Other providers and accounts remain unchanged.
- The removal explanation names the routing effects before the action.
- A scripted 600-by-760 account-profile render shows the routing and Loadout
  section without clipping.
- Focused and full Swift tests pass, followed by a release build.
