import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { test } from "node:test";
import type { ChatMessageDetail } from "../api/types";
import { groupChatActivity } from "./chatActivity";
import { ChatMessageBubble } from "../components/ChatMessageBubble";
import { Markdown } from "../components/Markdown";

type FixtureDetail = ChatMessageDetail & { id: string; stepCount?: number };
type FixtureCase = {
  id: string;
  messages: { id: string; role: string; text: string; earlierSteps?: number; details?: FixtureDetail[] }[];
  expected: {
    tool_groups: { head: string; members: string[]; steps: number }[];
    thinking_groups: { head: string; members: string[]; expandable: boolean; steps?: number }[];
    detail_texts: Record<string, string>;
    visible_text_ids: string[];
  };
};
const fixture = JSON.parse(readFileSync(new URL("../../../contract/fixtures/transcript_presentation/v1.json", import.meta.url), "utf8")) as { cases: FixtureCase[] };

test("groupChatActivity: counted reasoning sums logical steps without consuming tool records", () => {
  const details: (ChatMessageDetail & { stepCount?: number })[] = [
    { kind: "thinking", title: "Thinking", text: "", failed: false, stepCount: 121 },
    { kind: "tool", title: "Synthetic retained tool", text: "input", output: "output", failed: false },
    { kind: "thinking", title: "Thinking", text: "", failed: false, stepCount: 3 },
  ];
  const original = JSON.stringify(details);
  const groups = groupChatActivity(details);
  assert.equal(JSON.stringify(details), original);
  assert.deepEqual(groups.map(({ kind, sourceIndexes, steps, expandable, allEmpty }) =>
    ({ kind, sourceIndexes, steps, expandable, allEmpty })), [
    { kind: "reasoning", sourceIndexes: [0, 2], steps: 124, expandable: false, allEmpty: true },
    { kind: "detail", sourceIndexes: [1], steps: 1, expandable: true, allEmpty: false },
  ]);
  assert.equal(groups[1].details[0], details[1]);
});

test("groupChatActivity: missing count metadata retains one step per reasoning record", () => {
  const groups = groupChatActivity([
    { kind: "thinking", title: "Thinking", text: "Synthetic reason", failed: false },
    { kind: "thinking", title: "Thinking", text: "", failed: false },
  ]);
  assert.equal(groups.length, 1);
  assert.equal(groups[0].steps, 2);
  assert.equal(groups[0].expandable, true);
  assert.equal(groups[0].allEmpty, false);
});

test("groupChatActivity: explicit zero count retains the legacy single reasoning step", () => {
  const groups = groupChatActivity([
    { kind: "thinking", title: "Thinking", text: "Synthetic reason", failed: false },
    { kind: "thinking", title: "Thinking", text: "", failed: false, stepCount: 0 },
  ]);
  assert.equal(groups[0].steps, 2);
  assert.equal(groups[0].expandable, true);
});

for (const entry of fixture.cases) {
  test(`groupChatActivity: shared corpus ${entry.id}`, () => {
    const toolGroups: FixtureCase["expected"]["tool_groups"] = [];
    const thinkingGroups: FixtureCase["expected"]["thinking_groups"] = [];
    const projectedDetailTexts = new Map<string, string>();
    const renderedTextIDs: string[] = [];
    for (const message of entry.messages) {
      const details = message.details ?? [];
      const original = JSON.stringify(details);
      const groups = groupChatActivity(details);
      assert.equal(JSON.stringify(details), original, "projection mutated source records");
      const seen = groups.flatMap((group) => group.sourceIndexes).sort((a, b) => a - b);
      assert.deepEqual(seen, details.map((_, index) => index), "a source detail vanished or duplicated");
      for (const group of groups) {
        const members = group.sourceIndexes.map((i) => details[i].id);
        assert.equal(group.details.length, members.length, "projected member/text cardinality differs");
        group.details.forEach((detail, index) => {
          const id = members[index];
          assert.ok(!projectedDetailTexts.has(id), "a projected detail identity appeared twice");
          projectedDetailTexts.set(id, detail.text);
        });
        if (group.kind === "tools") toolGroups.push({ head: members[0], members, steps: group.steps });
        if (group.kind === "reasoning" && (group.expandable || group.allEmpty)) {
          thinkingGroups.push({ head: members[0], members, expandable: group.expandable, steps: group.steps });
        }
      }
      for (const detail of details) assert.equal(detail.text, entry.expected.detail_texts[detail.id]);
      if (message.text.length > 0) {
        const rendered = renderToStaticMarkup(React.createElement(ChatMessageBubble, { message }));
        const mainBeforeActivity = rendered.split('<div class="chat-details">', 1)[0];
        const expectedMain = renderToStaticMarkup(React.createElement(Markdown, { text: message.text }));
        assert.ok(expectedMain.length > 0 && mainBeforeActivity.includes(expectedMain),
          "narration or answer disappeared from the main surface outside activity disclosures");
        if ((message.earlierSteps ?? 0) > 0) {
          assert.ok(mainBeforeActivity.includes(`${message.earlierSteps} earlier steps not shown`),
            "omitted activity must remain disclosed outside the activity fold");
        }
        renderedTextIDs.push(message.id);
      }
    }
    assert.deepEqual(toolGroups, entry.expected.tool_groups);
    assert.deepEqual(thinkingGroups, entry.expected.thinking_groups.map((group) =>
      ({ ...group, steps: group.steps ?? group.members.length })));
    assert.deepEqual(Object.fromEntries(projectedDetailTexts), entry.expected.detail_texts,
      "normalized detail text must survive the actual grouping projection");
    assert.deepEqual(renderedTextIDs, entry.expected.visible_text_ids,
      "all declared narration, user and answer messages must remain visibly rendered in source order");
  });
}

test("groupChatActivity: unknown details break runs and output-only records add no calls", () => {
  const detail = (kind: string, title: string, text: string, output = ""): ChatMessageDetail =>
    ({ kind, title, text, output, failed: false });
  const separated = groupChatActivity([detail("tool", "Read", "a"), detail("future-kind", "Visible", "b"), detail("tool", "Read", "c")]);
  assert.equal(separated.length, 3);
  assert.ok(separated.every((g) => g.kind === "detail"));
  const paired = groupChatActivity([detail("tool", "Read", "a"), detail("tool", "", "", "result a"), detail("tool", "Read", "b")]);
  assert.equal(paired.length, 1);
  assert.equal(paired[0].steps, 2);
  assert.equal(paired[0].details.length, 3);
});
