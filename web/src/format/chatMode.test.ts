import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { AccessModePicker } from "../components/AccessModePicker";
import { FullAccessConfirmSetting } from "../screens/SettingsScreen";
import { loadChatMode, loadConfirmFull, saveChatMode, saveConfirmFull } from "../state/chatModeStore";
import {
  accessCaption,
  chatTurnBody,
  effectiveMode,
  FULL_CONFIRM_MESSAGE,
  modeDescription,
  modeLabel,
  modesFor,
  resolveModeChange,
  unavailableReason,
} from "./chatMode";

// Mission m-92ecc379, Access mode picker (owner decisions relayed
// 2026-11-24). Trigger: client.ts carried an optional `mode` that no screen
// sent, so every web chat ran in Ask. These pin: the request carries the
// chosen mode; each agent is offered only what it supports, with the Mac's
// labels; and Full follows the opt-in confirmation setting (off by default).

function memoryStore(): Pick<Storage, "getItem" | "setItem"> {
  const data = new Map<string, string>();
  return { getItem: (k) => data.get(k) ?? null, setItem: (k, v) => void data.set(k, v) };
}

const turn = { project: "alpha", resume: "s1", message: "hi", idempotencyKey: "k1" };

test("the request carries the chosen mode; Ask stays the server default", () => {
  assert.equal(chatTurnBody({ ...turn, mode: "acceptEdits", agent: "claude" }).mode, "acceptEdits");
  assert.equal(chatTurnBody({ ...turn, mode: "bypassPermissions", agent: "codex" }).mode, "bypassPermissions");
  assert.equal(chatTurnBody({ ...turn, mode: "plan", agent: "claude" }).mode, "plan");
  const ask = chatTurnBody({ ...turn, mode: "default", agent: "claude" });
  assert.ok(!("mode" in ask));
  assert.deepEqual(ask, { project: "alpha", resume: "s1", message: "hi", idempotency_key: "k1" });
  assert.ok(!("mode" in chatTurnBody({ ...turn, mode: null, agent: "claude" })));
});

test("a mode the agent cannot honor is never sent: it falls back to Ask, not wider", () => {
  assert.ok(!("mode" in chatTurnBody({ ...turn, mode: "plan", agent: "gemini" })));
  assert.ok(!("mode" in chatTurnBody({ ...turn, mode: "plan", agent: "copilot" })));
  assert.ok(!("mode" in chatTurnBody({ ...turn, mode: "acceptEdits", agent: "grok" })));
  assert.ok(!("mode" in chatTurnBody({ ...turn, mode: "anything-else", agent: "claude" })));
  assert.ok(!("mode" in chatTurnBody({ ...turn, mode: "auto", agent: "gemini" })));
  assert.equal(effectiveMode("dontAsk", "claude"), "default");
});

test("each agent is offered exactly its modes, with the Mac's labels", () => {
  assert.deepEqual(modesFor("claude").map((m) => modeLabel(m, "claude")), ["Plan", "Ask", "Accept edits", "Auto", "Custom auto"]);
  assert.deepEqual(modesFor("codex"), ["plan", "default", "acceptEdits", "auto", "bypassPermissions"]);
  assert.deepEqual(modesFor("gemini"), ["plan", "default", "acceptEdits", "bypassPermissions"]);
  assert.deepEqual(modesFor("grok"), ["default", "bypassPermissions"]);
  assert.deepEqual(modesFor("antigravity").map((m) => modeLabel(m, "antigravity")), ["Default", "Accept edits", "Plan", "Custom auto"]);
  assert.match(unavailableReason("plan", "gemini") ?? "", /Plan is unavailable for Gemini/);
  assert.match(unavailableReason("plan", "copilot") ?? "", /Plan is unavailable for Copilot/);
  assert.equal(unavailableReason("plan", "claude"), null);
  assert.equal(unavailableReason("default", "gemini"), null);
});

test("Gemini's rule-skipping warning shows for every mode it can run, and for no other agent", () => {
  for (const mode of ["default", "acceptEdits", "bypassPermissions"]) {
    assert.match(accessCaption("gemini", mode) ?? "", /Ask and Deny rules/);
    assert.equal(accessCaption("claude", mode), null);
  }
  const html = renderToStaticMarkup(
    React.createElement(AccessModePicker, { agent: "gemini", mode: "default", onChange: () => {} }),
  );
  assert.match(html, /Gemini can skip your Ask and Deny rules/);
  assert.match(html, /<option value="plan" disabled="">Plan<\/option>/);
  assert.match(html, /Plan is unavailable for Gemini/);
  const claude = renderToStaticMarkup(
    React.createElement(AccessModePicker, { agent: "claude", mode: "default", onChange: () => {} }),
  );
  assert.doesNotMatch(claude, /disabled=""/);
  assert.doesNotMatch(claude, /skip your/);
  assert.equal((claude.match(/<option /g) ?? []).length, 5);
});

