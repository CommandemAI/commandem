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
        bucket: string;
        git_ahead?: number;
        git_behind?: number;
        git_branch?: string;
        git_dirty?: boolean;
        name: string;
        suggest: string;
        suggestion_text?: string;
        summary: string;
        tags: string;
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
        bucket: string;
        git_ahead?: number;
        git_behind?: number;
        git_branch?: string;
        git_dirty?: boolean;
        name: string;
        suggest: string;
        suggestion_text?: string;
        summary: string;
        tags: string;
        working_dir: string;
        [k: string]: unknown;
      }[]
    | null;
  idle:
    | {
        action?: {
          kind: string;
          label?: string;
          ref?: string;
          [k: string]: unknown;
        };
        bucket: string;
        git_ahead?: number;
        git_behind?: number;
        git_branch?: string;
        git_dirty?: boolean;
        name: string;
        suggest: string;
        suggestion_text?: string;
        summary: string;
        tags: string;
        working_dir: string;
        [k: string]: unknown;
      }[]
    | null;
  refresh_ms: number;
  ts: string;
  [k: string]: unknown;
}
