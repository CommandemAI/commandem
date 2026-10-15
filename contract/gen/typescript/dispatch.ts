// AUTO-GENERATED from contract/schema/dispatch.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of POST /api/dispatch, /api/inbox/decision, and /api/approvals/decision. Generated from internal/contract.DispatchResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiDispatchV1 {
  error?: string;
  ok: boolean;
  [k: string]: unknown;
}
