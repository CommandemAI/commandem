import Foundation

// Only stdout/exit cross this adapter boundary. Arbitrary stderr/combined
// output can quote the draft and is never eligible for UI status or logs.
struct SettingsFileCommandResult {
    let exitCode: Int32
    let stdout: Data
}

@MainActor
struct SettingsFileDraftCLI {
    typealias Capture = @MainActor ([String], String?, TimeInterval) async -> SettingsFileCommandResult
    let capture: Capture
    private let maximumDraftBytes = 16 << 20
    private let maximumRuntimeBytes = 64 << 20
    private struct ValidationEnvelope: Decodable {
        let schema_version: Int
        struct Validation: Decodable { let valid: Bool; let code: String }
        let validation: Validation
    }
    func validate(_ text: String) async -> SettingsFileDraftValidation {
        guard text.utf8.count <= maximumDraftBytes else { return .rejected(.tooLarge) }
        let result = await capture(["prefs", "--validate-stdin", "--json"], text, 15)
        guard result.stdout.count <= 4096,
              let decoded = try? JSONDecoder().decode(ValidationEnvelope.self, from: result.stdout),
              decoded.schema_version == 1 else { return .rejected(.validationUnavailable) }
        if decoded.validation.valid {
            return result.exitCode == 0 && decoded.validation.code == "valid"
                ? .valid : .rejected(.validationUnavailable)
        }
        guard result.exitCode == 1 else { return .rejected(.validationUnavailable) }
        switch decoded.validation.code {
        case "invalid_toml": return .rejected(.invalidTOML)
        case "invalid_values": return .rejected(.invalidValues)
        case "draft_too_large": return .rejected(.tooLarge)
        default: return .rejected(.validationUnavailable)
        }
    }
    func runtimeJSON() async throws -> Data {
        let result = await capture(["prefs", "--json"], nil, 15)
        guard result.exitCode == 0, !result.stdout.isEmpty,
              result.stdout.count <= maximumRuntimeBytes else { throw SettingsFileDraftFailure.applyFailed }
        return result.stdout // The synchronous one-way adopter decodes fully before any mirror write.
    }
}
