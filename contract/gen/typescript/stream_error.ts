// AUTO-GENERATED from contract/schema/stream_error.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * NDJSON line reporting a source-level failure during a stream tick (internal/stream.Encoder.Error). Generated from internal/contract.StreamErrorEvent; do not hand-edit.
 */
export interface CommandemStreamErrorEventV1 {
  event: string;
  message: string;
  ts: string;
  [k: string]: unknown;
}
