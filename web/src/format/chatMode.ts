// The Access mode a web chat turn runs in. Trigger (owner decision relayed
// 2026-11-24): the client API carried an optional `mode` that no screen
// sent, so every web chat ran in Ask. The picker offers exactly what the
// selected agent supports, with the Mac app's labels and gating
// (ChatModePrefs in menubar/.../ChatPrefs.swift and
// ProviderPermissionDisclosure.swift). Values are the wire vocabulary
// (contract/vocab.json chat_modes); labels are display only.

export type ChatMode = "plan" | "default" | "acceptEdits" | "auto" | "bypassPermissions";

export const FULL_MODE: ChatMode = "bypassPermissions";
export const DEFAULT_MODE: ChatMode = "default";

/** The curated set, in escalating order (ChatModePrefs.all): Plan, Ask,
 * Accept edits, Auto, Full. */
export const CHAT_MODES: ChatMode[] = ["plan", "default", "acceptEdits", "auto", "bypassPermissions"];

/** The modes an agent supports, in the order its menu shows them
 * (ChatModePrefs.modes(for:)). Plan stays listed for Gemini and Copilot but
 * is unavailable there: see unavailableReason. */
export function modesFor(agent: string): ChatMode[] {
  switch (agent) {
    case "antigravity":
      return ["default", "acceptEdits", "plan", "bypassPermissions"];
    case "gemini":
    case "local":
      // No Auto here: the Mac offers it only where the default set applies
      // (Claude, Codex and the other agents without a case of their own).
      return ["plan", "default", "acceptEdits", "bypassPermissions"];
    case "grok":
    case "muse":
      return ["default", "bypassPermissions"];
    default:
      return CHAT_MODES;
  }
}

/** Why a listed mode cannot be chosen for this agent, or null. */
export function unavailableReason(mode: string, agent: string): string | null {
  if (mode !== "plan") return null;
  if (agent === "gemini") {
    return "Plan is unavailable for Gemini because its CLI did not reliably prevent writes and commands. Choose an agent that supports Plan.";
  }
  if (agent === "copilot") {
    return "Plan is unavailable for Copilot. Choose an agent that supports Plan.";
  }
  return null;
}

export function isSelectable(mode: string, agent: string): mode is ChatMode {
  return (modesFor(agent) as string[]).includes(mode) && unavailableReason(mode, agent) === null;
}

/** The mode a turn actually runs in: a stored mode this agent does not
 * support (or cannot honor) falls back to Ask, never to something wider. */
export function effectiveMode(mode: string | null | undefined, agent: string): ChatMode {
  return mode && isSelectable(mode, agent) ? mode : DEFAULT_MODE;
}

export function modeLabel(mode: string, agent: string): string {
  switch (mode) {
    case "plan":
      return "Plan";
    case "acceptEdits":
      return "Accept edits";
    case "auto":
      return "Auto";
    case "bypassPermissions":
      return "Full";
    default:
      return agent === "antigravity" ? "Default" : "Ask";
  }
}

const AGENT_NAMES: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  antigravity: "Antigravity",
  gemini: "Gemini (API key, legacy)",
  copilot: "Copilot",
};

/** The one-line description after the name (ChatModePrefs.description). */
export function modeDescription(mode: string, agent: string): string {
  switch (mode) {
    case "plan":
      return "read-only; plans, never edits or runs";
    case "default":
      return "prompts before every tool";
    case "acceptEdits":
      return "applies edits; asks before running";
    case "auto":
      return `${AGENT_NAMES[agent] ?? agent} approves safe actions itself`;
    case "bypassPermissions":
      return "reversible auto-approves; outward actions prompt";
    default:
      return "";
  }
}

/** Gemini's disclosure (ProviderPermissionDisclosure.geminiAccessCaption):
 * it can act outside the owner's Ask and Deny rules in every mode it runs. */
export function accessCaption(agent: string, mode: string): string | null {
  if (agent !== "gemini") return null;
  switch (mode) {
    case "default":
      return "Gemini can skip your Ask and Deny rules for commands or edits it trusts or runs through helper agents.";
    case "acceptEdits":
      return "Gemini can skip your Ask and Deny rules for commands it trusts, edits it accepts, or actions run by helper agents.";
    case "bypassPermissions":
      return "In Full, Gemini can run commands and change files without checking your Ask and Deny rules.";
    default:
      return null;
  }
}

/** What the confirmation says before Full, when the owner asked for one. */
export const FULL_CONFIRM_MESSAGE =
  "Switch this chat to Full access? Agents on your Mac will run commands and change files without asking.";

/** Decides a picker change. Full is the only choice that can need a fresh
 * confirmation, and only when the "Confirm before switching to Full access"
 * setting is on (off by default, owner decision 2026-11-24). A declined or
 * unavailable choice leaves the current mode exactly as it was. */
export function resolveModeChange(
  current: ChatMode,
  requested: string,
  agent: string,
  opts: { confirmFull: boolean; confirm: (message: string) => boolean },
): ChatMode {
  if (!isSelectable(requested, agent)) return current;
  if (requested === FULL_MODE && current !== FULL_MODE && opts.confirmFull && !opts.confirm(FULL_CONFIRM_MESSAGE)) {
    return current;
  }
  return requested;
}

/** The POST /api/chat body for one turn. Ask is the server's own default,
 * so it is sent as an absent field (what every web turn sent before). */
export function chatTurnBody(input: {
  project: string;
  resume: string;
  message: string;
  idempotencyKey: string;
  mode: string | null | undefined;
  agent: string;
}): { project: string; resume: string; message: string; idempotency_key: string; mode?: string } {
  const mode = effectiveMode(input.mode, input.agent);
  return {
    project: input.project,
    resume: input.resume,
    message: input.message,
    idempotency_key: input.idempotencyKey,
    ...(mode === DEFAULT_MODE ? {} : { mode }),
  };
}
