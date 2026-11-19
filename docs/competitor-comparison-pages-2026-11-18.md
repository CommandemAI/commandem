# Paseo's "Alternatives" comparison pages, analyzed (2026-11-18)

Method: public pages only, read 2026-11-18 from the footer of https://paseo.sh (Alternatives section).
No sign-ups, downloads or code run; nothing about Commandem or its owner was sent out. Page bodies were
read through a summarizing fetch tool, so quoted wording is as reported by that tool and should be
re-checked against the live page before we quote it publicly. Title tags and meta descriptions were read
directly from the HTML (curl, same day). Paseo's claims about competitors are uncited and unverified by us.

## 1. The eight pages

All share one slug pattern, `https://paseo.sh/alternatives/<name>`, a canonical tag pointing at itself, and
the same page skeleton (section 2). Per page, only what differs is listed.

### Conductor, https://paseo.sh/alternatives/conductor
- **Title:** "Open Source Conductor Alternative With Linux, Windows, and Mobile". Meta: Apache-2.0-style pitch
  (open source, native mobile, self-hosted daemon, extensible client).
- **Structure:** H1 "Paseo vs Conductor"; The main difference, Architecture, Providers, Application plugins,
  Panes, GitHub, CLI, Worktrees and services, Mobile, Voice, Comparison (about 25 rows), Sponsors. About
  1,000 to 1,200 words.
- **Dimensions:** license, platforms, remote access, providers, plugin API, PR hosts, worktree dev URLs,
  mobile, voice, price.
- **Framing of the rival:** factual and hedged ("does not currently support", "does not document", "coming
  soon"). Names a fact about money: "$22 million Series A", "$50 per month Pro plan". No link to Conductor docs.
- **Claims about Paseo:** Apache 2.0; macOS, Linux, Windows, iOS, Android; mobile is "the full app ... with
  full feature parity with desktop"; per-worktree dev server URLs; local speech-to-text and text-to-speech.
- **Testable against us:** none directly (Conductor is a Mac app; no overlap claim about verification).

### Superset, https://paseo.sh/alternatives/superset
- **Title:** "Open Source Superset Alternative With Native Mobile". About 1,000 words.
- **Sections:** The main difference, License, Architecture and access, Providers, Application plugins,
  Workspaces and review, Automation, Pricing, Comparison (24 rows, 3 columns), Sponsors.
- **Framing:** leads with licensing and accounts: Superset "requires a Superset account and GitHub sign-in",
  is source-available under Elastic License 2.0; remote and team features behind paid plans; mobile "coming
  soon". Gives Superset credit in shared rows (CLI plus SDK plus MCP server; terminals; diff review).
- **Claims about Paseo:** "runs locally without an account", "free with no seat limits", opt-in E2E
  encrypted relay, telemetry "None", plugins across all clients.
- **Testable against us:** account-free and no-telemetry claims are shared with us; do not present as ours alone.

### OpenChamber, https://paseo.sh/alternatives/openchamber
- **Title:** "OpenChamber Alternative With Multi-Provider Orchestration". About 1,000 words.
- **Sections:** The main difference, Architecture, Providers, Application plugins, Workspaces and review,
  Automation, Mobile and voice, Comparison (about 25 rows), Sponsors.
- **Framing:** narrower-versus-broader: "OpenChamber builds its agent workflow around OpenCode"; its mobile
  app is a Capacitor WebView versus Paseo's React Native. Concedes both are open source (MIT versus
  Apache-2.0) and credits OpenChamber features (multi-run comparison, Fusion, guided walkthroughs) in prose.
- **Claims about Paseo:** orchestrates many harnesses from desktop, mobile, web and CLI; "Paseo plugins
  extend Paseo itself".

### Happy Coder, https://paseo.sh/alternatives/happy-coder
- **Title:** "Happy Coder Alternative With Worktrees and Multi-Provider Support". Meta leads with worktrees.
- **Sections:** The main difference, Architecture, Panes, GitHub, Mobile, Providers, Application plugins,
  Worktrees and services, CLI, Voice, Comparison (24 rows), Sponsors. About 1,000 to 1,200 words.
- **Framing:** the most dash-heavy table: many Happy Coder cells are "-" (meaning "not listed", which a
  reader can take as "absent"). Concedes native iOS and Android apps, voice, and a macOS app with files,
  diffs, terminals and previews. Says it "does not currently create or manage the worktree lifecycle".
