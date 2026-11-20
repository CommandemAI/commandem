/* Clickable-window manifest. This file is the ONLY place a screen is added,
 * relabelled or re-pointed at a new capture; clickwindow.js reads it and draws
 * transparent buttons over the app's own toolbar/sidebar in each capture.
 * Loaded before clickwindow.js.
 *
 * Each screen is a FULL window capture of the app (the app's own toolbar included).
 * The page adds no frame or controls of its own, except the narrow-screen picker.
 *
 * screen fields
 *   id           unique, lowercase, stable
 *   label        picker/button name
 *   alt          alt text describing exactly what the image shows
 *   src, webp    capture, "./shots/<file>" (webp optional)
 *   dark         optional { src, webp } served when prefers-color-scheme: dark
 *   width,height intrinsic pixel size of src (avoids layout shift)
 *   placeholder  true while the image is a stand-in; the page then says so
 *   states[]     id, label, from (screen id), variant, alt, src, webp, width, height. A capture of an open
 *                menu, popover, sheet or filtered list over one screen variant. A hotspot with target
 *                "@state" and a state id opens it; any click or Escape closes it.
 *   variants     { "<panes>-<sidebar>": ... } for dual or single pane and expanded or collapsed sidebar; { expanded, collapsed } sidebar views of the same screen, each with its own
 *                alt, src, webp, width, height and hotspots (toolbar buttons shift with the sidebar).
 *                The top-level src and hotspots are the expanded view (the no-JS image).
 *                Hotspots with target "@sidebar" and "@panes" are the real sidebar toggle and the
 *                titlebar pane button; they switch every screen and keep the current one.
 *   hotspots[]   clickable areas over buttons pictured IN this image:
 *                { target: <screen id>, label, x, y, w, h } where x,y,w,h are
 *                PERCENT of this image (0-100). A hotspot whose target is not a
 *                screen here is skipped, so a new capture needs only new numbers.
 *
 * Every file named here must also be in scripts/site_screenshots.py SCREENSHOTS
 * (reviewed allowlist) and carry example data with cost figures hidden.
 * scripts/test_clickwindow.py checks this. The first screen is the initial one
 * and must match the no-JS <img> in index.html.
 */
