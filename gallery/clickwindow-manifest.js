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
 *   variants     { expanded, collapsed } sidebar views of the same screen, each with its own
 *                alt, src, webp, width, height and hotspots (toolbar buttons shift with the sidebar).
 *                The top-level src and hotspots are the expanded view (the no-JS image).
 *                A hotspot with target "@sidebar" is the real sidebar toggle: it switches every
 *                screen between the two variants and keeps the current screen.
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
  defaultSidebar: "expanded",
  caption: "Example data. Screenshots, not a live app.",
  screens: [
    { id: "chat", label: "Chat",
      alt: "Chat: Harbor Desk with Claude, Codex and Gemini tabs open, a conversation about showing the return date at checkout, and the composer showing Claude Sonnet with weekly use at 34%. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
      src: "./shots/cw-chat-expanded.png", webp: "./shots/cw-chat-expanded.webp", width: 1440, height: 900,
      variants: {
      expanded: {
        alt: "Chat: Harbor Desk with Claude, Codex and Gemini tabs open, a conversation about showing the return date at checkout, and the composer showing Claude Sonnet with weekly use at 34%. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-chat-expanded.png", webp: "./shots/cw-chat-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 26.81, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 32.50, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      collapsed: {
        alt: "Chat: Harbor Desk with Claude, Codex and Gemini tabs open, a conversation about showing the return date at checkout, and the composer showing Claude Sonnet with weekly use at 34%. The sidebar is collapsed to project icons with status badges. Example data.",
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
        { target: "chat", label: "Chat", x: 26.81, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
        { target: "plan", label: "Plan", x: 32.50, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
        { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
        { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
        { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 }
      ] },
    { id: "overview", label: "Overview",
      alt: "Overview: Harbor Desk with passing checks, nine agent jobs in seven days, 686M tokens in 30 days, Mission progress and a 30-day agent activity chart. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
      src: "./shots/cw-overview-expanded.png", webp: "./shots/cw-overview-expanded.webp", width: 1440, height: 900,
      variants: {
      expanded: {
        alt: "Overview: Harbor Desk with passing checks, nine agent jobs in seven days, 686M tokens in 30 days, Mission progress and a 30-day agent activity chart. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-overview-expanded.png", webp: "./shots/cw-overview-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 26.81, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 32.50, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      collapsed: {
        alt: "Overview: Harbor Desk with passing checks, nine agent jobs in seven days, 686M tokens in 30 days, Mission progress and a 30-day agent activity chart. The sidebar is collapsed to project icons with status badges. Example data.",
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
        { target: "chat", label: "Chat", x: 26.81, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
        { target: "plan", label: "Plan", x: 32.50, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
        { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
        { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
        { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 }
      ] },
    { id: "plan", label: "Plan",
      alt: "Plan: the Missions board with Now, Next, Later and Done columns and the Mission list under it. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
      src: "./shots/cw-plan-expanded.png", webp: "./shots/cw-plan-expanded.webp", width: 1440, height: 900,
      variants: {
      expanded: {
        alt: "Plan: the Missions board with Now, Next, Later and Done columns and the Mission list under it. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-plan-expanded.png", webp: "./shots/cw-plan-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "chat", label: "Chat", x: 26.81, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
          { target: "plan", label: "Plan", x: 32.50, y: 5.00, w: 2.36, h: 3.33 },
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 }
        ] },
      collapsed: {
        alt: "Plan: the Missions board with Now, Next, Later and Done columns and the Mission list under it. The sidebar is collapsed to project icons with status badges. Example data.",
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
        { target: "chat", label: "Chat", x: 26.81, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Overview", x: 29.65, y: 5.00, w: 2.36, h: 3.33 },
        { target: "plan", label: "Plan", x: 32.50, y: 5.00, w: 2.36, h: 3.33 },
        { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
        { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
        { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
        { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 }
      ] },
    { id: "bridge", label: "Bridge",
      alt: "Bridge: an approval and a stalled session waiting on you, four runs in progress, one queued run and a squadron. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
      src: "./shots/cw-bridge-expanded.png", webp: "./shots/cw-bridge-expanded.webp", width: 1440, height: 900,
      variants: {
      expanded: {
        alt: "Bridge: an approval and a stalled session waiting on you, four runs in progress, one queued run and a squadron. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-bridge-expanded.png", webp: "./shots/cw-bridge-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "overview", label: "Harbor Desk", x: 0.69, y: 29.33, w: 16.53, h: 4.44 }
        ] },
      collapsed: {
        alt: "Bridge: an approval and a stalled session waiting on you, four runs in progress, one queued run and a squadron. The sidebar is collapsed to project icons with status badges. Example data.",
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
        { target: "overview", label: "Harbor Desk", x: 0.69, y: 29.33, w: 16.53, h: 4.44 }
      ] },
    { id: "review", label: "Review",
      alt: "Review: four example runs to decide, each with Diff, Merge, Reject, Debrief and Retry. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
      src: "./shots/cw-review-expanded.png", webp: "./shots/cw-review-expanded.webp", width: 1440, height: 900,
      variants: {
      expanded: {
        alt: "Review: four example runs to decide, each with Diff, Merge, Reject, Debrief and Retry. The sidebar lists ten example projects in three groups, three of them needing you. Example data.",
        src: "./shots/cw-review-expanded.png", webp: "./shots/cw-review-expanded.webp", width: 1440, height: 900,
        hotspots: [
          { target: "overview", label: "Home", x: 31.11, y: 0.67, w: 2.08, h: 3.11 },
          { target: "bridge", label: "Bridge", x: 35.35, y: 0.67, w: 2.08, h: 3.11 },
          { target: "review", label: "Review", x: 37.29, y: 0.67, w: 2.08, h: 3.11 },
          { target: "@sidebar", label: "Sidebar", x: 15.35, y: 0.78, w: 1.81, h: 2.89 },
          { target: "overview", label: "Harbor Desk", x: 0.69, y: 29.33, w: 16.53, h: 4.44 }
        ] },
      collapsed: {
        alt: "Review: four example runs to decide, each with Diff, Merge, Reject, Debrief and Retry. The sidebar is collapsed to project icons with status badges. Example data.",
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
        { target: "overview", label: "Harbor Desk", x: 0.69, y: 29.33, w: 16.53, h: 4.44 }
      ] }
  ]
};
// Cache note 2026-11-19: content edits change this file's version hash; a request racing a deploy can pin an old copy under a new hash.
