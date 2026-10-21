// AUTO-GENERATED from contract/schema/pair_response.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Successful one-time code exchange for a revocable per-device token, scope, and server dispatch ceiling. Generated from internal/contract.PairResponse; do not hand-edit.
 */
export interface CommandemPOSTApiPairResponseV1 {
  allow_dispatch: boolean;
  name: string;
  scope: string;
  token: string;
  [k: string]: unknown;
}
