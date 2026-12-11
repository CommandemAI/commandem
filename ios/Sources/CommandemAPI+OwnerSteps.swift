import Foundation

// Owner steps on the phone (Mission m-2504fcf6; design: docs/design-owner-steps-mobile.md).
// GET /api/steps lists the open steps; POST /api/steps/answer picks an option by
// its 1-based index plus the server's options_hash, never by text; POST
// /api/steps/done closes a task step. Wire shapes: contract/schema/owner_steps.v1.json,
// owner_step_answer_request.v1.json, owner_step_answer_response.v1.json,
// owner_step_done_request.v1.json. The shell renders and posts; ordering, the
// option list and the stale-hash check all stay on the Mac.

/// One open owner step as a paired phone sees it.
struct OwnerStep: Decodable, Identifiable, Equatable {
    let id: String
    let project: String
    let taskId: String
    let missionId: String
    let missionTitle: String?
    let title: String
    let note: String?
    let options: [String]
    let optionsHash: String
    let kind: String
    let status: String
    let age: String?
    let askedBy: String?
    let answeredAt: String?

    /// What the row offers. The kind decides, never the option list: a decision
    /// whose options could not be read must not fall back to Done.
    enum Action: Equatable { case options, unreadableOptions, done, none }

    /// Answered on the Mac but still open (the server keeps it until closed):
    /// status "answered" or an answered_at stamp. Not the stale or incomplete
    /// flags the Mac queue computes: those are not on the wire row.
    var isAnswered: Bool { status == "answered" || !(answeredAt ?? "").isEmpty }

    var action: Action {
        if isAnswered { return .none }
        if kind == "decision" { return options.isEmpty ? .unreadableOptions : .options }
        return .done
    }

    init(id: String, project: String, taskId: String = "", missionId: String = "", missionTitle: String? = nil,
         title: String, note: String? = nil, options: [String] = [], optionsHash: String = "",
         kind: String, status: String, age: String? = nil, askedBy: String? = nil, answeredAt: String? = nil) {
        self.id = id; self.project = project; self.taskId = taskId; self.missionId = missionId
        self.missionTitle = missionTitle; self.title = title; self.note = note; self.options = options
        self.optionsHash = optionsHash; self.kind = kind; self.status = status; self.age = age
        self.askedBy = askedBy; self.answeredAt = answeredAt
    }

    private enum CodingKeys: String, CodingKey {
        case id, project, title, note, options, kind, status, age
        case taskId = "task_id", missionId = "mission_id", missionTitle = "mission_title"
        case optionsHash = "options_hash", askedBy = "asked_by", answeredAt = "answered_at"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        taskId = try c.decodeIfPresent(String.self, forKey: .taskId) ?? ""
        missionId = try c.decodeIfPresent(String.self, forKey: .missionId) ?? ""
        missionTitle = try c.decodeIfPresent(String.self, forKey: .missionTitle)
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        note = try c.decodeIfPresent(String.self, forKey: .note)
        // The schema allows null for an empty option list.
        options = try c.decodeIfPresent([String].self, forKey: .options) ?? []
        optionsHash = try c.decodeIfPresent(String.self, forKey: .optionsHash) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        age = try c.decodeIfPresent(String.self, forKey: .age)
        askedBy = try c.decodeIfPresent(String.self, forKey: .askedBy)
        answeredAt = try c.decodeIfPresent(String.self, forKey: .answeredAt)
    }
}

struct OwnerStepsResponse: Decodable, Equatable {
    let count: Int
    let awaiting: Int
    let nextId: String?
    let steps: [OwnerStep]

    private enum CodingKeys: String, CodingKey { case count, awaiting, steps, nextId = "next_id" }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        count = try c.decodeIfPresent(Int.self, forKey: .count) ?? 0
        awaiting = try c.decodeIfPresent(Int.self, forKey: .awaiting) ?? 0
        nextId = try c.decodeIfPresent(String.self, forKey: .nextId)
        steps = try c.decodeIfPresent([OwnerStep].self, forKey: .steps) ?? []
    }

    init(steps: [OwnerStep], awaiting: Int? = nil) {
        self.steps = steps
        count = steps.count
        self.awaiting = awaiting ?? steps.count
        nextId = steps.first?.id
    }
}

