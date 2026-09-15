import XCTest
@testable import Commandem

// ModelsTests pins the WIRE CONTRACT: the JSON literals here are copied from
// the Go emitters (webProjectJSON / webStatusResponse / webRunJSON /
// agents.Receipt), so a field rename on either side fails a test instead of
// silently blanking a screen -- the same drift class the Mac app's
// contract/vocab.json guards against (the awaiting-approval hyphen incident).
final class ModelsTests: XCTestCase {
    func testMobileThemeVocabularyAndSafeFallbacks() {
        XCTAssertEqual(MobileAppearance.allCases.map(\.rawValue), ["system", "light", "dark"])
        XCTAssertEqual(MobileAppearance.resolve("future-value"), .system)
        XCTAssertEqual(MobileAccent.allCases.map(\.rawValue),
                       ["blue", "indigo", "purple", "teal", "orange", "pink"])
        XCTAssertEqual(MobileAccent.resolve("future-value"), .blue)
    }

    func testApprovalDurationsMatchSharedPermissionScopes() {
        XCTAssertEqual(ApprovalDuration.allCases.map(\.rawValue), ["", "session", "project", "global"])
        XCTAssertEqual(ApprovalDuration.allProjects.label, "All projects")
    }

    func testChatConfirmDecodesRememberablePattern() throws {
        let data = Data(#"{"event":"confirm","confirm_id":"c1","tool":"Bash","pattern":"go test"}"#.utf8)
        let event = try JSONDecoder().decode(ChatEvent.self, from: data)
        XCTAssertEqual(event.pattern, "go test")
    }

    func testRoadmapOptionalFieldsDecodeFromOlderServerShape() throws {
        let data = Data(#"{"projects":[{"project":"p","phases_done":1,"phases_total":2}],"active":0,"phases_done":1,"phases_total":2,"cards":[{"project":"p","working_dir":"/tmp/p","index":2,"title":"Next","status":"next"}]}"#.utf8)
        let roadmap = try JSONDecoder().decode(RoadmapResponse.self, from: data)
        XCTAssertNil(roadmap.projects[0].now)
        XCTAssertNil(roadmap.cards[0].tasksTotal)
        XCTAssertEqual(roadmap.cards[0].id, "p\u{1f}2")
    }

    func testStatusResponseDecodesWireJSON() throws {
        let json = """
        {"attention":[{"name":"commandem","working_dir":"/x","bucket":"attention",
          "summary":"PR awaiting review","tags":"git:+2","suggest":"review it",
          "git_branch":"master","git_dirty":true,"git_ahead":2,"git_behind":0}],
         "active":[],"idle":[{"name":"beacon","bucket":"idle","summary":"clean"}],
         "ts":"2026-07-04T10:00:00Z","refresh_ms":5000}
        """
        let s = try JSONDecoder().decode(StatusResponse.self, from: Data(json.utf8))
        XCTAssertEqual(s.attention.count, 1)
        XCTAssertEqual(s.attention[0].name, "commandem")
        XCTAssertEqual(s.attention[0].gitAhead, 2)
        XCTAssertEqual(s.attention[0].suggest, "review it")
        // Optional-tolerant: idle project omits working_dir/tags/suggest/git.
        XCTAssertEqual(s.idle[0].name, "beacon")
        XCTAssertNil(s.idle[0].gitBranch)
        XCTAssertEqual(s.refreshMs, 5000)
    }

    func testWebRunDecodesEnrichedAndMinimal() throws {
        let enriched = """
        {"run_id":"1751-abc","project":"commandem","task":"add tests","phase":"executing",
         "kind":"conduct","out_tokens":12400,"started_at":"2026-07-04T10:00:00Z",
         "live":"editing rules_test.go"}
        """
        let r = try JSONDecoder().decode(WebRun.self, from: Data(enriched.utf8))
        XCTAssertEqual(r.kind, "conduct")
        XCTAssertEqual(r.outTokens, 12400)
        XCTAssertNotNil(r.startedDate)
        XCTAssertEqual(r.live, "editing rules_test.go")

        // The original four fields alone (an older server) must still decode.
        let minimal = """
        {"run_id":"1","project":"p","task":"t","phase":"queued"}
        """
        let m = try JSONDecoder().decode(WebRun.self, from: Data(minimal.utf8))
        XCTAssertNil(m.kind)
        XCTAssertNil(m.outTokens)
        XCTAssertNil(m.startedDate)
    }

    func testReceiptToleratesOmissions() throws {
        let json = """
        {"project":"hearthsim","task":"refactor","kind":"conduct","reason":"completed",
         "turns":9,"cost_usd":0.84,"duration_s":412,"branch":"conduct-h-1",
         "diff_stat":"+214 -96","finished_at":"2026-07-04T09:00:00Z"}
        """
        let r = try JSONDecoder().decode(Receipt.self, from: Data(json.utf8))
        XCTAssertEqual(r.costUSD, 0.84)
        XCTAssertEqual(r.diffStat, "+214 -96")
        XCTAssertNotNil(r.finishedDate)

        let bare = try JSONDecoder().decode(Receipt.self, from: Data("{}".utf8))
        XCTAssertNil(bare.project)
        XCTAssertNil(bare.finishedDate)
    }

    func testQueueResponseToleratesNullArrays() throws {
        let q = try JSONDecoder().decode(QueueResponse.self,
                                         from: Data(#"{"runs":null,"receipts":null}"#.utf8))
        XCTAssertNil(q.runs)
        XCTAssertNil(q.receipts)
    }

    // RFC3339 edges, exercised through the public date accessors: plain,
    // fractional seconds, the Go zero-time (must read as "no date"), junk.
    func testRFC3339Parsing() {
        func run(_ s: String?) -> Date? {
            WebRun(runID: "r", project: "p", task: "t", phase: "done",
                   kind: nil, err: nil, outTokens: nil, startedAt: s, live: nil).startedDate
        }
        XCTAssertNotNil(run("2026-07-04T10:00:00Z"))
        XCTAssertNotNil(run("2026-07-04T10:00:00.123456Z"))
        XCTAssertNil(run("0001-01-01T00:00:00Z"), "the Go zero-time is 'no date'")
        XCTAssertNil(run(""))
        XCTAssertNil(run(nil))
        XCTAssertNil(run("not a date"))
    }
}

extension ModelsTests {
    func testGroupsResponseDecodesWireJSON() throws {
        let json = #"{"groups":[{"name":"Personal","emoji":"⭐","projects":3},{"name":"Work","projects":5}]}"#
        let r = try JSONDecoder().decode(GroupsResponse.self, from: Data(json.utf8))
        XCTAssertEqual(r.groups?.count, 2)
        XCTAssertEqual(r.groups?[0].emoji, "⭐")
        XCTAssertNil(r.groups?[1].emoji, "emoji is omitempty on the wire")
        // Null/absent groups tolerated (older server).
        let empty = try JSONDecoder().decode(GroupsResponse.self, from: Data("{}".utf8))
        XCTAssertNil(empty.groups)
    }

    func testPairingPayloadParse() {
        let ok = PairingPayload("commandem://pair?u=http://mac.ts.net:7375&c=123456789")
        XCTAssertNotNil(ok)
        XCTAssertEqual(ok?.url, "http://mac.ts.net:7375")
        XCTAssertEqual(ok?.code, "123456789")
        // rejects the wrong scheme, missing params, and garbage
        XCTAssertNil(PairingPayload("https://pair?u=x&c=y"))
        XCTAssertNil(PairingPayload("commandem://pair?u=x"))
        XCTAssertNil(PairingPayload("not a url at all"))
    }
}
