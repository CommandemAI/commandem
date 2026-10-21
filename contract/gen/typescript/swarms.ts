// AUTO-GENERATED from contract/schema/swarms.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/swarms: the bounded, newest-first swarm list (S11). Generated from internal/contract.SwarmListResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiSwarmsV1 {
  count: number;
  swarms:
    | {
        created_at: string;
        ended_at?: string;
        goal: string;
        id: string;
        name: string;
        origin: string;
        status: string;
        verdict: string;
        worker_counts: {
          by_phase: {
            [k: string]: unknown;
          } | null;
          by_state: {
            [k: string]: unknown;
          } | null;
          cost_label: string;
          cost_usd: number;
          duration_s: number;
          failed: number;
          in_tokens: number;
          killed: number;
          out_tokens: number;
          passed: number;
          pending: number;
          removed: number;
          turns: number;
          ungraded: number;
          unverified: number;
          [k: string]: unknown;
        };
        [k: string]: unknown;
      }[]
    | null;
  total: number;
  [k: string]: unknown;
}
