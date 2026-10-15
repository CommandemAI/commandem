// AUTO-GENERATED from contract/schema/chat_sessions.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/sessions: one project's chat session list. Generated from internal/contract.SessionsResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiSessionsV1 {
  project: string;
  provider: string;
  sessions:
    | {
        id: string;
        last_activity?: string;
        messages: number;
        provider: string;
        source_project?: string;
        title?: string;
        workbench_agent?: string;
        [k: string]: unknown;
      }[]
    | null;
  [k: string]: unknown;
}
