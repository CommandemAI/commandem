// Hand-typed mirror of the Go wire types served by `commandem web`
// (cmd/commandem/web.go, web_inbox.go). These are NOT generated.
//
// TODO(contract): agent/claude-g2-contract (Mission 830, not yet on main as
// of this writing) adds `internal/contract` + a TS codegen step
// (`make generate-contract-ts`) that will replace this file with a
// generated one reflected directly off the Go types, the same way
// internal/agentdef/gen already generates schema/commandem.agent.v1.json.
// When that lane lands: delete this file's hand-typed shapes, import the
// generated ones, and keep only the parts of this module that aren't pure
// data shape (none, today). Every field below was read directly off the Go
// struct definitions in cmd/commandem/web.go / web_inbox.go / inbox.go /
// internal/agents/receipt.go on 2026-10-14; a field add on the Go side is
// additive and ignored here by contract (CLAUDE.md's "Swift decoders
// degrade, don't blank" doctrine, translated to TS: an unknown JSON key is
// simply absent from the typed view, never an error).

/** One project row as rendered in an attention/active/idle bucket. */
export interface ProjectRow {
  name: string;
  working_dir: string;
  bucket: "attention" | "active" | "idle" | string;
  summary: string;
  tags: string;
  suggest: string;
  git_branch?: string;
  git_dirty?: boolean;
  git_ahead?: number;
  git_behind?: number;
  urgency?: number;
  attention_reason?: string;
  pending_approvals?: number;
  workbench_of?: string;
}

export interface FleetAttentionItem {
  // Shape is intentionally loose (node/run-id/reason); the Status screen
  // only needs to count + list these, not act on them in P1.
  [key: string]: unknown;
}

export interface StatusResponse {
  attention: ProjectRow[];
  active: ProjectRow[];
  idle: ProjectRow[];
  ts: string;
  refresh_ms: number;
  generated_at: string;
  stale?: boolean;
  stale_seconds?: number;
  fleet_attention?: FleetAttentionItem[];
}

export interface ProjectCheck {
  name: string;
  ok: boolean;
}

export interface ProjectDetail {
  name: string;
  working_dir: string;
  bucket: string;
  summary: string;
  suggest: string;
  git_branch?: string;
  git_dirty: boolean;
  git_ahead: number;
  git_behind: number;
  checks: ProjectCheck[];
}

/** One queued/in-flight/finished agent run (webRunJSON). */
export interface RunRow {
  run_id: string;
  project: string;
  task: string;
  phase:
    | "queued"
    | "planning"
    | "planned"
    | "awaiting-approval"
    | "awaiting_context_review"
    | "executing"
    | "waiting_quota"
    | "executed"
    | "running"
    | "done"
    | "failed"
    | "killed"
    | string;
  kind?: string;
  account?: string;
  err?: string;
  out_tokens?: number;
  started_at?: string;
  live?: string;
  node?: string;
  swarm_id?: string;
  swarm_worker?: string;
}

/** One finished-run receipt (internal/agents.Receipt, fields this client
 * renders only -- the Go struct carries many more). */
export interface Receipt {
  project: string;
  task: string;
  kind: string;
  reason: string;
  turns?: number;
  cost_usd?: number;
  duration_s?: number;
  branch?: string;
  diff_stat?: string;
  finished_at: string;
  graded?: string;
}

export interface Readiness {
  status: "ready" | "degraded" | "down" | "unknown" | string;
  [key: string]: unknown;
}

export interface QueueResponse {
  runs: RunRow[];
  receipts: Receipt[];
  readiness: Readiness;
  total?: number;
  counts?: Record<string, number>;
}

/** One unified-inbox item (cmd/commandem/inbox.go's inboxItem). */
export interface InboxItem {
  swarm_id?: string;
  kind: "approval" | "plan" | "killed" | "review" | "run" | string;
  urgency: number;
  project: string;
  title: string;
  detail?: string;
  ref: string;
  action: string;
  url?: string;
  age?: string;
  created?: string;
  node?: string;
  risk?: number;
  risk_why?: string;
}

export interface InboxResponse {
  items: InboxItem[];
  total: number;
  by_kind: Record<string, number>;
}

export interface DispatchResponse {
  ok?: boolean;
  error?: string;
}
