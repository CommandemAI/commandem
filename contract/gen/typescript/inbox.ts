// AUTO-GENERATED from contract/schema/inbox.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/inbox: the unified, urgency-ranked review inbox. Generated from internal/contract.InboxResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiInboxV1 {
  by_kind: {
    [k: string]: unknown;
  } | null;
  complete?: boolean;
  items:
    | {
        action: string;
        age?: string;
        count?: number;
        created?: string;
        detail?: string;
        episode?: string;
        failure?: {
          action?: string;
          file?: string;
          kind: string;
          line?: number;
          message: string;
          [k: string]: unknown;
        };
        failure_signature?: string;
        group_id?: string;
        kind: string;
        node?: string;
        notify: boolean;
        privacy_recovery?: {
          descriptor: {
            audit_failed: boolean;
            created_at: string;
            id: string;
            kind: string;
            project: string;
            retention: string;
            schema_version: number;
            scope: string;
            [k: string]: unknown;
          };
          publication: string;
          reason: string;
          review_state: string;
          reviewed_at: string | null;
          [k: string]: unknown;
        };
        project: string;
        ref: string;
        risk?: number;
        risk_why?: string;
        run_ids?: string[];
        swarm_id?: string;
        title: string;
        urgency: number;
        url?: string;
        [k: string]: unknown;
      }[]
    | null;
  source_health?: {
    [k: string]: unknown;
  };
  total: number;
  [k: string]: unknown;
}
