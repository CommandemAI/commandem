import XCTest
@testable import CommandemMenuBar

final class TerminalEnvironmentTests: XCTestCase {
    private func charmap(_ env: [String: String]) throws -> String {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/locale")
        p.arguments = ["charmap"]
        p.environment = env
        let out = Pipe()
        p.standardOutput = out
        try p.run(); p.waitUntilExit()
        return String(decoding: out.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }

    func testLaunchdStyleEnvironmentGetsAUTF8Locale() throws {
        let base = ["PATH": "/usr/bin:/bin", "HOME": NSTemporaryDirectory()]
        let env = TerminalEnvironment.build(base: base)
        XCTAssertEqual(try charmap(env), "UTF-8")
        XCTAssertEqual(env["COLORTERM"], "truecolor")
        XCTAssertEqual(env["TERM_PROGRAM"], "Commandem")
        XCTAssertEqual(env["TERM"], "xterm-256color")
    }

    func testControlShowsTheUnfixedEnvironmentIsNotUTF8() throws {
        XCTAssertNotEqual(try charmap(["PATH": "/usr/bin:/bin"]), "UTF-8")
    }

    func testAnExistingLocaleIsNeverOverridden() {
        for key in ["LANG", "LC_ALL", "LC_CTYPE"] {
            let env = TerminalEnvironment.build(base: [key: "de_DE.ISO8859-1"])
            XCTAssertEqual(env[key], "de_DE.ISO8859-1")
            XCTAssertEqual(env.filter { $0.key.hasPrefix("L") }.count, 1)
        }
    }

    func testLocaleDerivedFromCurrentWithFallback() {
        XCTAssertEqual(TerminalEnvironment.build(base: [:], locale: Locale(identifier: "fr_FR"))["LANG"], "fr_FR.UTF-8")
        XCTAssertEqual(TerminalEnvironment.build(base: [:], locale: Locale(identifier: "en"))["LANG"], "en_US.UTF-8")
    }
}
