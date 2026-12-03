import React from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import "./state/installPrompt";
import { applyCachedTheme } from "./state/theme";

// Before the first render, so a reload paints the last served theme.
applyCachedTheme();

const container = document.getElementById("root");
if (!container) {
  throw new Error("commandem web: missing #root mount point");
}
createRoot(container).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);

// Register the service worker for PWA installability -- unchanged from the
// prior page, kept verbatim per the design doc's "already correct, already
// shared with the push flow, no reason to rewrite" guidance (section
// "P1 Deletes").
if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/sw.js").catch(() => {
    // best-effort; a failed SW registration degrades to "not installable",
    // never breaks the page itself
  });
}