/// The answer and done response. `relay` is one of vocab.json owner_step_relay_statuses.
struct OwnerStepActionResult: Decodable, Equatable {
    let ok: Bool
    let id: String?
    let recorded: Bool
    let closed: Bool
    let relay: String?
    let error: String?

    private enum CodingKeys: String, CodingKey { case ok, id, recorded, closed, relay, error }

    init(ok: Bool = true, id: String? = nil, recorded: Bool = false, closed: Bool = false,
         relay: String? = nil, error: String? = nil) {
        self.ok = ok; self.id = id; self.recorded = recorded; self.closed = closed
        self.relay = relay; self.error = error
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        ok = try c.decodeIfPresent(Bool.self, forKey: .ok) ?? false
        id = try c.decodeIfPresent(String.self, forKey: .id)
        recorded = try c.decodeIfPresent(Bool.self, forKey: .recorded) ?? false
        closed = try c.decodeIfPresent(Bool.self, forKey: .closed) ?? false
        relay = try c.decodeIfPresent(String.self, forKey: .relay)
        error = try c.decodeIfPresent(String.self, forKey: .error)
    }
}

/// A refused write, carrying the server's own words.
enum OwnerStepError: LocalizedError, Equatable {
    /// 409: the option list changed under the phone. Reload the step and choose again.
    case optionsChanged(String)
    /// 403: dispatch is off on the Mac, or this device lacks the dispatch scope.
    case refused(String)

    var errorDescription: String? {
        switch self {
        case .optionsChanged(let m), .refused(let m): return m
        }
    }
}

extension CommandemAPI {
    func ownerSteps() async throws -> OwnerStepsResponse {
        if demo { return OwnerStepsResponse(steps: Self.demoOwnerSteps) }
        return try await get("/api/steps")
    }

    /// Answers a decision by its 1-based option index and the hash the phone read.
    func answerOwnerStep(_ step: OwnerStep, optionIndex: Int) async throws -> OwnerStepActionResult {
        if demo { return OwnerStepActionResult(id: step.id, recorded: true, relay: "staged") }
        return try await postOwnerStep("/api/steps/answer", body: [
            "id": step.id, "option_index": optionIndex, "options_hash": step.optionsHash,
        ])
    }

    func markOwnerStepDone(id: String) async throws -> OwnerStepActionResult {
        if demo { return OwnerStepActionResult(id: id, closed: true) }
        return try await postOwnerStep("/api/steps/done", body: ["id": id])
    }

    private func postOwnerStep(_ path: String, body: [String: Any]) async throws -> OwnerStepActionResult {
        var base = baseURL.trimmingCharacters(in: .whitespaces)
        if base.hasSuffix("/") { base.removeLast() }
        guard let url = URL(string: base + path) else { throw APIError.badURL }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.timeoutInterval = 20
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONSerialization.data(withJSONObject: body)
        let (data, resp) = try await MobileTransport.data(for: req)
        guard let http = resp as? HTTPURLResponse else { throw APIError.message("No response from the server.") }
        let result = try? JSONDecoder().decode(OwnerStepActionResult.self, from: data)
        switch http.statusCode {
        case 200: return result ?? OwnerStepActionResult()
        case 401: throw APIError.status(401)
        case 403:
            throw OwnerStepError.refused(result?.error ?? "Answering is not enabled on this Mac.")
        case 409:
            throw OwnerStepError.optionsChanged(result?.error ?? "The options changed. Reload the step and choose again.")
        default:
            throw APIError.message(result?.error ?? "Request failed (\(http.statusCode)).")
        }
    }

    // Synthetic local illustration only; nothing leaves the phone in demo mode.
    static let demoOwnerSteps: [OwnerStep] = [
        OwnerStep(id: "demo-step-1", project: "Atlas", missionTitle: "Search that survives typos",
                  title: "Land the fuzzy-match fix?", note: "Branch agent/fuzzy is green.",
                  options: ["Land to main, no push", "Hold for my review", "Discard the branch"],
                  optionsHash: "demo-hash", kind: "decision", status: "asked", age: "12m", askedBy: "Coordinator"),
        OwnerStep(id: "demo-step-2", project: "Harbor", missionTitle: "Sign-in on the new Mac",
                  title: "Sign in to the new account", note: "Open Settings, then Accounts, then Add.",
                  kind: "task", status: "pending", age: "2h", askedBy: "Admiral"),
    ]
}