- **Claims about Paseo:** each agent in its own git worktree; dev-server URLs so "parallel agents don't fight
  for the same port"; telemetry none.

### Codex App, https://paseo.sh/alternatives/codex-app
- **Title:** "Open Source Codex App Alternative With Native Mobile and Multi-Provider Support".
- **Sections:** The main difference, Architecture, Providers, Application plugins, Desktop platforms, Mobile,
  Worktrees and local setup, GitHub and review, CLI and automation, Voice, Comparison (24 rows), Sponsors.
  About 1,500 words, the longest with Orca.
- **Framing:** privacy and ownership: "Using those product surfaces requires an OpenAI account, and cloud
  work runs on OpenAI-managed infrastructure". Credits Codex with CLI, IDE extension, web app, automations,
  SDK, ChatGPT Remote on mobile. Notes the Codex CLI is open source while the app is proprietary (fair detail).
- **Claims about Paseo:** "does not upload or store your code"; the relay "cannot read your code, messages,
  or agent output"; "does not require a Paseo account, collect telemetry, or depend on a Paseo cloud
  service"; supports any ACP agent.
- **Testable against us:** the relay claim is about their relay; we have no third-party relay at all. Our
  local-first line can be put beside it without disparagement.

### Claude Desktop, https://paseo.sh/alternatives/claude-desktop
- **Title:** "Open Source Claude Desktop Alternative With Native Mobile and Multi-Provider Support".
- **Sections:** The main difference, Architecture, Providers, Application plugins, Desktop platforms, Mobile,
  Panes, GitHub, CLI and automation, Worktrees and services, Voice, Comparison (about 25 rows), Sponsors.
  About 1,200 to 1,400 words.
- **Framing:** the fairest page. Credits a graphical Code tab, live app preview, PR monitoring "depending on
  the workflow and permissions", scheduled tasks, SSH hosts. Describes Claude Desktop as "the
  Anthropic-controlled host application" (the one loaded phrase).
- **Claims about Paseo:** same set as Codex App; plugins add "workspace panels, sidebar items, composer
  attachments, themes, and Command Center items".

### OpenCode Desktop, https://paseo.sh/alternatives/opencode-desktop
- **Title:** "OpenCode Desktop Alternative With Native Mobile and Multi-Provider Orchestration".
- **Sections:** as Claude Desktop plus a "Privacy and source" section (14 headings). About 1,000 to 1,200 words.
- **Framing:** frames OpenCode as a strong multi-model runtime and Paseo as the layer around it (and
  Paseo runs OpenCode). Hedges with attribution to OpenCode's own docs. Notes "OpenCode share links are
  public when you create them" (a specific, checkable fact). Desktop described as beta.
- **Weak spot:** many "-" cells; "Plan usage: Yes" is vague.

### Orca, https://paseo.sh/alternatives/orca
- **Title:** "Orca Alternative for Agentic Development" (no "Open Source" prefix: Orca is also open source).
- **Sections:** The main difference, Architecture and remote machines, Mobile and the relay, Chat, Providers,
  Application plugins, Scope, Workspaces and review, Automation, Accounts and telemetry, Comparison
  (about 24 rows), Sponsors. About 1,500 words.
- **Framing:** the most specific of the eight. The main difference is stated as a design choice: "Paseo is
  built around agent chat" versus "Orca is built around terminals", and "includes many tools in the core
  app" is credited as a real advantage. Table cells carry qualifiers instead of dashes ("beta, Orca account
  required", "Anonymous usage data, opt-out"). Does state the funding fact: "venture-funded company (Y
  Combinator)". Links to Paseo's own connectivity doc and relay repo.
- **Claims about Paseo:** the relay needs "no VPN, port forwarding, SSH, or an account"; niche features are
  plugins.

## 2. Claims about Paseo we could test (all self-reported by Paseo)

| Claim (page) | Why it matters to us | How to test |
|---|---|---|
| Mobile has "full feature parity with desktop" (Conductor, Superset, OpenChamber, Codex App, Claude Desktop, OpenCode Desktop) | Sets the bar we are measured against | Run the public Android or web app, compare to the desktop feature list. Needs a public beta and owner approval; no sign-ups were made here |
| "Does not upload or store your code"; relay "cannot read" content (Codex App, Claude Desktop) | Our local-first, no-relay claim sits next to it | Read https://github.com/getpaseo/paseo-relay (public) and its connectivity doc |
| Telemetry "None" (all) | Parity, not a differentiator | Their README claim; ours is the same |
| Plugins on desktop, web and mobile | Ecosystem reach | Count https://paseo.sh/plugins (paseo.sh says 400+) |
| Schedules and heartbeats "Yes" (all) | Probes are not built | Cannot answer until Probes ship |
| Agent orchestration "agents create worktrees and launch other agents" | Squadrons are not built | Same |
| "Plan usage: Yes" | Vague | Read docs |

