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
  stage: { width: 1701, height: 836 },
  caption: "Example data in every screenshot, with cost figures hidden. This is a set of screenshots, not a live app.",
  screens: [
    { id: "overview", label: "Overview",
      alt: "Overview: the Commandem window on a project Overview with Missions and checks, using example data.",
      src: "./shots/cw-overview.png", webp: "./shots/cw-overview.webp", width: 1701, height: 836,
      hotspots: [
        { target: "chat", label: "Chat", x: 26.22, y: 5.14, w: 2.12, h: 3.59 },
        { target: "overview", label: "Overview", x: 28.69, y: 5.14, w: 2.12, h: 3.59 },
        { target: "plan", label: "Plan", x: 31.04, y: 5.14, w: 2.12, h: 3.59 },
        { target: "overview", label: "Home", x: 34.16, y: 0.84, w: 1.53, h: 2.87 },
        { target: "bridge", label: "Bridge", x: 37.74, y: 0.84, w: 1.53, h: 2.87 },
        { target: "review", label: "Review", x: 39.39, y: 0.84, w: 1.53, h: 2.87 }
      ] },
    { id: "plan", label: "Plan",
      alt: "Plan: the Commandem window on the roadmap board, with example Missions grouped by Now, Next, Later and Done.",
      src: "./shots/cw-plan.png", webp: "./shots/cw-plan.webp", width: 1701, height: 836,
      hotspots: [
        { target: "chat", label: "Chat", x: 26.22, y: 5.14, w: 2.12, h: 3.59 },
        { target: "overview", label: "Overview", x: 28.69, y: 5.14, w: 2.12, h: 3.59 },
        { target: "plan", label: "Plan", x: 31.04, y: 5.14, w: 2.12, h: 3.59 },
        { target: "overview", label: "Home", x: 34.16, y: 0.84, w: 1.53, h: 2.87 },
        { target: "bridge", label: "Bridge", x: 37.74, y: 0.84, w: 1.53, h: 2.87 },
        { target: "review", label: "Review", x: 39.39, y: 0.84, w: 1.53, h: 2.87 }
      ] },
    { id: "chat", label: "Chat",
      alt: "Chat: the Commandem window on a project chat with example messages and a check result.",
      src: "./shots/cw-chat.png", webp: "./shots/cw-chat.webp", width: 1701, height: 836,
      hotspots: [
        { target: "chat", label: "Chat", x: 26.22, y: 5.14, w: 2.12, h: 3.59 },
        { target: "overview", label: "Overview", x: 28.69, y: 5.14, w: 2.12, h: 3.59 },
        { target: "plan", label: "Plan", x: 31.04, y: 5.14, w: 2.12, h: 3.59 },
        { target: "overview", label: "Home", x: 34.16, y: 0.84, w: 1.53, h: 2.87 },
        { target: "bridge", label: "Bridge", x: 37.74, y: 0.84, w: 1.53, h: 2.87 },
        { target: "review", label: "Review", x: 39.39, y: 0.84, w: 1.53, h: 2.87 }
      ] },
    { id: "bridge", label: "Bridge",
      alt: "Bridge: the Commandem window showing example running work, a waiting approval and a squadron.",
      src: "./shots/cw-bridge.png", webp: "./shots/cw-bridge.webp", width: 1701, height: 836,
      hotspots: [
        { target: "overview", label: "Home", x: 34.16, y: 0.84, w: 1.53, h: 2.87 },
        { target: "bridge", label: "Bridge", x: 37.74, y: 0.84, w: 1.53, h: 2.87 },
        { target: "review", label: "Review", x: 39.39, y: 0.84, w: 1.53, h: 2.87 },
        { target: "overview", label: "Harbor Desk", x: 0.65, y: 16.39, w: 17.40, h: 4.78 }
      ] },
    { id: "review", label: "Review",
      alt: "Review: the Commandem window showing two example runs to decide, with Diff, Merge, Reject and Debrief actions.",
      src: "./shots/cw-review.png", webp: "./shots/cw-review.webp", width: 1701, height: 836,
      hotspots: [
        { target: "overview", label: "Home", x: 34.16, y: 0.84, w: 1.53, h: 2.87 },
        { target: "bridge", label: "Bridge", x: 37.74, y: 0.84, w: 1.53, h: 2.87 },
        { target: "review", label: "Review", x: 39.39, y: 0.84, w: 1.53, h: 2.87 },
        { target: "overview", label: "Harbor Desk", x: 0.65, y: 16.39, w: 17.40, h: 4.78 }
      ] }
  ]
};
