// GENERATED-BACKED wire types for `commandem web`'s /api/* surface.
//
// Every interface below is derived from the versioned API contract
// (contract/schema/*.v1.json -> contract/gen/typescript/*.ts, produced by
// `make generate-contract-ts` from internal/contract's Go types -- see
// docs/design-api-contract.md and docs/design-web-client.md). This file
// does NOT hand-declare the wire shapes; it `import type`s the generated
// top-level response interfaces (renamed on import only -- the generated
// files themselves are never hand-edited) and derives each nested
// row/item type via an indexed-access type (`Response["field"][number]`),
// because the schema generator inlines nested objects rather than naming
// them (contract's schema.go deliberately emits no $ref -- see its doc
// comment), so json-schema-to-typescript has no separate name to export
// for e.g. one project row within StatusResponse.
//
// Every `import type` here is erased by esbuild at build time (proven:
// `go run ./web/gen` builds clean even with contract/gen/typescript/
// absent, since a type-only import is never resolved as a module -- see
// the final report), so this is a DEV-TIME dependency only: regenerate
// via `make generate-contract-ts` after an internal/contract type changes,
// then `go generate ./web/...` to rebuild web/dist. A handful of fields
// get a locally NARROWED literal-union override for ergonomics (the
// generator emits `string`, no enum info) -- the override is additive and
// never contradicts the generated shape (the union always ends in
// `| string`, so an unrecognized value still type-checks). The narrowing
// is a plain INTERSECTION (`Raw & { field: "a" | "b" | string }`), never
// `Omit<Raw, "field"> & {...}`: every generated interface carries a
// catch-all `[k: string]: unknown` index signature (additionalProperties
// is intentionally unconstrained, schema.go's doc comment), and `keyof`
// an indexed type collapses to plain `string` -- so `Omit`/`Pick` over one
// of these silently degrades EVERY named property to `unknown` (proven
// with an isolated tsc repro; not a hypothetical). A bare intersection
// does not go through `keyof` and has no such hazard: TS resolves
// `string & "a"` to the literal `"a"`, narrowing cleanly.
import type { CommandemApiApprovalsV1 } from "../../../contract/gen/typescript/approvals";
import type { CommandemChatProxyNDJSONEventV1 } from "../../../contract/gen/typescript/chat_event";
import type { CommandemApiSessionV1 } from "../../../contract/gen/typescript/chat_session_messages";
import type { CommandemApiSessionsV1 } from "../../../contract/gen/typescript/chat_sessions";
import type { CommandemApiDispatchV1 } from "../../../contract/gen/typescript/dispatch";
import type { CommandemApiHealthV1 } from "../../../contract/gen/typescript/health";
import type { CommandemApiInboxV1 } from "../../../contract/gen/typescript/inbox";
import type { CommandemApiPairDevicesV1 } from "../../../contract/gen/typescript/pair_devices";
import type { CommandemPOSTApiPairResponseV1 } from "../../../contract/gen/typescript/pair_response";
import type { CommandemApiProjectV1 } from "../../../contract/gen/typescript/project";
import type { CommandemApiProjectDiffV1 } from "../../../contract/gen/typescript/project_diff";
import type { CommandemApiQueueV1 } from "../../../contract/gen/typescript/queue";
import type { CommandemApiRoadmapV1 } from "../../../contract/gen/typescript/roadmap";
import type { CommandemApiStatusV1 } from "../../../contract/gen/typescript/status";
import type { CommandemApiSwarmV1 } from "../../../contract/gen/typescript/swarm";
import type { CommandemApiBotsV1 } from "../../../contract/gen/typescript/bots";
import type { CommandemApiSwarmsV1 } from "../../../contract/gen/typescript/swarms";

// ---- GET /api/status --------------------------------------------------

export type StatusResponse = CommandemApiStatusV1;
type RawProjectRow = NonNullable<StatusResponse["attention"]>[number];
export type ProjectRow = RawProjectRow & {
  bucket: "attention" | "active" | "idle" | string;
};
export type FleetAttentionItem = NonNullable<StatusResponse["fleet_attention"]>[number];

// ---- GET /api/project ---------------------------------------------------

export type ProjectDetail = CommandemApiProjectV1;
export type ProjectCheck = NonNullable<ProjectDetail["checks"]>[number];

// ---- GET /api/project/diff ----------------------------------------------

export type ProjectDiffResponse = CommandemApiProjectDiffV1;
type RawProjectDiffFile = NonNullable<ProjectDiffResponse["files"]>[number];
export type ProjectDiffFile = RawProjectDiffFile & {
  status: "added" | "modified" | "deleted" | "renamed" | string;
};

// ---- GET /api/queue ------------------------------------------------------

export type QueueResponse = CommandemApiQueueV1;
type RawRunRow = NonNullable<QueueResponse["runs"]>[number];
export type RunRow = RawRunRow & {
  phase:
    | "queued"
    | "planning"
    | "planned"
    | "awaiting-approval"
    | "awaiting_context_review"
    | "executing"
    | "waiting_quota"
    | "executed"
    | "dismissed"
    | "running"
    | "done"
    | "failed"
    | "killed"
    | string;
};
/** One finished-run receipt. Named `Receipt` to match the project's prior
 * hand-typed interface -- the field set is the documented SUBSET
 * contract.ReceiptSummary describes (see its Go doc comment); the real
 * wire payload carries more fields this client never reads. */
export type Receipt = NonNullable<QueueResponse["receipts"]>[number];
export type Readiness = QueueResponse["readiness"];

// ---- GET /api/inbox --------------------------------------------------

