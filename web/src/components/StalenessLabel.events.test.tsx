import assert from "node:assert/strict";
import { test } from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import { eventsHealthSignal } from "../state/events";
import { StalenessLabel } from "./StalenessLabel";

const at = new Date().toISOString();

test("a degraded stream says so beside the as-of text; a healthy or absent one says nothing", () => {
  for (const quiet of ["off", "live"] as const) {
    eventsHealthSignal.set(quiet);
    assert.doesNotMatch(renderToStaticMarkup(<StalenessLabel generatedAt={at} />), /Updating every/);
  }
  eventsHealthSignal.set("degraded");
  const html = renderToStaticMarkup(<StalenessLabel generatedAt={at} />);
  assert.match(html, /Updating every 8s/);
  assert.match(html, /Updated/);
  eventsHealthSignal.set("off");
});