Not on any page: verification of "done", a cross-agent guardrail policy, an ACP-agent-in-editor mode.
Absence from a comparison table is not evidence of absence in the product; see the 2026-11-18 analysis.

## 3. Common patterns

**Template (identical across all eight).**
1. Title: "[Open Source] <Rival> Alternative With <3 Paseo differentiators>". Slug `/alternatives/<rival>`.
2. H1 "Paseo vs <Rival>", no hero or CTA.
3. "The main difference": one paragraph, the thesis.
4. 7 to 11 dimension sections, one short prose paragraph each: Architecture, Providers, Application plugins,
   Mobile, Worktrees, GitHub, CLI, Voice (order varies by rival).
5. "Comparison": one table, three columns (Dimension, Paseo, Rival), 22 to 25 rows. The Paseo column is
   the same on every page (the rows are fixed; the Rival column is rewritten).
6. Sponsor block (Hoplite), then the site footer with the other seven Alternatives links (cross-linking
   all eight), downloads, community.

**Tone.** Confident, product-focused, declarative. The rival is described neutrally in the first sentence,
then limited by phrasing ("does not document", "does not currently", "coming soon", "-"). The sentence
"<Rival> does not document an application extension API for adding both server behavior and native client
components" recurs on six pages: it is a careful claim (about documentation) that always lands on Paseo's
strongest unique feature.

**Length and SEO.** 1,000 to 1,500 words plus a table. Titles put the rival's name first and the
differentiators last, 60 to 85 characters (some run long). Meta descriptions are one sentence naming the
rival and three Paseo features. Slugs are the rival's name. Canonicals self-reference. Internal links from
each page to three or four other alternatives pages. Target query: "<rival> alternative".

**What makes the good ones persuasive.**
- A one-paragraph thesis that names the real design difference (Orca page: chat versus terminals).
- Concessions that cost something: the rival's real strengths named with specifics (Claude Desktop's Code
  tab and scheduled tasks; Happy Coder's native apps; Codex CLI is open source).
- A table with qualifiers in cells, not bare dashes. Bare dashes ("-") read as "absent" when they mean
  "not listed"; that is the weakest habit and invites a rebuttal.
- Verifiable specifics: funding, license names, plan price, beta status.
- Same table shape everywhere, so readers who open two pages learn the format once.

**Weaknesses worth not copying.**
- No sources for any claim about the rival; no dates; no "last checked" line.
- The Paseo column is the same on every page, so rows where Paseo is merely at parity (telemetry, license)
  are shown as wins.
- "Full feature parity with desktop" is repeated without evidence.
- No reader-side "choose them if" guidance except implicitly; only the Orca and Claude Desktop pages come close.

**Ranking.** Strongest: Claude Desktop (https://paseo.sh/alternatives/claude-desktop), because it credits
the rival's real features and permissions caveats, uses qualified cells, and keeps one loaded phrase.
Runner-up: Orca, for the clearest thesis and the most specific table cells. Weakest: Happy Coder (many
bare dashes) and OpenCode Desktop (vague rows).

## 4. What we do differently

Dated source for every claim about the rival; a "last checked" line; "we found no public evidence"
instead of "does not"; a "choose them if" section; a table with qualifiers and a status column
(shipped, coming, not planned) for our own side. See `docs/drafts/commandem-vs-paseo.md`.

## Updates 2026-11-19

Appended, not a rewrite; the sections above stay as captured on 2026-11-18.

- **Superset: renamed and relicensed.** Superset was renamed Paradev and
  relicensed from Elastic License 2.0 (ELv2) to MIT on 2026-11-04. Verified from
  its repository commit. The Superset section above, which cites ELv2 as
  "source-available", is out of date on license and name; any Paseo claim built
  on that license difference no longer holds.
- **Conductor: reported acquisition, unconfirmed.** A third-party report says
  Conductor was acquired by Meta and that its cloud shuts down on 2026-11-20.
  This is not confirmed by a first-party source (no Conductor or Meta
  announcement was found). Treat it as a report only, and do not cite it as fact
  in anything we publish.
