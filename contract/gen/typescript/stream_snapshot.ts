// AUTO-GENERATED from contract/schema/stream_snapshot.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * NDJSON line carrying the full attention-bucketed project list (internal/stream.Encoder.SnapshotFull/SnapshotStale). Generated from internal/contract.StreamSnapshotEvent; do not hand-edit.
 */
export interface CommandemStreamSnapshotEventV1 {
  as_of?: string;
  event: string;
  fleet_attention?: {
    err?: string;
    node: string;
    phase: string;
    project: string;
    reason: string;
    run: string;
    task?: string;
    [k: string]: unknown;
  }[];
  offline?: boolean;
  projects:
    | {
        acknowledged_checks?: string[];
        acknowledged_count?: number;
        action?: {
          kind: string;
          label?: string;
          ref?: string;
          [k: string]: unknown;
        };
        agent?: {
          phase: string;
          run_id?: string;
          task: string;
          updated_at: string;
          [k: string]: unknown;
        };
        agent_activity?: string;
        agent_cli?: string;
        attention_excluded?: boolean;
        attention_excluded_tag?: string;
        attention_rules?: {
          max_uncommitted_files?: number;
          require_recent_commit?: string;
          stale_branch_days?: number;
          [k: string]: unknown;
        };
        board_unread?: number;
        bucket: string;
        chat_waiting_agent?: string;
        chat_waiting_input?: boolean;
        check_ok: boolean | null;
        check_results:
          | {
              acknowledged?: boolean;
              msg?: string;
              name: string;
              ok: boolean;
              [k: string]: unknown;
            }[]
          | null;
        claude?: {
          ended_early?: boolean;
          last_activity: string;
          last_assistant_tail?: string;
          last_model?: string;
          last_role?: string;
          last_turn_at?: string;
          owned_session?: string;
          session_count: number;
          standing_goal?: string;
          waiting_input?: boolean;
          waiting_since?: string;
          [k: string]: unknown;
        };
        codescan?: {
          critical?: number;
          high?: number;
          low?: number;
          medium?: number;
          scanned_at?: string;
          skip_reason?: string;
          skipped?: boolean;
          total?: number;
          [k: string]: unknown;
        };
        dir_missing?: boolean;
        error: string;
        gh?: {
          awaiting_my_review: number;
          fetched_at: string;
          my_open_prs: number;
          open_prs: number;
          [k: string]: unknown;
        };
        git?: {
          ahead: number;
          behind: number;
          branch: string;
          dirty: boolean;
          dirty_file_count?: number;
          fetched_at: string;
          last_commit_subject?: string;
          last_commit_time?: string;
          [k: string]: unknown;
        };
        group?: string;
        icon_color?: string;
        icon_emoji?: string;
        icon_image?: string;
        instruction_alerts?: number;
        is_periodic: boolean;
        last_action?: string;
        last_action_summary?: string;
        last_action_time?: string;
        last_completion: string;
        last_completion_at?: string;
        links?: {
          broken_count?: number;
          errored?: boolean;
          last_checked?: string;
          ok: boolean;
          [k: string]: unknown;
        };
        log_glob?: string;
        monitor?: {
          consecutive_down?: number;
          environment?: string;
          last_checked?: string;
          latency_ms?: number;
          status: string;
          url: string;
          [k: string]: unknown;
        };
        monogram?: string;
        name: string;
        pending_approvals?: number;
        progress_done: number | null;
        progress_total: number | null;
        running_elapsed: string;
        running_pid: number | null;
        smart_groups?: string[];
        stalled?: boolean;
        suggest?: string;
        suggestion_text?: string;
        tags?: string[];
        token_budget?: {
          limit: number;
          measured_at: string;
          partial: boolean;
          percent: number;
          scope: string;
          unreported_runs?: number;
          used: number;
          window: string;
          [k: string]: unknown;
        };
        unlanded_workbenches?: string[];
        urgency?: number;
        vscode_open?: boolean;
        vuln?: {
          critical?: number;
          high?: number;
          low?: number;
          medium?: number;
          scanned_at?: string;
          skip_reason?: string;
          skipped?: boolean;
          total?: number;
          unknown?: number;
          [k: string]: unknown;
        };
        workbench_count?: number;
        workbench_of?: string;
        working_dir: string;
        [k: string]: unknown;
      }[]
    | null;
  review_total?: number;
  smart_groups?: {
    expr: string;
    matches: string[] | null;
    name: string;
    [k: string]: unknown;
  }[];
  source_availability?: {
    reason: string;
    source: string;
    state: string;
    [k: string]: unknown;
  };
  stale?: boolean;
  ts: string;
  [k: string]: unknown;
}
