// AUTO-GENERATED from contract/schema/chat_session_messages.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/session: one chat session's paged transcript. Generated from internal/contract.SessionMessagesResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiSessionV1 {
  effort: string;
  has_more: boolean;
  id: string;
  messages:
    | {
        details?: {
          correlationID?: string;
          failed: boolean;
          filePath?: string;
          kind: string;
          output?: string;
          stepCount?: number;
          text: string;
          title: string;
          [k: string]: unknown;
        }[];
        earlierSteps?: number;
        role: string;
        text: string;
        ts?: string;
        [k: string]: unknown;
      }[]
    | null;
  model: string;
  next_before?: number;
  project: string;
  provider: string;
  truncated?: boolean;
  [k: string]: unknown;
}
