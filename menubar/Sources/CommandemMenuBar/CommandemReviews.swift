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

    private struct ListEnvelope: Decodable { let reviews: [PR] }
    private struct ReviewEnvelope: Decodable {
        struct Finding: Decodable { let project: String; let findings: [String] }
        let reviews: [Finding]
    }

    static func list(commandemPath: String?) async -> [PR] {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["reviews", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(ListEnvelope.self, from: data)
        else { return [] }
        return env.reviews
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
