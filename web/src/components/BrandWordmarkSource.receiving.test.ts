import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import path from "node:path";
// Run through the ordinary web/gen test build; source ownership is the repository cwd.
function source(relative: string): string {
  const root = process.cwd().endsWith(path.sep + "web") ? process.cwd() : path.join(process.cwd(), "web");
  return readFileSync(path.join(root, "src", relative), "utf8");
}
test("actual web brand header and both Pair branches use one inherited platform leaf", () => {
  const app = source("App.tsx");
  const header = app.slice(app.indexOf('className="brand"'), app.indexOf("</button>", app.indexOf('className="brand"')));
  assert.match(header, /<BrandWordmark\s*\/>/); assert.match(header, /aria-label="Commandem home"/);
  assert.equal((source("screens/PairScreen.tsx").match(/<h1><BrandWordmark\s*\/><\/h1>/g) ?? []).length, 2);
  assert.match(source("screens/AuthScreen.tsx"), /<h1><BrandWordmark\s*\/><\/h1>/);
});