window.COMMANDEM_CLICKWINDOW = {
  stage: { width: 1440, height: 900 },
  defaultPanes: "dual",
  defaultSidebar: "expanded",
  caption: "Example data. Screenshots, not a live app.",
  screens: [
    { id: "chat", label: "Chat",
      alt: "Chat: Harbor Desk with Claude, Codex and Gemini tabs open and a conversation about showing the return date at checkout, with the composer showing Claude Sonnet and weekly use at 34%. Two panes side by side. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
      src: "./shots/cw-chat-dual-expanded.png", webp: "./shots/cw-chat-dual-expanded.webp", width: 1440, height: 900,
      variants: {
      "dual-expanded": {
        alt: "Chat: Harbor Desk with Claude, Codex and Gemini tabs open and a conversation about showing the return date at checkout, with the composer showing Claude Sonnet and weekly use at 34%. Two panes side by side. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-chat-dual-expanded.png", webp: "./shots/cw-chat-dual-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 26.88, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 32.22, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@state", label: "Needs you filter", state: "needs", x: 2.01, y: 5.33, w: 6.25, h: 2.44 },
          { target: "@state", label: "Active filter", state: "active", x: 8.19, y: 5.33, w: 4.17, h: 2.44 },
          { target: "@state", label: "Codex tab", state: "codex", x: 26.60, y: 10.33, w: 4.86, h: 3.11 },
          { target: "@state", label: "Gemini tab", state: "gemini", x: 33.19, y: 10.33, w: 5.00, h: 3.11 },
          { target: "@state", label: "Notifications", state: "notifications", x: 43.54, y: 0.67, w: 1.94, h: 3.11 },
          { target: "@state", label: "Search or run a command", state: "palette", x: 46.18, y: 1.00, w: 22.22, h: 2.44 },
          { target: "@state", label: "Profile menu", state: "profile", x: 0.28, y: 96.22, w: 17.08, h: 3.33 }
        ] },
      "dual-collapsed": {
        alt: "Chat: Harbor Desk with Claude, Codex and Gemini tabs open and a conversation about showing the return date at checkout, with the composer showing Claude Sonnet and weekly use at 34%. Two panes side by side. The sidebar is collapsed to project icons with status badges. Example data.",
        src: "./shots/cw-chat-dual.png", webp: "./shots/cw-chat-dual.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 12.99, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 15.76, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 18.33, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 5.76, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      "single-expanded": {
        alt: "Chat: Harbor Desk with Claude, Codex and Gemini tabs open and a conversation about showing the return date at checkout, with the composer showing Claude Sonnet and weekly use at 34%. One pane. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-chat-expanded.png", webp: "./shots/cw-chat-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 26.81, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 32.50, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      "single-collapsed": {
        alt: "Chat: Harbor Desk with Claude, Codex and Gemini tabs open and a conversation about showing the return date at checkout, with the composer showing Claude Sonnet and weekly use at 34%. One pane. The sidebar is collapsed to project icons with status badges. Example data.",
        src: "./shots/cw-chat.png", webp: "./shots/cw-chat.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 12.92, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 15.76, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 18.61, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 5.76, y: 0.78, w: 1.81, h: 2.89 }
        ] } },
      hotspots: [
        { target: "chat", label: "Chat", x: 26.88, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
        { target: "plan", label: "Plan", x: 32.22, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
        { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
        { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
        { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
        { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 },
        { target: "@state", label: "Needs you filter", state: "needs", x: 2.01, y: 5.33, w: 6.25, h: 2.44 },
        { target: "@state", label: "Active filter", state: "active", x: 8.19, y: 5.33, w: 4.17, h: 2.44 },
        { target: "@state", label: "Codex tab", state: "codex", x: 26.60, y: 10.33, w: 4.86, h: 3.11 },
        { target: "@state", label: "Gemini tab", state: "gemini", x: 33.19, y: 10.33, w: 5.00, h: 3.11 },
        { target: "@state", label: "Notifications", state: "notifications", x: 43.54, y: 0.67, w: 1.94, h: 3.11 },
        { target: "@state", label: "Search or run a command", state: "palette", x: 46.18, y: 1.00, w: 22.22, h: 2.44 },
        { target: "@state", label: "Profile menu", state: "profile", x: 0.28, y: 96.22, w: 17.08, h: 3.33 }
      ] },
    { id: "overview", label: "Overview",
      alt: "Overview: Harbor Desk with passing checks, nine agent jobs in seven days, 686M tokens in 30 days, Mission progress and a 30-day agent activity chart. Two panes side by side. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
      src: "./shots/cw-overview-dual-expanded.png", webp: "./shots/cw-overview-dual-expanded.webp", width: 1440, height: 900,
      variants: {
      "dual-expanded": {
        alt: "Overview: Harbor Desk with passing checks, nine agent jobs in seven days, 686M tokens in 30 days, Mission progress and a 30-day agent activity chart. Two panes side by side. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-overview-dual-expanded.png", webp: "./shots/cw-overview-dual-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 26.88, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 32.22, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      "dual-collapsed": {
        alt: "Overview: Harbor Desk with passing checks, nine agent jobs in seven days, 686M tokens in 30 days, Mission progress and a 30-day agent activity chart. Two panes side by side. The sidebar is collapsed to project icons with status badges. Example data.",
        src: "./shots/cw-overview-dual.png", webp: "./shots/cw-overview-dual.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 12.99, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 15.76, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 18.33, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 5.76, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      "single-expanded": {
        alt: "Overview: Harbor Desk with passing checks, nine agent jobs in seven days, 686M tokens in 30 days, Mission progress and a 30-day agent activity chart. One pane. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-overview-expanded.png", webp: "./shots/cw-overview-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 26.81, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 32.50, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      "single-collapsed": {
        alt: "Overview: Harbor Desk with passing checks, nine agent jobs in seven days, 686M tokens in 30 days, Mission progress and a 30-day agent activity chart. One pane. The sidebar is collapsed to project icons with status badges. Example data.",
        src: "./shots/cw-overview.png", webp: "./shots/cw-overview.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 12.92, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 15.76, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 18.61, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 5.76, y: 0.78, w: 1.81, h: 2.89 }
        ] } },
      hotspots: [
        { target: "chat", label: "Chat", x: 26.88, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
        { target: "plan", label: "Plan", x: 32.22, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
        { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
        { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
        { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
        { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 }
      ] },
    { id: "plan", label: "Plan",
      alt: "Plan: the Missions board with Now, Next, Later and Done columns and the Mission list under it. Two panes side by side. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
      src: "./shots/cw-plan-dual-expanded.png", webp: "./shots/cw-plan-dual-expanded.webp", width: 1440, height: 900,
      variants: {
      "dual-expanded": {
        alt: "Plan: the Missions board with Now, Next, Later and Done columns and the Mission list under it. Two panes side by side. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-plan-dual-expanded.png", webp: "./shots/cw-plan-dual-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 26.88, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 32.22, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      "dual-collapsed": {
        alt: "Plan: the Missions board with Now, Next, Later and Done columns and the Mission list under it. Two panes side by side. The sidebar is collapsed to project icons with status badges. Example data.",
        src: "./shots/cw-plan-dual.png", webp: "./shots/cw-plan-dual.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 12.99, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 15.76, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 18.33, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 5.76, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      "single-expanded": {
        alt: "Plan: the Missions board with Now, Next, Later and Done columns and the Mission list under it. One pane. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-plan-expanded.png", webp: "./shots/cw-plan-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 26.81, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 32.50, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      "single-collapsed": {
        alt: "Plan: the Missions board with Now, Next, Later and Done columns and the Mission list under it. One pane. The sidebar is collapsed to project icons with status badges. Example data.",
        src: "./shots/cw-plan.png", webp: "./shots/cw-plan.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 12.92, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 15.76, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 18.61, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 5.76, y: 0.78, w: 1.81, h: 2.89 }
        ] } },
      hotspots: [
        { target: "chat", label: "Chat", x: 26.88, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
        { target: "plan", label: "Plan", x: 32.22, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
        { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
        { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
        { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
        { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 }
      ] },
    { id: "bridge", label: "Bridge",
      alt: "Bridge: an approval and a stalled session waiting on you, four runs in progress, one queued run and a squadron. One pane. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
      src: "./shots/cw-bridge-expanded.png", webp: "./shots/cw-bridge-expanded.webp", width: 1440, height: 900,
      variants: {
      "dual-expanded": {
        alt: "Bridge: an approval and a stalled session waiting on you, four runs in progress, one queued run and a squadron. One pane. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-bridge-expanded.png", webp: "./shots/cw-bridge-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 },
          { target: "overview", label: "Harbor Desk", x: 0.69, y: 29.33, w: 16.53, h: 4.44 }
        ] },
      "dual-collapsed": {
        alt: "Bridge: an approval and a stalled session waiting on you, four runs in progress, one queued run and a squadron. One pane. The sidebar is collapsed to project icons with status badges. Example data.",
        src: "./shots/cw-bridge.png", webp: "./shots/cw-bridge.webp", width: 1440, height: 900,
        hotspots: [
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 5.76, y: 0.78, w: 1.81, h: 2.89 },
          { target: "overview", label: "Harbor Desk", x: 0.28, y: 29.11, w: 3.33, h: 4.44 }
        ] },
      "single-expanded": {
        alt: "Bridge: an approval and a stalled session waiting on you, four runs in progress, one queued run and a squadron. One pane. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-bridge-expanded.png", webp: "./shots/cw-bridge-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 },
          { target: "overview", label: "Harbor Desk", x: 0.69, y: 29.33, w: 16.53, h: 4.44 }
        ] },
      "single-collapsed": {
        alt: "Bridge: an approval and a stalled session waiting on you, four runs in progress, one queued run and a squadron. One pane. The sidebar is collapsed to project icons with status badges. Example data.",
        src: "./shots/cw-bridge.png", webp: "./shots/cw-bridge.webp", width: 1440, height: 900,
        hotspots: [
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 5.76, y: 0.78, w: 1.81, h: 2.89 },
          { target: "overview", label: "Harbor Desk", x: 0.28, y: 29.11, w: 3.33, h: 4.44 }
        ] } },
      hotspots: [
        { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
        { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
        { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
        { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
        { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 },
        { target: "overview", label: "Harbor Desk", x: 0.69, y: 29.33, w: 16.53, h: 4.44 }
      ] },
    { id: "review", label: "Review",
      alt: "Review: four example runs to decide, each with Diff, Merge, Reject, Debrief and Retry. One pane. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
      src: "./shots/cw-review-expanded.png", webp: "./shots/cw-review-expanded.webp", width: 1440, height: 900,
      variants: {
      "dual-expanded": {
        alt: "Review: four example runs to decide, each with Diff, Merge, Reject, Debrief and Retry. One pane. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-review-expanded.png", webp: "./shots/cw-review-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 },
          { target: "overview", label: "Harbor Desk", x: 0.69, y: 29.33, w: 16.53, h: 4.44 }
        ] },
      "dual-collapsed": {
        alt: "Review: four example runs to decide, each with Diff, Merge, Reject, Debrief and Retry. One pane. The sidebar is collapsed to project icons with status badges. Example data.",
        src: "./shots/cw-review.png", webp: "./shots/cw-review.webp", width: 1440, height: 900,
        hotspots: [
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 5.76, y: 0.78, w: 1.81, h: 2.89 },
          { target: "overview", label: "Harbor Desk", x: 0.28, y: 29.11, w: 3.33, h: 4.44 }
        ] },
      "single-expanded": {
        alt: "Review: four example runs to decide, each with Diff, Merge, Reject, Debrief and Retry. One pane. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-review-expanded.png", webp: "./shots/cw-review-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 },
          { target: "overview", label: "Harbor Desk", x: 0.69, y: 29.33, w: 16.53, h: 4.44 }
        ] },
      "single-collapsed": {
        alt: "Review: four example runs to decide, each with Diff, Merge, Reject, Debrief and Retry. One pane. The sidebar is collapsed to project icons with status badges. Example data.",
        src: "./shots/cw-review.png", webp: "./shots/cw-review.webp", width: 1440, height: 900,
        hotspots: [
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 5.76, y: 0.78, w: 1.81, h: 2.89 },
          { target: "overview", label: "Harbor Desk", x: 0.28, y: 29.11, w: 3.33, h: 4.44 }
        ] } },
      hotspots: [
        { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
        { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
        { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
        { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
        { target: "@panes", label: "Panes", x: 10.76, y: 0.78, w: 1.81, h: 2.89 },
        { target: "overview", label: "Harbor Desk", x: 0.69, y: 29.33, w: 16.53, h: 4.44 }
      ] }
  ],
  states: [
    { id: "needs", label: "Needs you filter", from: "chat", variant: "dual-expanded",
      alt: "The sidebar filtered to Needs you: Harbor Pocket waiting on an approval, Lighthouse Metrics with a failing check and Tideline Auth with a stalled session, next to the dual-pane Chat and Overview. Example data.",
      src: "./shots/cw-state-needs.png", webp: "./shots/cw-state-needs.webp", width: 1440, height: 900 },
    { id: "active", label: "Active filter", from: "chat", variant: "dual-expanded",
      alt: "The sidebar filtered to Active: Harbor Desk and Mooring Sync with running agents and Kiosk Sketch with a queued run, next to the dual-pane Chat and Overview. Example data.",
      src: "./shots/cw-state-active.png", webp: "./shots/cw-state-active.webp", width: 1440, height: 900 },
    { id: "codex", label: "Codex tab", from: "chat", variant: "dual-expanded",
      alt: "The Codex tab of the Harbor Desk chat: a short exchange about a pickup-window rule with a passing check, and the composer showing Codex GPT-5-Codex. Example data.",
      src: "./shots/cw-state-codex.png", webp: "./shots/cw-state-codex.webp", width: 1440, height: 900 },
    { id: "gemini", label: "Gemini tab", from: "chat", variant: "dual-expanded",
      alt: "The Gemini tab of the Harbor Desk chat: a question about return-note wording and Gemini's suggested rewrite, and the composer showing Gemini 2.5 Pro. Example data.",
      src: "./shots/cw-state-gemini.png", webp: "./shots/cw-state-gemini.webp", width: 1440, height: 900 },
    { id: "notifications", label: "Notifications", from: "chat", variant: "dual-expanded",
      alt: "Notifications in the Inbox: an approval for Harbor Pocket, a stalled session, a failing check and a directive sync notice, with Deny and Allow on the approval. Example data.",
      src: "./shots/cw-state-notifications.png", webp: "./shots/cw-state-notifications.webp", width: 1440, height: 900 },
    { id: "palette", label: "Command palette", from: "chat", variant: "dual-expanded",
      alt: "The command palette open over the Inbox, with a search field and results for approvals, projects, Notifications, Week, Plan, Bridge and Review. Example data.",
      src: "./shots/cw-state-palette.png", webp: "./shots/cw-state-palette.webp", width: 1440, height: 900 },
    { id: "profile", label: "Profile menu", from: "chat", variant: "dual-expanded",
      alt: "The profile menu from Sam Rivera in the sidebar footer, listing the Claude, Codex, Antigravity and Gemini accounts with usage, privacy and agent mode, then Usage, Edit profile and Settings. Example data.",
      src: "./shots/cw-state-profile.png", webp: "./shots/cw-state-profile.webp", width: 1440, height: 900 }
  ]
};
