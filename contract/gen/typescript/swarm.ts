// AUTO-GENERATED from contract/schema/swarm.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/swarm?id=<ref>: one swarm's bounded, redacted report (S11). Generated from internal/contract.SwarmDetailResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiSwarmV1 {
  swarm: {
    events_total: number;
    items_total: number;
    report: {
      created_at: string;
      ended_at?: string;
      events:
        | {
            actor: string;
            at: string;
            detail?: string;
            kind: string;
            worker?: string;
            [k: string]: unknown;
          }[]
        | null;
      goal: string;
      id: string;
      items: string[] | null;
      name: string;
      notes: string[] | null;
      origin: string;
      plan_revision?: string;
      status: string;
      stop_requested?: string;
      synthesis?: string;
      template?: {
        name: string;
        revision: string;
        version: number;
        [k: string]: unknown;
      };
      totals: {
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
      verdict: string;
      wall_time_s: number;
      workers:
        | {
            account?: string;
            added_at: string;
            agent?: string;
            branch?: string;
            cost_usd?: number;
            diff_stat?: string;
            duration_s?: number;
            effort?: string;
            err?: string;
            finished_at: string;
            grade_detail?: string;
            graded?: string;
            id: string;
            in_tokens?: number;
            loadout?: string;
            model?: string;
            out_tokens?: number;
            passed: boolean;
            phase: string;
            project: string;
            reason?: string;
            role?: string;
            run_id?: string;
            state: string;
            surface: string;
            task: string;
            turns?: number;
            ungraded: boolean;
            unverified: boolean;
            vacuous_verify?: boolean;
            verify?: string;
            verify_fails?: number;
            [k: string]: unknown;
          }[]
        | null;
      [k: string]: unknown;
    };
    workers_total: number;
    [k: string]: unknown;
  };
  [k: string]: unknown;
}
