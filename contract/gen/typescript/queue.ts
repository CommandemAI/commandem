// AUTO-GENERATED from contract/schema/queue.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/queue: the agent run queue + recent receipts. Generated from internal/contract.QueueResponse by `go generate ./internal/contract/...`; do not hand-edit. See QueueResponse's doc comment for the Receipts field's documented-subset caveat.
 */
export interface CommandemApiQueueV1 {
  counts?: {
    [k: string]: unknown;
  };
  readiness: {
    observed_at?: string;
    provider?: string;
    reason?: string;
    status: string;
    [k: string]: unknown;
  };
  receipts:
    | {
        branch?: string;
        branch_state?: string;
        cost_usd?: number;
        diff_stat?: string;
        duration_s?: number;
        finished_at: string;
        graded?: string;
        kind: string;
        origin_signal?: string;
        project: string;
        reason: string;
        task: string;
        turns?: number;
        [k: string]: unknown;
      }[]
    | null;
  runs:
    | {
        account?: string;
        agent?: string;
        enqueued_at?: string;
        err?: string;
        kind?: string;
        live?: string;
        mission_ref?: string;
        node?: string;
        origin_signal?: string;
        out_tokens?: number;
        phase: string;
        project: string;
        run_id: string;
        started_at?: string;
        swarm_id?: string;
        swarm_worker?: string;
        task: string;
        [k: string]: unknown;
      }[]
    | null;
  total?: number;
  [k: string]: unknown;
}
