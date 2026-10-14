import { useSyncExternalStore } from "react";

const QUERY = "(min-width: 768px)";

/** Desktop breakpoint signal (design doc section 2.3): a `matchMedia`
 * listener driving a single boolean, read by components to choose
 * tab-bar-vs-sidebar chrome. No separate "desktop mode" code path beyond
 * this. */
export function useIsWide(): boolean {
  return useSyncExternalStore(subscribe, getSnapshot, () => false);
}

function getSnapshot(): boolean {
  if (typeof window === "undefined" || !window.matchMedia) return false;
  return window.matchMedia(QUERY).matches;
}

function subscribe(onChange: () => void): () => void {
  if (typeof window === "undefined" || !window.matchMedia) return () => {};
  const mql = window.matchMedia(QUERY);
  mql.addEventListener("change", onChange);
  return () => mql.removeEventListener("change", onChange);
}
