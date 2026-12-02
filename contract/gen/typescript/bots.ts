// AUTO-GENERATED from contract/schema/bots.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/bots: the read-only Bots list, squadron templates (built-in and the owner's own) and Loadout names. Generated from internal/contract.BotsResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiBotsV1 {
  loadouts:
    | {
        agent?: string;
        built_in?: boolean;
        id: string;
        name: string;
        [k: string]: unknown;
      }[]
    | null;
  loadouts_error?: string;
  templates:
    | {
        builtin: boolean;
        description?: string;
        name: string;
        shadows_builtin?: boolean;
        version: number;
        [k: string]: unknown;
      }[]
    | null;
  [k: string]: unknown;
}
