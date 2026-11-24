// Test data: the eight built-in palettes, as internal/theme/builtins.go
// defines them (name, appearance, background, foreground, accent). A Go test
// (TestWebThemeFixturesMatchBuiltins) fails if this list drifts from Go.
// Status hues and the surface ladder are derived the way builtins.go does.
import type { ThemePalette } from "../api/types";
import { mix, parseHex, toHex, type RGB } from "./theme";

export const BUILTIN_THEMES: Array<[string, "dark" | "light", string, string, string]> = [
  ["Commandem Midnight", "dark", "#0b1020", "#dbe7ff", "#7c9cff"],
  ["Commandem Carbon", "dark", "#15171a", "#e8eaed", "#8ab4f8"],
  ["Commandem Aurora", "dark", "#10221c", "#d7f5e8", "#4dd5a7"],
  ["Commandem Ember", "dark", "#211512", "#f3dfd3", "#ff8a5b"],
  ["Commandem Dusk", "dark", "#211a2d", "#ece1ff", "#c792ea"],
  ["Commandem Paper", "light", "#f7f5ef", "#272822", "#356ae6"],
  ["Commandem Glacier", "light", "#edf6fb", "#163449", "#007c9e"],
  ["Commandem Sandstone", "light", "#fbf3e4", "#3d3025", "#b55d2a"],
];

export function builtinPalette(name: string): ThemePalette {
  const row = BUILTIN_THEMES.find((t) => t[0] === name);
  if (!row) throw new Error(`no built-in theme ${name}`);
  const [, appearance, background, foreground, accent] = row;
  const bg = parseHex(background) as RGB;
  const fg = parseHex(foreground) as RGB;
  const dark = appearance === "dark";
  return {
    id: name.toLowerCase().replace(/\s+/g, "-"),
    name,
    appearance,
    background,
    foreground,
    accent,
    status: dark
      ? { good: "#63d48a", warn: "#e7c75f", bad: "#ff6b6b", info: "#5ed3d3" }
      : { good: "#137333", warn: "#7a5d00", bad: "#b3261e", info: "#00796b" },
    surfaces: {
      base: background,
      surface: toHex(mix(bg, fg, 0.06)),
      elevated: toHex(mix(bg, fg, 0.12)),
      sidebar: toHex(mix(bg, fg, 0.03)),
      inset: toHex(mix(bg, [0, 0, 0], 0.06)),
    },
    source: "commandem:builtin",
  };
}
