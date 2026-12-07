import Foundation

// CommandemReviews backs the app's peer-review inbox: it reads the cross-project
// PR list (`commandem reviews --json`), pulls a PR's diff and an AI review on
// demand (`commandem pr --diff`, `commandem review --pr --execute --json`), and
// dispatches the outward-facing actions (`commandem pr --approve/--merge/...`).
// Pure transport -- the Go side owns gh + the LLM; the app renders + triggers.
enum CommandemReviews {
    struct PR: Decodable, Identifiable, Hashable {
        let project: String
        let workingDir: String
        let number: Int
        let title: String
        let url: String
        let author: String
        let age: String
        let baseRefName: String
        let headRefName: String

        var id: String { "\(project)#\(number)" }

        enum CodingKeys: String, CodingKey {
            case project, number, title, url, author, age
            case workingDir = "working_dir"
            case baseRefName = "base_ref_name"
            case headRefName = "head_ref_name"
        }
    }

    /// `{"reviews": [...] | null, "total": N}`. A missing `reviews` key is a
    /// contract error (reported as a failed load), never "no PRs"; an explicit
    /// null is the legitimate empty list.
    private struct ListEnvelope: Decodable {
        let reviews: [PR]
        private enum CodingKeys: String, CodingKey { case reviews }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            if try c.decodeNil(forKey: .reviews) { reviews = [] } else { reviews = try c.decode([PR].self, forKey: .reviews) }
        }
    }
    private struct ReviewEnvelope: Decodable {
        struct Finding: Decodable { let project: String; let findings: [String] }
        let reviews: [Finding]
    }

    /// A load either succeeded (possibly with zero PRs) or FAILED with a reason.
    /// Failure is never collapsed into an empty list: "no PRs awaiting you" and
    /// "the list could not be read" are different statements.
    enum ListOutcome: Equatable {
        case loaded([PR])
        case failed(String)
    }

    /// The words `commandem reviews` prints when gh is not on PATH (Go owns the text).
    static let ghMissingPhrase = "GitHub CLI (gh) is not installed"

    /// The `gh` fan-out behind `reviews --json` visits every registered
    /// project; bound it so a wedged `gh` cannot leave the pane loading forever.
    static let listTimeout: TimeInterval = 90

    static func listOutcome(commandemPath: String?, timeout: TimeInterval = listTimeout) async -> ListOutcome {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["reviews", "--json"], timeout: timeout)
        return outcome(ok: r.ok, output: r.output, detail: r.combined)
    }

    /// Pure classification of one `reviews --json` run (unit-tested).
    static func outcome(ok: Bool, output: String, detail: String) -> ListOutcome {
        guard ok else {
            let d = detail.trimmingCharacters(in: .whitespacesAndNewlines)
            return .failed(d.isEmpty ? "The review list command failed." : String(d.prefix(300)))
        }
        guard let data = output.data(using: .utf8),
              let env = try? JSONDecoder().decode(ListEnvelope.self, from: data)
        else { return .failed("The review list was not valid JSON (the app and CLI may disagree on its shape).") }
        return .loaded(env.reviews)
    }

    static func diff(commandemPath: String?, project: String, number: Int) async -> String {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["pr", project, "--number", String(number), "--diff"])
        return r.ok ? r.output : (r.combined.isEmpty ? "(couldn't load the PR diff)" : r.combined)
    }

    // aiReview runs the PR-targeted AI review and returns its findings.
    static func aiReview(commandemPath: String?, project: String, number: Int) async -> [String] {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["review", project, "--pr", String(number), "--execute", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(ReviewEnvelope.self, from: data),
              let first = env.reviews.first
        else {
            return [r.combined.isEmpty ? "AI review failed." : r.combined]
        }
        return first.findings
    }

    struct ActionResult { let ok: Bool; let message: String }

    enum Action { case approve, requestChanges, comment, merge }

    // act dispatches an outward-facing PR action. The dialog IS the
    // confirmation, so it passes --yes to skip the CLI's own prompt.
    static func act(commandemPath: String?, project: String, number: Int,
                    action: Action, body: String? = nil) async -> ActionResult {
        var args = ["pr", project, "--number", String(number), "--yes"]
        switch action {
        case .approve: args += ["--approve"]
        case .merge: args += ["--merge"]
        case .requestChanges:
            args += ["--request-changes"]
            if let body, !body.isEmpty { args += ["--comment", body] }
        case .comment:
            args += ["--comment", body ?? ""]
        }
        let r = await CommandemExec.capture(commandemPath: commandemPath, args)
        return ActionResult(ok: r.ok, message: r.combined)
    }
}
