// AUTO-GENERATED from contract/schema/stream_approvals.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * NDJSON line carrying the full pending tool-approval list (internal/stream.Encoder.Approvals). Generated from internal/contract.StreamApprovalsEvent; do not hand-edit.
 */
export interface CommandemStreamApprovalsEventV1 {
  event: string;
  items:
    | {
        approval_reason?: string;
        approval_source?: string;
        args_hash?: string;
        argv_hash?: string;
        created_at: string;
        diff?: string;
        expires_at?: string;
        id: string;
        incognito?: boolean;
        kind?: string;
        nonce?: string;
        owner_pid: number;
        pattern?: string;
        preference_key?: string;
        preview: string;
        proc_started?: string;
        project: string;
        run_id?: string;
        socket: string;
        tool: string;
        [k: string]: unknown;
      }[]
    | null;
  ts: string;
  [k: string]: unknown;
}
