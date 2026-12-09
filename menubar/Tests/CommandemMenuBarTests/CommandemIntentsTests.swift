import XCTest
@testable import CommandemMenuBar

// Tests for the Shortcuts / App Intents integration. Bucket decisions belong
// to Go; Swift decodes the small status contract and owns spoken phrasing.
final class CommandemIntentsTests: XCTestCase {

    // MARK: - Go-owned status summary

    func testStatusSummaryDecodesAndBoundsSpokenProjectNames() throws {
        let json = #"{"summary":{"attention":4,"active":2,"quiet":3,"attention_projects":["Alpha","Beta","Gamma","PrivateFourth"],"muted_acked":1,"muted_snoozed":2,"state_available":true},"sources":{}}"#
        let summary = try XCTUnwrap(decodeStatusSummary(Data(json.utf8)))
        XCTAssertEqual(summary.attention, 4)
        XCTAssertEqual(summary.mutedAcked, 1)
        let spoken = buildStatusSpokenSummary(summary)
        XCTAssertEqual(spoken, "4 need attention (Alpha, Beta, Gamma), 2 active, 3 idle")
        XCTAssertFalse(spoken.contains("PrivateFourth"))
    }

    func testStatusSummaryHandlesEmptyAndCachedEvidenceHonestly() {
        let empty = IntentStatusSummary(
            attention: 0, active: 0, quiet: 0, attentionProjects: [],
            mutedAcked: 0, mutedSnoozed: 0, stateAvailable: true)
        XCTAssertEqual(buildStatusSpokenSummary(empty), "No projects registered.")
        XCTAssertEqual(buildStatusSpokenSummary(empty, cached: true),
                       "Last known Commandem status: no projects registered.")

        let cached = IntentStatusSummary(
            attention: 1, active: 0, quiet: 2, attentionProjects: ["API"],
            mutedAcked: 0, mutedSnoozed: 0, stateAvailable: false)
        XCTAssertEqual(buildStatusSpokenSummary(cached, cached: true),
                       "Last known Commandem status: 1 needs attention (API), 2 idle.")
        XCTAssertEqual(buildStatusSpokenSummary(cached),
                       "Partial Commandem status: 1 needs attention (API), 2 idle.")
    }

