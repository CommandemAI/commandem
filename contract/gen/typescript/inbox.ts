// AUTO-GENERATED from contract/schema/inbox.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/inbox: the unified, urgency-ranked review inbox. Generated from internal/contract.InboxResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiInboxV1 {
  by_kind: {
    [k: string]: unknown;
  } | null;
  items:
    | {
        action: string;
        age?: string;
        created?: string;
        detail?: string;
        episode?: string;
        kind: string;
        node?: string;
        notify: boolean;
        project: string;
        ref: string;
        risk?: number;
        risk_why?: string;
        swarm_id?: string;
        title: string;
        urgency: number;
        url?: string;
        [k: string]: unknown;
      }[]
    | null;
  total: number;
  [k: string]: unknown;
}
