import XCTest
@testable import CommandemMenuBar

/// AgentIdentityPrefs is the display name of the fleet orchestration agent
/// (default "Admiral"), the value substituted into the copy commandem itself owns
/// (the chat empty state, fleet notifications). It is PRODUCT SURFACE only --
/// never a model persona prompt, never renaming engine attribution -- so this
/// test pins the two behaviors the copy depends on: the built-in default, and a
/// user override round-tripping through the same key the empty state / the
/// notification title read.
/// ISOLATION: `AgentIdentityPrefs` has no injectable `defaults` parameter --
/// it's a direct, uncached `UserDefaults.standard` read deliberately kept
/// cheap for a render leaf (see its doc comment in ChatPrefs.swift). Routed
/// through `TestPrefsOverride` instead, so this suite can redirect it to an
/// isolated per-test domain rather than racing every other `swift test`
/// process on the machine's shared `com.apple.dt.xctest.tool` domain.
final class AgentIdentityPrefsTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-agent-identity-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    func testDefaultIsAdmiral() {
        XCTAssertEqual(AgentIdentityPrefs.name, "Admiral")
        XCTAssertEqual(AgentIdentityPrefs.defaultName, "Admiral")
    }

    // The default applies only when nothing is saved: an explicitly saved Commander stays Commander,
    // and is never treated as unset or rewritten.
    func testASavedCommanderStaysCommander() {
        AgentIdentityPrefs.setName("Commander")
        XCTAssertEqual(defaults.string(forKey: AgentIdentityPrefs.key), "Commander")
        XCTAssertEqual(AgentIdentityPrefs.name, "Commander")
        defaults.set("Commander", forKey: AgentIdentityPrefs.key)
        XCTAssertEqual(AgentIdentityPrefs.name, "Commander", "a value saved before this change is read as saved")
    }

    func testOverrideRoundTrips() {
        AgentIdentityPrefs.setName("Rex")
        XCTAssertEqual(AgentIdentityPrefs.name, "Rex")
        // The exact string the empty state renders is a pure interpolation of
        // this value, so proving the value proves the copy.
        XCTAssertEqual("Chat with \(AgentIdentityPrefs.name) about API Server",
                       "Chat with Rex about API Server")
    }

    func testEmptyAndDefaultClearTheKey() {
        // Setting the default (or empty/whitespace) removes the key so the file
        // stays minimal; the effective name falls back to "Admiral".
        AgentIdentityPrefs.setName("Rex")
        AgentIdentityPrefs.setName(AgentIdentityPrefs.defaultName)
        XCTAssertNil(defaults.string(forKey: AgentIdentityPrefs.key))
        XCTAssertEqual(AgentIdentityPrefs.name, "Admiral")

        AgentIdentityPrefs.setName("   ")
        XCTAssertNil(defaults.string(forKey: AgentIdentityPrefs.key))
        XCTAssertEqual(AgentIdentityPrefs.name, "Admiral")
    }

    func testWhitespaceIsTrimmed() {
        AgentIdentityPrefs.setName("  Nova  ")
        XCTAssertEqual(AgentIdentityPrefs.name, "Nova")
    }
}
