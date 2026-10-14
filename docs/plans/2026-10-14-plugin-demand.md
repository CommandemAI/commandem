# Plugin / extension / MCP server demand research — raw findings
Owner request 2026-10-14. Research only; nothing installed, no sign-ins performed.
All web numbers accessed 2026-10-14 unless a source shows its own different
"as of" timestamp (noted inline). This file is being assembled in two passes:
raw sourced data first, demand-theme synthesis + Commandem gap analysis +
Missions appended once all research threads report back.

---

## A. Paseo plugin directory (paseo.sh/plugins) — verified live, 2026-10-14

Source: `/tmp/paseo-src` (cloned 2026-10-13, v0.11.2) for the install-count
*mechanism* (`packages/website/src/plugins/install-count.tsx`, `installs.ts` —
daily/weekly/total windows, "advisory install counts" per `docs/plugins.md:141`),
plus live fetches of https://paseo.sh/plugins and its category pages for the
actual numbers (the clone has no live counts; the website does).

**Directory size**: 248 plugins by 84 authors (https://paseo.sh/plugins, fetched 2026-10-14).

**Most installed, all-time** (https://paseo.sh/plugins):
1. Progress (workspace progress tracker) — Steve Castaneda — 309-320 installs (site showed 309 in the ranked list, 320 on its own featured card)
2. Beautiful Chat (chat UI skin) — aborakati — 242
3. Bots (multi-agent orchestration) — Ondrej Rehacek — 192
4. Skills (Claude Skills management) — gpambrozio — 113
5. TokenLedger (sidebar token/cost tracker) — stv1024 — 98
6. Zerosub (provider) — Kapybara — 82-90

**By category, size** (https://paseo.sh/plugins): Themes 103, Utils 62, Workspaces 45,
Sidebar 44, Git 20, Providers 17, Orchestration 17, Daemon management 14, Extras 8.
(Themes is the single largest category by plugin COUNT, but no theme cracked the
all-time top-6 by installs — cosmetic plugins draw many small, low-install
submissions, not concentrated demand.)

**Git/issue-tracker category** (https://paseo.sh/plugins/category/git, 20 plugins):
Prompt Manager 56, Git Tree 38, Fresh Worktrees 17, GitHub Board 11, PR Radar 9,
Issues Workspaces 7, Github Integration 7, Turn Changes 7, Review Deck 6, Git
workspace 5, worktreeinclude 4, Github Kanban 4, Pr Views 4, Ado 2, gh stack 1,
Beam 1, Branch Garden 1, Plugin 1, Archive Branch Cleanup 0, Graphite 0.
Fragmented: 7 independent "GitHub integration"-shaped plugins, none over 11 installs.

**Providers category** (https://paseo.sh/plugins/category/providers, 17 plugins):
Zerosub 82, OMP 68-70, Deepseek Harness 36, Antigravity Cli 13, Continuity 10,
Context Mode 10, ZCode Provider 9, Provider Usage 8, Commandcode Provider 7,
Account Switcher 6, cswap usage 3, Aside browser agent 3, Agy Provider 2, Obol 2,
Paseo Accounts 1, Maka 0, Paseo 0.

**Workspaces category** (45 plugins): Progress 309, Workboard 77, Quote 75, Git
Tree 38, Shared Browser 27, Workspace Activity 26, Markdown Viewer 26, Agent Crew
18, Server Browser 12, Playwright Pulse 10, Workspace Links 10, ... long tail to 0.

**Utils category** (62 plugins, largest functional category): Beautiful Chat 242,
Bots 192, Skills 113, Quote 75, Mermaid 62, Prompt Manager 56, Usage Monitor 50,
Agent Observatory 34, Markdown Viewer 26, Annotations 23, Canvas 21, Cafe 20,
... long tail to 0.

**Orchestration category** (17 plugins): Bots 192, Firstmate 58, Agent Monitor 38,
Canvas 21, Agent Crew 19, Usage Auto Resume 11, Continuity 10, Agent Lobby 8,
PigMonitor 8, Cross Daemon 7, Tell Agent 7, Github Kanban 4, Paseo SLP 3, Parent
Wake 2, Gas City 1, Peer Agents 1, Grafana 0.

**Daemon management category** (14 plugins): Usage Monitor 50, Host Monitor 38,
Keep Awake 22, Daemon 21, Vitals 9, Mcp 6, Runtime Radar 4, Composio 3, Vercel
Sandbox 2, Mcp Tools 2, launchd Jobs 1, Gas City 1, Paseo 0, K8s 0.

**Sidebar category** (44 plugins): TokenLedger 98, Workboard 77, Prompt Manager 56,
Usage Monitor 50, Host monitor 38, Agent Observatory 34, Session Usage 24, Agent
Crew 19, Agents History 14, Antigravity Cli 13, Sidebar organizer 13, Time Since
13, Server Browser 12, Usage Auto Resume 11, ... long tail to 0 (Model Pricing 0,
Usage Sidebar 1).

**Cross-cutting observation**: usage/cost tracking is attempted by at least 8
SEPARATE plugins across categories (TokenLedger 98, Usage Monitor 50, Session
Usage 24, Usage Auto Resume 11, Provider Usage 8, Token usage 4, Usage Sidebar 1,
Model Pricing 0) — no single dominant solution, strong signal of unmet demand
nobody has consolidated.

**Scale context**: this is a genuinely SMALL, early plugin ecosystem — the single
most-installed plugin across all 248 sits at ~309-320 installs. Compare to
Claude Code's official marketplace (section B) where the top plugin has 1.29M
installs — roughly 4,000x larger. Any demand signal from Paseo should be read as
"what a few hundred early-adopter Paseo users wanted," not population-scale
demand.

---

## B. Claude Code plugin marketplaces + Skills — 2026-10-14

### B1. Anthropic's official marketplace
Source: direct fetch of Anthropic's own stats JSON (the file community scrapers
mirror daily — github.com/prime-radiant-inc/claude-plugin-stats):
`https://storage.googleapis.com/claude-code-dist-86c565f3-f756-42ad-8dfa-d59b1c096819/plugin-stats/plugin-details.json`
(generated_at 2026-10-13, installs_generated_at 2026-10-02).

- 315 total plugins, **10,259,383 total unique installs** summed across all.
- Top plugins by unique_installs:

| Plugin | Installs | Publisher | Category |
|---|---|---|---|
| frontend-design | 1,290,640 | Anthropic | development |
| superpowers | 1,153,057 | community (obra) | development |
| code-review | 492,072 | Anthropic | productivity |
| context7 | 458,090 | Upstash | development |
| skill-creator | 440,508 | Anthropic | development |
| code-simplifier | 382,698 | Anthropic | productivity |
| playwright | 367,020 | community (Microsoft) | testing |
| github | 354,371 | community | productivity |
| claude-md-management | 322,277 | Anthropic | productivity |
| vercel | 285,359 | community | deployment |
| feature-dev | 277,516 | Anthropic | development |
| security-guidance | 273,024 | Anthropic | security |
| typescript-lsp | 233,310 | Anthropic | development |
| claude-code-setup | 225,382 | Anthropic | productivity |
| ralph-loop | 207,033 | Anthropic | development |
| figma | 188,259 | community | design |
| commit-commands | 185,041 | Anthropic | productivity |
| supabase | 129,065 | community | database |
| pr-review-toolkit | 126,278 | Anthropic | productivity |
| chrome-devtools-mcp | 124,063 | community | development |

- By category (total installs across all 315 plugins): development 5,605,438
  (123 plugins) > productivity 2,764,825 (69) > testing 367,252 (2 plugins only —
  concentrated) > security 355,444 (18) > deployment 343,959 (9) > database
  230,421 (39) > design 217,042 (8) > learning 114,577 (3) > monitoring 108,140 (22).
- claude.com/plugins storefront lists 341 plugins today but shows no public
  install counts (the JSON above is the only numeric source, undocumented/
  unofficial-but-real per the mirrored-scraper evidence).
- Cross-check: vibecoding.app's 2026-09-08 snapshot (291 plugins / 8.95M
  installs / median 1,863/plugin) is consistent with the trajectory to the
  315-plugin / 10.26M-install snapshot a month later.
  https://vibecoding.app/blog/best-claude-code-plugins

### B2. Community marketplaces / repos (GitHub stars unless noted)
- obra/superpowers — 298.8k stars, 26.7k forks. Also #2 in the OFFICIAL
  marketplace by installs (1,153,057) — a rare case of stars and real installs
  agreeing. https://github.com/obra/superpowers
- hesreallyhim/awesome-claude-code — 55.6k stars. Curated list (skills,
  subagents, status lines, tooling). https://github.com/hesreallyhim/awesome-claude-code
- wshobson/agents — 40.6k stars, 4.3k forks. 94-plugin multi-harness
  marketplace (Claude Code/Codex/Cursor/OpenCode/Copilot/Antigravity); 202
  agents/184 skills/105 commands. https://github.com/wshobson/agents
- davila7/claude-code-templates — 32.6k stars. **NPM weekly downloads
  (verified via api.npmjs.org, 2026-10-14): 4,918** (week of 2026-10-06 to
  2026-10-12). https://api.npmjs.org/downloads/point/last-week/claude-code-templates
- anthropics/claude-plugins-community — 4.6k stars. Nightly mirror of
  community submissions reviewed through Anthropic's pipeline.
  https://github.com/anthropics/claude-plugins-community
- composio-community/awesome-claude-plugins — 1.9k stars.
- brennercruvinel/CCPlugins — 2.8k stars, 167 forks; **archived 2026-10-02**
  ("V2 in active development") — churn signal in this space.
  https://github.com/brennercruvinel/CCPlugins
- ClaudePluginHub.com (third-party aggregator) self-reports ~74-93k plugins
  and 625k+ skill files indexed; its June 2026 trending post shows stars and
  real 7-day installs diverging sharply (andrej-karpathy-skills: 168,322
  stars but only 103 installs/7d). https://www.claudepluginhub.com/blog/trending-claude-plugins-june-2026
- claude-flow (ruvnet) — multi-agent orchestration, npm-distributed.
  **Verified npm weekly downloads: 15,655** (api.npmjs.org, week of
  2026-10-06–2026-10-12). Secondary unverified claim of "710,000+ lifetime
  downloads" by mid-2026 — NOT independently confirmed, label qualitative.

### B3. Claude "Skills" repos (GitHub stars; no install telemetry exists for skills themselves)
- anthropics/skills (official) — 181k stars, 21.4k forks. docx/pdf/pptx/xlsx +
  dev/enterprise skill examples. https://github.com/anthropics/skills
- ComposioHQ/awesome-claude-skills — 77k stars ("1000+ production-ready").
- VoltAgent/awesome-agent-skills — 35.7k stars (cross-tool: Claude Code,
  Codex, Gemini CLI, Cursor; 1000+ skills).
- travisvn/awesome-claude-skills — 15.4k stars.
- Closest real usage proxy: the Anthropic-authored **skill-creator** plugin
  (the tool devs install to AUTHOR skills) has 440,508 installs in the
  official marketplace (section B1) — stronger signal than any skill repo's
  stars, since it's install telemetry, not stars.
- No skills-specific npm/download metric exists; GitHub stars are the only
  available proxy and are explicitly flagged in-source as misleading for this
  ecosystem (ClaudePluginHub's stars-vs-installs divergence finding, B2).

---

## C. MCP server registries with usage/popularity data — 2026-10-14

### C1. PulseMCP (pulsemcp.com) — metric: "Est Visitors (All Time)", SEO/traffic-derived
Top (https://www.pulsemcp.com/servers?sort=popular-total-desc):
1. Playwright Browser Automation — 76.9M
2. Chrome DevTools — 62.6M
3. Storybook — 43.9M
4. Context7 (Upstash) — 38.4M
5. Fetch (official reference server) — 33M
6. Browser Use — 31.1M
7. Filesystem (official reference server) — 20.3M
8. AWS Documentation — 11.1M
9. PostHog — 10.7M
10. Git (official reference server) — 9.4M
11. EDGAR Tools — 8.7M
12. Excel File Manipulation — 8.1M
13. Zapier — 8M
14. Sequential Thinking (official reference server) — 7.8M
15. Activepieces — 7.2M

Directory size: "21,716 Servers" (pulsemcp.com/servers, 2026-10-14).

### C2. Smithery (smithery.ai) — metric: "uses" — LOW CONFIDENCE, unstable across page loads
Different snapshots of the same site returned materially different top lists
(evidence it surfaces a rotating "featured/trending" set, not a stable
leaderboard): Brave Search 87.57k, Gmail 57.73k, Google Sheets 56.13k, Agent
News 43.39k, PubMed 42.13k, Slack 12.11k, Exa Search 9.18k (one fetch);
Agent News 43.39k, OneSignal 22.49k, Context7 5.56k (a different fetch). An
older, undated community snapshot (github.com/pedrojaques99/popular-mcp-servers)
shows yet another ordering: Sequential Thinking 5,550+, wcgw 4,920+, Github
2,890+, Brave Search 680+, Playwright 257+. Treat Smithery numbers as real but
NOT comparable across snapshots or to PulseMCP.

### C3. Glama (glama.ai/mcp/servers) — LOW CONFIDENCE via automated fetch
Claims 97,619 MCP servers scanned/scored (homepage copy). Direct fetches
(default + `?sort=github-stars-desc`) returned low-profile servers, not the
ecosystem's actual top repos — sort likely not captured by the fetch tool.
GitHub's own star data (C6) is the more trustworthy stars source.

### C4. mcp.so
Direct fetch of /rankings/servers returned HTTP 403 (blocked). Via search
snippets only: brands itself "Top 100 MCP Servers... ranked by GitHub stars"
but its cited leaders (Medplum ~2.5K stars, Atomic Mail Agentic 255) are far
below the actual highest-starred MCP repos on GitHub — its "top" appears
scoped to its own index, not ecosystem-wide.

### C5. Official MCP registry (registry.modelcontextprotocol.io)
Confirmed via direct query of /v0/servers: a **pure catalog with no
popularity/usage data** — name, description, version, repo URL, timestamp,
isLatest/active flag only. Size: a third-party count (dev.to, dated
2026-09-14) found 101,219 total entries representing 31,309 distinct servers;
an earlier count (2026-05-24) found 9,652 latest-version / 28,959 total
version records. Anthropic's own Dec-2025 figure cited "10,000+ active public
MCP servers." https://registry.modelcontextprotocol.io/v0/servers ,
https://dev.to/leroy_jenkins_951c84b2838/i-counted-the-mcp-registry-101219-entries-are-31309-servers-and-23-have-no-source-repo-33a6

### C6. GitHub stars for named MCP servers (GitHub REST API, direct, 2026-10-14)
| Repo | Stars |
|---|---|
| modelcontextprotocol/servers (official reference monorepo: Filesystem, Fetch, Git, Sequential Thinking, Memory, Brave Search, Puppeteer, ...) | 91,233 |
| browser-use/browser-use | 117,903 |
| punkpeye/awesome-mcp-servers (curated list) | 96,305 |
| upstash/context7 | 63,001 |
| ChromeDevTools/chrome-devtools-mcp (official Google) | 53,491 |
| microsoft/playwright-mcp | 38,114 |
| github/github-mcp-server (official) | 33,596 |
| modelcontextprotocol/python-sdk | 24,569 |
| czlonkowski/n8n-mcp | 23,063 |
| GLips/Figma-Context-MCP (leading community Figma server; no official Figma repo found) | 15,982 |
| modelcontextprotocol/typescript-sdk | 13,577 |
| exa-labs/exa-mcp-server (web search) | 5,126 |
| makenotion/notion-mcp-server (official) | 4,666 |
| modelcontextprotocol/registry (official registry code) | 7,352 |
| crystaldba/postgres-mcp | 3,396 |
| stripe/ai (official, renamed from agent-toolkit) | 1,936 |
| korotovsky/slack-mcp-server (leading community Slack server) | 1,864 |
| getsentry/toolkit (official, renamed from sentry-mcp) | 928 |
| redis/mcp-redis (official) | 634 |

(Caveat: a secondary source claiming "n8n is the most-starred MCP server with
182K+ stars" almost certainly conflates n8n-io/n8n's main repo, 207,303
stars, with the dedicated MCP-server repo — flagged as a likely source error,
not used above.)

### C7. Search-volume cross-check (mcpmanager.ai, Ahrefs-based, article dated 2026-03-17/updated 2026-03-25) — demand/awareness proxy, not installs
Playwright 82,000/mo; Figma 74,000; GitHub 69,000; Jira/Atlassian/Confluence
40,000; Context7 32,000; Supabase 26,000; Notion 23,000; Serena 19,000; Slack
17,700; Browser 16,100; AWS 16,000; Azure 13,000; Sequential Thinking 13,000;
Zapier 10,800; Linear 10,600; Docker 10,300; GitLab 9,700; Obsidian 8,100;
Postgres 7,900; Puppeteer 7,300. https://mcpmanager.ai/blog/most-popular-mcp-servers/

### C8. Aggregator / ecosystem-wide stats (secondary)
- MCP Toplist cross-directory aggregate top 5: Chrome DevTools MCP, Browser
  Use, Context7, Ha MCP, n8n-MCP. https://mcptoplist.com/
- NordicAPIs (citing PulseMCP, dated April 2026): ~67M monthly MCP server
  downloads, ~18M weekly views (same traffic-derived methodology as C1 — not
  verified install telemetry). https://nordicapis.com/10-interesting-mcp-statistics/
- Directory-size cross-check: mcp.so ~20,000+ servers, Glama ~23,000+ (June
  2026) in that same roundup — both lower than Glama's own later 97,619
  claim, suggesting rapid growth or a counting-method change.

---

## D. Cursor, VS Code Marketplace, Open VSX, Zed — 2026-10-14

### D1. Cursor MCP directory
**No install/download counts published anywhere.** cursor.com/docs/mcp is
docs-only; cursor.com/marketplace (official in-app marketplace, confirmed via
fetch) shows no counts, organized by category (Infrastructure, Data &
Analytics, Productivity) and editorial sections: Featured Plugins (Google
Drive, Google Calendar, Gmail, Granola, Slack, Notion), Featured Automations
(assign PR reviewers, summarize changes daily, find vulnerabilities, fix bugs
reported in Slack, triage failed GitHub Actions), Recently Added (HighLevel,
Fullenrich, BulkPublish, Upstash Redis, Basecamp, Motion, 21st.dev,
Streamline Icons). github.com/cursor/mcp-servers is deprecated. Qualitative
signal only: Context7, GitHub, Playwright/Chrome DevTools, Supabase, Figma,
Linear, Sentry are the most-recommended MCP servers for Cursor across
third-party guides (not Cursor-published).

### D2. VS Code Marketplace — exact install counts (direct item-page fetch)
| Extension | ID | Installs | Version |
|---|---|---|---|
| GitHub Copilot Chat | GitHub.copilot-chat | 78,777,963 | 0.48.1 |
| GitHub Copilot | GitHub.copilot | 74,745,950 | 1.388.0 |
| Claude Code (official) | anthropic.claude-code | 27,730,502 | 2.1.299 |
| Cline (was Claude Dev) | saoudrizwan.claude-dev | 5,616,582 | 4.1.24 |
| Continue | Continue.continue | 4,341,490 | 2.1.0 |
| Azure MCP Server (Microsoft) | ms-azuretools.vscode-azure-mcp-server | 1,587,589 | — |
| Roo Code (Roo Cline) | RooVeterinaryInc.roo-cline | 2,075,731 | 3.54.0 (archived 2026-05-15) |

No MCP filter/category exists on the Marketplace; other individual MCP/proxy
extensions found (MCP Store, MCP Inspector Beta, Roslyn MCP, Windows
Management MCP, Microsoft Fabric MCP Server) are qualitative-only — none
approach six-figure installs except Azure MCP Server above.

### D3. Open VSX (open-vsx.org) — registry JSON API, same extensions
| Extension | Downloads | As-of |
|---|---|---|
| Claude Code | 57,641,761 | 2026-10-14T02:52 |
| Cline | 7,049,844 | 2026-10-13T15:02 |
| Roo Code | 2,007,265 | 2026-05-15T17:52 (archived) |
| Continue | 1,681,134 | 2026-06-19T00:37 |
| GitHub Copilot Chat | not published (404 — licensing-gated, not on Open VSX) | — |

Notable divergence from D2 (flag, don't smooth over): Open VSX counts are
HIGHER for Claude Code (57.6M vs 27.7M) and Cline (7.0M vs 5.6M) but LOWER
for Continue (1.68M vs 4.34M) and roughly flat for Roo Code. Likely mechanism:
Open VSX is the default registry for VSCodium/Cursor/Windsurf/Gitpod/etc., so
its count aggregates many distinct editors' pulls (including CI/automated
update checks) — not a single comparable "install" metric.

### D4. Zed extensions (zed.dev/extensions)
Top overall by downloads: HTML 7.4M, Git Firefly 1.8M, TOML 1.3M, Java 1.3M,
Catppuccin (theme) 1.2M, Dockerfile 1.2M, SQL 853K, PHP 846K, Vue 679K, Ruby
615K — dominated by language/theme packs, NOT agent tooling.

MCP ("context server") extensions: Context7 MCP Server 173,409 downloads
(updated Sep 30 2025); GitHub MCP Server 130,077 (updated Oct 1 2026); Brave
Search MCP Server ~62,674 (search-indexed, not independently re-verified);
Supabase MCP Server ~56,112 (search-indexed). Chrome DevTools MCP, Exa MCP,
Container Use MCP, Sentry MCP, Notion MCP, Kubernetes MCP exist but
individual counts not independently verified this pass.
Zed ships a native built-in AI agent, so some agent demand never touches the
extension gallery — structurally undercounts agent usage versus VS Code/Cursor.

---

## E. Raycast, Cline/Roo Code marketplaces, Codex CLI, Gemini CLI — 2026-10-14

### E1. Raycast Store (raycast.com/store) — live per-extension install counter
Kill Process 780,661; Visual Studio Code 414,832; Linear 404,749; Brew 296,893;
Notion (official) 281,133; ChatGPT 262,302; GitHub (official) 211,576; Speedtest
187,345; System Monitor 122,256; CleanShot X 121,605; Warp 116,902; Google
Gemini 86,268; Jira (official) 66,684; Docker 53,616; Figma File Search 49,500;
**Model Context Protocol Registry 43,565** (a meta-extension for discovering
OTHER MCP servers — the Raycast analog of `commandem mcp catalog`); Claude
(official) 38,504; Vercel 12,387; Sentry 2,382.
https://www.raycast.com/store/category/developer-tools ,
https://www.raycast.com/linear/linear , https://www.raycast.com/raycast/github ,
https://www.raycast.com/raycast/model-context-protocol-registry

### E2. Cline's MCP Marketplace (cline.bot/mcp-marketplace) — public per-server install counter
Knowledge Graph Memory 91,221; Google Drive 91,209; Git Tools 91,208;
Sequential Thinking 91,183; GitLab 91,120; SQLite 91,115; File System 91,109;
PostgreSQL Reader 91,097; Puppeteer 90,998; Sentry 90,566; Time 90,452;
Context7 62,849; Browser Automation 38,092; GitHub 33,482; Blender 30,230;
Figma 15,975; AWS Documentation 9,761; AWS Knowledge 9,748; FireCrawl 7,558;
Browser Tools 7,327; Notion 4,657; Azure 3,758; Supabase (community) 2,936.
**Caveat**: ~11 servers cluster tightly at 90,450-91,220 — almost certainly a
shared historical default-bundle baseline, not independently earned adoption;
treat that band as "default tier," not organic popularity. Context7 (62,849),
Browser Automation (38,092), GitHub (33,482), Figma (15,975) sit clearly below
that band and read as real, organically-chosen installs.
https://cline.bot/mcp-marketplace

### E3. Roo Code's MCP marketplace
**The extension shut down May 15, 2026**; repo archived; roocode.com redirects
to roomote.dev. Pre-shutdown all-time VS Code Marketplace installs: 2,075,731
(same figure as section D2/D3). No per-MCP-item install counts were ever
published (it was built into the extension, not a public web gallery like
Cline's) — qualitative only, and now moot. Docs point departing users to
Cline or the ZooCode community fork — Cline is the explicit beneficiary.
https://marketplace.visualstudio.com/items?itemName=RooVeterinaryInc.roo-cline ,
https://docs.roocode.com/features/marketplace

### E4. OpenAI Codex CLI extensions — no published install numbers exist
A plugin marketplace launched 2026-03-26 ("more than 20 launch-day
integrations": Slack, Figma, Notion, Sentry, etc.), organized in-product as
Curated-by-OpenAI / Shared-with-you / Created-by-you tabs — **no install
counts anywhere in official docs**. One month post-launch, secondary coverage
cited "12+ official plugins, 40+ community contributions." An unofficial
aggregator (codex-marketplace.com) claims ~425 artifacts (167+ plugins, 200+
skills, 15+ hooks) as of 2026-10-14 but shows no per-item numbers despite a
sort-by-popularity UI. The dominant real mechanism remains direct MCP server
config in `~/.codex/config.toml` per multiple independent how-to guides — the
gallery is a newer, thinner layer on top. **Verdict: qualitative only.**
https://www.unite.ai/openai-adds-plugin-marketplace-to-codex/ ,
https://codex.danielvaughan.com/2026/04/24/codex-cli-plugin-marketplace-building-distributing-extending/

### E5. Gemini CLI extensions gallery (geminicli.com/extensions)
Official gallery per GitHub Discussion #10718 (2025-10-08): "ranked by
popularity by GitHub stars" — i.e. the public popularity metric IS stars, not
installs. Google's own `gemini-cli-extensions` GitHub org (direct fetch, 48
repos): conductor 3,766 stars; nanobanana 1,128; security 794; workspace 646;
code-review 532; stitch 477; sre 84; cicd 51; bigquery-conversational-analytics
28; looker-conversational-analytics 11; cloud-sql-sqlserver-observability 4;
google-secops 2. Community curation
(Piebald-AI/awesome-gemini-cli-extensions, 68 stars) catalogs ~100+ extensions
across Image Generation, Automation/Remote Access, 3rd-Party Services,
Dev/Cloud, Databases. Partner extensions named in press coverage (Atlassian
Rovo MCP, Figma, GitLab Duo Agent Platform, Terraform, Stripe) have no
published install numbers — stars are the only public signal in this
ecosystem. https://github.com/google-gemini/gemini-cli/discussions/10718 ,
https://github.com/gemini-cli-extensions , https://github.com/Piebald-AI/awesome-gemini-cli-extensions

---

## F. Cross-source demand-theme synthesis (ranked by strength + consistency of evidence)

Themes below are ordered by how consistently they appear as a TOP performer
across independent sources (not just one chart). A theme that tops PulseMCP
AND the official Claude Code marketplace AND Cline's marketplace AND search
volume is categorically stronger evidence than one that appears on a single
site's featured list.

### 1. Browser automation / web interaction (Playwright, Chrome DevTools, Puppeteer, Browser Use) — STRONGEST, most consistent signal in the whole dataset
- PulseMCP: #1 Playwright (76.9M visitors), #2 Chrome DevTools (62.6M), #6 Browser Use (31.1M)
- Claude Code official marketplace: `playwright` 367,020 installs (testing
  category is basically just this plugin — 2 plugins totaling 367,252)
- Cline marketplace: Puppeteer 90,998 (default-tier band), Browser Automation 38,092, Browser Tools 7,327
- GitHub stars: microsoft/playwright-mcp 38,114; ChromeDevTools/chrome-devtools-mcp 53,491; browser-use/browser-use 117,903
- VS Code/Zed: chrome-devtools-mcp 124,063 installs in CC marketplace; no dedicated Zed figure independently verified but qualitatively present
- Search volume: Playwright #1 at 82,000/mo (mcpmanager.ai)
- **Commandem has**: `internal/webshot` (headless-Chrome screenshot, used only by `analyze --against <url>` for design-verify) — narrow, single-purpose, NOT a general browser-automation MCP preset.
- **Gap**: zero browser-automation entry in `mcpCatalog` today.

### 2. Docs/context retrieval for coding (Context7) — second-strongest, a category unto itself
- PulseMCP #4 (38.4M visitors); CC marketplace 458,090 installs (#4 overall,
  the single biggest THIRD-PARTY — non-Anthropic — plugin); Cline 62,849
  installs; Zed's single biggest MCP extension (173,409 downloads, 8x its
  nearest MCP rival there); GitHub stars 63,001; search volume 32,000/mo.
- **Commandem has**: `context7` ALREADY in `mcpCatalog` (cmd/commandem/mcpcatalog.go:60-67)
  — one `commandem mcp add <project> context7`. Also has its OWN single-project
  RAG (`internal/coderag`, `commandem context`) which is a different, complementary
  capability (indexes the PROJECT's own code, not library docs).
- **Gap**: none — already routed. Validates the catalog mechanism works for exactly this shape of demand.

### 3. Source control / issue tracking / PR review (GitHub, GitLab, Jira, Linear) — consistently top-tier
- CC marketplace: `code-review` 492,072 (#3 overall, #1 non-Anthropic-authored
  by a wide margin among Anthropic's own... actually Anthropic-authored),
  `github` 354,371 (#8), `pr-review-toolkit` 126,278, `commit-commands` 185,041
- GitHub stars: github/github-mcp-server 33,596 (official)
- Cline: GitHub 33,482 installs
- Raycast: Linear 404,749 (!), GitHub 211,576, Jira 66,684 — Linear's Raycast
  number RIVALS GitHub's, a notable individual-tool signal
- Search volume: GitHub #3 (69,000/mo), Jira/Atlassian/Confluence #4 (40,000/mo), Linear (10,600/mo)
- Paseo (small-scale corroboration): 20 separate Git-category plugins, all
  under 56 installs — fragmented repeated attempts at the same thing.
- **Commandem has**: this is Commandem's DEEPEST-covered theme already —
  `mcp catalog`'s `github` preset (remote, token-gated), `commandem pr`
  (raw PR dispatch: view/approve/request-changes/comment/merge), `commandem
  review --pr N --post`, `commandem inbox` (unified review inbox), `commandem
  issue` (GitHub issue/CI-run -> queued AgentRun), `commandem roadmap --sync`
  (two-way Mission<->GitHub-issue sync), `commandem sync linear` (one-way
  attention push, NOT an agent-side MCP source), `internal/recipe/builtin/review-diff.md`.
- **Gap**: narrow but real — no Linear or Jira MCP preset in `mcpCatalog` (the
  existing `sync linear` verb pushes STATUS out; it does not give an in-chat
  agent live Linear read/write the way an MCP server would), and GitLab is
  entirely absent from Commandem (no preset, no verb).

### 4. Design (Figma) — solid, consistent mid-tier demand
- CC marketplace: `figma` 188,259 installs (#16)
- Cline: 15,975; Raycast: Figma File Search 49,500; Codex launch-day plugins
  included Figma; Gemini CLI partner extensions include Figma; search volume
  #2 overall (74,000/mo) — second only to Playwright.
- GitHub stars: GLips/Figma-Context-MCP (leading community server) 15,982 —
  notably, no OFFICIAL Figma-run MCP repo tops any chart; the community
  implementation is what people actually use.
- **Commandem has**: `figma` ALREADY in `mcpCatalog` pointing at the official
  `https://mcp.figma.com/mcp` remote server, PLUS the full `commandem design`
  intake pipeline (Figma link / claude.ai artifact / local mockup) and
  `analyze --against <design>` verify mode — this is Commandem's most mature
  single-theme pipeline end to end.
- **Gap**: none structurally; worth cross-checking the catalog's Figma URL
  still matches the official endpoint on a cadence (external contract drift
  risk, not a feature gap).

### 5. Databases (Postgres, Supabase, SQLite, MySQL, Redis) — broad, persistent mid-tier
- CC marketplace: `supabase` 129,065 (#18, notably high for a single DB vendor)
- Cline: SQLite 91,115, PostgreSQL Reader 91,097 (both default-tier band),
  Supabase (community) 2,936
- GitHub stars: crystaldba/postgres-mcp 3,396; redis/mcp-redis 634
- Search volume: Supabase 26,000/mo, Postgres 7,900/mo
- **Commandem has**: nothing — no database MCP preset, no database-adjacent
  verb. This is a real, if moderate, gap.
- **Gap**: real. No preset exists for Postgres/Supabase/SQLite anywhere in Commandem.

### 6. Cloud / deploy / automation platforms (Vercel, AWS, Azure, Zapier, n8n, Docker, Terraform) — strong on specific winners, broad on the long tail
- CC marketplace: `vercel` 285,359 (#10 — notably high)
- VS Code: Azure MCP Server 1,587,589 installs — the SINGLE highest-installed
  standalone MCP extension found anywhere in this research (higher than
  Context7's Zed number by 9x)
- PulseMCP: AWS Documentation #8 (11.1M), Zapier #13 (8M)
- GitHub stars: czlonkowski/n8n-mcp 23,063
- Raycast: Docker 53,616
- Gemini CLI partner extensions: Terraform
- **Commandem has**: `commandem deploy` (pre-deploy gate + `deploy_command`
  execution + post-deploy monitor verification + receipts) — a DEPLOY-TIME
  orchestration verb, structurally different from an agent-side cloud MCP
  server (which lets the agent itself query/manage cloud resources mid-chat).
  No AWS/Azure/Vercel/Terraform MCP preset exists.
- **Gap**: real for the agent-chat-time use case; Commandem's `deploy` verb
  solves a different, narrower problem (running your OWN declared deploy
  command), not "let the agent inspect/manage your cloud account."

### 7. Observability / error tracking / monitoring (Sentry, PostHog, Grafana) — demand signal is present but more modest than its competitors' marketing suggests
- PulseMCP: PostHog #9 (10.7M visitors)
- Cline: Sentry 90,566 (inside the default-tier band — read with the caveat above)
- CC marketplace: `monitoring` category totals only 108,140 installs across
  22 plugins (small relative to development/productivity) — this is the
  SMALLEST of the 9 official categories by install volume.
- GitHub stars: getsentry/toolkit (official) only 928 — notably low for an
  official vendor repo, suggesting adoption lags name recognition here.
- **Commandem has**: `commandem monitor` (synthetic HTTP uptime/SSL checks)
  and `commandem vulns` (OSV-Scanner dependency vulnerability scanning) —
  NEITHER is runtime error/exception tracking, which is what "Sentry" demand
  actually means (catching exceptions thrown in production, not uptime or
  CVEs). This is a real category Commandem has nothing analogous to.
- **Gap**: real, but the EVIDENCE for it is the weakest of the gaps found
  (smallest official-marketplace category, lowest official-repo star count)
  — do not over-invest here relative to browser automation/Playwright.

### 8. Memory / knowledge-graph / reasoning scaffolding (generic MCP Memory, Sequential Thinking) — present but largely superseded by what Commandem already ships
- Cline: Knowledge Graph Memory is literally the #1-installed item (91,221)
  — but inside the "default tier" cluster flagged above, so read this as
  "comes bundled, most people never remove it," not "organically chosen."
  Sequential Thinking is in the same band (91,183).
- PulseMCP: Sequential Thinking #14 (7.8M)
- **Commandem has**: `internal/memory` / `commandem memory` + `recall` +
  `--seed` — a CROSS-PROJECT, optionally embedding-backed (cosine similarity)
  memory system extracted from real session history across every tracked
  repo. The generic MCP "memory" server is a single-session, manually-authored
  knowledge-graph tool with no cross-project dimension at all.
- **Gap**: none functionally — Commandem's own memory system is a strict
  superset of what the generic MCP memory server offers. Worth explicitly
  NOT routing to it (adding it to the catalog would be a regression: it
  would give an agent a second, shallower, per-session memory store that
  competes with commandem's own cross-project one).

### 9. Search (Brave Search, Exa, Tavily) — stable mid-tier, "always present," never a chart-topper
- Smithery: Brave Search was the top "uses" figure in one snapshot (87.57k);
  Exa recurs across every Smithery snapshot (9.18k)
- **Commandem has**: `commandem search` (cross-project EXACT git grep) and
  `commandem context` (single-project semantic RAG) — both are REPO search,
  not WEB search. No web-search MCP preset exists; claude's native WebFetch/
  WebSearch tools (gated by the RiskyToolDenylist's `--allow-web`) already
  cover the "let the agent search the web" need without a third-party server.
- **Gap**: low priority — claude's native web tools already satisfy this at
  the agent layer; adding Brave/Exa as a catalog preset is a marginal win at best.

### 10. Notifications / chat / communication (Slack, Gmail, Discord) — moderate, mostly personal-productivity-flavored rather than engineering-flavored
- Cursor's own Featured Plugins list: Google Drive, Google Calendar, Gmail,
  Slack, Notion — Cursor's editors chose these as the FIRST things to feature.
  Cursor's Featured Automations: assign PR reviewers, summarize changes
  daily, find vulnerabilities, fix bugs reported in Slack, triage failed
  GitHub Actions — these are RECIPES/triggers, not raw MCP servers.
- Smithery: Gmail 57.73k, Google Sheets 56.13k, Slack 12.11k (one snapshot)
- Search volume: Slack #9 (17,700/mo)
- **Commandem has**: `commandem slack` (post attention TO Slack, outbound
  only), `commandem webhook` (GitHub webhook receiver), `commandem notify`
  (macOS notifications), `commandem announce` (operator notes into live
  sessions). No Slack MCP preset for agent-side read/write (e.g. "let the
  agent read a Slack thread and reply").
- **Gap**: moderate. Slack is the clearest single miss; Gmail/Calendar/Drive
  sit outside Commandem's coding-coordination scope boundary (CLAUDE.md
  explicitly excludes "calendar, email... unrelated administrative work")
  and should NOT be chased even though Cursor features them — this is
  exactly the kind of feature Cursor's broader "do everything" positioning
  pulls toward that Commandem's own scope boundary correctly refuses.

### 11. Multi-agent orchestration / bots / "swarm" tooling — real but smaller and more fragmented than it might appear from stars alone
- Paseo: Bots is its #3 plugin (192 installs) but the whole Orchestration
  CATEGORY is only 17 of 248 plugins; Progress (#1, 309-320) is closer to a
  kanban/workspace-progress tracker than orchestration.
- CC marketplace: absent from the top-20 install list entirely.
- GitHub stars are high for curation repos (wshobson/agents 40.6k) but the
  one independently-npm-verified orchestration TOOL, claude-flow, pulls only
  15,655 weekly downloads — modest next to Context7's or Playwright's
  hundred-thousand-plus install counts.
- **Commandem has**: this is Commandem's single deepest existing investment
  — `conduct`, `orchestrate`, `swarm`, `roles`, `autopilot --worktree`, the
  whole agent-runtime guardrail stack (CLAUDE.md "How the agent runtime
  works"). The data suggests this is a real but NICHE, power-user-scale
  demand across the wider market, not mass-market — which is exactly
  consistent with CLAUDE.md's own "power devs, not average users" thesis
  (see "Positioning" section) rather than evidence to expand marketing claims beyond it.
- **Gap**: none to close by building more; the finding is a POSITIONING
  calibration (don't oversell this as mass-market demand) rather than a
  feature gap.

### 12. Usage / cost / token tracking — Commandem is measurably AHEAD of everything found in this research
- Paseo: the clearest single finding in this whole research pass. At least 8
  INDEPENDENT plugins attempt usage/cost tracking (TokenLedger 98 installs —
  the #5 most-installed plugin in the entire 248-plugin directory — plus
  Usage Monitor 50, Session Usage 24, Usage Auto Resume 11, Provider Usage 8,
  Token usage 4, Usage Sidebar 1, Model Pricing 0): strong, unconsolidated
  demand nobody in that ecosystem has solved well.
- No comparable dedicated usage/cost plugin cracks the CC marketplace's top 20.
- **Commandem has**: `commandem tokens` (cache-aware, per-model-family cost
  breakdown, `--by-session`/`--by-model`), `commandem cost`, `commandem usage`,
  `commandem waste` (two measured, labelled-corpus-accuracy detectors:
  model-tier misrouting and cache-hit-rate shortfall) — this is categorically
  more sophisticated than anything found installed anywhere in this research.
- **Gap**: none — this is a MARKETING/POSITIONING opportunity (an
  under-sold strength), not a build gap. The Paseo TokenLedger finding is
  concrete, dated, cited evidence that could sharpen a "we already solved
  what 8 independent plugin authors on a competitor are still fumbling
  toward" claim, consistent with the "Measured, not stockpiled" doctrine
  (CLAUDE.md measure section) of citing real numbers rather than assertions.

### 13. Themes / UI cosmetics — large by plugin COUNT everywhere, never by demand concentration; low priority
- Paseo: Themes is the single largest category by plugin count (103/248, 42%)
  yet zero theme plugin cracks the all-time top-6 by installs.
- Zed: themes/languages (Catppuccin 1.2M) outsell Zed's own best MCP
  extension (Context7, 173K) by ~7x, but this is an artifact of Zed's
  extension gallery being general-purpose, not agent-specific.
- **Commandem has**: `commandem theme` (VS Code theme import + full palette
  engine) already — a self-serve import tool, not a marketplace.
- **Gap**: none worth pursuing; this is cosmetic appetite spread thin across
  many authors, not consolidated demand for a specific integration. Skip.

### 14. Meta-discovery of MCP servers itself — a theme that directly validates Commandem's existing approach
- Raycast's own "Model Context Protocol Registry" extension — literally a
  tool whose job is to help you FIND other MCP servers — has 43,565 installs,
  more than Claude (official, 38,504) or Vercel (12,387) in the same store.
- The official MCP registry itself holds 31,309 distinct servers (dev.to
  count, 2026-09-14) with zero popularity signal of its own (section C5) —
  a long tail nobody can browse unaided.
- **Commandem has**: `commandem mcp catalog` — a small, curated, hand-picked
  set (6 entries today) with one-command attach (`mcp add <project> <preset>`).
  This finding is direct validation that the SHAPE of Commandem's existing
  solution (curated picks + one-command attach, not a raw unfiltered
  31,000-server list) matches what the market itself builds standalone tools
  to solve.
- **Gap**: breadth, not shape — 6 curated presets is thin against a
  31,000-server field growing daily; see Mission on catalog expansion + live search below.

---

## G. What NOT to do (guardrail / security-model conflicts)

Commandem's `plugins` marketplace (`commandem plugins search/install/...`,
`docs/plugin-security.md`) is a **moderated, source-visible, single-file
script** model by deliberate design: 512KB cap, `sh/bash/zsh/python3`
interpreters only, no binaries ("an approval gate that cannot audit is
theater"), per-version immutability, sha256 pinning, a deny-network sandbox
for `network = false`. This is the RIGHT model for what it is — small,
auditable automation scripts — and the WRONG model for anything resembling
the demand found above:

- **None of the top-demand items are single-file scripts.** The GitHub,
  Playwright, Context7, Figma, Sentry, and Postgres MCP servers are all
  actively-maintained, multi-file (often compiled-binary or large npm
  package) projects run as SEPARATE PROCESSES by the agent's own MCP client
  — not code Commandem itself would execute. Porting their functionality
  into a Commandem "plugin" would violate both the security model (nothing
  that complex can be honestly reviewed as a single auditable script) and
  the ROUTE-NEVER-REBUILD doctrine (CLAUDE.md Positioning) in the same move.
- **The correct mechanism for all of section F's gaps is `commandem mcp add`
  / `mcp catalog`, never `commandem plugins`.** `mcp add` writes a pointer
  (a URL or a `command` + args) into the PROJECT's `.mcp.json`; Commandem
  never executes the MCP server itself, so none of the plugin marketplace's
  moderation/sandboxing machinery is even relevant. This is the load-bearing
  distinction to keep clean in any Mission that follows: expanding
  `mcpCatalog` is categorically LOW RISK (the same shape as the existing 6
  entries — curated metadata only), while anything that tried to wrap a
  Playwright-shaped capability as a Commandem "plugin" would be a scope and
  security-model violation.
- **One narrow exception worth flagging, not avoiding**: Paseo's own plugin
  model (full-code JS/TS, unsandboxed, "trust every plugin you add" per
  `docs/plugins.md:7`) is explicitly looser than Commandem's. Paseo's
  install-count data (section A) is still useful DEMAND evidence even though
  its security posture is not a model to adopt — the finding is about what
  users WANT, not how Paseo chose to ship it.

---

## H. Recommended Missions

### Expand the MCP catalog with the five best-evidenced, currently-missing presets
- status: now
- estimate: S
- why: Playwright/browser-automation is the single strongest, most
  consistent demand signal found anywhere in this research (PulseMCP #1 at
  76.9M visitors; CC marketplace `playwright` at 367,020 installs, the whole
  official "testing" category's entire volume; Cline Puppeteer/Browser
  Automation at 90,998/38,092; search volume #1 at 82,000/mo) and
  `mcpCatalog` has zero browser-automation entry today. Postgres/Supabase
  (CC marketplace `supabase` 129,065 installs; Cline SQLite/PostgreSQL
  Reader both ~91,100), Sentry (Cline 90,566; PulseMCP PostHog proxy-signal
  10.7M; though the weakest-evidenced of the five — see section F.7), Slack
  (Cursor's own #1 featured integration; search volume 17,700/mo), and
  Linear (Raycast 404,749 installs, rivaling GitHub's 211,576) round out the
  five clearest gaps against real, cited usage.
- scope: add 5 `mcpCatalogEntry` rows to `cmd/commandem/mcpcatalog.go`
  (playwright via `@modelcontextprotocol/server-playwright` or
  `microsoft/playwright-mcp`, postgres via a pinned reference server,
  sentry's official `getsentry/toolkit` MCP mode, slack's community/official
  server, linear's official MCP endpoint if one exists else the
  best-maintained community one) with the same `Category`/`NeedsToken`/
  `TokenHint`/`DocsURL` shape the existing 6 entries use; no new mechanism.
- acceptance: `commandem mcp catalog --json` includes all 5 new preset names;
  a new test alongside the existing catalog test asserts the count and that
  each entry resolves via `mcpCatalogLookup`.
- depends: none (extends the shipped `mcpCatalogEntry`/`mcp add` mechanism, CLAUDE.md "MCP server phase 2" Mission m-a76bf581)

### `commandem mcp search <query>`: live query against the official MCP registry
- status: next
- estimate: M
- why: the official MCP registry holds 31,309 distinct servers (dev.to
  count, 2026-09-14) with zero built-in popularity signal (section C5), and
  Raycast's own standalone "Model Context Protocol Registry" discovery tool
  has 43,565 installs — MORE than Raycast's own Claude extension (38,504) —
  direct evidence that "help me find the right MCP server" is itself a
  demanded capability, not just a nice-to-have on top of a small curated list.
- scope: a thin client over `registry.modelcontextprotocol.io/v0/servers`
  (stdlib `net/http`, no SDK, same doctrine as every other `internal/llm`/
  `internal/sources` client) that filters by name/description substring and
  prints name + repo + version; `mcp catalog` stays the "staff picks" curated
  layer, `mcp search` is the long-tail fallback when nothing in the curated
  6-11 entries fits. Read-only, no install side effect (mirrors `mcp add`'s
  existing "paste a URL" path for anything `search` surfaces).
- acceptance: an e2e case (`test/e2e`) hits a seeded/fake registry response
  and asserts `mcp search playwright` prints the matching entry; fails if the
  official registry's JSON shape (name/description/version/repo) drifts
  without the parser being updated.
- depends: none (new verb; reuses `mcpattach.go`'s existing `.mcp.json` writer for anything a user then `mcp add`s from a search hit)

### `commandem mcp add <project> --bundle <name>`: one-command preset groups
- status: next
- estimate: S
- why: Cline's marketplace shows ~11 servers (filesystem, git, SQLite,
  Postgres, GDrive, GitLab, time, memory, Sentry, Puppeteer, sequential-
  thinking) clustered at a near-identical ~91,000-install "default tier"
  (section E2) — read plainly, that is evidence users want a REASONABLE
  DEFAULT SET wired at once, not a one-by-one picker. Cursor's own
  "Featured Plugins" editorial choice (Google Drive/Calendar/Gmail/Slack/
  Notion, section D1) is the same shape of signal from a different vendor.
- scope: a `--bundle` flag on `mcp add` (or a `mcp bundle <name>` subverb)
  that resolves to an ordered list of existing `mcpCatalog` entries (e.g.
  `web-dev` -> filesystem+github+context7+playwright once Mission 1 lands)
  and attaches all of them in one pass, each still shown individually before
  confirming (no silent multi-attach). Starts with 2-3 bundles mapped to the
  existing `recipe` starter-prefix families (`app-api`, `site-*`) so the
  grouping logic is data, not new code per bundle.
- acceptance: `commandem mcp add <project> --bundle web-dev --json` writes
  all bundle members to `.mcp.json` in one call; a test asserts partial
  failure (one preset needs a token the user didn't supply) does not corrupt
  the file and reports exactly which members attached vs were skipped.
- depends: Expand the MCP catalog (needs >=4-5 presets to make a bundle meaningful)

### `commandem skills new <name>`: scaffold a SKILL.md + eval.toml
- status: now
- estimate: XS
- why: Anthropic's own `skill-creator` plugin is the #5-most-installed
  plugin in the ENTIRE official Claude Code marketplace at 440,508 installs
  (section B1) — more than `playwright` (367,020) or `github` (354,371).
  Commandem ships `commandem skills` (list/observe), `skills install`
  (fleet distribute), and the skill registry client (`skill_registry.go`,
  publish/search) but has no scaffold/"new" command anywhere in the skills
  surface (confirmed by source read: only `cmdSkills` and
  `cmdSkillsInstall` exist in `cmd/commandem/skills.go` /
  `skills_install.go`) — authoring a skill from scratch today has no
  Commandem-provided starting point, despite distribution and measurement
  (`measure --skill`) both already existing.
- scope: `commandem skills new <name> [<project>]` writes a
  `.claude/skills/<name>/SKILL.md` with the standard YAML frontmatter
  (`name`/`description`) and body placeholders, plus a starter `eval.toml`
  (since `skill_registry.go`'s publish path already warns "no eval.toml --
  this skill can't be measured" when absent) so a scaffolded skill is
  measure-ready from creation, not just publish-ready.
- acceptance: a golden-output test (`test/e2e`, matching the project's
  existing golden-test doctrine) asserts the exact SKILL.md + eval.toml
  content scaffolded for a fixed `<name>`, and that `commandem skills`
  immediately lists the new skill.
- depends: Skills pillar (m-ce42cc6d, m-71421533 — both shipped; this extends the shipped observe/distribute/measure chain with the missing author step)

### Automations starter pack: port Cursor's top-featured automations as `triggers` + `recipe` presets
- status: later
- estimate: M
- why: Cursor's own editorial "Featured Automations" (assign PR reviewers,
  summarize changes daily, find vulnerabilities, fix bugs reported in Slack,
  triage failed GitHub Actions — section D1, a vendor's own curated
  first-impression choice, a qualitative but directly-named signal from a
  major competitor) are all RECIPE-shaped tasks, not raw integrations — and
  Commandem already has the two primitives that compose into exactly this
  (`commandem triggers`, a closed notify/slack/enqueue-plan-only action set
  reacting to attention events, and `commandem recipe`, project-context-
  rendered prompt templates). Porting the IDEA (not the code — Cursor is a
  different architecture entirely) is a pure composition exercise over
  shipped primitives.
- scope: 3-4 new builtin recipes (`pr-reviewer-assign`, `daily-change-
  summary`, `ci-failure-triage` — paralleling the existing
  `internal/recipe/builtin/review-diff.md`/`commit-msg.md` shape) plus a
  documented `triggers` recipe showing how to wire one to a schedule/event
  (e.g. `failing_checks` threshold -> enqueue `ci-failure-triage`).
- acceptance: `commandem recipe ls --json` lists the 3-4 new recipes with
  correct `+++ TOML +++` facets; a rendered-output test confirms each
  substitutes `{{diff}}`/`{{files}}`/`{{status}}` correctly against a fixed
  fixture project, matching the existing recipe-render test pattern.
- depends: none (composes `triggers` and `recipe`, both shipped)

### Cite the Paseo usage-tracking finding in positioning docs (not a build item)
- status: later
- estimate: XS
- why: section F.12 is the single cleanest "Commandem is already ahead"
  finding in this research — 8 independent Paseo plugins (TokenLedger #5
  all-time at 98 installs in a 248-plugin field, Usage Monitor, Session
  Usage, Usage Auto Resume, Provider Usage, Token usage, Usage Sidebar,
  Model Pricing) are all separately, incompletely solving what `commandem
  tokens`/`cost`/`usage`/`waste` already ships with cache-aware, per-model,
  measured-detector depth. CLAUDE.md's own "Measured, not stockpiled"
  doctrine asks for dated, cited numbers over assertions — this is exactly that.
- scope: add a dated, cited note (this doc's section F.12, or a condensed
  version) to wherever Commandem's positioning docs already cite competitor
  evidence (the pattern `docs/paseo-analysis-2026-10-13.md` itself
  established) — no code change.
- acceptance: the citation appears with its URL + access date, matching the
  verification bar `docs/paseo-analysis-2026-10-13.md` itself holds ([verified]/[inferred] tagging).
- depends: none

### Add Linear + GitLab as `mcp catalog` presets (close the PM-interop MCP gap)
- status: next
- estimate: XS
- why: Linear's Raycast install count (404,749) rivals GitHub's (211,576) in
  the SAME store (section E1) — a concrete, individually-cited signal that
  Linear specifically, not just "PM tools" generically, is high-demand.
  GitLab sits in Cline's default-tier band (91,120, section E2) and is
  entirely absent from Commandem today (no verb, no preset) despite
  Commandem's GitHub coverage being deep (`pr`, `review --pr`, `issue`,
  `roadmap --sync`). This closes the one real gap identified under theme
  F.3 ("Source control / issue tracking") without touching the
  already-strong GitHub side.
- scope: 2 more `mcpCatalogEntry` rows (`linear`, `gitlab`), same shape as
  the existing 6; explicitly distinct from and complementary to the
  existing one-way `commandem sync linear` (status push OUT) — this preset
  lets an AGENT read/write Linear live during a chat, which `sync linear` does not do.
- acceptance: same as Mission 1's acceptance bar, folded into the same test
  if shipped together; if shipped separately, its own catalog-count assertion.
- depends: Expand the MCP catalog (same mechanism/PR if convenient, independently shippable)

---

## I. Sources consulted (consolidated, all accessed 2026-10-14 unless noted inline above)

**Paseo**: /tmp/paseo-src (cloned 2026-10-13, v0.11.2) for the install-count
mechanism; https://paseo.sh/plugins and its category pages
(/plugins/category/{git,providers,workspaces,utils,orchestration,daemon-management,sidebar})
fetched live for actual numbers.

**Claude Code official marketplace**: https://storage.googleapis.com/claude-code-dist-86c565f3-f756-42ad-8dfa-d59b1c096819/plugin-stats/plugin-details.json ;
https://claude.com/plugins ; https://vibecoding.app/blog/best-claude-code-plugins ;
https://github.com/anthropics/claude-code/issues/46163 ; https://github.com/prime-radiant-inc/claude-plugin-stats

**Community Claude Code marketplaces/repos**: https://github.com/obra/superpowers ;
https://github.com/hesreallyhim/awesome-claude-code ; https://github.com/wshobson/agents ;
https://github.com/davila7/claude-code-templates ; https://api.npmjs.org/downloads/point/last-week/claude-code-templates ;
https://github.com/anthropics/claude-plugins-community ; https://github.com/composio-community/awesome-claude-plugins ;
https://github.com/brennercruvinel/CCPlugins ; https://www.claudepluginhub.com/blog/trending-claude-plugins-june-2026 ;
https://api.npmjs.org/downloads/point/last-week/claude-flow

**Claude Skills**: https://github.com/anthropics/skills ; https://github.com/ComposioHQ/awesome-claude-skills ;
https://github.com/VoltAgent/awesome-agent-skills ; https://github.com/travisvn/awesome-claude-skills

**MCP registries**: https://www.pulsemcp.com/servers?sort=popular-total-desc ;
https://www.pulsemcp.com/statistics ; https://smithery.ai/servers ; https://smithery.ai/ ;
https://github.com/pedrojaques99/popular-mcp-servers ; https://glama.ai/ ; https://glama.ai/mcp/servers ;
https://mcp.so/rankings/servers ; https://registry.modelcontextprotocol.io/v0/servers ;
https://dev.to/leroy_jenkins_951c84b2838/i-counted-the-mcp-registry-101219-entries-are-31309-servers-and-23-have-no-source-repo-33a6 ;
https://mcpmanager.ai/blog/most-popular-mcp-servers/ ; https://mcptoplist.com/ ;
https://nordicapis.com/10-interesting-mcp-statistics/ ; GitHub REST API (api.github.com/repos/...)

**Cursor / VS Code / Open VSX / Zed**: https://cursor.com/docs/mcp ; https://cursor.com/marketplace ;
https://marketplace.visualstudio.com/items?itemName={GitHub.copilot-chat,GitHub.copilot,anthropic.claude-code,saoudrizwan.claude-dev,Continue.continue,ms-azuretools.vscode-azure-mcp-server,RooVeterinaryInc.roo-cline} ;
https://open-vsx.org/api/{anthropic/claude-code,saoudrizwan/claude-dev,RooVeterinaryInc/roo-cline,Continue/continue,GitHub/copilot-chat} ;
https://zed.dev/extensions and per-extension pages (mcp-server-context7, mcp-server-github, mcp-server-brave-search, mcp-server-supabase)

**Raycast / Cline / Roo / Codex / Gemini CLI**: https://www.raycast.com/store/category/developer-tools ;
https://www.raycast.com/linear/linear ; https://www.raycast.com/raycast/github ;
https://www.raycast.com/raycast/model-context-protocol-registry ; https://cline.bot/mcp-marketplace ;
https://github.com/cline/mcp-marketplace ; https://docs.roocode.com/features/marketplace ;
https://www.unite.ai/openai-adds-plugin-marketplace-to-codex/ ;
https://codex.danielvaughan.com/2026/04/24/codex-cli-plugin-marketplace-building-distributing-extending/ ;
https://github.com/google-gemini/gemini-cli/discussions/10718 ; https://github.com/gemini-cli-extensions ;
https://github.com/Piebald-AI/awesome-gemini-cli-extensions

**Commandem source** (for the "what Commandem already has" mapping):
`CLAUDE.md` (Positioning, ROUTE-NEVER-REBUILD, plugin marketplace/recipe
registry/`mcp add`/skills sections); `docs/plugin-security.md`;
`docs/paseo-analysis-2026-10-13.md`; `cmd/commandem/mcpcatalog.go`;
`cmd/commandem/mcpattach.go`; `cmd/commandem/plugin.go`;
`cmd/commandem/pluginmarket.go`; `cmd/commandem/recipe.go`;
`internal/recipe/recipe.go` + `internal/recipe/builtin/*.md`;
`cmd/commandem/skills.go`; `cmd/commandem/skills_install.go`;
`cmd/commandem/skill_registry.go`; `cmd/commandem/linear.go`;
`internal/sync/notion/notion.go`; `cmd/commandem/vulns.go`;
`cmd/commandem/triggers.go`; `internal/memory/embed.go`; `commandem.toml`
(existing roadmap Missions m-fdaea4f8, m-18897937, m-40977cb0, m-ce42cc6d,
m-71421533, m-a76bf581).
