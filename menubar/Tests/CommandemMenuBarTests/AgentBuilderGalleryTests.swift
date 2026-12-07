import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Agent Builder gallery (Mission m-ad137ec2 task t-761b418c, U2 slice).
// Covers the three pieces of logic the gallery needs that are pure enough
// to unit-test without mounting a view: category grouping (a display-only
// bucketing of fields the Go core already discloses, never a new judgment
// call), the search filter, and the AgentTemplateCard Equatable-row
// boundary (the AgentTemplateRow/PaneRowBoundaryTests pattern, reapplied).
final class AgentBuilderGalleryTests: XCTestCase {

    // MARK: - category

    func testCategoryPrefersRecurringOverEngine() {
        let t = AgentTemplateInfo(slug: "stack-monitor", name: "Stack monitor",
                                   engine: "claude", hasSchedule: true)
        XCTAssertEqual(t.category, "Recurring",
            "a scheduled template groups as Recurring even when it also names an engine")
    }

    func testCategoryGroupsByEngineWhenNotScheduled() {
        let t = AgentTemplateInfo(slug: "commander", name: "Commander", engine: "claude")
        XCTAssertEqual(t.category, "Claude")
    }

    func testCategoryGroupsRolePersonasFirst() throws {
        let t = AgentTemplateInfo(slug: "developer", name: "Developer",
                                   engine: "claude", hasSchedule: true, personaRole: "developer")
        XCTAssertEqual(t.category, "Role personas",
            "a declared persona.role outranks schedule and engine grouping")
        let json = #"{"slug":"debugger","name":"Debugger","persona_role":"debugger"}"#
        let decoded = try JSONDecoder().decode(AgentTemplateInfo.self, from: Data(json.utf8))
        XCTAssertEqual(decoded.personaRole, "debugger")
        XCTAssertEqual(AgentTemplateGallery.filter([decoded], query: "debugger").count, 1)
        let none = try JSONDecoder().decode(AgentTemplateInfo.self, from: Data(#"{"slug":"blank","name":"Blank"}"#.utf8))
        XCTAssertEqual(none.personaRole, "", "an absent persona_role decodes to empty, not a failure")
    }

    func testCategoryFallsBackToGeneralPurposeWithNoEngineOrSchedule() {
        let t = AgentTemplateInfo(slug: "blank", name: "Blank")
        XCTAssertEqual(t.category, "General purpose")
    }

    func testCategoryUsesTheSharedEngineLabelsNotRawCapitalization() {
        // codex/gemini/antigravity/local all happen to self-capitalize
        // correctly today; this pins that the category goes through the
        // SAME label table the engine picker/badges use, so a future
        // engine with a different display form (an acronym, say) can't
        // drift between the badge and the category header.
        let t = AgentTemplateInfo(slug: "x", name: "X", engine: "codex")
        XCTAssertEqual(t.category, AgentBuilderSheet.engineLabels["codex"])
    }

    // MARK: - search filter (AgentTemplateGallery.filter, pure)

    private let fixtures: [AgentTemplateInfo] = [
        .init(slug: "deep-researcher", name: "Deep researcher",
              description: "Conducts multi-step web research with source synthesis and citations.",
              engine: "claude"),
        .init(slug: "release-manager", name: "Release Manager",
              description: "Owns the merge queue and ships to TestFlight.", engine: "codex"),
        .init(slug: "blank", name: "Blank", description: "A blank starting point."),
    ]

    func testFilterEmptyQueryReturnsEverything() {
        XCTAssertEqual(AgentTemplateGallery.filter(fixtures, query: "").map(\.slug),
                       fixtures.map(\.slug))
        XCTAssertEqual(AgentTemplateGallery.filter(fixtures, query: "   ").map(\.slug),
                       fixtures.map(\.slug), "an all-whitespace query is also \"show everything\"")
    }

    func testFilterMatchesNameCaseInsensitively() {
        XCTAssertEqual(AgentTemplateGallery.filter(fixtures, query: "BLANK").map(\.slug), ["blank"])
    }

    func testFilterMatchesDescription() {
        XCTAssertEqual(AgentTemplateGallery.filter(fixtures, query: "testflight").map(\.slug),
                       ["release-manager"])
    }

    func testFilterMatchesEngine() {
        XCTAssertEqual(AgentTemplateGallery.filter(fixtures, query: "codex").map(\.slug),
                       ["release-manager"])
    }

    func testFilterNoMatchReturnsEmpty() {
        XCTAssertEqual(AgentTemplateGallery.filter(fixtures, query: "nonexistent-xyz"), [])
    }

    // MARK: - section grouping (AgentTemplateGallery.sections, pure)

    func testSectionsGroupInFirstSeenOrderNeverAlphabetical() {
        // "Claude" would sort before "General purpose" alphabetically; the
        // CLI order here puts a General-purpose template first, and the
        // grouping must preserve that -- it buckets, it never re-sorts.
        let ordered: [AgentTemplateInfo] = [
            .init(slug: "blank", name: "Blank"),
            .init(slug: "commander", name: "Commander", engine: "claude"),
            .init(slug: "spec-extractor", name: "Spec extractor"),
        ]
        let sections = AgentTemplateGallery.sections(ordered)
        XCTAssertEqual(sections.map(\.category), ["General purpose", "Claude"])
        XCTAssertEqual(sections[0].items.map(\.slug), ["blank", "spec-extractor"])
        XCTAssertEqual(sections[1].items.map(\.slug), ["commander"])
    }

    func testSectionsOfEmptyInputIsEmpty() {
        XCTAssertEqual(AgentTemplateGallery.sections([]), [])
    }

    // MARK: - AgentTemplateCard Equatable boundary (PaneRowBoundaryTests pattern)

    func testAgentTemplateCardEquality() {
        let t = AgentTemplateInfo(slug: "blank", name: "Blank", description: "A blank starting point.")
        XCTAssertEqual(AgentTemplateCard(template: t, selected: false, onSelect: {}),
                       AgentTemplateCard(template: t, selected: false, onSelect: { _ = 1 }),
                       "identical template + selection compares equal despite freshly-captured closures")
        XCTAssertNotEqual(AgentTemplateCard(template: t, selected: false, onSelect: {}),
                          AgentTemplateCard(template: t, selected: true, onSelect: {}),
                          "selecting this card must change its own equatable identity")
        let other = AgentTemplateInfo(slug: "deep-researcher", name: "Deep researcher")
        XCTAssertNotEqual(AgentTemplateCard(template: t, selected: false, onSelect: {}),
                          AgentTemplateCard(template: other, selected: false, onSelect: {}))
    }
}

// Runtime body-eval probe (the AgentTemplateRowBodyEvalTests pattern,
// reapplied to the card): a card's own equatable identity must be
// unchanged by an unrelated keystroke (the search field) and must change
// when its own selection state changes.
@MainActor
final class AgentTemplateCardBodyEvalTests: XCTestCase {
    final class Driver: ObservableObject {
        @Published var query = ""
        @Published var selected = false
    }

    struct Host: View {
        @ObservedObject var driver: Driver
        let template: AgentTemplateInfo
        var body: some View {
            VStack {
                // The search-field stand-in: typing here re-evaluates THIS
                // parent body on every keystroke, same as the real gallery.
                Text("query \(driver.query)")
                AgentTemplateCard(template: template, selected: driver.selected).equatable()
            }
        }
    }

    private func pump(_ seconds: TimeInterval = 0.05) {
        RunLoop.main.run(until: Date().addingTimeInterval(seconds))
    }

    func testTypingInSearchDoesNotChangeCardIdentity() throws {
        var count = 0
        AgentTemplateCard.bodyEvalProbe = { _ in count += 1 }
        defer { AgentTemplateCard.bodyEvalProbe = nil }

        let template = AgentTemplateInfo(slug: "blank", name: "Blank", description: "A blank starting point.")
        let driver = Driver()
        let hosting = NSHostingView(rootView: Host(driver: driver, template: template))
        hosting.frame = NSRect(x: 0, y: 0, width: 420, height: 200)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        pump()

        guard count > 0 else {
            throw XCTSkip("NSHostingView did not evaluate SwiftUI bodies in this environment")
        }

        let before = AgentTemplateCard(template: template, selected: driver.selected)
        driver.query = "re"
        hosting.layoutSubtreeIfNeeded()
        pump()
        driver.query = "research"
        hosting.layoutSubtreeIfNeeded()
        pump()
        let after = AgentTemplateCard(template: template, selected: driver.selected)
        XCTAssertEqual(before, after,
            "typing in the search field must never change the template card's own equatable identity")

        driver.selected = true
        hosting.layoutSubtreeIfNeeded()
        pump()
        let selected = AgentTemplateCard(template: template, selected: driver.selected)
        XCTAssertNotEqual(after, selected,
            "selecting the template must change the card's own equatable identity")
    }
}
