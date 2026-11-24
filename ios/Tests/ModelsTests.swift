import XCTest
@testable import Commandem

// ModelsTests pins the WIRE CONTRACT: the JSON literals here are copied from
// the Go emitters (webProjectJSON / webStatusResponse / webRunJSON /
// agents.Receipt), so a field rename on either side fails a test instead of
// silently blanking a screen -- the same drift class the Mac app's
// contract/vocab.json guards against (the awaiting-approval hyphen incident).
final class ModelsTests: XCTestCase {
    func testProviderSpecificEffortChoicesPreferModelCatalog() {
        let option = ChatProviderOption(
            id: "codex", label: "Codex", models: ["default", "gpt-x"],
            efforts: ["default", "low", "high"],
            effortsByModel: ["gpt-x": ["medium", "xhigh"]],
            defaultModel: "gpt-x", defaultEffort: "xhigh", isDefault: true)
        XCTAssertEqual(option.effortChoices(model: "gpt-x"), ["default", "medium", "xhigh"])
        XCTAssertEqual(option.effortChoices(model: "default"), ["default", "low", "high"])
        XCTAssertEqual(option.initialModel, "gpt-x")
        XCTAssertEqual(option.initialEffort, "xhigh")
        XCTAssertEqual(option.isDefault, true)
        XCTAssertEqual(option.modelLabel("default"), "Codex decides")
        XCTAssertEqual(option.effortLabel("xhigh"), "Extra high")
    }

    func testSessionSelectionsResolveExactModelsAndClaudeAliases() {
        let codex = ChatProviderOption(
            id: "codex", label: "Codex", models: ["default", "gpt-6-astra"],
            efforts: ["default", "high", "xhigh"], effortsByModel: nil,
            defaultModel: nil, defaultEffort: nil, isDefault: nil)
        XCTAssertEqual(codex.sessionModel("gpt-6-astra"), "gpt-6-astra")
        XCTAssertEqual(codex.sessionEffort("xhigh", model: "gpt-6-astra"), "xhigh")
        // An unrecognized model is still the SESSION's real model, not
        // grounds to show "default" -- see
        // testPickerReflectsTheRealSessionModelEvenWhenAbsentFromTheFallbackCatalog.
        XCTAssertEqual(codex.sessionModel("unknown"), "unknown")

        let claude = ChatProviderOption.fallbacks[0]
        XCTAssertEqual(claude.sessionModel("claude-sonnet-5"), "sonnet")
        XCTAssertEqual(claude.sessionModel("claude-haiku-4-5-20251001"), "haiku")
        XCTAssertEqual(claude.sessionEffort("low", model: "sonnet"), "low")
    }

    // Live TestFlight feedback (2026-10-14): "The list of models doesn't
    // update and isn't accurate. I thought we had some string to use the
    // same agent and model as the desktop session." Root cause:
    // sessionModel's non-exact-match path was gated `id == "claude"`, so
    // every other provider silently returned nil (-> the picker shows
    // "<Agent> decides") whenever its session's real model wasn't already
    // in ChatProviderOption.fallbacks' static, short model list -- which a
    // real codex/gemini/antigravity/local model id almost never is. This
    // reproduces the exact scenario: a codex session persisted
    // "gpt-5.1-codex-max", a model newer than this build's fallback catalog
    // (ChatProviderOption.fallbacks' codex entry only lists "default").
    // Before the fix this returned nil, resolving the picker to "default"
    // ("Codex decides") instead of the session's real model.
    func testPickerReflectsTheRealSessionModelEvenWhenAbsentFromTheFallbackCatalog() {
        let codex = ChatProviderOption.fallbacks.first { $0.id == "codex" }!
        XCTAssertFalse(codex.models.contains("gpt-5.1-codex-max"),
                        "fixture invalid: the fallback catalog already lists this model")
        XCTAssertEqual(codex.sessionModel("gpt-5.1-codex-max"), "gpt-5.1-codex-max")
        XCTAssertEqual(codex.sessionEffort("xhigh", model: "gpt-5.1-codex-max"), "xhigh")
    }

    // TestFlight report: continuing a desktop session showed "Claude decides"
    // instead of the model/effort that session actually ran. One cause was
    // sessionModel's match list being a hard-coded ["sonnet", "opus",
    // "haiku"] -- a new catalog family (Fable) silently never resolved. The
    // match must come from the SAME catalog the composer displays (`models`,
    // sourced from /api/chat/options), so a new family just works.
    func testSessionModelMatchesAnyDiscoveredCatalogFamilyNotAHardcodedList() {
        let claude = ChatProviderOption(
            id: "claude", label: "Claude",
            models: ["default", "opus", "fable", "sonnet", "haiku"],
            efforts: ["default", "low", "medium", "high", "xhigh", "max"],
            effortsByModel: nil, defaultModel: nil, defaultEffort: nil, isDefault: true)
        XCTAssertEqual(claude.sessionModel("claude-fable-5-1"), "fable")
        XCTAssertEqual(claude.sessionEffort("xhigh", model: "fable"), "xhigh")
        XCTAssertEqual(claude.sessionEffort("max", model: "opus"), "max")
    }

