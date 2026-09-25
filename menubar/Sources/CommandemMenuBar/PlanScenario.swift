import Foundation

/// A local, reviewable overlay on canonical roadmap Missions. The document
/// stores the value observed when a field was first staged (`before`) and the
/// proposed value (`after`), which makes external edits detectable before an
/// apply or undo. It never becomes another task database.
struct PlanScenarioDocument: Codable, Equatable {
    var schemaVersion = 1
    var changes: [PlanScenarioChange] = []
    var undo: [PlanScenarioChange] = []

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case changes, undo
    }

    @discardableResult
    mutating func stage(_ mutation: PlanMutation,
                        for mission: CommandemRoadmapBoard.Mission) -> PlanScenarioStageResult {
        guard let id = mission.missionID,
              let field = PlanScenarioField(mutation: mutation),
              let after = field.value(from: mutation) else { return .unsupported }
        let key = "\(mission.ref)|\(field.rawValue)"
        let prior = changes.first(where: { $0.id == key })
        let before = prior?.before ?? field.value(in: mission)
        changes.removeAll { $0.id == key }
        if before != after {
            changes.append(.init(project: mission.project, missionID: id,
                                 missionRef: mission.ref, field: field,
                                 before: before, after: after))
            changes.sort { $0.id < $1.id }
            return .staged
        }
        return .removed
    }

    func projecting(_ missions: [CommandemRoadmapBoard.Mission]) -> [CommandemRoadmapBoard.Mission] {
        var state = PlanState(missions: missions, committed: [])
        for change in changes {
            guard let mission = state.missions.first(where: { $0.ref == change.missionRef }),
                  let mutation = change.field.mutation(for: change.after) else { continue }
            state = mutation.apply(to: state, missionKey: mission.id)
        }
        return state.missions
    }

    func reviews(against missions: [CommandemRoadmapBoard.Mission]) -> [PlanScenarioReview] {
        var byRef: [String: CommandemRoadmapBoard.Mission] = [:]
        for mission in missions { byRef[mission.ref] = mission }
        return changes.map { change in
            guard let mission = byRef[change.missionRef] else {
                return PlanScenarioReview(change: change, state: .missing)
            }
            let current = change.field.value(in: mission)
            if current == change.after { return .init(change: change, state: .alreadyApplied) }
            if current == change.before { return .init(change: change, state: .ready) }
            return .init(change: change, state: .conflict)
        }
    }

    mutating func recordApply(applied: [PlanScenarioChange],
                              alreadyAppliedIDs: Set<String>) {
        let completed = Set(applied.map(\.id)).union(alreadyAppliedIDs)
        changes.removeAll { completed.contains($0.id) }
        undo = applied.map { $0.reversed() }
    }

    mutating func recordUndo(restoredIDs: Set<String>) {
        undo.removeAll { restoredIDs.contains($0.id) }
    }
}

enum PlanScenarioStageResult: Equatable {
    case staged
    case removed
    case unsupported
}

struct PlanScenarioChange: Codable, Identifiable, Equatable {
    let project: String
    let missionID: String
    let missionRef: String
    let field: PlanScenarioField
    let before: PlanScenarioValue
    let after: PlanScenarioValue

    var id: String { "\(missionRef)|\(field.rawValue)" }

    enum CodingKeys: String, CodingKey {
        case project
        case missionID = "mission_id"
        case missionRef = "mission_ref"
        case field, before, after
    }

    func reversed() -> Self {
        .init(project: project, missionID: missionID, missionRef: missionRef,
              field: field, before: after, after: before)
    }
}

enum PlanScenarioValue: Codable, Equatable {
    case text(String?)
    case integer(Int?)
    case list([String])

    var display: String {
        switch self {
        case .text(let value): return value ?? "None"
        case .integer(let value): return value.map(String.init) ?? "None"
        case .list(let values): return values.isEmpty ? "None" : values.joined(separator: ", ")
        }
    }
}

enum PlanScenarioField: String, Codable, CaseIterable {
    case title, status, due, priority, estimate
    case plannedStart = "planned_start"
    case plannedEnd = "planned_end"
    case dependencies

