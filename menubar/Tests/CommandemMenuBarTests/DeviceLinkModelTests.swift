import XCTest
@testable import CommandemMenuBar

/// The Mac's device-linking toggle and cards, against a fake `commandem link`
/// and a fake account service. No process, Keychain, network or preference.
@MainActor
final class DeviceLinkModelTests: XCTestCase {
    final class FakeCLI: DeviceLinkCLI {
        var calls: [[String]] = []
        var enabled = false
        var macID = ""
        var failKeygen = false
        var waiting: [(String, String, String)] = []
        var extra = ""
        func run(_ args: [String]) async -> (ok: Bool, output: String) {
            calls.append(args)
            switch args.first ?? "" {
            case "status":
                return (true, #"{"link":{"schema_version":1,"enabled":\#(enabled),"signed_in":true,"service_url":"","account_id":"","mac_device_id":"\#(macID)"}}"#)
            case "pending":
                let rows = waiting.map { #"{"id":"\#($0.0)","name":"\#($0.1)","fingerprint":"\#($0.2)"\#(extra)}"# }.joined(separator: ",")
                return (true, #"{"requests":[\#(rows)]}"#)
            case "keygen":
                return failKeygen ? (false, "no") : (true, #"{"key":{"name":"Test Mac","public_key":"PUB","proof":"SIG","role":"mac"}}"#)
            case "config":
                if args.contains("--enable") { enabled = true; macID = "mac1" }
                if args.contains("--disable") { enabled = false }
                return (true, "{}")
            default:
                return (true, "{}")
            }
        }
    }

    final class Store: CommandemAccountTokenStore {
        var token: String? = "tok"
        func load() -> CommandemAccountStoredSession? { token.map { .init(token: $0, origin: "https://account.example.test") } }
        func save(_ token: String, origin: String) -> Bool { self.token = token; return true }
        func delete() { token = nil }
    }

    final class Remote: CommandemAccountTransport {
        var requests: [URLRequest] = []
        var registerStatus = 201
        func send(_ request: URLRequest) async throws -> (Data, Int) {
            requests.append(request)
            switch request.url?.path {
            case "/v1/me": return (Data(#"{"account":{"id":"acct1","email":"owner@example.org"}}"#.utf8), 200)
            case "/v1/devices": return (Data(#"{"schema_version":1,"device":{"id":"mac1"}}"#.utf8), registerStatus)
            default: return (Data(), 204)
            }
        }
    }

    private struct Web: CommandemAccountWebSession {
        func authenticate(url: URL, callbackScheme: String) async throws -> URL { throw URLError(.cancelled) }
    }

    private func rig(signedIn: Bool = true) async -> (DeviceLinkModel, FakeCLI, Remote, CommandemAccountModel) {
        let remote = Remote(), cli = FakeCLI(), store = Store()
        let account = CommandemAccountModel(service: URL(string: "https://account.example.test"), web: Web(), tokens: store, transport: remote)
        if signedIn { await account.restore() }
        return (DeviceLinkModel(account: account, cli: cli, macName: { "Test Mac" }), cli, remote, account)
    }

    func testOffByDefaultAndWaitingCardsAreOnlyReadWhenOn() async {
        let (model, cli, _, _) = await rig()
        await model.refresh()
        XCTAssertFalse(model.enabled)
        XCTAssertEqual(cli.calls.map { $0[0] }, ["status"], "off: nothing is asked for")
        cli.enabled = true
        cli.waiting = [("r1", "Ada's iPhone", "3f9a 02bc d41e 77a0")]
        await model.refresh()
        XCTAssertEqual(model.pending, [DeviceLinkPending(id: "r1", name: "Ada's iPhone", fingerprint: "3f9a 02bc d41e 77a0")])
    }

    func testTurningOnRegistersTheMacThenSavesTheSetting() async {
        let (model, cli, remote, _) = await rig()
        await model.setEnabled(true)
        XCTAssertTrue(model.enabled)
        XCTAssertNil(model.problem)
        XCTAssertTrue(cli.calls.contains(["keygen", "--account-id", "acct1", "--name", "Test Mac", "--role", "mac", "--json"]))
        let register = remote.requests.first { $0.url?.path == "/v1/devices" }
        XCTAssertEqual(register?.httpMethod, "POST")
        let body = (try? JSONSerialization.jsonObject(with: register?.httpBody ?? Data())) as? [String: String]
        XCTAssertEqual(body, ["role": "mac", "name": "Test Mac", "public_key": "PUB", "proof": "SIG"])
        XCTAssertTrue(cli.calls.contains(["config", "--enable", "--service-url", "https://account.example.test", "--account-id", "acct1", "--mac-device-id", "mac1"]))
    }

    func testFailureToRegisterLeavesLinkingOff() async {
        let (model, cli, remote, _) = await rig()
        remote.registerStatus = 409
        await model.setEnabled(true)
        XCTAssertFalse(model.enabled)
        XCTAssertNotNil(model.problem)
        XCTAssertFalse(cli.calls.contains { $0.first == "config" }, "no setting is saved when the service refused")
    }

    func testSignedOutCannotTurnItOn() async {
        let (model, cli, _, _) = await rig(signedIn: false)
        await model.setEnabled(true)
        XCTAssertFalse(model.enabled)
        XCTAssertNotNil(model.problem)
        XCTAssertTrue(cli.calls.isEmpty)
    }

    func testTurningOffClearsTheSettingAndForgetsTheMacAtTheService() async {
        let (model, cli, remote, _) = await rig()
        await model.setEnabled(true)
        await model.setEnabled(false)
        XCTAssertFalse(model.enabled)
        XCTAssertTrue(cli.calls.contains(["config", "--disable", "--sign-out"]))
        XCTAssertTrue(remote.requests.contains { $0.httpMethod == "DELETE" && $0.url?.path == "/v1/devices/mac1" })
    }

    func testAllowIsReadUnlessTheOwnerChoosesDispatch() async {
        let (model, cli, _, _) = await rig()
        let card = DeviceLinkPending(id: "r1", name: "Ada's iPhone", fingerprint: "x")
        await model.allow(card, dispatch: false)
        await model.allow(card, dispatch: true)
        await model.deny(card)
        XCTAssertEqual(cli.calls.filter { $0.first == "allow" || $0.first == "deny" },
                       [["allow", "r1"], ["allow", "r1", "--scope", "dispatch"], ["deny", "r1"]])
    }

    func testSigningOutOfTheAccountTurnsLinkingOffHere() async {
        let (model, cli, _, account) = await rig()
        await model.setEnabled(true)
        cli.calls = []
        await account.signOut()
        for _ in 0..<50 where !cli.calls.contains(["config", "--disable", "--sign-out"]) { try? await Task.sleep(nanoseconds: 20_000_000) }
        XCTAssertTrue(cli.calls.contains(["config", "--disable", "--sign-out"]))
        XCTAssertFalse(model.enabled)
    }

    func testCardWordsNameTheDeviceAndTheChoices() {
        XCTAssertEqual(DeviceLinkConfirmCard.title("Ada's iPhone"), "Link this phone (Ada's iPhone)?")
        XCTAssertFalse(DeviceLinkConfirmCard.explain.contains("\u{2014}"))
        XCTAssertFalse(DeviceLinkSettingsRow.detail.contains("\u{2014}"))
    }

    func testNameAlteredAndThumbprintComeThroughFromTheVerb() async {
        let (model, cli, _, _) = await rig()
        cli.enabled = true
        cli.waiting = [("r1", "iPhone", "aaaa bbbb cccc dddd")]
        cli.extra = #","thumbprint":"abc123","name_altered":true"#
        await model.refresh()
        XCTAssertEqual(model.pending.first?.thumbprint, "abc123")
        XCTAssertEqual(model.pending.first?.nameAltered, true)
    }

    func testClosingThePanelHidesTheDeviceKeyNotOneRequestId() {
        var dismissals = DeviceLinkDismissals()
        let first = DeviceLinkPending(id: "r1", name: "Ada", fingerprint: "f", thumbprint: "key-A")
        dismissals.dismiss(first)
        let resubmitted = DeviceLinkPending(id: "r2", name: "Ada", fingerprint: "f", thumbprint: "key-A")
        let other = DeviceLinkPending(id: "r3", name: "Bo", fingerprint: "g", thumbprint: "key-B")
        XCTAssertEqual(dismissals.open([resubmitted, other]).map(\.id), ["r3"],
                       "the same key under a new request id stays closed; another key still shows")
    }

    func testCardClicksAreHeldBrieflyAndSnapshotsAreArmed() async {
        XCTAssertEqual(DeviceLinkModel(fixtureEnabled: true).cardArmDelay, 0)
        let (model, _, _, _) = await rig()
        XCTAssertGreaterThanOrEqual(model.cardArmDelay, 1.0, "a live card ignores clicks for a moment after it changes")
    }
}
