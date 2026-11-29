import XCTest
@testable import CommandemMenuBar

/// The Admiral skin (Mission m-dba62cfd): the one status strip, the amber
/// problem badge, the fleet composer wording and the relayed owner-step card.
@MainActor
final class AdmiralSkinTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suite = "commandem-admiral-skin-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)!
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    private func strip(_ phase: AdmiralStatusStore.Phase, steps: Int = 0, failure: String? = nil, on: Bool = true,
                       undelivered: String? = nil, control: String? = nil) -> AdmiralStrip {
        AdmiralStrip.make(phase: phase, stepCount: steps, stepFailure: failure, deliverOn: on,
                          undelivered: undelivered, controlError: control)
    }

    func testStripCarriesStateStepsAndDeliveryInOneValue() {
        let s = strip(.loaded(AdmiralSnapshotCatalog.fixture), steps: 2)
        XCTAssertEqual(s.state, "Watching")
        XCTAssertEqual(s.steps, "2 steps waiting")
        XCTAssertEqual(s.delivery, "Wakes auto")
        XCTAssertTrue(s.problems.isEmpty, "a healthy strip shows no amber badge")
        XCTAssertEqual(strip(.idle, steps: 1, on: false).steps, "1 step waiting")
        XCTAssertEqual(strip(.idle, on: false).delivery, "Wakes held")
        XCTAssertNil(strip(.idle).steps)
    }

    func testEveryRecordingAndDeliveryProblemRaisesTheBadge() {
        let s = strip(.loaded(AdmiralSnapshotCatalog.fixture), failure: "Posted a step but could not record it yet; will retry.",
                      undelivered: "Wake #7 undelivered: chat not running", control: "could not switch")
        XCTAssertEqual(s.problems.count, 3)
        XCTAssertEqual(strip(.unavailable("no verb")).problems.count, 1)
        XCTAssertEqual(strip(.idle, failure: "").problems.count, 0, "an empty failure is not a problem")
        XCTAssertTrue(s.accessibilitySummary.contains("3 problems"))
    }

    func testFleetPlaceholderOnlyInTheAdmiralChat() {
        let ns = AdmiralTab.ensureNamespace(host: "Commandem")
        XCTAssertEqual(AdmiralTab.composerPlaceholder(namespace: ns, project: "Commandem"), "Command the fleet...")
        XCTAssertEqual(AdmiralTab.composerPlaceholder(namespace: "Commandem", project: "Commandem"),
                       "What's next for Commandem?")
    }

    /// The exact shape Go posts (internal/admiral/steps.go stepMessage).
    private let post = "@Admiral [commandem owner step t-0a1b2c3d] Owner step from Pathem: Pick the release channel\n\n"
        + "Show this step to the owner as written, with its options, and wait for their reply. Do not answer for them and do not act on it yourself; the app relays the reply to the lane that asked.\n\n"
        + "Project: Pathem | Kind: decision | Waiting: 2h\n\nStable reaches everyone at once."

    func testOwnerStepPostParsesToAnInsetCardWithoutTheInstruction() throws {
        let card = try XCTUnwrap(FleetRelayCard.parse(post))
        XCTAssertEqual(card.project, "Pathem")
        XCTAssertEqual(card.title, "Pick the release channel")
        XCTAssertTrue(card.body.contains("Stable reaches everyone"))
        XCTAssertFalse(card.body.contains("Show this step to the owner"), "the instruction to the Admiral is not for the owner")
        // The legacy post without the redundant @handle still parses.
        XCTAssertNotNil(FleetRelayCard.parse(String(post.dropFirst("@Admiral ".count))))
    }

    func testOrdinaryTurnsAreNeverCards() {
        XCTAssertNil(FleetRelayCard.parse("What is waiting on me?"))
        XCTAssertNil(FleetRelayCard.parse("@Admiral check the fleet"))
        XCTAssertNil(FleetRelayCard.parse("[commandem owner step t-1] no stem"))
    }

    func testRelayCardIsOneAccentDecoratedRunInTheDocument() throws {
        let card = try XCTUnwrap(FleetRelayCard.parse(post))
        let m = CommandemChat.ChatMessage(role: "user", text: post)
        let out = TranscriptDoc.fleetRelayFragment(card, m: m, style: TranscriptDoc.Style(bodySize: 13, designName: "System"), grouped: false, expanded: false)
        XCTAssertTrue(out.string.contains("OWNER STEP"))
        XCTAssertTrue(out.string.contains("Pick the release channel"))
        var found = false
        out.enumerateAttribute(TranscriptDoc.bubbleAttr, in: NSRange(location: 0, length: out.length)) { v, _, _ in
            if let d = v as? BubbleDecoration, d.treatment == .accentCard, d.messageID == m.id { found = true }
        }
        XCTAssertTrue(found, "the card carries the accent card decoration, in the one document")
    }
}
