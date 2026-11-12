// AUTO-GENERATED from contract/schema/agent_catalog.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Static built-in agent declarations with ordered model hints and discovery argv; not runtime capability or installation status. Generated from internal/contract.AgentCatalogResponse; do not hand-edit.
 */
export interface CommandemAgentCatalogV1 {
  catalog:
    | {
        id: string;
        label: string;
        models: {
          discover_cmd: string[] | null;
          effort_levels: string[] | null;
          static:
            | {
                id: string;
                label: string;
                [k: string]: unknown;
              }[]
            | null;
          [k: string]: unknown;
        };
        summary?: string;
        [k: string]: unknown;
      }[]
    | null;
  schema_version: number;
  [k: string]: unknown;
}
