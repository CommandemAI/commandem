---
mission_id: m-cebc0bc3
---

# Complete app feature reference

Mission 646, owner request 2026-10-04. The six task guides from Mission 645
do not provide comprehensive feature discovery or configuration reference.
Evidence: 16 project tabs, 12 Settings sections, six named product workspaces,
17 Home widgets and configurable shortcuts live in independent app registries;
the handbook covers seven workflow groups. A new feature can ship without any
documentation change. The mechanism is missing inventory-to-document coverage.

Build a reviewed feature inventory and searchable reference hub, not another
set of primers. Distinguish tutorials (procedures), reference (feature behavior,
entry points, configuration and limits), troubleshooting and dated research.
Keep source-compatible `.html` links, offline reading, local search, shared
styles and no remote analytics/fonts/CMS. Existing guides remain useful.

## Coverage and confidence

- Inventory exact identifiers from project-tab, Settings, product workspace,
  Home-widget, sidebar and keyboard registries. Each must map to a real section.
- Use the Go core's existing `man --json` contract for the complete visible CLI
  command index. Do not invent a second command tree or run the indexed actions.
- Include a source-derived preferences/control appendix. Literal defaults are
  source defaults, not the user's current values; expression-defined defaults
  stay explicit rather than guessed. Credential values are never inventoried.
- Author substantive chapters explaining entry points, operations, scopes,
  persistence, cost/authority, provider limits and recovery. A control label
  alone is not adequate conceptual documentation.
- Publish an honest coverage summary: every declared registry entry can be
  accounted for; this does not certify every contextual UI action, runtime path,
  provider sign-in, OS behavior or future feature. Add sources as inventories grow.
- Fail closed on unknown/new/deleted IDs, invalid targets and changed reviewed
  source. Include a negative fixture with an added feature to prove the gate.

## Chapters

Reference overview/search/glossary; workspaces and Home; all project tabs;
planning/Week and execution/gates; history/Matrix/context; Profiles/Loadouts,
privacy and provider boundaries; collaboration/integrations/extensions;
all Settings categories and preference defaults; navigation/shortcuts;
the complete CLI index. Each connects to detailed workflow/recovery guides.

## Verification

Review source and inventory; links and current-source freshness; deterministic
inventory/coverage and search failure fixtures; real CLI JSON parity without
model calls; narrow/desktop browser checks and representative accessibility
audits. Keep failed controls and any unknown behavior visible. Commit and land
each coherent slice, update the Mission in the same session, preserve ongoing
studies, installed CLI/app and other agents' work. No deployment/publication
is authorized here; Mission 645 retains that owner gate and Mission 637 its
separate human acceptance.
