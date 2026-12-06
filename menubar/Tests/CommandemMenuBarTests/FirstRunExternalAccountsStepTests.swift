import XCTest
@testable import CommandemMenuBar

@MainActor
final class FirstRunExternalAccountsStepTests: XCTestCase {
    func testOptionalChecksUseExactSelectorsAndPreserveRemediation() async {
        var arguments: [[String]] = []
        let model = FirstRunExternalAccountsModel(commandemPath: "/fixture/commandem") { _, args, _ in
            arguments.append(args)
            return .init(stdout: """
                {"schema_version":1,"inventory_scope":"infra.notion","items":[
                  {"id":"infra.notion","kind":"infra","vendor":"notion","profile":"",
                   "state":"not_configured","fix":"set COMMANDEM_NOTION_TOKEN to a Notion integration token"}]}
                """, exitCode: 0)
        }

        XCTAssertFalse(model.expanded)
        XCTAssertTrue(arguments.isEmpty)
        await model.check(.notion)
        XCTAssertEqual(model.results[.notion], .init(
            state: .needsSetup, remediation: "set COMMANDEM_NOTION_TOKEN to a Notion integration token"))
        await model.check(.github)
        XCTAssertEqual(arguments, [
            ["setup", "--json", "--only", "notion"], ["setup", "--json", "--only", "gh"]
        ])
        XCTAssertEqual(model.results[.github], .init(state: .unverified, remediation: nil))
    }
}
