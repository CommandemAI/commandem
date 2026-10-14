package main

// webDashboardHTML is the thin HTML shell for the commandem web client
// (Mission 805 P1, docs/design-web-client.md). The dashboard itself is now
// a real React + TypeScript single-page app built by `web/gen` (esbuild's
// Go API) and embedded via web.FS -- this string is just the document:
// meta/PWA tags, the stylesheet + bundle <link>/<script> tags, and the
// #root mount point React attaches to. No inline JS, no inline CSS: every
// byte of application logic lives in web/src and is served from /app.js +
// /app.css (servePublicAsset), which is also what keeps this file small
// and auditable on its own.
//
// Superseded: the prior version of this file (through commit 2f0b7314) was
// an ~880-line hand-built innerHTML+=/vanilla-JS dashboard with no
// structured reactivity -- the root cause the design doc names for the
// measured overlapping-poll bug (section "Mechanism"). It is gone, not
// patched; see git history for the old implementation if ever needed for
// reference.

var webDashboardHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, user-scalable=no">
<meta name="apple-mobile-web-app-capable" content="yes">
<meta name="mobile-web-app-capable" content="yes">
<meta name="apple-mobile-web-app-status-bar-style" content="black-translucent">
<meta name="apple-mobile-web-app-title" content="Commandem">
<link rel="manifest" href="/manifest.json">
<link rel="apple-touch-icon" sizes="180x180" href="/apple-touch-icon.png">
<link rel="icon" type="image/png" sizes="192x192" href="/icon-192.png">
<link rel="stylesheet" href="/app.css">
<meta name="theme-color" content="#1a1a2e">
<title>Commandem</title>
</head>
<body>
<div id="root"></div>
<script src="/app.js"></script>
</body>
</html>
`
