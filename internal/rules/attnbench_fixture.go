package rules

import (
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/project"
)

// AttnCorpus is the labelled synthetic fixture for the B7 attention-precision
// benchmark. Each case is a hand-built project.Project state constructed to
// exercise exactly one attention reason, plus a ground-truth Relevant label:
// would a power user ACT on this flag, or IGNORE it as noise?
//
// The RELEVANT/NOISE labels encode the attention policy's own stated intent,
// not a subjective guess:
//   - approvals / stalled / monitor-down / links / agent-plan / killed / review
//     / error / failing-checks are all documented as genuinely actionable.
//   - finished-run is the deliberate policy floor (urgency 45): a completed
//     long-run is worth a glance but is the SOFTEST attention reason. We label
//     one finished-run RELEVANT (a run that actually produced something to
//     review) and one NOISE (a trivial/already-seen completion) so the reason's
//     precision reflects that mixed reality rather than an all-or-nothing 100%.
//   - custom (user-configured thresholds) is opt-in, so when it fires it is by
//     definition wanted -> RELEVANT.
//
// True negatives (WantReason == ReasonNone) are healthy/active/parked projects
// that MUST stay out of attention -- they make precision meaningful (without
// them a policy that flags everything scores 100% precision).
//
// Timestamps use ago(...) so a "stalled" case stays aged past the model-tiered
// window and a "fresh/parked" case stays inside it, deterministically, on every
// run.
var AttnCorpus = buildAttnCorpus()

func boolPtr(b bool) *bool { return &b }
func intPtr(n int) *int    { return &n }

