// AUTO-GENERATED from contract/schema/project.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/project: one project's git/check detail. Generated from internal/contract.ProjectDetail by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiProjectV1 {
  bucket: string;
  checks:
    | {
        name: string;
        ok: boolean;
        [k: string]: unknown;
      }[]
    | null;
  git_ahead: number;
  git_behind: number;
  git_branch?: string;
  git_dirty: boolean;
  name: string;
  suggest: string;
  summary: string;
  working_dir: string;
  [k: string]: unknown;
}
