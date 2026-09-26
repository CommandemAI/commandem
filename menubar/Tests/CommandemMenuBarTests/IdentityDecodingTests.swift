import XCTest
@testable import CommandemMenuBar

// The visual-identity fields (internal/identity, additive 2026-07)
// decode from their snake_case wire names, and their absence (an older
// Go binary) decodes to nil rather than failing the project row.
final class IdentityDecodingTests: XCTestCase {
    func testProjectIdentityFieldsDecode() throws {
        let json = """
        [{"name":"Commandem","working_dir":"/p",
          "icon_emoji":"🧭","icon_image":"/tmp/icons/Commandem.png",
          "icon_color":"#4f9fd6","monogram":"P"},
         {"name":"Old","working_dir":"/o"}]
        """
        let ps = try JSONDecoder().decode([CommandemProject].self, from: json.data(using: .utf8)!)
        XCTAssertEqual(ps[0].iconEmoji, "🧭")
        XCTAssertEqual(ps[0].iconImage, "/tmp/icons/Commandem.png")
        XCTAssertEqual(ps[0].iconColor, "#4f9fd6")
        XCTAssertEqual(ps[0].monogram, "P")
        XCTAssertNil(ps[1].iconEmoji, "older-binary project decodes with nil identity")
        XCTAssertNil(ps[1].monogram)
    }

	func testProjectTokenBudgetDecodesAdditively() throws {
		let json = """
		[{"name":"Commandem","working_dir":"/p","token_budget":{"limit":2000000,"used":1700000,"percent":85,"window":"7d","scope":"claude transcripts + token-reporting agent runs","partial":true,"unreported_runs":2,"measured_at":"2026-09-26T12:00:00Z"}},
		 {"name":"Old","working_dir":"/o"}]
		"""
		let projects = try JSONDecoder().decode([CommandemProject].self, from: Data(json.utf8))
		XCTAssertEqual(projects[0].tokenBudget?.percent, 85)
		XCTAssertEqual(projects[0].tokenBudget?.unreportedRuns, 2)
		XCTAssertNil(projects[1].tokenBudget)
	}
}
