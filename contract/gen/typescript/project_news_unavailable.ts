// AUTO-GENERATED from contract/schema/project_news_unavailable.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Project-news handler error body; no partial events or successful snapshot. Generated from internal/contract.ProjectNewsUnavailable; do not hand-edit.
 */
export interface CommandemProjectNewsUnavailableV1 {
  checked_at: string;
  error: string;
  project: string;
  reason_code: string;
  [k: string]: unknown;
}
