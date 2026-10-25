import Foundation

/// App-internal completion metadata. It is never decoded from a CLI receipt.
enum CreatedProjectPostOpenHint: Equatable {
    case buildTaskStaged
}

struct CreatedProjectOpenTarget: Equatable {
    let directory: String
    let expectedName: String?
    let displayName: String
    let postOpenHint: CreatedProjectPostOpenHint?

    /// Successful `new` uses filepath.Abs with inherited process cwd. Normalize
    /// once at this action boundary, keeping generic request admission absolute.
    /// This does not assert physical/symlink identity.
    static func successfulCreation(directory: String, name: String,
                                   postOpenHint: CreatedProjectPostOpenHint? = nil) -> Self {
        .init(directory: URL(fileURLWithPath: directory).standardizedFileURL.path,
              expectedName: name, displayName: name, postOpenHint: postOpenHint)
    }

    init(directory: String, expectedName: String? = nil, displayName: String,
         postOpenHint: CreatedProjectPostOpenHint? = nil) {
        self.directory = directory
        self.expectedName = expectedName
        self.displayName = displayName
        self.postOpenHint = postOpenHint
    }
}

struct CreatedProjectOpenRequest: Equatable, Identifiable {
    let id: UUID
    let target: CreatedProjectOpenTarget
    let deadline: TimeInterval
}

struct CreatedProjectOpenDelivery: Equatable {
    let requestID: UUID
    let project: CommandemProject
}

enum CreatedProjectOpenFailure: Error, Equatable {
    case invalidDirectory, invalidExpectedName, ambiguousDirectory
    case nameMismatch, changedBeforeDelivery, timedOut

    var explanation: String {
        switch self {
        case .invalidDirectory: return "the project directory is invalid"
        case .invalidExpectedName: return "the expected project name is invalid"
        case .ambiguousDirectory: return "more than one registered project has that directory"
        case .nameMismatch: return "the registered project name does not match"
        case .changedBeforeDelivery: return "the project identity changed before opening"
        case .timedOut: return "the project did not become available within 10 seconds"
        }
    }
}

enum CreatedProjectOpenDecision: Equatable {
    case waiting
    case ready(CommandemProject)
    case refused(CreatedProjectOpenFailure)
}

/// Foundation-standardized directory/registry identity. No explicit realpath
/// resolution, preferences, process, fuzzy name lookup or tab policy belongs
/// to this reducer. Distinct filesystem aliases may remain distinct.
enum CreatedProjectOpenResolver {
    static func directory(_ raw: String) -> String? {
        guard !raw.isEmpty, (raw as NSString).isAbsolutePath else { return nil }
        return URL(fileURLWithPath: raw).standardizedFileURL.path
    }

    static func normalized(_ target: CreatedProjectOpenTarget)
        -> Result<CreatedProjectOpenTarget, CreatedProjectOpenFailure> {
        guard let root = directory(target.directory) else { return .failure(.invalidDirectory) }
        if let name = target.expectedName,
           name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return .failure(.invalidExpectedName)
        }
        return .success(.init(directory: root, expectedName: target.expectedName,
                              displayName: target.displayName, postOpenHint: target.postOpenHint))
    }

    static func resolve(_ target: CreatedProjectOpenTarget,
                        projects: [CommandemProject]) -> CreatedProjectOpenDecision {
        var match: CommandemProject?
        for project in projects where directory(project.workingDir) == target.directory {
            guard match == nil else { return .refused(.ambiguousDirectory) }
            match = project
        }
        guard let match else { return .waiting }
        if let name = target.expectedName, match.name != name { return .refused(.nameMismatch) }
        return .ready(match)
    }

    static func expired(_ request: CreatedProjectOpenRequest, now: TimeInterval) -> Bool {
        now >= request.deadline
    }
}

@MainActor
struct ActionFlash: Identifiable {
    let id: UUID
    let title: String
    let perform: () -> Void

    init(id: UUID = UUID(), title: String, perform: @escaping () -> Void) {
        self.id = id
        self.title = title
        self.perform = perform
    }
}

/// Backend receipt identity, never inferred from the selected manifest folder.
/// Unknown JSON fields are allowed; missing/blank/relative identity is refused.
struct CreatedProjectRegistrationReceipt: Decodable {
    struct Project: Decodable {
        let name: String
        let workingDir: String
        enum CodingKeys: String, CodingKey { case name; case workingDir = "working_dir" }
    }
    let project: Project

    static func target(from output: String) -> CreatedProjectOpenTarget? {
        guard let data = output.data(using: .utf8),
              let receipt = try? JSONDecoder().decode(Self.self, from: data),
              !receipt.project.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              let directory = CreatedProjectOpenResolver.directory(receipt.project.workingDir)
        else { return nil }
        return .init(directory: directory, expectedName: receipt.project.name,
                     displayName: receipt.project.name)
    }
}

/// Action-begin registry knowledge only; never fuzzy and never inferred from
/// a selected manifest directory. A known name covers an explicit repoint.
struct CreatedProjectRegistrationContext {
    private let names: Set<String>
    private let directories: Set<String>

    init(projects: [CommandemProject]) {
        names = Set(projects.map(\.name))
        directories = Set(projects.compactMap {
            CreatedProjectOpenResolver.directory(($0.workingDir as NSString).expandingTildeInPath)
        })
    }

    func wasKnown(_ target: CreatedProjectOpenTarget) -> Bool {
        target.expectedName.map(names.contains) == true || directories.contains(target.directory)
    }
}
