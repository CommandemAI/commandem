import XCTest
@testable import CommandemMenuBar

final class AntigravityOrderingTests: XCTestCase {
    private func assertAntigravityBeforeGemini(_ list: [String], _ label: String, file: StaticString = #filePath, line: UInt = #line) {
        guard let agy = list.firstIndex(of: "antigravity"),
              let gem = list.firstIndex(of: "gemini") else {
            XCTFail("\(label) must contain both antigravity and gemini: \(list)", file: file, line: line)
            return
        }
        XCTAssertLessThan(agy, gem, "\(label) must list antigravity before legacy gemini", file: file, line: line)
    }

    func testSwiftPickersListAntigravityBeforeLegacyGemini() {
        assertAntigravityBeforeGemini(AgentBuilderSheet.engineChoices, "AgentBuilderSheet.engineChoices")
        assertAntigravityBeforeGemini(CredentialRoutePresentation.agentChoices, "CredentialRoutePresentation.agentChoices")
        assertAntigravityBeforeGemini(MentionRoute.agents, "MentionRoute.agents")
        assertAntigravityBeforeGemini(ChatAgentPrefs.builtIn, "ChatAgentPrefs.builtIn")
    }
}
