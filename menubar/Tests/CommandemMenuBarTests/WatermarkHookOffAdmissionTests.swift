import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class WatermarkHookOffAdmissionTests: XCTestCase {
    private actor Probe {
        struct Call: Equatable, Sendable {
            let path: String
            let args: [String]
            let timeout: TimeInterval
        }
        var calls: [Call] = []
        private var replies: [WatermarkHookSettingsModel.Reply]
        init(_ replies: [WatermarkHookSettingsModel.Reply]) { self.replies = replies }
        func capture(_ path: String, _ args: [String], _ timeout: TimeInterval) -> WatermarkHookSettingsModel.Reply {
            calls.append(.init(path: path, args: args, timeout: timeout))
            return replies.isEmpty ? .init(ok: false, output: "") : replies.removeFirst()
        }
    }

    private let cli = "/fixture/commandem"
    private let project = "fixture-off-admission"
    private var statusArgs: [String] { ["plugins", "hook", "status", project, "--json"] }
    private var offArgs: [String] { ["plugins", "hook", "mode", project, "off", "--json"] }

    private func status(mode: String, unavailable: Bool, bound: Bool) throws -> WatermarkHookSettingsModel.Reply {
        var fields: [String: Any] = [
            "schema_version": 1, "project_root": "/fixture/off-workspace",
            "mode": mode, "state": unavailable ? "unavailable" : "off",
            "reason": unavailable ? "bound source or interpreter changed; rebind explicitly" : "no local bundle bound",
            "supported_agents": ["claude"],
            "coverage_note": "macOS interactive Claude file tools only; exact physical folder"
        ]
        if bound {
            fields["bundle_path"] = "/fixture/reviewed-checkout"
            fields["bundle_sha256"] = String(repeating: "a", count: 64)
            fields["python_path"] = "/fixture/python3"
        }
        let bytes = try JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys])
        return .init(ok: true, output: String(decoding: bytes, as: UTF8.self))
    }

    private func model(_ probe: Probe) -> WatermarkHookSettingsModel {
        WatermarkHookSettingsModel(project: project, commandemPath: cli,
            capture: { path, args, timeout in await probe.capture(path, args, timeout) })
    }

    func testOffRequiresExistingBindingAndAllowsUnavailableBoundStop() async throws {
        // Healthy opposite: changed source pins must not prevent disabling an
        // existing binding. This mirrors SetMode's deliberate Off exception.
        let boundProbe = Probe([
            try status(mode: "check", unavailable: true, bound: true),
            .init(ok: true, output: "ignored mutation body"),
            try status(mode: "off", unavailable: true, bound: true)
        ])
        let bound = model(boundProbe)
        await bound.load()
        XCTAssertEqual(bound.status?.mode, .check)
        XCTAssertEqual(bound.status?.state, .unavailable)
        XCTAssertTrue(bound.status?.hasBinding == true)
        XCTAssertFalse(bound.canApply, "unavailable pins cannot enable Check")
        bound.desiredMode = .off
        XCTAssertTrue(bound.canApply, "Off must remain possible for an existing unavailable binding")
        await bound.requestApply()
        let boundCalls = await boundProbe.calls
        XCTAssertEqual(boundCalls, [
            .init(path: cli, args: statusArgs, timeout: 10),
            .init(path: cli, args: offArgs, timeout: 10),
            .init(path: cli, args: statusArgs, timeout: 10)
        ])
        XCTAssertEqual(bound.status?.mode, .off)
        XCTAssertEqual(bound.status?.state, .unavailable)

        // Tripwire: no binding is already Off. Selecting Off must not offer or
        // deliver a mutation that the backend necessarily refuses.
        let unboundProbe = Probe([try status(mode: "off", unavailable: false, bound: false)])
        let unbound = model(unboundProbe)
        await unbound.load()
        XCTAssertEqual(unbound.status?.mode, .off)
        XCTAssertFalse(unbound.status?.hasBinding == true)
        unbound.desiredMode = .off
        XCTAssertFalse(unbound.canApply, "unbound Off cannot be applied")
        await unbound.requestApply()
        let unboundCalls = await unboundProbe.calls
        XCTAssertEqual(unboundCalls, [.init(path: cli, args: statusArgs, timeout: 10)],
            "unbound Off must retain the status-only call journal")
    }
}
