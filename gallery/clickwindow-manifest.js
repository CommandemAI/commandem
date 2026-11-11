/* Clickable-window manifest. This file is the ONLY place a screen is added,
 * relabelled or re-pointed at a new capture; clickwindow.js reads it and draws
 * transparent buttons over the app's own toolbar/sidebar in each capture.
 * Loaded before clickwindow.js.
 *
 * Each screen is a FULL real window capture (the app's own toolbar included).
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
  caption: "Captures of the Commandem app with example data and cost figures hidden. This is a set of screenshots, not a live app.",
  screens: [
    { id: "overview", label: "Overview",
      alt: "Overview: the Commandem window showing projects, running work and what needs attention.",
      src: "./shots/01-command-center-current.png", webp: "./shots/01-command-center-current.webp", width: 1707, height: 794,
      hotspots: [
        { target: "overview", label: "Overview", x: 28.06, y: 5.79, w: 5.39, h: 3.78 },
        { target: "plan", label: "Plan", x: 33.80, y: 5.79, w: 3.28, h: 3.78 }
      ] },
    { id: "plan", label: "Plan",
      alt: "Plan: the Commandem window on the roadmap board with Missions grouped by Now, Next, Later and Done.",
      src: "./shots/23-plan-current.png", webp: "./shots/23-plan-current.webp", width: 1701, height: 836,
      hotspots: [
        { target: "overview", label: "Overview", x: 24.57, y: 5.14, w: 5.06, h: 3.59 },
        { target: "plan", label: "Plan", x: 29.92, y: 5.14, w: 3.64, h: 3.59 }
      ] }
  ]
};
