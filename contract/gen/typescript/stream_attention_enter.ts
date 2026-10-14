// AUTO-GENERATED from contract/schema/stream_attention_enter.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * NDJSON line emitted when a project enters the attention bucket (internal/stream.Encoder.AttentionEnter). Generated from internal/contract.StreamAttentionEnterEvent; do not hand-edit.
 */
export interface CommandemStreamAttentionEnterEventV1 {
  event: string;
  project: string;
  ts: string;
  [k: string]: unknown;
}
