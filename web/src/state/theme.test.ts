import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import type { ThemesResponse } from "../api/types";
import { contrast, DEFAULT_THEME_NAME, mix, parseHex, pickTheme, themeTokens, type RGB } from "./theme";
import { BUILTIN_THEMES, builtinPalette } from "./themeFixtures";

// Mission m-92ecc379, theme parity. Trigger: the stylesheet's surfaces were
// hand-picked hex that matched no built-in theme, and GET /api/themes was
// served but never called. The tokens are now derived from the served
// palette; these hold every built-in theme to WCAG AA and tie the
// stylesheet's first-paint values to Midnight.

function rgb(v: string): RGB {
  const hex = parseHex(v);
  if (hex) return hex;
  const m = /rgba?\(([^)]+)\)/.exec(v);
  assert.ok(m, `cannot parse ${v}`);
  const p = m[1].split(",").map((x) => parseFloat(x));
  return [p[0], p[1], p[2]];
}

function alpha(v: string): number {
  const m = /rgba\(([^)]+)\)/.exec(v);
  return m ? parseFloat(m[1].split(",")[3]) : 1;
}

const SURFACES = ["--cmd-bg", "--cmd-surface", "--cmd-input-bg"];
const TEXTS = ["--cmd-fg", "--cmd-fg-dim", "--cmd-accent", "--cmd-placeholder", "--cmd-status-good", "--cmd-status-warn", "--cmd-status-bad"];
const TINTS: Array<[string, string]> = [
  ["--cmd-accent", "--cmd-accent-tint"],
  ["--cmd-status-good", "--cmd-good-tint"],
  ["--cmd-status-warn", "--cmd-warn-tint"],
  ["--cmd-status-bad", "--cmd-bad-tint"],
];

export function assertAA(name: string, t: Record<string, string>): void {
  for (const text of TEXTS) {
    for (const s of SURFACES) {
      const r = contrast(rgb(t[text]), rgb(t[s]));
      assert.ok(r >= 4.5, `${name}: ${text} on ${s} = ${r.toFixed(2)}`);
    }
  }
  const white: RGB = [255, 255, 255];
  for (const fill of ["--cmd-accent-solid", "--cmd-status-bad-solid"]) {
    const r = contrast(white, rgb(t[fill]));
    assert.ok(r >= 4.5, `${name}: white on ${fill} = ${r.toFixed(2)}`);
  }
  for (const [text, tint] of TINTS) {
    const chip = mix(rgb(t["--cmd-surface"]), rgb(t[tint]), alpha(t[tint]));
    const r = contrast(rgb(t[text]), chip);
    assert.ok(r >= 4.5, `${name}: ${text} on ${tint} = ${r.toFixed(2)}`);
  }
}

for (const [name] of BUILTIN_THEMES) {
  test(`${name}: every text, fill and chip pair is WCAG AA`, () => {
    const tokens = themeTokens(builtinPalette(name));
    assert.ok(tokens);
    assertAA(name, tokens);
  });
}

test("the page background is the served theme's, for every built-in", () => {
  for (const [name, , background, foreground] of BUILTIN_THEMES) {
    const tokens = themeTokens(builtinPalette(name));
    assert.equal(tokens?.["--cmd-bg"], background);
    assert.equal(tokens?.["--cmd-fg"], foreground);
  }
});

test("a low-contrast imported accent is pulled to AA instead of shipped unreadable", () => {
  const palette = { ...builtinPalette("Commandem Paper"), accent: "#ffe08a", status: { good: "#b7f5c5", warn: "#fff3a0", bad: "#ffc9c9" } };
  const tokens = themeTokens(palette);
  assert.ok(tokens);
  assertAA("pale-on-paper", tokens);
});

test("an unusable palette changes nothing", () => {
  assert.equal(themeTokens({ ...builtinPalette(DEFAULT_THEME_NAME), background: "nope", surfaces: {} }), null);
  assert.equal(themeTokens({ ...builtinPalette(DEFAULT_THEME_NAME), foreground: "" }), null);
});

test("pickTheme: the Mac app's active theme, else Midnight, else nothing", () => {
  const themes = BUILTIN_THEMES.map(([name]) => builtinPalette(name));
  const served = (active: string): ThemesResponse => ({ active, themes });
  assert.equal(pickTheme(served("commandem-paper"))?.name, "Commandem Paper");
  assert.equal(pickTheme(served(""))?.name, DEFAULT_THEME_NAME);
  assert.equal(pickTheme(served("a-theme-that-was-removed"))?.name, DEFAULT_THEME_NAME);
  assert.equal(pickTheme({ active: "", themes: [] }), null);
  assert.equal(pickTheme(null), null);
});

// The stylesheet's :root block is what paints before /api/themes answers
// (and on the sign-in screen, which has no token to ask with). It must be
// exactly Midnight as derived here, so first paint and the served theme
// cannot disagree, and no hand-picked surface can creep back in.
test("the stylesheet's first-paint tokens are exactly the derived Midnight theme", () => {
  const css = readFileSync("src/styles/index.css", "utf8");
  const start = css.indexOf(":root {");
  const block = css.slice(start, css.indexOf("}", start));
  const declared: Record<string, string> = {};
  for (const m of block.matchAll(/(--cmd-[\w-]+)\s*:\s*([^;]+);/g)) declared[m[1]] = m[2].trim();
  const tokens = themeTokens(builtinPalette(DEFAULT_THEME_NAME));
  assert.ok(tokens);
  for (const [name, value] of Object.entries(tokens)) {
    assert.equal(declared[name], value, `${name} in index.css`);
  }
  const extra = Object.keys(declared).filter((k) => !(k in tokens) && k !== "--cmd-radius");
  assert.deepEqual(extra, [], "a color token in index.css is not derived from the theme");
  assert.doesNotMatch(css, /prefers-color-scheme/, "appearance comes from the served theme, not a second hand-picked block");
  assertAA("index.css", declared);
});