export type InboxResponse = CommandemApiInboxV1;
type RawInboxItem = NonNullable<InboxResponse["items"]>[number];
export type InboxItem = RawInboxItem & {
  kind: "approval" | "plan" | "killed" | "review" | "run" | string;
};

// ---- POST /api/dispatch, /api/inbox/decision, /api/approvals/decision --

export type DispatchResponse = CommandemApiDispatchV1;

// ---- GET /api/sessions, GET /api/session, chat NDJSON events ----------

export type SessionsResponse = CommandemApiSessionsV1;
type RawChatSession = NonNullable<SessionsResponse["sessions"]>[number];
export type ChatSession = RawChatSession & {
  provider: "claude" | "codex" | "antigravity" | "gemini" | "local" | string;
};

export type SessionMessagesResponse = CommandemApiSessionV1;
type RawChatMessage = NonNullable<SessionMessagesResponse["messages"]>[number];
export type ChatMessage = RawChatMessage & { role: "user" | "assistant" | string };
export type ChatMessageDetail = NonNullable<RawChatMessage["details"]>[number];

/** One NDJSON line from the live chat proxy (POST /api/chat). The
 * `event` field is intentionally left as plain `string` (not narrowed):
 * the event vocabulary is large (CLAUDE.md's chat_events list in
 * contract/vocab.json) and this client only switches on a handful of
 * values, ignoring everything else by contract (the "unknown events are
 * ignored, forward-compatible" rule the design doc section 2.5 states). */
export type ChatEvent = CommandemChatProxyNDJSONEventV1;

// ---- GET /api/approvals, POST /api/approvals/decision ------------------

export type ApprovalsResponse = CommandemApiApprovalsV1;
export type Approval = NonNullable<ApprovalsResponse["approvals"]>[number];

// ---- GET /api/pair/devices ---------------------------------------------

export type PairDevicesResponse = CommandemApiPairDevicesV1;
type RawPairedDevice = NonNullable<PairDevicesResponse["devices"]>[number];
export type PairedDevice = RawPairedDevice & { scope: "read" | "dispatch" | string };

// ---- POST /api/pair (the one-time code exchange) -----------------------

export type PairResponse = CommandemPOSTApiPairResponseV1 & { scope: "read" | "dispatch" | string };

// ---- GET /api/health -----------------------------------------------------

export type HealthResponse = CommandemApiHealthV1 & {
  device_scope: "read" | "dispatch" | string;
};

// ---- GET /api/roadmap ---------------------------------------------------

export type RoadmapResponse = CommandemApiRoadmapV1;
export type RoadmapProject = NonNullable<RoadmapResponse["projects"]>[number];
export type RoadmapMission = NonNullable<RoadmapResponse["missions"]>[number];
export type RoadmapCampaign = NonNullable<RoadmapResponse["campaigns"]>[number];

// ---- GET /api/swarms -------------------------------------------------------

export type SwarmsResponse = CommandemApiSwarmsV1;

// ---- GET /api/bots ---------------------------------------------------------

export type BotsResponse = CommandemApiBotsV1;
export type SwarmRow = NonNullable<SwarmsResponse["swarms"]>[number];
export type SwarmReportTotals = SwarmRow["worker_counts"];

// ---- GET /api/swarm?id=<ref> -----------------------------------------------

export type SwarmDetailResponse = CommandemApiSwarmV1;
export type SwarmReport = SwarmDetailResponse["swarm"]["report"];
export type SwarmWorkerRow = NonNullable<SwarmReport["workers"]>[number];
export type SwarmEventItem = NonNullable<SwarmReport["events"]>[number];

// ---- GET /api/bridge ----------------------------------------------------
//
// Hand-typed (unlike the generated-backed shapes above): /api/bridge is a
// long-tail route not yet in the versioned contract registry
// (docs/design-api-contract.md, "migrate opportunistically"). The Go source
// of truth is cmd/commandem/web_bridge.go; keep the two in step.

/** "ok" is an exact count, "partial" a lower bound, "unknown" a failed read.
 * `value` is null when unknown: unknown is never zero. */
export type BridgeTileState = "ok" | "partial" | "unknown" | string;

export interface BridgeTile {
  id: "waiting" | "running" | "queued" | "failed" | string;
  label: string;
  state: BridgeTileState;
  value: number | null;
  detail: string;
  help: string;
  reason?: string;
}

export interface BridgeRow {
  kind: "waiting" | "running" | "queued" | "failed" | string;
  item_kind?: string;
  title: string;
  detail?: string;
  age?: string;
  run_id?: string;
  node?: string;
}

export interface BridgeCard {
  project: string;
  waiting: number | null;
  running: number | null;
  queued: number | null;
  failed: number | null;
  rows: BridgeRow[];
  rows_total: number;
}

export interface BridgeResponse {
  generated_at: string;
  tiles: BridgeTile[];
  cards: BridgeCard[];
  cards_total: number;
  card_cap: number;
  row_cap: number;
  sources: Record<string, { status: string; error?: string }>;
  stale?: boolean;
}

// ---- GET /api/themes ----------------------------------------------------

/** The display-safe palette subset handleThemes serves (web.go). */
export interface ThemePalette {
  id: string;
  name: string;
  appearance: "dark" | "light" | string;
  background: string;
  foreground: string;
  accent: string;
  status?: { good?: string; warn?: string; bad?: string; info?: string };
  surfaces?: { base?: string; surface?: string; elevated?: string; sidebar?: string; inset?: string };
  source?: string;
}

export interface ThemesResponse {
  active: string;
  themes: ThemePalette[];
}
