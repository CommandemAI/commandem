// AUTO-GENERATED from contract/schema/chat_event.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * One commandem-framed line from the chat proxy (served live and by POST /api/chat): delta/message/tool/tool_result/result/confirm/error/... Mirrors internal/agents.ChatEvent (see chat.go's doc comment for why this is a mirror, not a type alias). Generated from internal/contract.ChatEvent; do not hand-edit.
 */
export interface CommandemChatProxyNDJSONEventV1 {
  account?: string;
  actual_model?: string;
  approval_reason?: string;
  approval_source?: string;
  attempt?: number;
  cached_tokens?: number;
  capabilities?: string[];
  capacity?: boolean;
  confirm_id?: string;
  context_window?: number;
  continuity_reason?: string;
  cost_usd?: number;
  diff?: string;
  earlierSteps?: number;
  elevated?: boolean;
  elevated_note?: string;
  elicitation?: {
    elicitation_id?: string;
    fields?: {
      default_bool?: boolean;
      default_text?: string;
      description?: string;
      format?: string;
      max_items?: number;
      max_length?: number;
      maximum?: number;
      min_items?: number;
      min_length?: number;
      minimum?: number;
      name: string;
      option_labels?: string[];
      options?: string[];
      required: boolean;
      title?: string;
      type: string;
      [k: string]: unknown;
    }[];
    message: string;
    mode: string;
    server_name: string;
    unsupported_reason?: string;
    url?: string;
    [k: string]: unknown;
  };
  error_class?: string;
  event: string;
  failure_kind?: string;
  file_path?: string;
  flagged?: boolean;
  floor?: boolean;
  floor_note?: string;
  historical?: boolean;
  history_activity_kind?: string;
  history_page?: {
    account: string;
    accounting: {
      decoded_records: number;
      discovery_bytes: number;
      lookup_microseconds: number;
      lookup_unbounded: boolean;
      metadata_bytes: number;
      source_bytes: number;
      witness_bytes: number;
      [k: string]: unknown;
    };
    body_preview_limited: boolean;
    has_more: boolean;
    limits?: {
      code: string;
      offset: number;
      [k: string]: unknown;
    }[];
    next_cursor?: string;
    provider: string;
    representation: string;
    rows:
      | {
          earlierSteps?: number;
          event: string;
          file_path?: string;
          historical: boolean;
          history_activity_kind?: string;
          history_partial?: boolean;
          message_body_truncated?: boolean;
          record_revision: string;
          role?: string;
          source_id: string;
          stepCount?: number;
          text?: string;
          tool?: string;
          tool_error?: boolean;
          tool_id?: string;
          tool_input?: string;
          ts: string;
          [k: string]: unknown;
        }[]
      | null;
    schema_version: number;
    session: string;
    source_current: boolean;
    [k: string]: unknown;
  };
  history_partial?: boolean;
  history_session?: string;
  history_source?: string;
  id?: string;
  images?: {
    id: string;
    media_type: string;
    path: string;
    size_bytes: number;
    [k: string]: unknown;
  }[];
  images_available?: boolean;
  incognito?: boolean;
  max_attempts?: number;
  message?: string;
  message_body_truncated?: boolean;
  mode?: string;
  model?: string;
  notice_category?: string;
  output_tokens?: number;
  overage?: boolean;
  pattern?: string;
  pending?: number;
  persona?: string;
  persona_enforcement?: string;
  persona_label?: string;
  policy_ask?: boolean;
  policy_ask_note?: string;
  post_tokens?: number;
  privacy?: {
    ackable?: boolean;
    audit_failed: boolean;
    authorship?: string;
    categories?: string[];
    cause?: string;
    kind: string;
    occurrence_id?: string;
    phase: string;
    rule_id?: string;
    rule_source?: string;
    [k: string]: unknown;
  };
  privacy_ack?: {
    accepted: boolean;
    occurrence_id: string;
    reason?: string;
    [k: string]: unknown;
  };
  privacy_label?: {
    authorship: string;
    categories: string[] | null;
    covered?: boolean;
    inserted_content?: boolean;
    message_id?: string;
    rule_id: string;
    rule_source: string;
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
  privacy_recovery?: {
    descriptor: {
      audit_failed: boolean;
      created_at: string;
      id: string;
      kind: string;
      project: string;
      retention: string;
      schema_version: number;
      scope: string;
      [k: string]: unknown;
    };
    publication: string;
    reason: string;
    review_state: string;
    reviewed_at: string | null;
    [k: string]: unknown;
  };
  privacy_recovery_item?: {
    action: string;
    created: string;
    detail: string;
    episode: string;
    kind: string;
    notify: boolean;
    privacy_recovery?: {
      descriptor: {
        audit_failed: boolean;
        created_at: string;
        id: string;
        kind: string;
        project: string;
        retention: string;
        schema_version: number;
        scope: string;
        [k: string]: unknown;
      };
      publication: string;
      reason: string;
      review_state: string;
      reviewed_at: string | null;
      [k: string]: unknown;
    };
    project: string;
    ref: string;
    title: string;
    urgency: number;
    url: string;
    [k: string]: unknown;
  };
  project?: string;
  prompt_tokens?: number;
  provider?: string;
  rate_status?: string;
  rate_type?: string;
  reconnect_generation?: string;
  record_revision?: string;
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
  source_id?: string;
  stepCount?: number;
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
