import assert from "node:assert/strict";
import { test } from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import type { ProjectRow } from "../api/types";
import { ProjectCard } from "./ProjectCard";

const project = { name: "alpha", working_dir: "/x", bucket: "attention", summary: "", tags: "" } as ProjectRow;
const noop = () => {};

// Trigger: design review. Mute/Snooze/Open were always live, so a read-only
// device tapped them and only then met a 403 (InboxRow already gates).
test("ProjectCard: the primary action is Chat and it works on a read-only device", () => {
  const html = renderToStaticMarkup(
    <ProjectCard project={project} onOpenDetail={noop} onDispatch={noop} onChat={noop} gate="read_only" />,
  );
  assert.match(html, /aria-label="Chat"/);
  assert.doesNotMatch(html, /aria-label="Chat"[^>]*disabled/);
});

test("ProjectCard: Mute, Snooze and Open live in an overflow and are disabled with a visible reason when read-only", () => {
  const html = renderToStaticMarkup(
    <ProjectCard project={project} onOpenDetail={noop} onDispatch={noop} onChat={noop} gate="read_only" />,
  );
  assert.match(html, /<details[^>]*class="card-overflow"/);
  for (const label of ["Mute", "Snooze", "Open on Mac"]) {
    assert.match(html, new RegExp(`<button[^>]*disabled=""[^>]*aria-label="${label}"`), label);
  }
  assert.match(html, /read-only/i);
});

test("ProjectCard: with dispatch allowed the overflow actions are enabled", () => {
  const html = renderToStaticMarkup(
    <ProjectCard project={project} onOpenDetail={noop} onDispatch={noop} onChat={noop} gate="ok" />,
  );
  assert.doesNotMatch(html, /disabled=""/);
});

// Real ProjectCard seam: arbitrary project titles are data, never brand marks.
test("ProjectCard: Commandem and Pathem project titles remain plain exact names", () => {
  for (const name of ["Commandem", "Pathem"]) {
    const html = renderToStaticMarkup(<ProjectCard project={{ ...project, name }}
      onOpenDetail={noop} onDispatch={noop} onChat={noop} gate="read_only" />);
    const cardName = html.match(/<button\b[^>]*class="card-name-btn"[^>]*>([\s\S]*?)<\/button>/)?.[1];
    assert.equal(cardName, name, "PROJECT_TITLE_IS_DATA: retain the actual project name without branded markup");
    assert.match(html, new RegExp(`aria-label="Open ${name} details"`));
    assert.doesNotMatch(cardName ?? "", /brand-wordmark|wordmark-suffix/);
  }
});