    func testMobileThemeVocabularyAndSafeFallbacks() {
        XCTAssertEqual(MobileAppearance.allCases.map(\.rawValue), ["system", "light", "dark"])
        XCTAssertEqual(MobileAppearance.resolve("future-value"), .system)
        XCTAssertEqual(MobileAccent.allCases.map(\.rawValue),
                       ["blue", "indigo", "purple", "teal", "orange", "pink"])
        XCTAssertEqual(MobileAccent.resolve("future-value"), .blue)
    }

    func testMobileThemeWireSelectionAndOfflineCache() throws {
        let data = Data("""
        {"active":"paper","themes":[
          {"id":"midnight","name":"Commandem Midnight","appearance":"dark",
           "background":"#0b1020","foreground":"#dbe7ff","accent":"#7c9cff",
           "status":{"good":"#63d48a","warn":"#e7c75f","bad":"#ff6b6b","info":"#5ed3d3"},
           "surfaces":{"base":"#0b1020","surface":"#171c2d","elevated":"#272c3b","sidebar":"#121727","inset":"#0a0f1e"},
           "source":"commandem:builtin"},
          {"id":"paper","name":"Commandem Paper","appearance":"light",
           "background":"#f7f5ef","foreground":"#272822","accent":"#356ae6",
           "status":{"good":"#137333","warn":"#7a5d00","bad":"#b3261e","info":"#00796b"},
           "surfaces":{"base":"#f7f5ef","surface":"#eae8e2","elevated":"#deddd8","sidebar":"#efede7","inset":"#e8e7e1"},
           "source":"commandem:builtin"}
        ]}
        """.utf8)
        let response = try JSONDecoder().decode(MobileThemesResponse.self, from: data)
        XCTAssertEqual(response.themes.count, 2)
        XCTAssertTrue(response.themes[0].isDark)
        XCTAssertTrue(response.themes[0].isIncluded)
        XCTAssertEqual(MobileThemeSelection.resolve("midnight", in: response)?.name, "Commandem Midnight")
        XCTAssertEqual(MobileThemeSelection.resolve(MobileThemeSelection.followMac, in: response)?.id, "paper")
        XCTAssertNil(MobileThemeSelection.resolve("missing", in: response))

        let defaults = UserDefaults(suiteName: "MobileThemeWireSelectionAndOfflineCache")!
        defer { defaults.removePersistentDomain(forName: "MobileThemeWireSelectionAndOfflineCache") }
        MobileThemeSelection.cache(response, defaults: defaults)
        XCTAssertEqual(MobileThemeSelection.cached(defaults: defaults), response)
    }

    func testApprovalDurationsMatchSharedPermissionScopes() {
        XCTAssertEqual(ApprovalDuration.allCases.map(\.rawValue), ["", "session", "project", "global"])
        XCTAssertEqual(ApprovalDuration.allProjects.label, "All projects")
    }

    func testInboxDecodesCanonicalGoContract() throws {
        let data = Data(#"{"items":[{"kind":"plan","urgency":70,"project":"commandem","title":"ship it","detail":"reviewed plan","ref":"1751-abc","action":"approve --run 1751-abc","created":"2026-09-26T12:00:00Z","risk":3,"risk_why":"1 verify retry"}],"total":1,"by_kind":{"plan":1}}"#.utf8)
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        let response = try decoder.decode(InboxResponse.self, from: data)
        XCTAssertEqual(response.total, 1)
        XCTAssertEqual(response.byKind["plan"], 1)
        XCTAssertEqual(response.items[0].id, "plan:local:1751-abc")
        XCTAssertEqual(response.items[0].riskWhy, "1 verify retry")
        XCTAssertNotNil(response.items[0].created)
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
        XCTAssertNil(roadmap.missions[0].tasksTotal)
        XCTAssertEqual(roadmap.missions[0].id, "p\u{1f}2")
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
        let ok = PairingPayload("commandem://pair?u=https://mac.ts.net:7375&c=123456789")
        XCTAssertNotNil(ok)
        XCTAssertEqual(ok?.url, "https://mac.ts.net:7375")
        XCTAssertEqual(ok?.code, "123456789")
        // rejects the wrong scheme, missing params, and garbage
        XCTAssertNil(PairingPayload("https://pair?u=x&c=y"))
        XCTAssertNil(PairingPayload("commandem://pair?u=x"))
        XCTAssertNil(PairingPayload("not a url at all"))
    }
}
