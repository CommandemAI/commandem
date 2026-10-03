---
mission_id: m-5d574c56
---

# Website documentation and guides

Status: draft. Owner requested this Mission on 2026-10-03; publication is
a separate decision. This is not the deferred blog or editorial calendar.

## Causal chain

Trigger: the owner wants more release-ready workflows and a website guides
section. Evidence: product contracts live in repository designs and CLI help;
the public-facing handbook has not been certified against those contracts.
Mechanism: implementation evidence is organized for contributors rather than
someone trying to configure a project, recover a session, or resolve a sync.
Change: create a task-oriented, searchable, version-aware handbook with explicit
capability limits and verified examples. Confidence: the need is owner-stated;
task-finding usability and the current website content inventory remain to be
measured, not assumed.

## Information architecture

- Start: installation, prerequisites, first project and first agent conversation.
- Configure: Profiles, accounts, Loadouts, workspace settings, Saved Views and
  project defaults; explain which values are pane-, project- or Profile-scoped.
- Work: Plan, Campaigns/Missions, Monitor, approvals, receipts and Replay.
- Collaborate: Private Notes, Local Comments, addressed Board Messages, optional
  tracker destinations, exact review, retries and conflict resolution.
- Connect: Matrix context bridges, provider/account switching, capability and
  privacy limits. Deterministic retrieval is not described as an active GNN.
- Recover: quota/model-capacity errors, notifications, offline state, session
  ownership, update/relaunch and diagnostics without exposing credentials.
- Reference: navigation glossary, CLI links, supported/degraded/unavailable
  capabilities, troubleshooting and release-specific changes.

Each guide names its verified release/commit, intended platform, prerequisites,
steps, expected result, recovery route, capability limits and evidence source.
Use fictional fixtures only; screenshots must not contain personal data,
private projects, credentials or transcript content from real users.

## Implementation and acceptance

1. Audit the website repository and select its existing build/navigation/content
   mechanism; do not introduce a separate documentation app without evidence.
2. Add a Docs entry and guide landing page, task categories, accessible headings,
   breadcrumbs and stable URLs. Preserve the existing `.html` local-preview
   contract and validate source and built-output cross-links.
3. Write and verify the installation, Profile/account, Saved Views, notifications,
   Notes/Comments and provider-transition guides against the shipped contracts.
   Planned features are labelled planned; unavailable actions have alternatives.
4. Add a bounded static search/index and release metadata using the existing site
   stack, with empty/no-result/error states and no analytics or remote search
   dependency by default. Define an update check in the release checklist.
5. Run the site build/link checks, desktop and narrow-screen screenshots,
   keyboard/accessibility checks, stale-example checks and task-finding review.
   Prepare an offline preview. Deploy only after separate publication approval.

## Non-goals

No blog launch, undocumented SaaS promises, automatic public deployment,
provider-consent claims, account credentials or new training requirements.
Developer architecture remains in the repository rather than duplicated as a
second competing source of truth. Guides link to verified reference material.
