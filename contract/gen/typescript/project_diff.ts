// AUTO-GENERATED from contract/schema/project_diff.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/project/diff: one project's uncommitted changes, redacted and capped, as a per-file list (file list first, then that file's hunks). Generated from internal/contract.ProjectDiffResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiProjectDiffV1 {
  dirty: boolean;
  error?: string;
  files:
    | {
        additions: number;
        binary?: boolean;
        deletions: number;
        old_path?: string;
        patch: string;
        path: string;
        staged: boolean;
        status: string;
        truncated?: boolean;
        [k: string]: unknown;
      }[]
    | null;
  project: string;
  total_files?: number;
  truncated?: boolean;
  working_dir: string;
  [k: string]: unknown;
}
