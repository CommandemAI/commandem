import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

// Trigger: design review measured white-on-primary 3.48:1, the inbox kind
// badge 3.72:1 and placeholders 3.98:1 (all below WCAG AA 4.5:1). This reads
// the real stylesheet (cwd is web/ under `npm test`) and fails if any
// documented text/background pair in either theme drops under AA again.

const css = readFileSync("src/styles/index.css", "utf8");
const tokens = readFileSync("../contract/gen/tokens.css", "utf8");

function declarations(block: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const m of block.matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)) out[m[1]] = m[2].trim();
  return out;
}

const tokenVars = declarations(tokens);
const darkBlock = css.slice(css.indexOf(":root {"), css.indexOf("@media (prefers-color-scheme: light)"));
const lightBlock = css.slice(css.indexOf("@media (prefers-color-scheme: light)"), css.indexOf("input::placeholder"));
const dark = { ...tokenVars, ...declarations(darkBlock) };
const light = { ...dark, ...declarations(lightBlock) };

type RGBA = [number, number, number, number];

function resolve(vars: Record<string, string>, name: string): RGBA {
  let v = vars[name];
  assert.ok(v, `missing ${name}`);
  for (let i = 0; i < 5 && v.startsWith("var("); i++) v = vars[v.slice(4, -1).trim()];
  if (v.startsWith("#")) {
    const h = v.slice(1);
    return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16)).concat(1) as RGBA;
  }
  const m = v.match(/rgba?\(([^)]+)\)/);
  assert.ok(m, `cannot parse ${name}: ${v}`);
  const p = m[1].split(",").map((x) => parseFloat(x));
  return [p[0], p[1], p[2], p[3] ?? 1];
}

function over(fg: RGBA, bg: RGBA): RGBA {
  const a = fg[3];
  return [0, 1, 2].map((i) => fg[i] * a + bg[i] * (1 - a)).concat(1) as RGBA;
}

function lum([r, g, b]: RGBA): number {
  const f = (c: number) => ((c /= 255) <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
}

function ratio(a: RGBA, b: RGBA): number {
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const SURFACES = ["--cmd-bg", "--cmd-surface", "--cmd-input-bg"];
const TEXTS = ["--cmd-fg", "--cmd-fg-dim", "--cmd-accent", "--cmd-placeholder"];
const STATUS = ["--cmd-status-good", "--cmd-status-warn", "--cmd-status-bad"];

for (const [theme, vars] of [["dark", dark], ["light", light]] as const) {
  test(`${theme}: body, dim, accent and placeholder text are AA on every surface`, () => {
    for (const t of TEXTS) {
      for (const s of SURFACES) {
        const r = ratio(resolve(vars, t), resolve(vars, s));
        assert.ok(r >= 4.5, `${theme} ${t} on ${s} = ${r.toFixed(2)}`);
      }
    }
  });

  test(`${theme}: white on the primary fill and on the badge fill is AA`, () => {
    const white: RGBA = [255, 255, 255, 1];
    for (const fill of ["--cmd-accent-solid", "--cmd-status-bad-solid"]) {
      const r = ratio(white, resolve(vars, fill));
      assert.ok(r >= 4.5, `${theme} white on ${fill} = ${r.toFixed(2)}`);
    }
  });

  test(`${theme}: status and accent text stays AA on the tinted chips and on the card surface`, () => {
    const tints: Array<[string, string]> = [
      ["--cmd-accent", "--cmd-accent-tint"],
      ["--cmd-status-good", "--cmd-good-tint"],
      ["--cmd-status-warn", "--cmd-warn-tint"],
      ["--cmd-status-bad", "--cmd-bad-tint"],
    ];
    for (const [text, tint] of tints) {
      const chip = over(resolve(vars, tint), resolve(vars, "--cmd-surface"));
      const r = ratio(resolve(vars, text), chip);
      assert.ok(r >= 4.5, `${theme} ${text} on ${tint} = ${r.toFixed(2)}`);
    }
    for (const s of STATUS) {
      const r = ratio(resolve(vars, s), resolve(vars, "--cmd-surface"));
      assert.ok(r >= 4.5, `${theme} ${s} on surface = ${r.toFixed(2)}`);
    }
  });
}
