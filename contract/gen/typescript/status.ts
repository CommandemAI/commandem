// AUTO-GENERATED from contract/schema/status.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/status: every registered project, attention-bucketed. Generated from internal/contract.StatusResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiStatusV1 {
  active:
    | {
        action?: {
          kind: string;
          label?: string;
          ref?: string;
          [k: string]: unknown;
        };
        attention_reason?: string;
        bucket: string;
        git_ahead?: number;
        git_behind?: number;
        git_branch?: string;
        git_dirty?: boolean;
        name: string;
        pending_approvals?: number;
        suggest: string;
        suggestion_text?: string;
        summary: string;
        tags: string;
        urgency?: number;
        workbench_of?: string;
        working_dir: string;
        [k: string]: unknown;
      }[]
    | null;
  attention:
    | {
        action?: {
          kind: string;
          label?: string;
          ref?: string;
          [k: string]: unknown;
        };
        attention_reason?: string;
        bucket: string;
        git_ahead?: number;
        git_behind?: number;
        git_branch?: string;
        git_dirty?: boolean;
        name: string;
        pending_approvals?: number;
        suggest: string;
        suggestion_text?: string;
        summary: string;
        tags: string;
        urgency?: number;
        workbench_of?: string;
        working_dir: string;
        [k: string]: unknown;
      }[]
    | null;
  fleet_attention?: {
    err?: string;
    node: string;
    phase: string;
    project: string;
    reason: string;
    run: string;
    task?: string;
    [k: string]: unknown;
  }[];
  generated_at: string;
  idle:
    | {
        action?: {
          kind: string;
          label?: string;
          ref?: string;
          [k: string]: unknown;
        };
        attention_reason?: string;
        bucket: string;
        git_ahead?: number;
        git_behind?: number;
        git_branch?: string;
        git_dirty?: boolean;
        name: string;
        pending_approvals?: number;
        suggest: string;
        suggestion_text?: string;
        summary: string;
        tags: string;
        urgency?: number;
        workbench_of?: string;
        working_dir: string;
        [k: string]: unknown;
      }[]
    | null;
  refresh_ms: number;
  review_total: number;
  stale?: boolean;
  stale_seconds?: number;
  ts: string;
  [k: string]: unknown;
}
