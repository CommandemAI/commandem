import XCTest
@testable import CommandemMenuBar

final class FirstRunDependencyTests: XCTestCase {
    func testMissingGitOffersCommandLineTools() {
        XCTAssertTrue(FirstRunDependency.gitNeedsCommandLineTools(
            "commandem: install merge driver: xcode-select: note: No developer tools were found, requesting install."))
        XCTAssertTrue(FirstRunDependency.gitNeedsCommandLineTools(
            "commandem: install merge driver: no trusted git binary found (checked /usr/bin, /opt/homebrew/bin, /usr/local/bin)"))
        XCTAssertFalse(FirstRunDependency.gitNeedsCommandLineTools("fatal: not a git repository"))
        XCTAssertFalse(FirstRunDependency.gitNeedsCommandLineTools("commandem: write manifest: permission denied"))
    }

    func testMissingNPMOffersOfficialNodeInstaller() {
        XCTAssertEqual(
            FirstRunDependency.nodeInstaller("commandem: npm not found on PATH. Install Node.js/npm first, or follow the vendor docs: https://example.invalid"),
            URL(string: "https://nodejs.org/en/download/"))
        XCTAssertNil(FirstRunDependency.nodeInstaller("commandem: npm prefix could not be determined."))
    }
}