    func testStatusSummaryRejectsLegacyProjectEnvelope() {
        XCTAssertNil(decodeStatusSummary(Data(#"{"projects":[{"name":"API","error":"secret"}]}"#.utf8)))
        XCTAssertNil(decodeStatusSummary(Data("not json".utf8)))
    }

    func testLastKnownStatusCacheRoundTripsAtOwnerOnlyPermissions() throws {
        let home = URL(fileURLWithPath: NSTemporaryDirectory())
            .appendingPathComponent("commandem-intent-cache-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: home) }
        let summary = IntentStatusSummary(
            attention: 2, active: 1, quiet: 3, attentionProjects: ["API", "Web"],
            mutedAcked: 1, mutedSnoozed: 0, stateAvailable: true)

        IntentStatusCache.save(summary, home: home)
        XCTAssertEqual(IntentStatusCache.load(home: home), summary)
        let attributes = try FileManager.default.attributesOfItem(
            atPath: IntentStatusCache.url(home: home).path)
        let permissions = try XCTUnwrap(attributes[.posixPermissions] as? NSNumber).intValue
        XCTAssertEqual(permissions & 0o777, 0o600)
    }

    // MARK: - Go-owned inbox and queue summaries

    func testIntentCLIResolutionUsesDesktopLookupOrder() {
        var checked: [String] = []
        let bundle = URL(fileURLWithPath: "/owned-intent-fixture/Commandem.app", isDirectory: true)
        let path = CommandemExec.commandemBinaryPath(home: "/Users/fixture", environment: [:], bundleURL: bundle) { candidate in
            checked.append(candidate)
            return candidate == "/opt/homebrew/bin/commandem"
        }
        XCTAssertEqual(path, "/opt/homebrew/bin/commandem")
        XCTAssertEqual(checked, [
            bundle.appendingPathComponent("Contents/Helpers/commandem").path,
            "/Users/fixture/go/bin/commandem",
            "/opt/homebrew/bin/commandem",
        ])
    }

    func testInboxSummaryUsesCoreKindsAndBoundsSpokenProjects() throws {
        let json = #"{"items":[{"kind":"approval","urgency":100,"project":"Alpha","title":"private approval details","ref":"a","action":"approve"},{"kind":"plan","urgency":90,"project":"Beta","title":"private plan","ref":"b","action":"approve"},{"kind":"review","urgency":80,"project":"Gamma","title":"private review","ref":"c","action":"review"},{"kind":"failed","urgency":70,"project":"Delta","title":"private failure","ref":"d","action":"queue --receipts"}],"total":4}"#
        let summary = try XCTUnwrap(decodeInboxSummary(Data(json.utf8)))
        XCTAssertTrue(summary.contains("1 tool approval"), summary)
        XCTAssertTrue(summary.contains("1 agent plan"), summary)
        XCTAssertTrue(summary.contains("1 code review"), summary)
        XCTAssertTrue(summary.contains("1 run follow-up"), summary)
        XCTAssertTrue(summary.contains("Alpha, Beta, Gamma"), summary)
        XCTAssertFalse(summary.contains("Delta"), summary)
        XCTAssertFalse(summary.contains("private"), summary)
    }

    func testQueueSummaryCountsOperationalPhasesAndHidesTasks() throws {
        let json = #"{"runs":[{"run_id":"1","project":"Alpha","task":"secret task one","phase":"executing"},{"run_id":"2","project":"Beta","task":"secret task two","phase":"waiting_quota"},{"run_id":"3","project":"Gamma","task":"secret task three","phase":"awaiting-approval"},{"run_id":"4","project":"Delta","task":"secret task four","phase":"failed"},{"run_id":"5","project":"Done","task":"old task","phase":"done"}]}"#
        let summary = try XCTUnwrap(decodeQueueSummary(Data(json.utf8)))
        XCTAssertTrue(summary.contains("2 active runs"), summary)
        XCTAssertTrue(summary.contains("1 waiting run"), summary)
        XCTAssertTrue(summary.contains("1 failed or stopped run"), summary)
        XCTAssertTrue(summary.contains("Alpha, Beta, Gamma"), summary)
        XCTAssertFalse(summary.contains("Delta"), summary)
        XCTAssertFalse(summary.contains("secret"), summary)
        XCTAssertFalse(summary.contains("Done"), summary)
    }

    func testIntentSummariesFailClosedOnMalformedWire() {
        XCTAssertNil(decodeInboxSummary(Data("not json".utf8)))
        XCTAssertNil(decodeQueueSummary(Data("not json".utf8)))
        XCTAssertEqual(buildInboxSummary([]), "Nothing needs review in Commandem.")
        XCTAssertEqual(buildQueueSummary([]), "No queued, active, or failed agent runs.")
    }

    // MARK: - Confirmed dispatch boundary

    func testIntentDispatchActionsMapToClosedArgv() {
        let hostile = "API; commandem approve --all"
        XCTAssertEqual(IntentDispatchAction.acknowledge(project: hostile).arguments,
                       ["ack", hostile], "project input stays one argv item, never a shell program")
        XCTAssertEqual(IntentDispatchAction.snooze(project: "Web App").arguments,
                       ["snooze", "Web App"])
        XCTAssertEqual(IntentDispatchAction.stopAll.arguments, ["kill", "--all"])
    }

    func testIntentDispatchNeverSpeaksRawCLIOutput() async {
        let action = IntentDispatchAction.acknowledge(project: "API")
        let success = await performIntentDispatch(action) { argv in
            XCTAssertEqual(argv, ["ack", "API"])
            return CommandemExec.Result(ok: true, output: "/private/path secret detail",
                                        stderr: "", exitCode: 0)
        }
        XCTAssertEqual(success, "Acknowledged API in Commandem.")
        XCTAssertFalse(success.contains("private"))

        let failure = await performIntentDispatch(.stopAll) { _ in
            CommandemExec.Result(ok: false, output: "", stderr: "credential detail", exitCode: 1)
        }
        XCTAssertEqual(failure, "Commandem could not stop the local agent work.")
        XCTAssertFalse(failure.contains("credential"))
    }

}
