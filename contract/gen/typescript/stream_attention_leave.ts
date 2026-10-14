// AUTO-GENERATED from contract/schema/stream_attention_leave.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * NDJSON line emitted when a project leaves the attention bucket (internal/stream.Encoder.AttentionLeave). Generated from internal/contract.StreamAttentionLeaveEvent; do not hand-edit.
 */
export interface CommandemStreamAttentionLeaveEventV1 {
  event: string;
  project: string;
  ts: string;
  [k: string]: unknown;
}
