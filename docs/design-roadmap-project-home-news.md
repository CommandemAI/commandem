# Roadmap as a project homepage

Status: owner proposal, design-first. No feed implementation or architecture approval is claimed here.

The owner wants a scrollable live project-news area at the top of each Roadmap. Make the page answer what changed, what needs attention, and what is next. Preserve the Roadmap route, mission references, clickable pulse, next action and existing engineering-health information.

## First visible slice

Add a compact Project news card near the top, initially showing three to five meaningful recorded updates. Use the same elevated card surface and theme vocabulary as the rest of Roadmap. Each row carries an event time, source and link to the underlying run, commit, deployment or check transition. Related failure/recovery events may be grouped while preserving their source records; no existing incident-correlation model is assumed. Urgent decisions remain easy to find alongside the feed. Missions and campaigns remain directly below the overview.

New updates must preserve the reader's position: show a new-items indicator instead of moving their scroll. Provide a full Activity destination and explicit older/end/unavailable states. Preserve last-good rows on refresh failure with checked-at and stale/partial information. Refresh only while visible, coalesce requests, bound each request, and fence responses on project changes. Read-only browsing must not mark Board messages read or perform notification/approval actions.

## Existing code to reuse and qualify

The existing internal/activity events and native ActivityFeedView provide recorded commits, runs, check transitions and deployments, stable row identities, fixtures, equatable rows and cached date formatting. The current feed loads on mount/manual refresh; it is not a live project-news contract. There is no activity HTTP endpoint/generated cross-client payload yet.

Source audit points to a prerequisite: explicit-project activity narrows Git configurations but can still gather global run/check/directive events, with limiting before final filtering. Qualify this through synthetic mixed-project controls before fixing or embedding it. Do not label the observation a reproduced privacy incident. The refresh path also currently maps failure to an empty list; the homepage must preserve last-good data and show the cause.

Roadmap has a history of ideal-height/nested-lazy layout wedges. Do not drop a large composed Activity list into its scroll hierarchy. Use a bounded independent leaf, retain the outer scroll allocation and lazy/document boundaries, and measure with the real mounted hierarchy. Keep draft, selected mission and reading anchor stable during updates.

## Reviewable phases and opposing controls

1. Qualify exact-project filtering for every event kind before limits, including a healthy selected-project event after many unrelated newer events. Retain read-only/process/tree controls and bounded local process ownership.
2. Define one versioned Go feed projection and generated TS/Kotlin/C# types for clients, with source fidelity, partial/stale states and an honest older-page contract. Reuse authenticated read scope; do not invent per-project ACLs the server does not implement. This is the intended shared seam; implementing every client consumer does not block the compact native prototype.
3. Prototype the compact native card using synthetic events. Compare short/tall windows, light/dark/authored themes, empty/error/partial/recovery, project-switch races, many updates, scrolling older, reduced motion, editor/selection continuity and request cancellation. New-items delivery must be demonstrated without reader jumps.
4. Review screenshots and the sample controls before broad rollout to desktop/web/mobile. No provider summary is required for the initial recorded-event feed; routine token/tool output does not become project news automatically.

Confidence: this is a source-grounded proposal, not shipped behavior. The mixed-project and refresh mechanisms still require current-source RED controls. Three independent read-only reviews are retained in local orchestration evidence; no provider calls, live owner-data scan, VM or UI experiment was used for this design discussion.
