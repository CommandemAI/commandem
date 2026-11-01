import type { ChatMessageDetail } from "../api/types";

/** Client-only projection. Source indexes keep distinct equal-text records
 * distinct; tool results never count as extra calls. Unknown detail kinds
 * are boundaries, so forward-compatible records are never hidden in a fold. */
export type ChatActivityGroup = {
  kind: "tools" | "reasoning" | "detail";
  sourceIndexes: number[];
  details: ChatMessageDetail[];
  steps: number;
  expandable: boolean;
  allEmpty: boolean;
};

function toolStep(detail: ChatMessageDetail): boolean {
  // REST history normally attaches output to its call. Retain an orphan
  // output if encountered, without counting it as another invocation.
  return !(detail.output && !detail.title && !detail.text && !detail.filePath);
}

export function groupChatActivity(details: readonly ChatMessageDetail[]): ChatActivityGroup[] {
  const groups: ChatActivityGroup[] = [];
  let start = 0;
  while (start < details.length) {
    if (details[start].kind !== "thinking" && details[start].kind !== "tool") {
      groups.push({ kind: "detail", sourceIndexes: [start], details: [details[start]],
        steps: 1, expandable: true, allEmpty: false });
      start += 1;
      continue;
    }
    let end = start;
    while (end < details.length && (details[end].kind === "thinking" || details[end].kind === "tool")) end += 1;
    const tools: number[] = [];
    const reasoning: number[] = [];
    for (let i = start; i < end; i += 1) {
      (details[i].kind === "tool" ? tools : reasoning).push(i);
    }
    const toolSteps = tools.filter((i) => toolStep(details[i])).length;
    // Empty reasoning records can summarize many source steps without
    // displacing retained tool content from the history detail window.
    const reasoningSteps = reasoning.reduce((sum, i) => sum + (Math.max(1, details[i].stepCount ?? 1)), 0);
    const allEmpty = reasoning.every((i) => !details[i].text.trim());
    let emittedTools = false;
    let emittedReasoning = false;
    for (let i = start; i < end; i += 1) {
      if (details[i].kind === "tool" && toolSteps >= 2) {
        if (!emittedTools) groups.push({ kind: "tools", sourceIndexes: tools,
          details: tools.map((index) => details[index]), steps: toolSteps, expandable: true, allEmpty: false });
        emittedTools = true;
      } else if (details[i].kind === "thinking") {
        if (!emittedReasoning) groups.push({ kind: "reasoning", sourceIndexes: reasoning,
          details: reasoning.map((index) => details[index]), steps: reasoningSteps,
          expandable: !allEmpty && reasoningSteps >= 2, allEmpty });
        emittedReasoning = true;
      } else {
        groups.push({ kind: "detail", sourceIndexes: [i], details: [details[i]],
          steps: toolStep(details[i]) ? 1 : 0, expandable: true, allEmpty: false });
      }
    }
    start = end;
  }
  return groups;
}
