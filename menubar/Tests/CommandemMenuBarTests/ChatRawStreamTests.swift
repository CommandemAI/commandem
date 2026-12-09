import XCTest
@testable import CommandemMenuBar

final class ChatRawStreamTests: XCTestCase {
    func testRenderCapsLinesAndLineLengthAndSaysSo() {
        let lines = (0..<(ChatRawStreamLoader.maxLines + 25)).map { "line \($0)" }
        let out = ChatRawStreamLoader.render(lines: lines)
        XCTAssertEqual(out.text.split(separator: "\n").count, ChatRawStreamLoader.maxLines)
        XCTAssertTrue(out.text.hasSuffix("line \(ChatRawStreamLoader.maxLines + 24)"))
        XCTAssertTrue(out.note.contains("25 earlier lines not shown"))
        let long = ChatRawStreamLoader.render(lines: [String(repeating: "x", count: ChatRawStreamLoader.maxLineChars + 50)])
        XCTAssertTrue(long.text.hasSuffix("[line cut]"))
        XCTAssertLessThan(long.text.count, ChatRawStreamLoader.maxLineChars + 20)
    }

    func testLoadReadsTheClaudeSessionFileFromAPrivateHome() throws {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent("rawstream-\(UUID().uuidString)")
        let dir = home.appendingPathComponent(".claude/projects/-tmp-x", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: home) }
        try "{\"type\":\"user\"}\n{\"type\":\"assistant\"}\n"
            .write(to: dir.appendingPathComponent("sess-1.jsonl"), atomically: true, encoding: .utf8)
        let support = home.appendingPathComponent("support")
        let hit = ChatRawStreamLoader.load(agent: "claude", sessionID: "sess-1", account: nil, home: home,
                                           support: support, environment: [:])
        XCTAssertEqual(hit.text, "{\"type\":\"user\"}\n{\"type\":\"assistant\"}")
        let miss = ChatRawStreamLoader.load(agent: "claude", sessionID: "other", account: nil, home: home,
                                            support: support, environment: [:])
        XCTAssertEqual(miss.text, "")
        XCTAssertTrue(miss.note.contains("No session file"))
        XCTAssertTrue(ChatRawStreamLoader.load(agent: "claude", sessionID: nil, account: nil, home: home,
                                               support: support, environment: [:]).note.contains("No session yet"))
    }
}