    init?(mutation: PlanMutation) {
        switch mutation {
        case .title: self = .title
        case .status: self = .status
        case .due: self = .due
        case .priority: self = .priority
        case .estimate: self = .estimate
        case .plannedStart: self = .plannedStart
        case .plannedEnd: self = .plannedEnd
        case .dependencies: self = .dependencies
        case .supports, .commitment: return nil
        }
    }

    func value(in mission: CommandemRoadmapBoard.Mission) -> PlanScenarioValue {
        switch self {
        case .title: return .text(mission.title)
        case .status: return .text(mission.status)
        case .due: return .text(mission.due)
        case .priority: return .integer(mission.priority)
        case .estimate: return .text(mission.estimate)
        case .plannedStart: return .text(mission.plannedStart)
        case .plannedEnd: return .text(mission.plannedEnd)
        case .dependencies: return .list(mission.dependsOn)
        }
    }

    func value(from mutation: PlanMutation) -> PlanScenarioValue? {
        switch (self, mutation) {
        case (.title, .title(let value)), (.status, .status(let value)):
            return .text(value)
        case (.due, .due(let value)), (.estimate, .estimate(let value)),
             (.plannedStart, .plannedStart(let value)), (.plannedEnd, .plannedEnd(let value)):
            return .text(value)
        case (.priority, .priority(let value)): return .integer(value)
        case (.dependencies, .dependencies(let value)): return .list(value)
        default: return nil
        }
    }

    func mutation(for value: PlanScenarioValue) -> PlanMutation? {
        switch (self, value) {
        case (.title, .text(let value)): return value.map(PlanMutation.title)
        case (.status, .text(let value)): return value.map(PlanMutation.status)
        case (.due, .text(let value)): return .due(value)
        case (.priority, .integer(let value)): return .priority(value)
        case (.estimate, .text(let value)): return .estimate(value)
        case (.plannedStart, .text(let value)): return .plannedStart(value)
        case (.plannedEnd, .text(let value)): return .plannedEnd(value)
        case (.dependencies, .list(let value)): return .dependencies(value)
        default: return nil
        }
    }
}

struct PlanScenarioReview: Identifiable, Equatable {
    enum State: String { case ready, alreadyApplied = "already applied", conflict, missing }
    let change: PlanScenarioChange
    let state: State
    var id: String { change.id }
}

enum PlanScenarioStore {
    static func defaultURL(fileManager: FileManager = .default) -> URL {
        let support = fileManager.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSHomeDirectory()).appendingPathComponent("Library/Application Support")
        return support.appendingPathComponent("commandem/plan-scenario.json")
    }

    static func load(from url: URL = defaultURL()) throws -> PlanScenarioDocument {
        guard FileManager.default.fileExists(atPath: url.path) else {
            return PlanScenarioDocument()
        }
        let data = try Data(contentsOf: url)
        let value = try JSONDecoder().decode(PlanScenarioDocument.self, from: data)
        guard value.schemaVersion == 1 else {
            throw CocoaError(.fileReadCorruptFile,
                             userInfo: [NSLocalizedDescriptionKey:
                                "Unsupported Plan scenario schema \(value.schemaVersion)."])
        }
        return value
    }

    static func save(_ document: PlanScenarioDocument, to url: URL = defaultURL()) throws {
        let fm = FileManager.default
        try fm.createDirectory(at: url.deletingLastPathComponent(),
                               withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o700])
        try? fm.setAttributes([.posixPermissions: 0o700],
                              ofItemAtPath: url.deletingLastPathComponent().path)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        let data = try encoder.encode(document)
        let temp = url.deletingLastPathComponent()
            .appendingPathComponent(".\(url.lastPathComponent).\(UUID().uuidString).tmp")
        guard fm.createFile(atPath: temp.path, contents: data,
                            attributes: [.posixPermissions: 0o600]) else {
            throw CocoaError(.fileWriteUnknown)
        }
        do {
            if fm.fileExists(atPath: url.path) {
                _ = try fm.replaceItemAt(url, withItemAt: temp)
            } else {
                try fm.moveItem(at: temp, to: url)
            }
            try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
        } catch {
            try? fm.removeItem(at: temp)
            throw error
        }
    }
}
