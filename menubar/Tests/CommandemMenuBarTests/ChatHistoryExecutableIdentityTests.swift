import Foundation
import XCTest
@testable import CommandemMenuBar

final class ChatHistoryExecutableIdentityTests: XCTestCase {
    private func scratch(_ body: (URL) throws -> Void) throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("history-executable-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        try body(root)
    }
    func testAbsentAndNonExecutableAreUnavailable() throws {
        try scratch { root in
            let path = root.appendingPathComponent("fake-cli")
            XCTAssertNil(ChatHistoryExecutableIdentity.inspect(path.path))
            try Data("fixture".utf8).write(to: path)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
            XCTAssertNil(ChatHistoryExecutableIdentity.inspect(path.path))
            XCTAssertNil(ChatHistoryExecutableIdentity.inspect(root.path))
        }
    }
    func testSameIdentityHealthyAndReplacementInvalidates() throws {
        try scratch { root in
            let path = root.appendingPathComponent("fake-cli")
            try Data("first fixture".utf8).write(to: path)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: path.path)
            let before = try XCTUnwrap(ChatHistoryExecutableIdentity.inspect(path.path))
            XCTAssertEqual(before, ChatHistoryExecutableIdentity.inspect(path.path))
            let replacement = root.appendingPathComponent("replacement")
            try Data("other fixture".utf8).write(to: replacement)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: replacement.path)
            try FileManager.default.removeItem(at: path)
            try FileManager.default.moveItem(at: replacement, to: path)
            XCTAssertNotEqual(before, ChatHistoryExecutableIdentity.inspect(path.path))
        }
    }
    func testConfiguredSymlinkRetargetChangesIdentity() throws {
        try scratch { root in
            let first = root.appendingPathComponent("first")
            let second = root.appendingPathComponent("second")
            for path in [first, second] {
                try Data("same fixture".utf8).write(to: path)
                try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: path.path)
            }
            let link = root.appendingPathComponent("cli-link")
            try FileManager.default.createSymbolicLink(at: link, withDestinationURL: first)
            let before = try XCTUnwrap(ChatHistoryExecutableIdentity.inspect(link.path))
            XCTAssertEqual(before.path, link.path)
            try FileManager.default.removeItem(at: link)
            try FileManager.default.createSymbolicLink(at: link, withDestinationURL: second)
            XCTAssertNotEqual(before, ChatHistoryExecutableIdentity.inspect(link.path))
        }
    }
}
