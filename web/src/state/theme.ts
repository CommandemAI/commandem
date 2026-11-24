// Runtime theme: the web client's colors come from GET /api/themes, the same
// palette catalog the Mac app uses, instead of hand-picked hex in the
// stylesheet (web dashboard audit 2026-11-24: the old surfaces matched no
// built-in theme and /api/themes was served but never called).
//
// A palette gives background, foreground, accent, four status hues and a
// surface ladder. Every `--cmd-*` custom property the stylesheet reads is
// derived from those here, and each text color is nudged toward the
// foreground until it meets WCAG AA (4.5:1) on every surface it is drawn on,
// so an imported or light theme cannot silently drop below AA.
//
// Content policy: tokens are applied with CSSOM `style.setProperty`, which a
// strict `style-src 'self'` allows. No <style> element or style attribute
// string is ever written.
import type { ThemePalette, ThemesResponse } from "../api/types";

export type RGB = [number, number, number];

export function parseHex(hex: string): RGB | null {
  const m = /^#?([0-9a-f]{3}|[0-9a-f]{6})$/i.exec((hex ?? "").trim());
  if (!m) return null;
  const h = m[1].length === 3 ? m[1].split("").map((c) => c + c).join("") : m[1];
  return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16)) as RGB;
}

export function toHex(c: RGB): string {
  return "#" + c.map((v) => Math.round(Math.min(255, Math.max(0, v))).toString(16).padStart(2, "0")).join("");
}

/** `a` moved toward `b` by `t` (0 keeps a, 1 gives b). */
export function mix(a: RGB, b: RGB, t: number): RGB {
  return [0, 1, 2].map((i) => a[i] + (b[i] - a[i]) * t) as RGB;
}

