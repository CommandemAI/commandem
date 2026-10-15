// AUTO-GENERATED from contract/schema/pair_devices.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/pair/devices: the read-only paired-device roster. Generated from internal/contract.PairDevicesResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiPairDevicesV1 {
  devices:
    | {
        created: string;
        last_seen?: string;
        name: string;
        scope: string;
        [k: string]: unknown;
      }[]
    | null;
  schema_version: number;
  [k: string]: unknown;
}