test("the confirmation setting is off by default, and only an explicit choice turns it on", () => {
  const store = memoryStore();
  assert.equal(loadConfirmFull(store), false);
  assert.equal(loadConfirmFull(null), false);
  saveConfirmFull(true, store);
  assert.equal(loadConfirmFull(store), true);
  saveConfirmFull(false, store);
  assert.equal(loadConfirmFull(store), false);
  store.setItem("commandem_confirm_full_access_v1", "true"); // not the stored form: stays off
  assert.equal(loadConfirmFull(store), false);
  const html = renderToStaticMarkup(React.createElement(FullAccessConfirmSetting));
  assert.match(html, /Confirm before switching to Custom auto/);
  assert.doesNotMatch(html, /checked=""/);
});

test("setting off: switching to Full needs no dialog", () => {
  let asked = 0;
  const next = resolveModeChange("default", "bypassPermissions", "claude", {
    confirmFull: false,
    confirm: () => (asked++, false),
  });
  assert.equal(next, "bypassPermissions");
  assert.equal(asked, 0);
});

test("setting on: Full is not set without a fresh confirmation that names the consequence", () => {
  const seen: string[] = [];
  const declined = resolveModeChange("default", "bypassPermissions", "claude", {
    confirmFull: true,
    confirm: (m) => (seen.push(m), false),
  });
  assert.equal(declined, "default", "a declined confirmation must leave the mode unchanged");
  assert.deepEqual(seen, [FULL_CONFIRM_MESSAGE]);
  assert.match(FULL_CONFIRM_MESSAGE, /Agents on your Mac will run commands and change files without asking/);
  const accepted = resolveModeChange("acceptEdits", "bypassPermissions", "claude", { confirmFull: true, confirm: () => true });
  assert.equal(accepted, "bypassPermissions");

  // Only Full asks; narrowing or staying never does.
  let asked = 0;
  const opts = { confirmFull: true, confirm: () => (asked++, false) };
  assert.equal(resolveModeChange("default", "acceptEdits", "claude", opts), "acceptEdits");
  assert.equal(resolveModeChange("bypassPermissions", "plan", "claude", opts), "plan");
  assert.equal(resolveModeChange("bypassPermissions", "bypassPermissions", "claude", opts), "bypassPermissions");
  assert.equal(asked, 0);
});

test("an unavailable choice changes nothing, whatever the setting", () => {
  const opts = { confirmFull: false, confirm: () => true };
  assert.equal(resolveModeChange("default", "plan", "gemini", opts), "default");
  assert.equal(resolveModeChange("default", "acceptEdits", "grok", opts), "default");
  assert.equal(resolveModeChange("default", "nonsense", "claude", opts), "default");
});

test("the mode is remembered per chat, not per project or globally", () => {
  const store = memoryStore();
  assert.equal(loadChatMode("alpha", "s1", store), null);
  saveChatMode("alpha", "s1", "bypassPermissions", store);
  saveChatMode("alpha", "s2", "plan", store);
  assert.equal(loadChatMode("alpha", "s1", store), "bypassPermissions");
  assert.equal(loadChatMode("alpha", "s2", store), "plan");
  assert.equal(loadChatMode("beta", "s1", store), null);
  assert.equal(loadChatMode("alpha", "new", store), null);
});

// Owner priority 2026-11-24: Auto, exactly where the Mac offers it
// (ChatModePrefs.modes(for:): the default set, so Claude and Codex; not
// Gemini, local, Grok, Muse or Antigravity), in the Mac's position, with its
// label and description, sent as the mode, and never behind the Full prompt.
test("Auto: offered for Claude and Codex between Accept edits and Full, and sent as the mode", () => {
  for (const agent of ["claude", "codex"]) {
    const modes = modesFor(agent);
    assert.equal(modes.indexOf("auto"), modes.indexOf("acceptEdits") + 1);
    assert.equal(modes.indexOf("auto"), modes.indexOf("bypassPermissions") - 1);
    assert.equal(modeLabel("auto", agent), "Auto");
    assert.equal(chatTurnBody({ ...turn, mode: "auto", agent }).mode, "auto");
  }
  assert.equal(modeDescription("auto", "claude"), "Claude approves safe actions itself");
  assert.equal(modeDescription("auto", "codex"), "Codex approves safe actions itself");
  for (const agent of ["gemini", "local", "grok", "muse", "antigravity"]) {
    assert.ok(!modesFor(agent).includes("auto"), `${agent} must not be offered Auto`);
    assert.equal(resolveModeChange("default", "auto", agent, { confirmFull: false, confirm: () => true }), "default");
  }
  const html = renderToStaticMarkup(React.createElement(AccessModePicker, { agent: "codex", mode: "auto", onChange: () => {} }));
  assert.match(html, /<option value="auto" selected="">Auto<\/option>/);
  assert.match(html, /Codex approves safe actions itself/);
});

test("Auto never triggers the Full confirmation, even with the setting on", () => {
  let asked = 0;
  const opts = { confirmFull: true, confirm: () => (asked++, false) };
  assert.equal(resolveModeChange("default", "auto", "claude", opts), "auto");
  assert.equal(asked, 0);
  assert.equal(resolveModeChange("auto", "bypassPermissions", "claude", opts), "auto");
  assert.equal(asked, 1);
});
