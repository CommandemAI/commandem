import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SettingsFileDraftCLITests: XCTestCase {
    private let valid = Data(#"{"schema_version":1,"validation":{"valid":true,"code":"valid"}}"#.utf8)
    private func isUnavailable(_ value: SettingsFileDraftValidation) -> Bool {
        if case .rejected(.validationUnavailable) = value { return true }
        return false
    }
    func testValidationCapturesExactStdinAndFixedArgv() async {
        var calls: [([String], String?, TimeInterval)] = []
        let expected = "lang = \"fr\"\n# exact draft\n"
        let cli = SettingsFileDraftCLI { args, stdin, timeout in
            calls.append((args, stdin, timeout))
            return SettingsFileCommandResult(exitCode: 0, stdout: self.valid)
        }
        let result = await cli.validate(expected)
        guard case .valid = result else { return XCTFail("Known valid JSON must admit") }
        XCTAssertEqual(calls.count, 1); XCTAssertEqual(calls[0].0, ["prefs", "--validate-stdin", "--json"])
        XCTAssertEqual(calls[0].1, expected); XCTAssertEqual(calls[0].2, 15)
    }
    func testMalformedWrongSchemaAndContradictoryRepliesNeverExposeCanary() async {
        let replies: [(Int32, Data)] = [
            (0, Data("PRIVATE_JSON_ERROR_CANARY".utf8)),
            (0, Data(#"{"schema_version":2,"validation":{"valid":true,"code":"valid"}}"#.utf8)),
            (1, valid),
            (0, Data(#"{"schema_version":1,"validation":{"valid":false,"code":"invalid_toml"}}"#.utf8)),
            (1, Data(#"{"schema_version":1,"validation":{"valid":false,"code":"PRIVATE_JSON_ERROR_CANARY"}}"#.utf8)),
            (0, Data("{}".utf8)),
        ]
        for (exit, body) in replies {
            let cli = SettingsFileDraftCLI { _, _, _ in SettingsFileCommandResult(exitCode: exit, stdout: body) }
            let result = await cli.validate("PRIVATE_DRAFT_CANARY")
            XCTAssertTrue(isUnavailable(result))
        }
        XCTAssertFalse(SettingsFileDraftFailure.validationUnavailable.localizedDescription.contains("CANARY"))
    }
    func testCategoricalRejectionsAndDraftSizeAdmission() async {
        let cli = SettingsFileDraftCLI { _, _, _ in
            SettingsFileCommandResult(exitCode: 1, stdout: Data(#"{"schema_version":1,"validation":{"valid":false,"code":"invalid_toml"}}"#.utf8))
        }
        let invalid = await cli.validate("lang = [")
        guard case .rejected(.invalidTOML) = invalid else { return XCTFail("Expected syntax category") }
        var calls = 0
        let bounded = SettingsFileDraftCLI { _, _, _ in calls += 1; return SettingsFileCommandResult(exitCode: 0, stdout: self.valid) }
        let result = await bounded.validate(String(repeating: "x", count: (16 << 20) + 1))
        guard case .rejected(.tooLarge) = result else { return XCTFail("Expected size admission") }
        XCTAssertEqual(calls, 0)
    }
    func testRuntimeRefetchHasNoStdinAndRequiresSuccessfulOutput() async throws {
        var seen: ([String], String?, TimeInterval)?
        let data = Data(#"{"settings":{}}"#.utf8)
        let cli = SettingsFileDraftCLI { args, stdin, timeout in
            seen = (args, stdin, timeout)
            return SettingsFileCommandResult(exitCode: 0, stdout: data)
        }
        let result = try await cli.runtimeJSON()
        XCTAssertEqual(result, data); XCTAssertEqual(seen?.0, ["prefs", "--json"]); XCTAssertNil(seen?.1)
        let bad = SettingsFileDraftCLI { _, _, _ in SettingsFileCommandResult(exitCode: -1, stdout: Data("PRIVATE_ERROR_CANARY".utf8)) }
        do { _ = try await bad.runtimeJSON(); XCTFail("Refetch failure must refuse") }
        catch { XCTAssertFalse(error.localizedDescription.contains("CANARY")) }
    }
}
