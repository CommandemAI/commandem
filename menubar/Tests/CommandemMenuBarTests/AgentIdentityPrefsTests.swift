import XCTest
@testable import CommandemMenuBar

/// AgentIdentityPrefs is the display name of the fleet orchestration agent
/// (default "Em"), the value substituted into the copy commandem itself owns
/// (the chat empty state, fleet notifications). It is PRODUCT SURFACE only --
/// never a model persona prompt, never renaming engine attribution -- so this
/// test pins the two behaviors the copy depends on: the built-in default, and a
/// user override round-tripping through the same key the empty state / the
/// notification title read.
final class AgentIdentityPrefsTests: XCTestCase {

    override func setUp() {
        super.setUp()
        UserDefaults.standard.removeObject(forKey: AgentIdentityPrefs.key)
    }

    override func tearDown() {
        UserDefaults.standard.removeObject(forKey: AgentIdentityPrefs.key)
        super.tearDown()
    }

    func testDefaultIsEm() {
        XCTAssertEqual(AgentIdentityPrefs.name, "Em")
        XCTAssertEqual(AgentIdentityPrefs.defaultName, "Em")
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
        // stays minimal; the effective name falls back to "Em".
        AgentIdentityPrefs.setName("Rex")
        AgentIdentityPrefs.setName(AgentIdentityPrefs.defaultName)
        XCTAssertNil(UserDefaults.standard.string(forKey: AgentIdentityPrefs.key))
        XCTAssertEqual(AgentIdentityPrefs.name, "Em")

        AgentIdentityPrefs.setName("   ")
        XCTAssertNil(UserDefaults.standard.string(forKey: AgentIdentityPrefs.key))
        XCTAssertEqual(AgentIdentityPrefs.name, "Em")
    }

    func testWhitespaceIsTrimmed() {
        AgentIdentityPrefs.setName("  Nova  ")
        XCTAssertEqual(AgentIdentityPrefs.name, "Nova")
    }
}
