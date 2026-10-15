// AUTO-GENERATED from contract/schema/approvals.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/approvals: pending tool-approval gates. Generated from internal/contract.ApprovalsResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiApprovalsV1 {
  approvals:
    | {
        created_at: string;
        diff?: string;
        id: string;
        kind?: string;
        pattern?: string;
        preview: string;
        project: string;
        run_id?: string;
        tool: string;
        [k: string]: unknown;
      }[]
    | null;
  count: number;
  [k: string]: unknown;
}
