// AUTO-GENERATED from contract/schema/chat_event.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * One commandem-framed line from the chat proxy (served live and by POST /api/chat): delta/message/tool/tool_result/result/confirm/error/... Mirrors internal/agents.ChatEvent (see chat.go's doc comment for why this is a mirror, not a type alias). Generated from internal/contract.ChatEvent; do not hand-edit.
 */
export interface CommandemChatProxyNDJSONEventV1 {
  account?: string;
  attempt?: number;
  capabilities?: string[];
  capacity?: boolean;
  confirm_id?: string;
  context_window?: number;
  continuity_reason?: string;
  cost_usd?: number;
  diff?: string;
  elevated?: boolean;
  elevated_note?: string;
  event: string;
  failure_kind?: string;
  file_path?: string;
  flagged?: boolean;
  floor?: boolean;
  floor_note?: string;
  historical?: boolean;
  id?: string;
  images?: {
    id: string;
    media_type: string;
    path: string;
    size_bytes: number;
    [k: string]: unknown;
  }[];
  incognito?: boolean;
  max_attempts?: number;
  message?: string;
  mode?: string;
  model?: string;
  output_tokens?: number;
  overage?: boolean;
  pattern?: string;
  pending?: number;
  policy_ask?: boolean;
  policy_ask_note?: string;
  privacy?: {
    audit_failed: boolean;
    kind: string;
    phase: string;
    [k: string]: unknown;
  };
  privacy_override?: {
    classification: string;
    message_ids?: string[];
    occurrence_id: string;
    phase: string;
    route: string;
    [k: string]: unknown;
  };
  project?: string;
  prompt_tokens?: number;
  provider?: string;
  rate_status?: string;
  rate_type?: string;
  refusal_path?: string;
  resets_at?: string;
  resumed?: string;
  retry_in_seconds?: number;
  role?: string;
  schema_version?: number;
  seed_injected?: boolean;
  session_id?: string;
  skipped_resume?: string;
  slash_commands?: string[];
  stop_reason?: string;
  text?: string;
  tool?: string;
  tool_error?: boolean;
  tool_id?: string;
  tool_input?: string;
  transient?: boolean;
  ts: string;
  turn_id?: string;
  usage_reported?: boolean;
  user_message_id?: string;
  [k: string]: unknown;
}
