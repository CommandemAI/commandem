import XCTest
@testable import Commandem

// StubURLProtocol intercepts every request URLSession.shared would send
// (registerClass reaches the shared session's default configuration), records
// it, and serves a canned response. NOTE: URLProtocol never sees httpBody --
// the body arrives as httpBodyStream (a classic gotcha), so capture drains
// the stream.
final class StubURLProtocol: URLProtocol {
    struct Captured {
        let request: URLRequest
        let body: Data
    }
    nonisolated(unsafe) static var captured: [Captured] = []
    nonisolated(unsafe) static var responseStatus = 200
    nonisolated(unsafe) static var responseBody = Data(#"{"ok":true}"#.utf8)
    nonisolated(unsafe) static var responseHeaders = ["Content-Type": "application/json"]
    /// When set, the request fails at the transport (a dropped connection)
    /// instead of getting a response. Cleared by reset.
    nonisolated(unsafe) static var failure: URLError?

    static func reset(status: Int = 200, body: String = #"{"ok":true}"#,
                      headers: [String: String] = ["Content-Type": "application/json"]) {
        failure = nil
        captured = []
        responseStatus = status
        responseBody = Data(body.utf8)
        responseHeaders = headers
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        var body = Data()
        if let stream = request.httpBodyStream {
            stream.open()
            defer { stream.close() }
            let bufSize = 4096
            var buf = [UInt8](repeating: 0, count: bufSize)
            while stream.hasBytesAvailable {
                let n = stream.read(&buf, maxLength: bufSize)
                if n <= 0 { break }
                body.append(buf, count: n)
            }
        }
        Self.captured.append(Captured(request: request, body: body))
        if let failure = Self.failure {
            client?.urlProtocol(self, didFailWithError: failure)
            return
        }

        let resp = HTTPURLResponse(url: request.url!, statusCode: Self.responseStatus,
                                   httpVersion: "HTTP/1.1", headerFields: Self.responseHeaders)!
        client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Self.responseBody)
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

// A request that deliberately never produces a response. URLSession must call
// stopLoading when chatStream's consumer goes away; observing only the Swift
// producer Task would miss a transport that kept running underneath it.
private final class BlockingURLProtocol: URLProtocol {
    nonisolated(unsafe) static var started = CancellationProbe()
    nonisolated(unsafe) static var stopped = CancellationProbe()

    static func reset() {
        started = CancellationProbe()
        stopped = CancellationProbe()
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func startLoading() { Self.started.mark() }
    override func stopLoading() { Self.stopped.mark() }
}

private final class CancellationProbe: @unchecked Sendable {
    private let lock = NSLock()
    private var value = false

    func mark() {
        lock.withLock { value = true }
    }

    var wasMarked: Bool {
        lock.withLock { value }
    }
}

@MainActor
final class CommandemAPITests: XCTestCase {
    func testSteeringSubmissionUsesExactAuthenticatedChannelAndID() async throws {
        StubURLProtocol.reset(status: 202, body: #"{"status":"submitted","id":"correction"}"#)
        try await freshAPI().chatSteer(key: "running-turn", id: "correction", text: "use tests first")
        let captured = try XCTUnwrap(StubURLProtocol.captured.last)
        XCTAssertEqual(captured.request.url?.path, "/api/chat/steer")
        XCTAssertEqual(captured.request.httpMethod, "POST")
        XCTAssertNotNil(captured.request.value(forHTTPHeaderField: "Authorization"))
        let body = try JSONSerialization.jsonObject(with: captured.body) as! [String: String]
        XCTAssertEqual(body, ["key": "running-turn", "id": "correction", "text": "use tests first"])
    }

    func testSteeringWrongReceiptAndRefusalNeverRetry() async {
        for (status, body) in [(202, #"{"status":"submitted","id":"foreign"}"#),
                               (409, #"{"error":"closed"}"#)] {
            StubURLProtocol.reset(status: status, body: body)
            do { try await freshAPI().chatSteer(key: "running", id: "correction", text: "plain")
                XCTFail("must refuse mismatching receipt or closed channel")
            } catch {}
            XCTAssertEqual(StubURLProtocol.captured.count, 1)
        }
    }

    func testMobileSteeringIsExplicitOptIn() {
        let body = CommandemAPI.chatRequestBody(project: "P", resume: "s", message: "x", mode: "",
                                              agent: "codex", model: "default", effort: "default",
                                              idempotencyKey: "k", approve: true, steering: true)
        XCTAssertEqual(body["steering"] as? Bool, true)
        XCTAssertEqual(body["approve"] as? Bool, true)
    }

    func testClaudeSessionSnapshotGroupsSharedReadableActivityAndAcceptsLegacyAnswer() async throws {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: root.appendingPathComponent("contract/fixtures/transcript_presentation/v1.json"))
        let corpus = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        let cases = try XCTUnwrap(corpus["cases"] as? [[String: Any]])
        let api = freshAPI()

        func assertClaudeRequest(session: String) throws {
            XCTAssertEqual(StubURLProtocol.captured.count, 1, "Each fixture must traverse exactly one actual API request")
            let captured = try XCTUnwrap(StubURLProtocol.captured.first)
            XCTAssertEqual(captured.request.httpMethod, "GET")
            let url = try XCTUnwrap(captured.request.url)
            XCTAssertEqual(url.host, "stub.test")
            XCTAssertEqual(url.path, "/api/session")
            let query = try XCTUnwrap(URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems)
            XCTAssertEqual(query.count, 3)
            XCTAssertEqual(query.filter { $0.name == "project" }.map(\.value), ["claude-route-fixture"])
            XCTAssertEqual(query.filter { $0.name == "id" }.map(\.value), [session])
            XCTAssertEqual(query.filter { $0.name == "provider" }.map(\.value), ["claude"])
        }

        for (caseID, tools, thoughts) in [
            ("real_http_17_detail_kind_sequence", 7, 10),
            ("real_http_29_detail_kind_sequence", 12, 17),
        ] {
            let scenario = try XCTUnwrap(cases.first { $0["id"] as? String == caseID })
            let sourceMessages = try XCTUnwrap(scenario["messages"] as? [[String: Any]])
            XCTAssertEqual(sourceMessages.count, 1)
            let source = try XCTUnwrap(sourceMessages.first)
            let sourceDetails = try XCTUnwrap(source["details"] as? [[String: Any]])
            let answer = try XCTUnwrap(source["text"] as? String)
            XCTAssertFalse(answer.isEmpty, "The visible answer must be part of the actual wire fixture")
            let wireDetails: [[String: Any]] = try sourceDetails.map { detail in
                let kind = try XCTUnwrap(detail["kind"] as? String)
                var wire: [String: Any] = [
                    "kind": kind,
                    "title": detail["title"] as? String ?? (kind == "tool" ? "Tool" : "Thinking"),
                    "text": try XCTUnwrap(detail["text"] as? String),
                    "failed": false,
                ]
                // Claude's saved adapter exposes call IDs; readable thinking
                // has no correlation ID. Do not invent provider identities.
                if kind == "tool" { wire["correlationID"] = try XCTUnwrap(detail["id"] as? String) }
                if let output = detail["output"] as? String { wire["output"] = output }
                return wire
            }
            let body: [String: Any] = [
                "project": "claude-route-fixture", "provider": "claude", "id": caseID,
                "messages": [["role": "assistant", "text": answer, "details": wireDetails]],
            ]
            let bodyData = try JSONSerialization.data(withJSONObject: body)
            StubURLProtocol.reset(body: try XCTUnwrap(String(data: bodyData, encoding: .utf8)))
            let snapshot = try await api.sessionSnapshot(project: "claude-route-fixture", id: caseID, provider: "claude")
            try assertClaudeRequest(session: caseID)
            XCTAssertEqual(snapshot.messages.count, 1)
            let message = try XCTUnwrap(snapshot.messages.first)
            XCTAssertEqual(message.role, "assistant")
            XCTAssertEqual(message.text, answer, "Grouping must leave the answer outside its activity projection")
            let details = try XCTUnwrap(message.details)
            XCTAssertEqual(details.count, sourceDetails.count)
            for (actual, expected) in zip(details, wireDetails) {
                XCTAssertEqual(actual.kind.rawValue, expected["kind"] as? String)
                XCTAssertEqual(actual.title, expected["title"] as? String)
                XCTAssertEqual(actual.text, expected["text"] as? String)
                XCTAssertEqual(actual.correlationID, expected["correlationID"] as? String)
                XCTAssertEqual(actual.output, expected["output"] as? String)
            }
            let groups = MobileDetailGrouping.group(details)
            XCTAssertEqual(groups.count, 2, "Normal Claude-shaped interleaving must share the generic grouping")
            let toolGroups = groups.compactMap { group -> [MobileChatDetail]? in
                guard case .toolRun(let members) = group else { return nil }
                return members
            }
            let thinkingGroups = groups.compactMap { group -> [MobileChatDetail]? in
                guard case .thinkingRun(let members) = group else { return nil }
                return members
            }
            let decodedTools = details.filter { $0.kind == .tool }
            let decodedThinking = details.filter { $0.kind == .thinking }
            XCTAssertEqual(decodedTools.count, tools)
            XCTAssertEqual(decodedThinking.count, thoughts)
            XCTAssertEqual(toolGroups, [decodedTools], "Attached outputs stay on their exact decoded calls")
            XCTAssertEqual(thinkingGroups, [decodedThinking])
            XCTAssertEqual(toolGroups.first?.compactMap(\.correlationID), sourceDetails.filter { $0["kind"] as? String == "tool" }.compactMap { $0["id"] as? String })
            XCTAssertEqual(thinkingGroups.first?.map(\.id), decodedThinking.map(\.id), "Actual model identities and reasoning order survive grouping")
            XCTAssertEqual(groups.flatMap(\.members).count, details.count, "No extra tool call is fabricated for an attached output")
        }

        // A legacy response without provider/paging/details/count fields must
        // still use the same real decoder and preserve its visible answer.
        StubURLProtocol.reset(body: #"{"project":"claude-route-fixture","id":"legacy","messages":[{"role":"assistant","text":"Legacy synthetic answer"}]}"#)
        let legacy = try await api.sessionSnapshot(project: "claude-route-fixture", id: "legacy", provider: "claude")
        try assertClaudeRequest(session: "legacy")
        XCTAssertEqual(legacy.messages.count, 1)
        let legacyMessage = try XCTUnwrap(legacy.messages.first)
        XCTAssertEqual(legacyMessage.text, "Legacy synthetic answer")
        XCTAssertNil(legacyMessage.details)
        XCTAssertTrue(MobileDetailGrouping.group(legacyMessage.details ?? []).isEmpty)
    }

    func testSessionSnapshotUsesETagAndHandlesNotModified() async throws {
        let api = freshAPI()
        StubURLProtocol.reset(
            body: #"{"project":"commandem","provider":"codex","id":"s1","model":"gpt-6-astra","effort":"xhigh","messages":[{"role":"assistant","text":"ready","details":[{"kind":"thinking","title":"Thinking","text":"checking","failed":false},{"kind":"tool","correlationID":"t1","title":"Bash","text":"go test","output":"ok","failed":false}]}]}"#,
            headers: ["Content-Type": "application/json", "ETag": "\"rev-1\""])
        let first = try await api.sessionSnapshot(project: "commandem", id: "s1", provider: "codex")
        XCTAssertEqual(first.messages.first?.text, "ready")
        XCTAssertEqual(first.messages.first?.details?.map(\.kind), [.thinking, .tool])
        XCTAssertEqual(first.messages.first?.details?.last?.output, "ok")
        XCTAssertEqual(first.model, "gpt-6-astra")
        XCTAssertEqual(first.effort, "xhigh")
        XCTAssertEqual(first.revision, "\"rev-1\"")
        XCTAssertFalse(first.notModified)

        StubURLProtocol.reset(status: 304, body: "", headers: ["ETag": "\"rev-1\""])
        let second = try await api.sessionSnapshot(project: "commandem", id: "s1",
                                                   provider: "codex", revision: first.revision)
        XCTAssertTrue(second.notModified)
        XCTAssertNil(second.model)
        XCTAssertNil(second.effort)
        XCTAssertEqual(StubURLProtocol.captured.last?.request.value(forHTTPHeaderField: "If-None-Match"),
                       "\"rev-1\"")
    }

    func testDemoSessionsSupportAllAgentsAndProviderFilters() async throws {
        let api = CommandemAPI(baseURL: "", token: "", demo: true)
        let all = try await api.sessions(project: "commandem", provider: "all")
        let codex = try await api.sessions(project: "commandem", provider: "codex")
        XCTAssertEqual(Set(all.compactMap(\.provider)), Set(["claude", "codex", "gemini"]))
        XCTAssertEqual(codex.count, 1)
        XCTAssertEqual(codex.first?.provider, "codex")
    }

    override func setUp() {
        super.setUp()
        URLProtocol.registerClass(StubURLProtocol.self)
        MobileTransport.useSession(protocolClasses: [StubURLProtocol.self])
        StubURLProtocol.reset()
    }

    override func tearDown() {
        URLProtocol.unregisterClass(StubURLProtocol.self)
        MobileTransport.useSession(protocolClasses: [])
        super.tearDown()
    }

    private func freshAPI() -> CommandemAPI {
        CommandemAPI(baseURL: "https://stub.test:7375",
                     token: "test-token-test-token-test-token-xx",
                     demo: false)
    }

    func testExplicitDemoFalseOverridesPersistedDemoChoice() {
        let key = "commandem.demoMode"
        let previous = UserDefaults.standard.object(forKey: key)
        defer {
            if let previous {
                UserDefaults.standard.set(previous, forKey: key)
            } else {
                UserDefaults.standard.removeObject(forKey: key)
            }
        }
        UserDefaults.standard.set(true, forKey: key)

        XCTAssertFalse(freshAPI().demo)
    }

    // The kill carve-out on the wire: no "project" key when project is empty,
    // flags carried verbatim, bearer header set.
    func testDispatchKillBodyOmitsProject() async throws {
        let api = freshAPI()
        try await api.dispatch(action: "kill", flags: ["run": "1751-abc"])
        XCTAssertEqual(StubURLProtocol.captured.count, 1)
        let cap = StubURLProtocol.captured[0]
        XCTAssertEqual(cap.request.url?.path, "/api/dispatch")
        XCTAssertEqual(cap.request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
        let obj = try JSONSerialization.jsonObject(with: cap.body) as! [String: Any]
        XCTAssertEqual(obj["action"] as? String, "kill")
        XCTAssertNil(obj["project"], "empty project must be OMITTED (the kill carve-out)")
        XCTAssertEqual((obj["flags"] as? [String: String])?["run"], "1751-abc")
    }

    func testConductExecuteBodyCarriesAssignsVerbatim() async throws {
        let api = freshAPI()
        try await api.conductExecute(goal: "improve tests", assigns: [
            ConductAssign(project: "commandem", task: "add rules tests"),
            ConductAssign(project: "beacon", task: "fix flaky alert test"),
        ])
        let obj = try JSONSerialization.jsonObject(with: StubURLProtocol.captured[0].body) as! [String: Any]
        XCTAssertEqual(obj["goal"] as? String, "improve tests")
        let assigns = obj["assigns"] as! [[String: String]]
        XCTAssertEqual(assigns.count, 2)
        XCTAssertEqual(assigns[0], ["project": "commandem", "task": "add rules tests"])
    }

    // 403 is a CONFIG state (dispatch disabled), mapped to the friendly line --
    // never a bare status error.
    func testDispatch403MapsToFriendlyMessage() async {
        StubURLProtocol.reset(status: 403, body: #"{"error":"dispatch is disabled"}"#)
        let api = freshAPI()
        do {
            try await api.dispatch(action: "ack", project: "commandem")
            XCTFail("expected an error")
        } catch {
            XCTAssertTrue(error.localizedDescription.contains("--allow-dispatch"),
                          "got: \(error.localizedDescription)")
        }
    }

    func testApprovalsDecodeRedactedInbox() async throws {
        StubURLProtocol.reset(body: #"{"approvals":[{"id":"approval-1","project":"commandem","tool":"Bash","preview":"go test ./...","pattern":"go test","kind":"ask","run_id":"run-1","created_at":"2026-09-14T12:34:56Z"}],"count":1}"#)
        let api = freshAPI()
        let approvals = try await api.approvals()
        XCTAssertEqual(approvals.count, 1)
        XCTAssertEqual(approvals[0].id, "approval-1")
        XCTAssertEqual(approvals[0].project, "commandem")
        XCTAssertEqual(approvals[0].tool, "Bash")
        XCTAssertEqual(approvals[0].runID, "run-1")
        XCTAssertEqual(StubURLProtocol.captured[0].request.url?.path, "/api/approvals")
        XCTAssertEqual(StubURLProtocol.captured[0].request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
    }

    func testApprovalDecisionCarriesAuthenticatedDurationScope() async throws {
        let api = freshAPI()
        StubURLProtocol.reset(body: #"{"ok":true,"decision":"allow"}"#)
        let accepted = try await api.approvalDecision(
            id: "approval-1", decision: "allow", scope: "project")
        XCTAssertEqual(accepted, "allow")
        XCTAssertEqual(StubURLProtocol.captured.count, 1)
        let captured = StubURLProtocol.captured[0]
        XCTAssertEqual(captured.request.url?.path, "/api/approvals/decision")
        XCTAssertEqual(captured.request.httpMethod, "POST")
        XCTAssertEqual(captured.request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
        let body = try JSONSerialization.jsonObject(with: captured.body) as! [String: String]
        XCTAssertEqual(body, ["id": "approval-1", "decision": "allow", "scope": "project", "source": "mobile"])
    }

    func testApprovalInstrumentationKeepsRunCausalityAndContentFreeOrdering() async throws {
        let path = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-api-events-\(UUID().uuidString).jsonl")
        let recorder = MobileInteractionRecorder(path: path, deviceID: "ios-test-device")
        let api = CommandemAPI(baseURL: "https://stub.test:7375",
                               token: "test-token-test-token-test-token-xx",
                               demo: false, interactions: recorder)
        StubURLProtocol.reset(body: #"{"ok":true,"decision":"allow"}"#)
        _ = try await api.approvalDecision(id: "approval SECRET", decision: "allow",
                                           scope: "project", runID: "run-1")
        let upload = try XCTUnwrap(StubURLProtocol.captured.first(where: {
            $0.request.url?.path == "/api/interaction-events"
        }))
        let object = try JSONSerialization.jsonObject(with: upload.body) as! [String: Any]
        let events = object["events"] as! [[String: Any]]
        XCTAssertEqual(events.map { $0["stage"] as? String }, ["approval_tapped", "approval_receipt"])
        XCTAssertEqual(Set(events.compactMap { $0["event_id"] as? String }).count, 1)
        XCTAssertEqual(events.compactMap { $0["run_id"] as? String }, ["run-1", "run-1"])
        XCTAssertTrue(events.allSatisfy { $0["redaction"] as? String == "content-free" })
        XCTAssertFalse(String(data: upload.body, encoding: .utf8)!.contains("SECRET"))
    }

    func testApprovalDecisionRejectsAContradictoryServerReceipt() async {
        StubURLProtocol.reset(body: #"{"ok":true,"decision":"allow"}"#)
        let api = freshAPI()
        do {
            _ = try await api.approvalDecision(id: "approval-1", decision: "deny")
            XCTFail("expected mismatched decision receipt to fail")
        } catch {
            XCTAssertTrue(error.localizedDescription.contains("different approval decision"))
        }
    }

    func testInboxReadAndPlanDecisionUseTypedAuthenticatedEndpoints() async throws {
        StubURLProtocol.reset(body: #"{"items":[{"kind":"plan","urgency":70,"project":"commandem","title":"ship it","ref":"1751-abc","action":"approve --run 1751-abc"}],"total":1,"by_kind":{"plan":1}}"#)
        let api = freshAPI()
        let items = try await api.inbox()
        XCTAssertEqual(items.first?.ref, "1751-abc")
        XCTAssertEqual(StubURLProtocol.captured[0].request.url?.path, "/api/inbox")
        XCTAssertEqual(StubURLProtocol.captured[0].request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")

        StubURLProtocol.reset()
        try await api.inboxDecision(ref: "1751-abc", decision: "deny")
        let captured = StubURLProtocol.captured[0]
        XCTAssertEqual(captured.request.url?.path, "/api/inbox/decision")
        XCTAssertEqual(captured.request.httpMethod, "POST")
        let body = try JSONSerialization.jsonObject(with: captured.body) as! [String: String]
        XCTAssertEqual(body, ["kind": "plan", "ref": "1751-abc", "decision": "deny"])
    }

    func testChatDecisionCarriesPatternOnlyForRememberedAllow() async throws {
        let api = freshAPI()
        try await api.chatDecision(key: "turn", confirmID: "confirm", decision: "allow",
                                   scope: "global", pattern: "go test")
        let body = try JSONSerialization.jsonObject(with: StubURLProtocol.captured[0].body) as! [String: String]
        XCTAssertEqual(body, ["key": "turn", "confirm_id": "confirm", "decision": "allow",
                              "scope": "global", "pattern": "go test", "source": "mobile"])
    }

    func testRunDiffUsesEncodedAuthenticatedQuery() async throws {
        StubURLProtocol.reset(body: #"{"project":"command em","branch":"agent/review one","stat":"1 file changed","diff":"+safe","truncated":false}"#)
        let api = freshAPI()
        let result = try await api.runDiff(project: "command em", branch: "agent/review one")
        XCTAssertEqual(result.diff, "+safe")
        let request = StubURLProtocol.captured[0].request
        XCTAssertEqual(request.url?.path, "/api/run/diff")
        let items = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)?.queryItems
        XCTAssertEqual(items?.first(where: { $0.name == "project" })?.value, "command em")
        XCTAssertEqual(items?.first(where: { $0.name == "branch" })?.value, "agent/review one")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
    }

    func testProjectDetailUsesEncodedAuthenticatedQueryAndDecodesChecks() async throws {
        StubURLProtocol.reset(body: #"{"name":"command em","working_dir":"/tmp/project","bucket":"attention","summary":"checks need review","suggest":"run tests","git_branch":"main","git_dirty":true,"git_ahead":2,"git_behind":1,"checks":[{"name":"unit tests","ok":false}]}"#)
        let api = freshAPI()
        let detail = try await api.project(name: "command em")
        XCTAssertEqual(detail.name, "command em")
        XCTAssertEqual(detail.checks, [ProjectCheck(name: "unit tests", ok: false)])
        let request = StubURLProtocol.captured[0].request
        XCTAssertEqual(request.url?.path, "/api/project")
        let items = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)?.queryItems
        XCTAssertEqual(items?.first(where: { $0.name == "name" })?.value, "command em")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
    }

    func testRoadmapDecodesRollupAndMissions() async throws {
        StubURLProtocol.reset(body: #"{"projects":[{"project":"commandem","now":"Mobile hardening","missions_done":3,"missions_total":5}],"active":1,"missions_done":3,"missions_total":5,"missions":[{"project":"commandem","working_dir":"/tmp/project","id":"m-deadbeef","index":434,"title":"Mobile hardening","status":"now","tasks_done":3,"tasks_total":5,"last_comment":"shipped one rung"}],"campaigns":[{"project":"commandem","id":"c-cafebabe","index":1,"title":"Mobile","status":"now","missions_done":3,"missions_total":5}]}"#)
        let api = freshAPI()
        let roadmap = try await api.roadmap()
        XCTAssertEqual(roadmap.active, 1)
        XCTAssertEqual(roadmap.projects[0].now, "Mobile hardening")
        XCTAssertEqual(roadmap.missions[0].index, 434)
        XCTAssertEqual(roadmap.missions[0].durableID, "m-deadbeef")
        XCTAssertEqual(roadmap.missions[0].lastComment, "shipped one rung")
        XCTAssertEqual(roadmap.campaigns[0].durableID, "c-cafebabe")
        let request = StubURLProtocol.captured[0].request
        XCTAssertEqual(request.url?.path, "/api/roadmap")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
    }

    func testLocalCommentsUseDurableTargetAndExplicitConversationTaxonomy() async throws {
        let response = #"{"conversation_kind":"local_comment","source":"local_store","local_comments":{"exists":true,"thread":{"id":"thread-1","target":{"kind":"mission","project_id":"commandem","object_id":"m-deadbeef","display_path":"commandem / Mobile"},"visibility":"project"},"comments":[{"id":"comment-1","thread_id":"thread-1","revision":"revision-1","body":"proof","author":{"kind":"human","id":"paired-device-1234","display_name":"Paired device"},"created_at":"2026-09-29T12:00:00Z","provenance":{"origin":"local"}}]}}"#
        StubURLProtocol.reset(body: response)
        let api = freshAPI()
        let thread = try await api.localComments(kind: "mission", projectID: "command em", objectID: "m-deadbeef")
        XCTAssertEqual(thread.conversationKind, "local_comment")
        XCTAssertEqual(thread.source, "local_store")
        XCTAssertEqual(thread.localComments.comments.first?.author.displayName, "Paired device")
        XCTAssertEqual(thread.localComments.comments.first?.provenance.origin, "local")
        let request = StubURLProtocol.captured[0].request
        let items = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)?.queryItems
        XCTAssertEqual(items?.first(where: { $0.name == "project_id" })?.value, "command em")
        XCTAssertEqual(items?.first(where: { $0.name == "object_id" })?.value, "m-deadbeef")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")

        StubURLProtocol.reset(status: 201, body: response)
        _ = try await api.addLocalComment(kind: "mission", projectID: "commandem",
                                          objectID: "m-deadbeef", body: "keep this draft")
        let post = StubURLProtocol.captured[0]
        XCTAssertEqual(post.request.url?.path, "/api/comments")
        XCTAssertEqual(post.request.httpMethod, "POST")
        let body = try JSONSerialization.jsonObject(with: post.body) as! [String: String]
        XCTAssertEqual(body["kind"], "mission")
        XCTAssertEqual(body["project_id"], "commandem")
        XCTAssertEqual(body["object_id"], "m-deadbeef")
        XCTAssertEqual(body["body"], "keep this draft")
    }

    func testLocalCommentPostSurfacesServerError() async {
        StubURLProtocol.reset(status: 403, body: #"{"error":"paired device token required"}"#)
        let api = freshAPI()
        do {
            _ = try await api.addLocalComment(kind: "project", projectID: "commandem",
                                              objectID: "commandem", body: "still in composer")
            XCTFail("expected paired-device rejection")
        } catch {
            XCTAssertEqual(error.localizedDescription, "paired device token required")
        }
    }

    func testThemesUseAuthenticatedReadOnlyCatalogAndRefreshCache() async throws {
        StubURLProtocol.reset(body: """
        {"active":"paper","themes":[{"id":"paper","name":"Paper","appearance":"light",
        "background":"#f7f5ef","foreground":"#272822","accent":"#356ae6",
        "status":{"good":"#137333","warn":"#7a5d00","bad":"#b3261e","info":"#00796b"},
        "surfaces":{"base":"#f7f5ef","surface":"#eae8e2","elevated":"#deddd8","sidebar":"#efede7","inset":"#e8e7e1"},
        "source":"commandem:builtin"}]}
        """)
        let api = freshAPI()
        await api.refreshThemes()
        XCTAssertEqual(api.themeCatalog.active, "paper")
        XCTAssertEqual(api.themeCatalog.themes.first?.name, "Paper")
        XCTAssertEqual(api.mobileTheme(selection: MobileThemeSelection.followMac)?.id, "paper")
        XCTAssertNil(api.themeLoadError)
        let request = StubURLProtocol.captured[0].request
        XCTAssertEqual(request.url?.path, "/api/themes")
        XCTAssertEqual(request.httpMethod, "GET")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer test-token-test-token-test-token-xx")
    }

    func testStaleApprovalDecisionSurfacesServerExplanation() async {
        StubURLProtocol.reset(status: 404, body: #"{"error":"approval already answered or expired"}"#)
        let api = freshAPI()
        do {
            _ = try await api.approvalDecision(id: "stale", decision: "deny")
            XCTFail("expected an error")
        } catch {
            XCTAssertEqual(error.localizedDescription, "approval already answered or expired")
        }
    }

    // Demo mode must serve fixtures with ZERO network: the stub records every
    // request URLSession.shared would send, so "no captures" is proof.
    func testDemoModeNeverTouchesTheNetwork() async throws {
        let api = freshAPI()
        api.enterDemo()
        _ = try await api.status()
        _ = try await api.queue()
        _ = try await api.runDiff(project: "commandem", branch: "demo")
        _ = try await api.project(name: "commandem")
        _ = try await api.roadmap()
        _ = try await api.themes()
        try await api.dispatch(action: "kill", flags: ["all": "true"])
        let plan = try await api.conductPlan(goal: "g")
        try await api.conductExecute(goal: "g", assigns: plan)
        let approvals = try await api.approvals()
        _ = try await api.approvalDecision(id: "demo-approval", decision: "allow")
        let inbox = try await api.inbox()
        try await api.inboxDecision(ref: "demo-plan", decision: "approve")
        try await api.chatDecision(key: "demo-key", confirmID: "demo-confirm", decision: "allow")
        XCTAssertFalse(plan.isEmpty)
        XCTAssertFalse(approvals.isEmpty)
        XCTAssertFalse(inbox.isEmpty)
        XCTAssertTrue(StubURLProtocol.captured.isEmpty,
                      "demo mode sent \(StubURLProtocol.captured.count) network request(s)")
        api.signOut()
        XCTAssertFalse(api.demo, "sign-out exits demo")
    }

    func testCancellingChatStreamCancelsProducer() async throws {
        let cancelled = CancellationProbe()
        let api = freshAPI()
        api.enterDemo()
        let consumer = Task {
            for try await _ in api.chatStream(
                project: "commandem", resume: "", message: "hello",
                idempotencyKey: "cancel-test",
                cancellationObserver: { cancelled.mark() }) {}
        }
        try await Task.sleep(for: .milliseconds(20))
        consumer.cancel()
        for _ in 0..<40 where !cancelled.wasMarked {
            try await Task.sleep(for: .milliseconds(25))
        }
        XCTAssertTrue(cancelled.wasMarked,
                      "cancelling the consumer must terminate the producer task")
    }

    func testCancellingChatStreamStopsURLSessionTransport() async throws {
        BlockingURLProtocol.reset()
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [BlockingURLProtocol.self]
        let session = URLSession(configuration: config)
        let api = freshAPI()
        let consumer = Task {
            for try await _ in api.chatStream(
                project: "commandem", resume: "", message: "hello",
                idempotencyKey: "transport-cancel-test", session: session) {}
        }

        for _ in 0..<80 where !BlockingURLProtocol.started.wasMarked {
            try await Task.sleep(for: .milliseconds(25))
        }
        XCTAssertTrue(BlockingURLProtocol.started.wasMarked,
                      "the test must reach live URLSession work before cancellation")

        consumer.cancel()
        for _ in 0..<80 where !BlockingURLProtocol.stopped.wasMarked {
            try await Task.sleep(for: .milliseconds(25))
        }
        XCTAssertTrue(BlockingURLProtocol.stopped.wasMarked,
                      "stream cancellation must call URLProtocol.stopLoading")
        session.invalidateAndCancel()
    }

    func testChatStreamCarriesProviderModelAndEffort() {
        let body = CommandemAPI.chatRequestBody(
            project: "commandem", resume: "thread", message: "hello", mode: "default",
            agent: "codex", model: "gpt-6-astra", effort: "xhigh",
            idempotencyKey: "provider-wire", approve: true)
        XCTAssertEqual(body["agent"] as? String, "codex")
        XCTAssertEqual(body["model"] as? String, "gpt-6-astra")
        XCTAssertEqual(body["effort"] as? String, "xhigh")
        XCTAssertEqual(body["resume"] as? String, "thread")
        XCTAssertEqual(body["approve"] as? Bool, true)
    }

    func testCameraPairingDeepLinkUsesTheExistingPairExchange() async throws {
        StubURLProtocol.reset(body: #"{"token":"paired-token-paired-token-paired-token","name":"Field iPhone","allow_dispatch":true}"#)
        let api = CommandemAPI(baseURL: "", token: "", demo: false)

        await api.handlePairingURL(
            URL(string: "commandem://pair?u=https://192.168.4.35:7375&c=123456789")!,
            deviceName: "Field iPhone")

        XCTAssertTrue(api.configured)
        XCTAssertFalse(api.pairingInProgress)
        XCTAssertNil(api.pairingError)
        XCTAssertEqual(api.baseURL, "https://192.168.4.35:7375")
        XCTAssertEqual(StubURLProtocol.captured.count, 1)
        let captured = StubURLProtocol.captured[0]
        XCTAssertEqual(captured.request.url?.path, "/api/pair")
        let body = try JSONSerialization.jsonObject(with: captured.body) as! [String: String]
        XCTAssertEqual(body["code"], "123456789")
        XCTAssertEqual(body["name"], "Field iPhone")
    }

    func testCameraPairingDeepLinkIgnoresOtherSchemesAndExplainsMalformedCommandemURL() async {
        let api = CommandemAPI(baseURL: "", token: "", demo: false)

        await api.handlePairingURL(URL(string: "https://example.test/pair")!,
                                   deviceName: "Field iPhone")
        XCTAssertNil(api.pairingError)
        XCTAssertTrue(StubURLProtocol.captured.isEmpty)

        await api.handlePairingURL(URL(string: "commandem://pair?u=x")!,
                                   deviceName: "Field iPhone")
        XCTAssertEqual(api.pairingError,
                       "That pairing link isn't valid. Create a new QR on your Mac and try again.")
        XCTAssertFalse(api.configured)
        XCTAssertTrue(StubURLProtocol.captured.isEmpty)
    }
}
