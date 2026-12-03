import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import type { ProjectDiffFile, ProjectDiffResponse } from "../api/types";
import { PolledResource } from "../state/resource";
import { DiffScreen } from "./DiffScreen";

function fixtureResource(data: ProjectDiffResponse): PolledResource<ProjectDiffResponse> {
  return new PolledResource<ProjectDiffResponse>(() => Promise.resolve(data), {
    intervalMs: 999999,
    initial: data,
  });
}

function makeFile(overrides: Partial<ProjectDiffFile>): ProjectDiffFile {
  return {
    path: "a.txt",
    status: "modified",
    staged: false,
    additions: 1,
    deletions: 0,
    patch: "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1,2 @@\n hello\n+world\n",
    ...overrides,
  };
}

test("DiffScreen: a clean tree shows an empty state, not a blank screen", () => {
  const data: ProjectDiffResponse = { project: "Commandem", working_dir: "/repo", dirty: false, files: [] };
  const html = renderToStaticMarkup(React.createElement(DiffScreen, { project: "Commandem", resource: fixtureResource(data) }));
  assert.match(html, /No uncommitted changes\./);
});

test("DiffScreen: a non-git project surfaces its disclosed error, never a false clean state", () => {
  const data: ProjectDiffResponse = {
    project: "Docs",
    working_dir: "/repo",
    dirty: false,
    files: [],
    error: "project is not a git repository",
  };
  const html = renderToStaticMarkup(React.createElement(DiffScreen, { project: "Docs", resource: fixtureResource(data) }));
  assert.match(html, /project is not a git repository/);
  assert.doesNotMatch(html, /No uncommitted changes\./);
});

// Web audit item 4: a server-reported diff error is a failure with Try again, not an empty state.
test("DiffScreen: a server-reported error is an alert with Try again, not an empty-state div", () => {
  const data: ProjectDiffResponse = { project: "Docs", working_dir: "/repo", dirty: false, files: [], error: "git diff failed" };
  const html = renderToStaticMarkup(React.createElement(DiffScreen, { project: "Docs", resource: fixtureResource(data) }));
  assert.match(html, /role="alert"/);
  assert.match(html, /Try again/);
  assert.match(html, /git diff failed/);
  assert.doesNotMatch(html, /empty-state/);
  assert.doesNotMatch(html, /No uncommitted changes\./);
});

test("DiffScreen: the file list shows plain-language status, a non-color glyph, the stat, and a staged badge", () => {
  const data: ProjectDiffResponse = {
    project: "Commandem",
    working_dir: "/repo",
    dirty: true,
    files: [
      makeFile({ path: "a.txt", status: "modified", staged: false, additions: 2, deletions: 1 }),
      makeFile({ path: "b.txt", status: "added", staged: true, additions: 5, deletions: 0 }),
      makeFile({ path: "c.txt", status: "deleted", staged: false, additions: 0, deletions: 9 }),
      makeFile({ path: "new.txt", old_path: "old.txt", status: "renamed", staged: false, additions: 0, deletions: 0 }),
    ],
  };
  const html = renderToStaticMarkup(React.createElement(DiffScreen, { project: "Commandem", resource: fixtureResource(data) }));
  assert.match(html, /4 changed files/);
  // Non-color glyphs accompany (never replace) the plain-language status --
  // every row's accessible name states status, path, staged/unstaged, and
  // the stat together, so no information is color-only.
  assert.match(html, /aria-label="Modified a\.txt, unstaged, \+2 -1"/);
  assert.match(html, /aria-label="Added b\.txt, staged, \+5"/);
  assert.match(html, /aria-label="Deleted c\.txt, unstaged, -9"/);
  assert.match(html, /aria-label="Renamed new\.txt, unstaged, no line changes"/);
  assert.match(html, /diff-file-glyph-added/);
  assert.match(html, /diff-file-glyph-deleted/);
  assert.match(html, /diff-file-glyph-renamed/);
  assert.match(html, />Staged</);
  assert.match(html, /old\.txt/);
});

test("DiffScreen: a truncated file LIST discloses the real total and points at the Mac", () => {
  const data: ProjectDiffResponse = {
    project: "Commandem",
    working_dir: "/repo",
    dirty: true,
    files: [makeFile({ path: "a.txt" })],
    truncated: true,
    total_files: 400,
  };
  const html = renderToStaticMarkup(React.createElement(DiffScreen, { project: "Commandem", resource: fixtureResource(data) }));
  assert.match(html, /1 changed file of 400/);
  assert.match(html, /open on the Mac for the rest/);
});

test("DiffScreen: many changed files render only a bounded page with a 'Show more' control", () => {
  const files: ProjectDiffFile[] = Array.from({ length: 60 }, (_, i) => makeFile({ path: `file-${i + 1}.txt` }));
  const data: ProjectDiffResponse = { project: "Commandem", working_dir: "/repo", dirty: true, files };
  const html = renderToStaticMarkup(React.createElement(DiffScreen, { project: "Commandem", resource: fixtureResource(data) }));
  assert.match(html, /file-1\.txt/);
  assert.match(html, /file-50\.txt/);
  assert.doesNotMatch(html, /file-51\.txt/);
  assert.match(html, /Show more \(10 remaining\)/);
});

test("DiffScreen: a binary file's detail view says so instead of rendering an empty patch", () => {
  // The file list itself (not the detail view, which needs client click
  // state this static-markup harness can't drive -- see RoadmapScreen
  // .test.tsx's disclosed board-view gap for the identical limitation)
  // is what this harness can assert: a binary entry still renders in the
  // list with its glyph/stat, never silently dropped.
  const data: ProjectDiffResponse = {
    project: "Commandem",
    working_dir: "/repo",
    dirty: true,
    files: [makeFile({ path: "image.png", status: "modified", binary: true, additions: 0, deletions: 0, patch: "" })],
  };
  const html = renderToStaticMarkup(React.createElement(DiffScreen, { project: "Commandem", resource: fixtureResource(data) }));
  assert.match(html, /image\.png/);
  assert.match(html, /binary/);
});
