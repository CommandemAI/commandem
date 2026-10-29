// AUTO-GENERATED from contract/schema/project_news.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Authenticated exact-project recent retained activity snapshot; older paging is not supported. Generated from internal/contract.ProjectNewsResponse; do not hand-edit.
 */
export interface CommandemApiProjectNewsV1 {
  count: number;
  coverage: string;
  events:
    | {
        group_count?: number;
        group_oldest_ts?: string;
        id: string;
        kind: string;
        ok?: boolean;
        project: string;
        significance?: string;
        title: string;
        ts: string;
        url?: string;
        [k: string]: unknown;
      }[]
    | null;
  git_commit_limit: number;
  limit: number;
  observed_at: string;
  observed_from: string;
  older: string;
  project: string;
  refresh_ms: number;
  snapshot_id: string;
  stale_runs_dropped?: number;
  [k: string]: unknown;
}
