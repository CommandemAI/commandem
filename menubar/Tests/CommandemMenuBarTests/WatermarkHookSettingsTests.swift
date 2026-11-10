import XCTest
@testable import CommandemMenuBar

@MainActor
final class WatermarkHookSettingsTests: XCTestCase {
    private actor Probe {
        struct Call: Equatable, Sendable { let path: String; let args: [String]; let timeout: TimeInterval }
        var calls: [Call] = []
        var replies: [WatermarkHookSettingsModel.Reply]
        init(_ replies: [WatermarkHookSettingsModel.Reply]) { self.replies = replies }
        func capture(_ path: String, _ args: [String], _ timeout: TimeInterval) -> WatermarkHookSettingsModel.Reply {
            calls.append(Call(path: path, args: args, timeout: timeout))
            return replies.isEmpty ? .init(ok: false, output: "") : replies.removeFirst()
        }
    }
    private func reply(mode: String = "off", state: String = "off", bound: Bool = false) -> WatermarkHookSettingsModel.Reply {
        var fields: [String: Any] = ["schema_version": 1, "project_root": "/fixture/workspace-é",
            "mode": mode, "state": state, "reason": NSNull(),
            "bundle_path": NSNull(), "bundle_sha256": NSNull(), "python_path": NSNull(),
            "supported_agents": ["claude"], "coverage_note": "Interactive Claude Write/Edit only"]
        if bound {
            fields["bundle_path"] = "/fixture/reviewed checkout"
            fields["bundle_sha256"] = String(repeating: "a", count: 64)
            fields["python_path"] = "/fixture/python3"
        }
        let bytes = try! JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys])
        return .init(ok: true, output: String(decoding: bytes, as: UTF8.self))
    }
    private func model(_ probe: Probe, path: String? = "/fixture/commandem") -> WatermarkHookSettingsModel {
        WatermarkHookSettingsModel(project: "fixture-project-é", commandemPath: path,
            capture: { path, args, timeout in await probe.capture(path, args, timeout) })
    }
    private var statusArgs: [String] { ["plugins", "hook", "status", "fixture-project-é", "--json"] }
    func testConstructionIsInertAndOpeningLoadsExactlyOnce() async {
        let probe = Probe([reply()]), value = model(probe)
        let before = await probe.calls
        XCTAssertTrue(before.isEmpty)
        XCTAssertEqual(value.desiredMode, .check)
        XCTAssertFalse(value.canApply)
        await value.load(); await value.load()
        let calls = await probe.calls
        XCTAssertEqual(calls, [.init(path: "/fixture/commandem", args: statusArgs, timeout: 10)])
        XCTAssertEqual(value.status?.mode, .off)
        XCTAssertFalse(value.canApply, "unbound Check cannot be applied")
    }
    func testNilCLIAndClosedLifetimeNeverCapture() async {
        let probe = Probe([]), unavailable = model(probe, path: nil), closed = model(probe)
        await unavailable.load()
        closed.invalidate(); await closed.load()
        let calls = await probe.calls
        XCTAssertTrue(calls.isEmpty)
        XCTAssertNil(unavailable.status)
        XCTAssertNotNil(unavailable.message)
    }
    func testBindPinsOnlyExplicitPathsAndLeavesOffWithCheckDraft() async {
        let probe = Probe([reply(), .init(ok: true, output: "ignored write body"), reply(bound: true)])
        let value = model(probe)
        await value.load()
        await value.bind(bundle: "/fixture/reviewed checkout", python: "/fixture/python3")
        let calls = await probe.calls
        XCTAssertEqual(calls.map(\.args), [statusArgs,
            ["plugins", "hook", "bind", "fixture-project-é", "/fixture/reviewed checkout", "/fixture/python3", "--app-confirmed", "--json"], statusArgs])
        XCTAssertEqual(value.status?.mode, .off)
        XCTAssertEqual(value.desiredMode, .check)
        XCTAssertTrue(value.canApply)
        XCTAssertFalse(value.canBind(bundle: "relative", python: "/fixture/python3"))
    }
    func testCheckRequiresExplicitApplyAndRereadsActualStatus() async {
        let probe = Probe([reply(bound: true), .init(ok: true, output: ""), reply(mode: "check", state: "ready", bound: true)])
        let value = model(probe)
        await value.load()
        let before = await probe.calls
        XCTAssertEqual(before.count, 1)
        await value.requestApply()
        let calls = await probe.calls
        XCTAssertEqual(calls.map(\.args), [statusArgs,
            ["plugins", "hook", "mode", "fixture-project-é", "check", "--json"], statusArgs])
        XCTAssertEqual(value.status?.mode, .check)
    }
    func testCleanCancelDoesNotWriteAndConfirmationClaimsExactlyOneWrite() async {
        let probe = Probe([reply(bound: true), .init(ok: true, output: ""), reply(mode: "clean", state: "ready", bound: true)])
        let value = model(probe)
        await value.load()
        value.desiredMode = .clean
        await value.requestApply()
        XCTAssertTrue(value.awaitingCleanConfirmation)
        value.cancelClean()
        XCTAssertNil(value.confirmClean())
        let canceled = await probe.calls
        XCTAssertEqual(canceled.count, 1)
        await value.requestApply()
        let task = value.confirmClean()
        XCTAssertTrue(value.busy, "Clean owns busy synchronously before its task starts")
        XCTAssertFalse(value.canApply)
        XCTAssertFalse(value.canBind(bundle: "/fixture/second", python: "/fixture/python3"))
        value.cancelClean() // SwiftUI dismisses its binding after the button.
        await task?.value
        XCTAssertNil(value.confirmClean())
        let calls = await probe.calls
        XCTAssertEqual(calls.map(\.args), [statusArgs,
            ["plugins", "hook", "mode", "fixture-project-é", "clean", "--app-confirmed", "--json"], statusArgs])
        XCTAssertEqual(value.status?.mode, .clean)
    }
    func testInvalidOrFailedReadsStayUnavailable() async {
        let valid = reply()
        for bad in [WatermarkHookSettingsModel.Reply(ok: false, output: valid.output),
                    .init(ok: true, output: "{"),
                    .init(ok: true, output: valid.output.replacingOccurrences(of: "\"schema_version\":1", with: "\"schema_version\":2")),
                    .init(ok: true, output: valid.output.replacingOccurrences(of: "\"state\":\"off\"", with: "\"state\":\"future\"")),
                    .init(ok: true, output: String(repeating: " ", count: 65 * 1024))] {
            let value = model(Probe([bad]))
            await value.load()
            XCTAssertNil(value.status)
            XCTAssertFalse(value.canApply)
        }
    }
    func testFailedWriteStillRereadsButNeverClaimsConfirmedChange() async {
        let probe = Probe([reply(bound: true), .init(ok: false, output: ""), reply(mode: "check", state: "ready", bound: true)])
        let value = model(probe)
        await value.load(); await value.requestApply()
        let calls = await probe.calls
        XCTAssertEqual(calls.count, 3)
        XCTAssertEqual(calls.last?.args, statusArgs)
        XCTAssertNil(value.status)
        XCTAssertFalse(value.canApply)
        XCTAssertTrue(value.message?.contains("could not be confirmed") == true)
    }
    func testMissingBindingCannotEnableButOffRemainsExplicitlyAvailable() async {
        let probe = Probe([reply(mode: "check", state: "missing", bound: true),
            .init(ok: true, output: ""), reply(bound: true)])
        let value = model(probe)
        await value.load()
        XCTAssertFalse(value.canApply)
        value.desiredMode = .off
        XCTAssertTrue(value.canApply)
        await value.requestApply()
        XCTAssertEqual(value.status?.mode, .off)
        let calls = await probe.calls
        XCTAssertEqual(calls[1].args, ["plugins", "hook", "mode", "fixture-project-é", "off", "--json"])
    }
}
