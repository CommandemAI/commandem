#if DEBUG
import Foundation

/// Harness-only fixture for the Run Reports pane (Snapshot / LiveSnapshot):
/// invented runs, so no number here comes from the owner's receipts.jsonl.
enum RunPaneFixture {
    static let receipts: [ReceiptJSON] = makeReceipts(count: 12)

    static func makeReceipts(count: Int) -> [ReceiptJSON] {
        let projects: [String] = ["Commandem", "Nimbus", "Docs Site", "Data Pipeline"]
        let reasons: [String] = ["done", "verified", "error", "quota_exhausted", "max-turns", "done"]
        var out: [ReceiptJSON] = []
        for i in 0..<count {
            let even: Bool = i % 2 == 0
            let hasBranch: Bool = i % 3 == 0
            let cost: Double? = i % 5 == 0 ? nil : 0.4 + Double(i) * 0.37
            let stat: String? = hasBranch ? "\(i + 2) files changed, \(40 + i * 7) insertions(+)" : nil
            let finished: String = String(format: "2026-11-%02dT%02d:%02d:00Z", 1 + (i / 24) % 28, i % 24, (i * 7) % 60)
            let r = ReceiptJSON(
                project: projects[i % 4],
                task: "fixture task \(i + 1): tighten the retry path and its test",
                kind: hasBranch ? "op" : "autopilot",
                agent: even ? "claude" : "codex",
                model: even ? "sonnet" : "gpt-6",
                effort: "medium",
                account: i % 4 == 0 ? "work" : nil,
                reason: reasons[i % 6],
                turns: 4 + i,
                cost_usd: cost,
                duration_s: 90 + i * 41,
                verify_fails: i % 4 == 2 ? 1 : 0,
                run_id: "fx-run-\(i + 1)",
                branch: hasBranch ? "agent/fixture-\(i + 1)" : nil,
                diff_stat: stat,
                graded: i % 6 == 0 ? "pass" : nil,
                finished_at: finished)
            out.append(r)
        }
        return out
    }

    static let economics = ReceiptEconomicsJSON(
        runs: 12, cost_usd: 31.4, cost_reported_runs: 9, cost_unknown_runs: 3, turns: 126,
        input_tokens: 2_400_000, output_tokens: 310_000, token_reported_runs: 10, token_unknown_runs: 2,
        duration_s: 5400, completed: 8, verify_fails: 3, quota_exhausted: 1)

    static let groups: [ReceiptGroupJSON] = [
        ReceiptGroupJSON(agent: "claude", account: "work", model: "sonnet", effort: "medium", attribution: "known",
                         runs: 7, cost_usd: 19.0, cost_reported_runs: 5, cost_unknown_runs: 2, turns: 70,
                         input_tokens: 1_500_000, output_tokens: 190_000, token_reported_runs: 6,
                         token_unknown_runs: 1, duration_s: 3000, completed: 5, verify_fails: 2, quota_exhausted: 1),
        ReceiptGroupJSON(agent: "codex", account: nil, model: "gpt-6", effort: "medium", attribution: "known",
                         runs: 5, cost_usd: 12.4, cost_reported_runs: 4, cost_unknown_runs: 1, turns: 56,
                         input_tokens: 900_000, output_tokens: 120_000, token_reported_runs: 4,
                         token_unknown_runs: 1, duration_s: 2400, completed: 3, verify_fails: 1, quota_exhausted: 0),
    ]

    static var parsed: ReceiptsLoad.Parsed {
        ReceiptsLoad.Parsed(receipts: receipts, economics: economics,
                            groups: ReceiptGroupsPayload(groups: groups, economics: economics), error: nil)
    }

    /// A larger fixture for the render probes (100 matches a real 30-day window).
    static func parsed(count: Int) -> ReceiptsLoad.Parsed {
        ReceiptsLoad.Parsed(receipts: makeReceipts(count: count), economics: economics,
                            groups: ReceiptGroupsPayload(groups: groups, economics: economics), error: nil)
    }

    static var failed: ReceiptsLoad.Parsed {
        ReceiptsLoad.Parsed(receipts: nil, economics: nil, groups: nil,
                            error: "The read timed out after 30 seconds.")
    }
}
#endif
