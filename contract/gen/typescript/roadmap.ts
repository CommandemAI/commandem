// AUTO-GENERATED from contract/schema/roadmap.v1.json by `make generate-contract-ts`. Do not hand-edit.

/**
 * Body of GET /api/roadmap: the cross-project roadmap rollup + board data. Generated from internal/contract.RoadmapResponse by `go generate ./internal/contract/...`; do not hand-edit.
 */
export interface CommandemApiRoadmapV1 {
  active: number;
  campaigns:
    | {
        due?: string;
        id?: string;
        index: number;
        local_comment_count?: number;
        missions_done?: number;
        missions_total?: number;
        pinned?: boolean;
        project: string;
        status: string;
        theater?: string;
        title: string;
        why?: string;
        [k: string]: unknown;
      }[]
    | null;
  missions:
    | {
        campaign?: string;
        campaign_due?: string;
        dependency_issues?: string[];
        depends_on?: string[];
        due?: string;
        estimate?: string;
        gate_id?: string;
        gate_readiness?: string;
        id?: string;
        index: number;
        issue?: number;
        last_comment?: string;
        last_comment_at?: string;
        local_comment_count?: number;
        note?: string;
        pinned?: boolean;
        planned_end?: string;
        planned_start?: string;
        priority?: number;
        project: string;
        status: string;
        tasks_done?: number;
        tasks_total?: number;
        theater?: string;
        title: string;
        working_dir: string;
        [k: string]: unknown;
      }[]
    | null;
  missions_done: number;
  missions_total: number;
  projects:
    | {
        missions_done: number;
        missions_total: number;
        now?: string;
        now_ref?: string;
        project: string;
        [k: string]: unknown;
      }[]
    | null;
  theater_progress?: {
    campaign_scope?: string;
    campaigns_done: number;
    campaigns_total: number;
    mission_scope?: string;
    missions_done: number;
    missions_total: number;
    project_scope?: string;
    projects: string[] | null;
    theater: string;
    [k: string]: unknown;
  }[];
  [k: string]: unknown;
}
