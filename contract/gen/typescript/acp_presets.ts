// AUTO-GENERATED from contract/schema/acp_presets.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Passive custom-ACP launch recipes, not built-in dispatch or native qualification. Generated from internal/contract.ACPPresetsResponse; do not hand-edit.
 */
export interface CommandemACPPresetsV1 {
  presets:
    | {
        args: string[] | null;
        command: string;
        documentation_url: string;
        id: string;
        label: string;
        native_qualification: string;
        [k: string]: unknown;
      }[]
    | null;
  schema_version: number;
  [k: string]: unknown;
}
