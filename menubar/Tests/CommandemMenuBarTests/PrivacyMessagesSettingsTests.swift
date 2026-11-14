import XCTest
@testable import CommandemMenuBar

/// The "Personal data" control reads and writes only through the CLI, off the
/// render path. A recording capture stands in for it: no real settings file,
/// no real support directory and no defaults are touched.
@MainActor
final class PrivacyMessagesSettingsTests: XCTestCase {
    private final class FakeCLI {
        var calls: [[String]] = []
        var global: [String: String] = [:]
        var projects: [String: [String: String]] = [:]
        var failWrites = false

        func capture(_ path: String?, _ arguments: [String], _ timeout: TimeInterval) async -> CommandemExec.Result {
            calls.append(arguments)
            func ok(_ body: String) -> CommandemExec.Result { .init(ok: true, output: body, stderr: "", exitCode: 0) }
            let failed = CommandemExec.Result(ok: false, output: "", stderr: "commandem: refused", exitCode: 1)
            if arguments == ["prefs", "--json"] {
                var settings: [String: Any] = [:]
                for (key, value) in global { settings[key] = value }
                for (key, value) in projects where !value.isEmpty { settings[key + "_projects"] = value }
                let data = try! JSONSerialization.data(withJSONObject: ["path": "/synthetic", "settings": settings])
                return ok(String(decoding: data, as: UTF8.self))
            }
            if arguments.count == 4, arguments[0] == "privacy", arguments[1] == "show" {
                let project = arguments[2]
                func line(_ key: String) -> [String: String] {
                    if let rule = projects[key]?[project] { return ["rule": rule, "source": "project_setting"] }
                    if let rule = global[key] { return ["rule": rule, "source": "global_setting"] }
                    return ["rule": "label", "source": "default"]
                }
                let data = try! JSONSerialization.data(withJSONObject: ["effective": [
                    "owner_messages": line("privacy_owner_messages"),
                    "non_owner_content": line("privacy_other_messages"),
                ]])
                return ok(String(decoding: data, as: UTF8.self))
            }
            guard arguments.first == "prefs", arguments.count >= 3, !failWrites else { return failed }
            let key = arguments[1]
            if arguments[2] == "--clear" {
                projects[key]?[arguments[3]] = nil
            } else if arguments.count == 4 {
                projects[key, default: [:]][arguments[3]] = arguments[2]
            } else {
                global[key] = arguments[2]
            }
            return ok("")
        }
    }

    private func model(_ cli: FakeCLI) -> PrivacyMessagesSettingsModel {
        PrivacyMessagesSettingsModel(commandemPath: "/synthetic/commandem") { path, arguments, timeout in
            await cli.capture(path, arguments, timeout)
        }
    }

    func testDefaultIsLabelAndSendForBothRulesFromTheBuiltInDefault() async {
        let cli = FakeCLI()
        let settings = model(cli)
        XCTAssertFalse(settings.loaded)
        await settings.load()
        XCTAssertTrue(settings.loaded)
        for scope in PrivacyMessagesSettingsModel.Scope.allCases {
            XCTAssertEqual(settings.globalRule(scope), .label)
            XCTAssertEqual(settings.effective(scope), .init(rule: .label, source: .default))
            XCTAssertEqual(settings.effectiveSummary(scope), "In every project: Label and send, from the built-in default.")
        }
        XCTAssertEqual(cli.calls, [["prefs", "--json"]], "no project chosen: one read, no writes")
    }

    func testChoosingARuleWritesThroughPrefsAndReadsItBack() async {
        let cli = FakeCLI()
        let settings = model(cli)
        await settings.load()
        await settings.setGlobal(.owner, .ask)
        XCTAssertTrue(cli.calls.contains(["prefs", "privacy_owner_messages", "ask"]))
        XCTAssertEqual(settings.globalRule(.owner), .ask)
        XCTAssertEqual(settings.effective(.owner), .init(rule: .ask, source: .globalSetting))
        await settings.setGlobal(.other, .block)
        XCTAssertTrue(cli.calls.contains(["prefs", "privacy_other_messages", "block"]))
        XCTAssertEqual(settings.globalRule(.other), .block)
        XCTAssertEqual(settings.globalRule(.owner), .ask, "the two rules are independent")
        let writes = cli.calls.filter { $0.first == "prefs" && $0 != ["prefs", "--json"] }.count
        await settings.setGlobal(.other, .block)
        XCTAssertEqual(cli.calls.filter { $0.first == "prefs" && $0 != ["prefs", "--json"] }.count, writes,
                       "choosing the stored value writes nothing")
    }

    func testAProjectOverrideIsSetClearedAndReportedWithItsSource() async {
        let cli = FakeCLI()
        cli.global["privacy_owner_messages"] = "ask"
        let settings = model(cli)
        settings.project = "harbor-api"
        await settings.load()
        XCTAssertNil(settings.projectRule(.owner))
        XCTAssertEqual(settings.effective(.owner), .init(rule: .ask, source: .globalSetting))

        await settings.setProject(.owner, .block)
        XCTAssertTrue(cli.calls.contains(["prefs", "privacy_owner_messages", "block", "harbor-api"]))
        XCTAssertEqual(settings.projectRule(.owner), .block)
        XCTAssertEqual(settings.effective(.owner), .init(rule: .block, source: .projectSetting))
        XCTAssertEqual(settings.effectiveSummary(.owner), "In harbor-api: Block, from your setting for this project.")
        XCTAssertEqual(settings.globalRule(.owner), .ask, "an override does not change the rule for all projects")

        await settings.setProject(.owner, nil)
        XCTAssertTrue(cli.calls.contains(["prefs", "privacy_owner_messages", "--clear", "harbor-api"]))
        XCTAssertNil(settings.projectRule(.owner))
        XCTAssertEqual(settings.effective(.owner), .init(rule: .ask, source: .globalSetting))
    }

    func testAFailedWriteChangesNothingAndSaysSo() async {
        let cli = FakeCLI()
        let settings = model(cli)
        await settings.load()
        cli.failWrites = true
        await settings.setGlobal(.owner, .block)
        XCTAssertEqual(settings.globalRule(.owner), .label, "the control shows what is stored")
        XCTAssertEqual(settings.failure, "Could not save that choice. Nothing changed.")
        cli.failWrites = false
        await settings.setGlobal(.owner, .block)
        XCTAssertEqual(settings.globalRule(.owner), .block)
        XCTAssertNil(settings.failure)
    }

    func testUnreadableOutputIsAFailureNotADefault() async {
        let settings = PrivacyMessagesSettingsModel(commandemPath: nil) { _, _, _ in
            .init(ok: true, output: "not json", stderr: "", exitCode: 0)
        }
        await settings.load()
        XCTAssertEqual(settings.failure, "Could not read these settings. They are unchanged.")
        XCTAssertNil(PrivacyMessagesSettingsModel.parsePrefs("{}"))
        XCTAssertEqual(PrivacyMessagesSettingsModel.parseEffective(#"{"effective":{"owner_messages":{"rule":"future","source":"default"}}}"#), [:])
    }
}
