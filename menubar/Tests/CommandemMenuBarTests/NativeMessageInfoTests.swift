import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class NativeMessageInfoTests: XCTestCase {
    func testAllNativeTooltipDelegatesResolveTheExactMessage() throws {
        _ = NSApplication.shared
        var one = CommandemChat.ChatMessage(role: "assistant", text: "Identical reply")
        one.timestamp = Date(timeIntervalSince1970: 1_700_000_000)
        var two = CommandemChat.ChatMessage(role: "assistant", text: "Identical reply")
        two.timestamp = one.timestamp.addingTimeInterval(3600)
        var style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        style.showInfoDot = true
        let document = TranscriptDoc.build([one, two], style: style, newMarker: nil)
        let view = TranscriptTextView()
        view.textStorage?.setAttributedString(document)
        view.infoMessages = { [one, two] }
        view.infoRecorded = { .init(model: $0 == one.id ? "first-model" : "second-model") }
        var anchors: [UUID: Int] = [:]
        document.enumerateAttribute(.link, in: NSRange(location: 0, length: document.length)) { value, range, _ in
            guard let url = value as? URL, let hit = TranscriptDoc.parseLink(url),
                  hit.action == MessageInfo.action else { return }
            anchors[hit.id] = range.location
        }
        let a = try XCTUnwrap(anchors[one.id])
        let b = try XCTUnwrap(anchors[two.id])
        let main = AppKitTranscriptView.Coordinator()
        let settled = TranscriptDocView.Coordinator()
        let tail = TranscriptFragmentHost.Coordinator()
        XCTAssertTrue(main.textView(view, willDisplayToolTip: MessageInfo.title, forCharacterAt: a)?.contains("Model: first-model") == true,
                      "MESSAGE_INFO_NATIVE_MAIN_TOOLTIP")
        XCTAssertTrue(settled.textView(view, willDisplayToolTip: MessageInfo.title, forCharacterAt: b)?.contains("Model: second-model") == true,
                      "MESSAGE_INFO_NATIVE_SETTLED_TOOLTIP")
        XCTAssertTrue(tail.textView(view, willDisplayToolTip: MessageInfo.title, forCharacterAt: b)?.contains("Model: second-model") == true,
                      "MESSAGE_INFO_NATIVE_TAIL_TOOLTIP")
    }
}
