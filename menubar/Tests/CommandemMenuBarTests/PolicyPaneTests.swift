import XCTest
@testable import CommandemMenuBar

// Decode contract for `commandem policy --json`: Go marshals nil slices as
// null, so every tier must tolerate null/absent arrays; entries map to
// friendly display names Swift-side.
final class PolicyPaneTests: XCTestCase {
    func testDecodeFullEnvelope() throws {
        let json = """
        {"project":"","global_path":"/x/policy.toml","effective":{
          "deny":[{"entry":"Bash(gh:*)","tier":"deny","source":"floor"}],
          "ask":[{"entry":"Bash(docker push:*)","tier":"ask","source":"global"}],
          "allow":null,
          "lifts":[{"entry":"Bash(git push:*)","tier":"lift","source":"global"}]}}
        """
        let env = try JSONDecoder().decode(PolicyEnvelope.self, from: Data(json.utf8))
        XCTAssertEqual(env.effective.deny.count, 1)
        XCTAssertEqual(env.effective.ask.first?.friendly, "docker push")
        XCTAssertEqual(env.effective.allow.count, 0, "null array must decode as empty")
        XCTAssertEqual(env.effective.lifts.first?.friendly, "git push")
    }

    func testDecodeAllNullTiers() throws {
        let json = #"{"global_path":null,"effective":{"deny":null,"ask":null,"allow":null,"lifts":null}}"#
        let env = try JSONDecoder().decode(PolicyEnvelope.self, from: Data(json.utf8))
        XCTAssertTrue(env.effective.deny.isEmpty && env.effective.lifts.isEmpty)
    }

    func testFriendlyNameMirror() {
        XCTAssertEqual(PolicyRule(entry: "Bash(git push:*)", tier: "deny", source: "floor").friendly, "git push")
        XCTAssertEqual(PolicyRule(entry: "WebFetch", tier: "deny", source: "floor").friendly, "WebFetch")
    }
}
