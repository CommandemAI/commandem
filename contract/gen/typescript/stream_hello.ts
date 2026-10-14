// AUTO-GENERATED from contract/schema/stream_hello.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * First NDJSON line on every `commandem stream` connection (internal/stream.Encoder.Hello). Generated from internal/contract.StreamHelloEvent; do not hand-edit.
 */
export interface CommandemStreamHelloEventV1 {
  event: string;
  schema_version: number;
  ts: string;
  [k: string]: unknown;
}
