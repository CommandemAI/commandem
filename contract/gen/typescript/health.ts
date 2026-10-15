// AUTO-GENERATED from contract/schema/health.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/health: the authenticated capability probe. Generated from internal/contract.HealthResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiHealthV1 {
  allow_dispatch: boolean;
  app: string;
  claude_auth: {
    age_days: number;
    configured: boolean;
    kind: string;
    stale: boolean;
    threshold_days: number;
    [k: string]: unknown;
  };
  device_scope: string;
  now: string;
  ok: boolean;
  version: string;
  [k: string]: unknown;
}