function luminance([r, g, b]: RGB): number {
  const f = (c: number) => ((c /= 255) <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
}

export function contrast(a: RGB, b: RGB): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const AA = 4.5;

/** `color`, moved toward `toward` only as far as needed to reach AA on every
 * background given. */
function readable(color: RGB, backgrounds: RGB[], toward: RGB): RGB {
  for (let step = 0; step <= 20; step++) {
    const c = mix(color, toward, step / 20);
    if (backgrounds.every((bg) => contrast(c, bg) >= AA)) return c;
  }
  return toward;
}

/** A fill that white text is AA on: `color` darkened only as far as needed. */
function solidFor(color: RGB): RGB {
  const white: RGB = [255, 255, 255];
  for (let step = 0; step <= 20; step++) {
    const c = mix(color, [0, 0, 0], step / 20);
    if (contrast(white, c) >= AA) return c;
  }
  return [0, 0, 0];
}

function rgba(c: RGB, alpha: number): string {
  return `rgba(${c.map((v) => Math.round(v)).join(", ")}, ${alpha})`;
}

const TINT_ALPHA = 0.15;

/** Every custom property the stylesheet reads, derived from one palette.
 * Returns null when the palette's core colors cannot be parsed, so the
 * caller keeps the current theme instead of painting garbage. */
export function themeTokens(theme: ThemePalette): Record<string, string> | null {
  const bg = parseHex(theme.surfaces?.base ?? "") ?? parseHex(theme.background);
  const fg = parseHex(theme.foreground);
  const accentSource = parseHex(theme.accent);
  if (!bg || !fg || !accentSource) return null;
  const light = theme.appearance === "light";

  const surface = parseHex(theme.surfaces?.surface ?? "") ?? mix(bg, fg, 0.06);
  const input = parseHex(theme.surfaces?.inset ?? "") ?? mix(bg, [0, 0, 0], 0.06);
  const surfaces = [bg, surface, input];
  const tintOn = (c: RGB) => mix(surface, c, TINT_ALPHA);

  const dim = readable(mix(fg, bg, 0.35), surfaces, fg);
  const accent = readable(accentSource, [...surfaces, tintOn(accentSource)], fg);

  const fallbackStatus = light
    ? { good: "#137333", warn: "#7a5d00", bad: "#b3261e" }
    : { good: "#63d48a", warn: "#e7c75f", bad: "#ff6b6b" };
  const status = (key: "good" | "warn" | "bad") => {
    const source = parseHex(theme.status?.[key] ?? "") ?? (parseHex(fallbackStatus[key]) as RGB);
    return { source, text: readable(source, [...surfaces, tintOn(source)], fg) };
  };
  const good = status("good");
  const warn = status("warn");
  const bad = status("bad");

  return {
    "--cmd-bg": toHex(bg),
    "--cmd-surface": toHex(surface),
    "--cmd-input-bg": toHex(input),
    "--cmd-border": toHex(mix(bg, fg, 0.22)),
    "--cmd-fg": toHex(fg),
    "--cmd-fg-dim": toHex(dim),
    "--cmd-placeholder": toHex(dim),
    "--cmd-accent": toHex(accent),
    "--cmd-accent-solid": toHex(solidFor(accentSource)),
    "--cmd-status-good": toHex(good.text),
    "--cmd-status-warn": toHex(warn.text),
    "--cmd-status-bad": toHex(bad.text),
    "--cmd-status-bad-solid": toHex(solidFor(bad.source)),
    "--cmd-accent-tint": rgba(accentSource, TINT_ALPHA),
    "--cmd-good-tint": rgba(good.source, TINT_ALPHA),
    "--cmd-warn-tint": rgba(warn.source, TINT_ALPHA),
    "--cmd-bad-tint": rgba(bad.source, TINT_ALPHA),
  };
}

export const DEFAULT_THEME_NAME = "Commandem Midnight";

/** The theme to draw: the Mac app's active theme when it names one that was
 * served, otherwise Midnight, otherwise nothing (keep the stylesheet). */
export function pickTheme(resp: ThemesResponse | null | undefined): ThemePalette | null {
  const themes = resp?.themes ?? [];
  const active = (resp?.active ?? "").trim();
  if (active) {
    const hit = themes.find((t) => t.id === active || t.name === active);
    if (hit) return hit;
  }
  return themes.find((t) => t.name === DEFAULT_THEME_NAME) ?? themes.find((t) => /midnight/i.test(t.id)) ?? null;
}

const THEME_CACHE_KEY = "commandem_theme_v1";

interface AppliedTheme {
  appearance: string;
  tokens: Record<string, string>;
}

/** Writes the tokens onto the root element (CSSOM, content-policy safe) and
 * keeps the browser chrome color in step. */
export function applyTheme(applied: AppliedTheme, doc: Document = document): void {
  const root = doc.documentElement;
  for (const [name, value] of Object.entries(applied.tokens)) {
    if (name.startsWith("--cmd-")) root.style.setProperty(name, value);
  }
  root.style.setProperty("color-scheme", applied.appearance === "light" ? "light" : "dark");
  root.setAttribute("data-appearance", applied.appearance === "light" ? "light" : "dark");
  const bg = applied.tokens["--cmd-bg"];
  if (bg) doc.querySelector('meta[name="theme-color"]')?.setAttribute("content", bg);
}

/** Applies a served theme and remembers it for the next first paint.
 * Returns false (and changes nothing) when the palette is unusable. */
export function applyServedTheme(resp: ThemesResponse | null | undefined): boolean {
  const theme = pickTheme(resp);
  const tokens = theme ? themeTokens(theme) : null;
  if (!theme || !tokens) return false;
  const applied: AppliedTheme = { appearance: theme.appearance, tokens };
  applyTheme(applied);
  try {
    window.localStorage.setItem(THEME_CACHE_KEY, JSON.stringify(applied));
  } catch {
    // best-effort: without the cache the next load starts on Midnight
  }
  return true;
}

/** Re-applies the last served theme before the first render, so a reload
 * does not flash Midnight under a different active theme. */
export function applyCachedTheme(): void {
  try {
    const raw = window.localStorage.getItem(THEME_CACHE_KEY);
    if (!raw) return;
    const applied = JSON.parse(raw) as AppliedTheme;
    if (applied && typeof applied.tokens === "object" && applied.tokens) applyTheme(applied);
  } catch {
    // corrupt or unavailable storage: the stylesheet's Midnight stands
  }
}
