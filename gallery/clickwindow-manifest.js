/* Clickable-window manifest. This file is the ONLY place a screen is added,
 * relabelled or re-pointed at a new capture; clickwindow.js reads it and builds
 * the toolbar, sidebar and image stack. Loaded before clickwindow.js.
 *
 * screen fields
 *   id           unique, lowercase, stable (used for element ids)
 *   group        "toolbar" (top buttons) | "sidebar" (left list)
 *   label        visible button text
 *   alt          alt text describing exactly what the image shows
 *   src, webp    light-or-default capture (webp optional), "./shots/<file>"
 *   dark         optional { src, webp } served when prefers-color-scheme: dark
 *   scheme       "light" | "dark" | "both": which scheme the capture itself is in
 *   width,height intrinsic pixel size of src (avoids layout shift)
 *   placeholder  true while the image is a stand-in for a not-yet-taken capture;
 *                the page then says so. Remove the flag when the real one lands.
 *
 * Every file named here must also be in scripts/site_screenshots.py SCREENSHOTS
 * (the reviewed publication allowlist) and must carry example data only, with
 * cost figures hidden. scripts/test_clickwindow.py checks this. The first
 * screen in the list is the initial one and must match the no-JS <img> in
 * index.html.
 */
window.COMMANDEM_CLICKWINDOW = {
  stage: { width: 1707, height: 960 },
  caption: "Captures of the Commandem app with example data and cost figures hidden. This is a set of screenshots, not a live app.",
  screens: [
    { id: "chat", group: "toolbar", label: "Chat", scheme: "dark", placeholder: true,
      alt: "Conversation-branches capture standing in for the Chat screen.",
      src: "./shots/20-session-graph.png", webp: "./shots/20-session-graph.webp", width: 1440, height: 1080 },
    { id: "overview", group: "toolbar", label: "Overview", scheme: "dark",
      alt: "Overview: the Commandem window showing projects, running work and what needs attention.",
      src: "./shots/01-command-center-current.png", webp: "./shots/01-command-center-current.webp", width: 1707, height: 794 },
    { id: "plan", group: "toolbar", label: "Plan", scheme: "dark",
      alt: "Plan: the roadmap workspace with Campaigns, Missions, dependencies and capacity.",
      src: "./shots/23-plan-current.png", webp: "./shots/23-plan-current.webp", width: 1701, height: 836 },
    { id: "monitor", group: "toolbar", label: "Monitor", scheme: "dark",
      alt: "Monitor: provider signals showing quota exhaustion, a partial-source warning and an inspector.",
      src: "./shots/60-monitor-current.png", webp: "./shots/60-monitor-current.webp", width: 1180, height: 590 },
    { id: "review", group: "toolbar", label: "Review", scheme: "dark",
      alt: "Review: peer review of a change set with findings.",
      src: "./shots/24-peer-review.png", webp: "./shots/24-peer-review.webp", width: 1560, height: 1200 },
    { id: "missions-active", group: "sidebar", label: "Missions: Active now", scheme: "dark", placeholder: true,
      alt: "Roadmap board capture standing in for the Missions list filtered to Active now.",
      src: "./shots/23-roadmap-board.png", webp: "./shots/23-roadmap-board.webp", width: 1960, height: 1240 },
    { id: "settings-agents", group: "sidebar", label: "Settings: Agents", scheme: "dark", placeholder: true,
      alt: "Context inspector capture standing in for Settings, Agents.",
      src: "./shots/44-context-current.png", webp: "./shots/44-context-current.webp", width: 1080, height: 700 },
    { id: "history", group: "sidebar", label: "History", scheme: "dark", placeholder: true,
      alt: "Replay capture standing in for History: a timestamped trace of a past run.",
      src: "./shots/44-replay-current.png", webp: "./shots/44-replay-current.webp", width: 1040, height: 680 }
  ]
};