func buildAttnCorpus() []AttnCase {
	var cases []AttnCase

	// ---- approvals (urgency 100): a blocked Allow/Deny gate. Always actionable.
	cases = append(cases,
		AttnCase{
			Name:       "approvals/blocked-bash-gate",
			Project:    project.Project{Name: "api", PendingApprovals: 1},
			WantReason: ReasonApprovals, Relevant: true,
			Note: "a chat is blocked mid-turn on Allow/Deny -- you must answer",
		},
		AttnCase{
			Name:       "approvals/multiple-gates",
			Project:    project.Project{Name: "web", PendingApprovals: 3},
			WantReason: ReasonApprovals, Relevant: true,
			Note: "three tool gates pending; the turn cannot proceed",
		},
	)

	// ---- stalled (urgency 90): you spoke last, the agent went silent past the
	// model-tiered window. Actionable (nudge it). The parked cases below (agent
	// spoke last / waiting on you) are deliberately NOT stalled -- they are true
	// negatives that prove the audit's #1 fix (parked != stalled) still holds.
	cases = append(cases,
		AttnCase{
			Name: "stalled/you-spoke-agent-silent",
			Project: project.Project{Name: "backend", Claude: &project.ClaudeStatus{
				LastRole: "user", LastTurnAt: ago(45 * time.Minute), LastModel: "claude-sonnet-4",
				OwnedSession: "sess-1",
			}},
			WantReason: ReasonStalled, Relevant: true,
			Note: "you asked, sonnet has been silent 45m (> 30m window) -- likely wedged",
		},
		AttnCase{
			Name: "stalled/haiku-silent-sooner",
			Project: project.Project{Name: "docs", Claude: &project.ClaudeStatus{
				LastRole: "user", LastTurnAt: ago(20 * time.Minute), LastModel: "claude-haiku",
			}},
			WantReason: ReasonStalled, Relevant: true,
			Note: "a fast model silent 20m (> 15m haiku tier) is suspicious",
		},
	)

	// ---- monitor-down (urgency 80): a service down 3+ consecutive checks.
	// Actionable. A 2x-down blip is NOT attention (transient) -> true negative.
	cases = append(cases,
		AttnCase{
			Name: "monitor-down/service-3x",
			Project: project.Project{Name: "site", Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 4,
			}},
			WantReason: ReasonMonitorDown, Relevant: true,
			Note: "the production site is down 4 checks running -- page-worthy",
		},
	)

	// ---- vuln-critical (urgency 78): the last dependency scan found a
	// critical/high CVE in a shipped dependency. Actionable -- a known
	// critical CVE in a dependency you ship is page-worthy. A scan with only
	// medium/low findings is NOT attention (visible-but-quiet) -> true negative.
	cases = append(cases,
		AttnCase{
			Name: "vuln-critical/high-cve",
			Project: project.Project{Name: "api", Vuln: &project.VulnInfo{
				Critical: 1, High: 2, Total: 3,
			}},
			WantReason: ReasonVulnCritical, Relevant: true,
			Note: "a critical + two high CVEs in declared deps -- fix or accept before ship",
		},
		AttnCase{
			Name: "vuln-critical/medium-only-quiet",
			Project: project.Project{Name: "docs-site", Vuln: &project.VulnInfo{
				Medium: 3, Low: 1, Total: 4,
			}},
			WantReason: ReasonNone,
			Note:       "only medium/low findings -- reported but never page-worthy (burst vs storm)",
		},
	)

	// ---- codescan-high-severity (urgency 77): the last code-content
	// security pattern scan found a critical/high dangerous pattern (eval
	// injection, unsafe deserialization, shell injection, ...) in the
	// project's OWN source. Actionable the same way a critical/high CVE is.
	// A scan with only medium/low findings stays quiet (burst vs storm).
	cases = append(cases,
		AttnCase{
			Name: "codescan/critical-eval-injection",
			Project: project.Project{Name: "api", CodeScan: &project.CodeScanInfo{
				Critical: 1, High: 2, Total: 3,
			}},
			WantReason: ReasonCodeScan, Relevant: true,
			Note: "a critical shell-injection pattern plus two high findings in the project's own code",
		},
		AttnCase{
			Name: "codescan/medium-only-quiet",
			Project: project.Project{Name: "docs-site", CodeScan: &project.CodeScanInfo{
				Medium: 2, Total: 2,
			}},
			WantReason: ReasonNone,
			Note:       "only medium findings (e.g. weak crypto) -- reported but never page-worthy",
		},
	)

	// ---- links (urgency 75): the last link-check found broken links.
	cases = append(cases,
		AttnCase{
			Name: "links/broken-found",
			Project: project.Project{Name: "blog", Links: &project.LinksInfo{
				OK: false, BrokenCount: 3,
			}},
			WantReason: ReasonLinks, Relevant: true,
			Note: "3 broken links found on the last check -- fixable",
		},
	)

	// ---- instruction-alerts (urgency 74): an agent's instruction file changed
	// during an agent run, install or third-party clone and is unaccepted.
	cases = append(cases,
		AttnCase{
			Name:       "instruction-alerts/agent-run-edit",
			Project:    project.Project{Name: "pathem", InstructionAlerts: 1},
			WantReason: ReasonInstructions, Relevant: true,
			Note: "an unattended run edited AGENTS.md -- review the diff, then accept",
		},
	)

	// ---- agent-plan (urgency 70): a plan awaiting your approve. Actionable.
	cases = append(cases,
		AttnCase{
			Name: "agent-plan/awaiting-approval",
			Project: project.Project{Name: "cli", Agent: &project.AgentStatus{
				Task: "add a flag", Phase: string(agents.AwaitingApproval), UpdatedAt: ago(2 * time.Minute),
			}},
			WantReason: ReasonAgentPlan, Relevant: true,
			Note: "the runner produced a plan; approve or reject it",
		},
		AttnCase{
			Name: "agent-plan/planned",
			Project: project.Project{Name: "tool", Agent: &project.AgentStatus{
				Task: "refactor", Phase: string(agents.Planned), UpdatedAt: ago(5 * time.Minute),
			}},
			WantReason: ReasonAgentPlan, Relevant: true,
			Note: "an ask produced a plan awaiting your approve",
		},
	)

	// ---- killed (urgency 65): a killed run to review the partial diff.
	cases = append(cases,
		AttnCase{
			Name: "killed/partial-diff",
			Project: project.Project{Name: "svc", Agent: &project.AgentStatus{
				Task: "migrate", Phase: string(agents.Killed), UpdatedAt: ago(10 * time.Minute),
			}},
			WantReason: ReasonKilled, Relevant: true,
			Note: "you killed a run; the partial diff needs a look",
		},
	)

	// ---- review (urgency 60): a PR requesting your review.
	cases = append(cases,
		AttnCase{
			Name: "review/pr-awaiting-me",
			Project: project.Project{Name: "core", GH: &project.GHStatus{
				AwaitingMyReview: 2, OpenPRs: 5,
			}},
			WantReason: ReasonReview, Relevant: true,
			Note: "2 PRs request your review",
		},
	)

	// ---- error (urgency 55): a source-level error. Actionable (debug it).
	cases = append(cases,
		AttnCase{
			Name:       "error/source-error",
			Project:    project.Project{Name: "worker", Error: "check runner crashed"},
			WantReason: ReasonError, Relevant: true,
			Note: "an error string is set -- something broke",
		},
	)

	// ---- failing-checks (urgency 50): a periodic project whose checks failed.
	cases = append(cases,
		AttnCase{
			Name: "failing-checks/test-red",
			Project: project.Project{Name: "lib", IsPeriodic: true, CheckOK: boolPtr(false),
				CheckResults: []project.CheckResult{{Name: "test", OK: false}},
			},
			WantReason: ReasonFailingChecks, Relevant: true,
			Note: "the periodic test suite is red -- fix it",
		},
	)

	// ---- finished-run (urgency 45): the SOFTEST reason. One relevant (a real
	// result to review + queue next), one NOISE (a completion you'd ignore). This
	// deliberately makes finished-run's precision < 100% so the table shows the
	// reason mostly likely to be noise, honestly.
	cases = append(cases,
		AttnCase{
			Name:       "finished-run/result-to-review",
			Project:    project.Project{Name: "pipeline", LastCompletion: "run-42.log"},
			WantReason: ReasonFinishedRun, Relevant: true,
			Note: "a long-run finished with output worth reviewing before the next",
		},
		AttnCase{
			Name:       "finished-run/stale-completion",
			Project:    project.Project{Name: "cron", LastCompletion: "nightly.log"},
			WantReason: ReasonFinishedRun, Relevant: false,
			Note: "a routine completion you glance past every morning -- noise",
		},
	)

	// ---- workbench (urgency 40): an agent workbench holds commits to land.
	// Always RELEVANT: unlanded work needs a land (or a conflict resolved),
	// and in the automatic-lifecycle future it only persists when land is
	// blocked -- which is exactly when the user must act.
	cases = append(cases,
		AttnCase{
			Name:       "workbench/commits-to-land",
			Project:    project.Project{Name: "Commandem", UnlandedWorkbenches: []string{"codex"}},
			WantReason: ReasonWorkbench, Relevant: true,
			Note: "the codex workbench committed work that has not reached trunk",
		},
	)

	// ---- custom (urgency 30): user-configured thresholds. Opt-in => when it
	// fires it is wanted.
	cases = append(cases,
		AttnCase{
			Name: "custom/uncommitted-over-threshold",
			Project: project.Project{Name: "spike",
				AttentionRules: project.AttentionRules{MaxUncommittedFiles: 10},
				Git:            &project.GitStatus{Dirty: true, DirtyFileCount: 25, Branch: "main"},
			},
			WantReason: ReasonCustom, Relevant: true,
			Note: "you set a 10-file cap; 25 uncommitted files tripped it",
		},
	)

	// ---- TRUE NEGATIVES: must NOT enter attention. These give precision teeth.
	cases = append(cases,
		AttnCase{
			Name:       "negative/healthy-periodic",
			Project:    project.Project{Name: "green", IsPeriodic: true, CheckOK: boolPtr(true), CheckResults: []project.CheckResult{{Name: "test", OK: true}}},
			WantReason: ReasonNone,
			Note:       "a periodic project whose checks pass -- quiet, never attention",
		},
		AttnCase{
			Name: "negative/parked-agent-spoke-last",
			Project: project.Project{Name: "chatty", Claude: &project.ClaudeStatus{
				LastRole: "assistant", LastTurnAt: ago(2 * time.Hour), LastModel: "claude-sonnet-4",
			}},
			WantReason: ReasonNone,
			Note:       "agent replied and is waiting on you -- parked, deliberately NOT stalled",
		},
		AttnCase{
			Name: "negative/parked-waiting-input",
			Project: project.Project{Name: "live", Claude: &project.ClaudeStatus{
				WaitingInput: true, WaitingSince: ago(90 * time.Minute), LastRole: "user", LastTurnAt: ago(90 * time.Minute),
			}},
			WantReason: ReasonNone,
			Note:       "a live chat waiting for you to type -- active, not attention",
		},
		AttnCase{
			Name:       "negative/running-longrun",
			Project:    project.Project{Name: "training", RunningPID: intPtr(4242), RunningElapsed: "12m"},
			WantReason: ReasonNone,
			Note:       "a long-run in flight -- active, not actionable yet",
		},
		AttnCase{
			Name: "negative/agent-in-flight",
			Project: project.Project{Name: "auto", Agent: &project.AgentStatus{
				Task: "build", Phase: string(agents.Running), UpdatedAt: ago(1 * time.Minute),
			}},
			WantReason: ReasonNone,
			Note:       "an agent actively running -- active, not attention",
		},
		AttnCase{
			Name: "negative/monitor-blip-2x",
			Project: project.Project{Name: "flaky", Monitor: &project.MonitorInfo{
				Status: "down", ConsecutiveDown: 2,
			}},
			WantReason: ReasonNone,
			Note:       "down only 2 checks -- below the 3x threshold, a transient blip",
		},
		AttnCase{
			Name: "negative/links-hook-errored",
			Project: project.Project{Name: "site2", Links: &project.LinksInfo{
				OK: false, Errored: true,
			}},
			WantReason: ReasonNone,
			Note:       "the link-check hook failed to run -- not a finding, must not alarm",
		},
		AttnCase{
			Name: "negative/my-open-pr-no-review",
			Project: project.Project{Name: "mine", GH: &project.GHStatus{
				MyOpenPRs: 1, OpenPRs: 1,
			}},
			WantReason: ReasonNone,
			Note:       "your own open PR with no review requested of you -- not attention",
		},
	)

	// ---- attention exclusion (owner, 2026-10-20): a project carrying an
	// excluded tag (p.AttentionExcluded, resolved from attention_exclude_tags
	// upstream of Bucket) must NEVER enter attention, even while it holds a
	// condition that would otherwise page loudly. These are TRUE NEGATIVES
	// specifically because the condition they pair with WOULD fire without
	// the exclusion -- the strongest proof the exclusion actually suppresses
	// (not merely coexists with) an attention-worthy signal.
	cases = append(cases,
		AttnCase{
			Name: "exclusion/error-but-excluded",
			Project: project.Project{Name: "project0", Error: "Traceback (most recent call last): ...",
				AttentionExcluded: true, AttentionExcludedTag: "research-fixture",
			},
			WantReason: ReasonNone,
			Note:       "a raw traceback would normally page (ReasonError) -- the research-fixture tag mutes it",
		},
		AttnCase{
			Name: "exclusion/failing-checks-but-excluded",
			Project: project.Project{Name: "benchmark-spike-v2-a", IsPeriodic: true, CheckOK: boolPtr(false),
				CheckResults:      []project.CheckResult{{Name: "test", OK: false}},
				AttentionExcluded: true, AttentionExcludedTag: "research-fixture",
			},
			WantReason: ReasonNone,
			Note:       "a red periodic check would normally page (ReasonFailingChecks) -- excluded by tag instead",
		},
		AttnCase{
			Name: "exclusion/finished-run-but-excluded",
			Project: project.Project{Name: "benchmark-spike-v2-b", LastCompletion: "run-9.log",
				AttentionExcluded: true, AttentionExcludedTag: "research-fixture",
			},
			WantReason: ReasonNone,
			Note:       "a finished run would normally page (ReasonFinishedRun) -- excluded, so it resolves quiet instead",
		},
	)

	return cases
}
