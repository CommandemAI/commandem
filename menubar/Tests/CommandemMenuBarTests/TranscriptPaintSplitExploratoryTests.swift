import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owned receiving exploration of the owner's reported state; NOT a reproduction
/// claim. A synthetic Overview companion fixes the pane width without reading any
/// real project or provider. Normal source/layout is used; no zero-height forcing.
@MainActor
final class TranscriptPaintSplitExploratoryTests: XCTestCase {
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    func testSevenHundredPointConversationDarkStreamingQueuedExploration() throws {
        let suite = "blank-transcript-fixture-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let chat = CommandemChat(), project = "owned-blank-fixture-" + UUID().uuidString
        chat.registryProject = project; chat.registryPreferenceKey = project; chat.registryAgent = "codex"
        chat.messages = (0..<8).map { .init(role: "assistant", text: "Owned received source \($0). Visible transcript text.") }
        var queued = CommandemChat.ChatMessage(role: "user", text: "Owned queued instruction")
        queued.queued = true
        var steering = CommandemChat.ChatMessage(role: "user", text: "Owned steering instruction")
        steering.steering = true
        chat.messages += [queued, steering]
        chat.streaming = "Owned streaming text continues"; chat.busy = true
        defer { chat.streaming = ""; chat.busy = false }
        ChatLastRead.set(project, try XCTUnwrap(chat.messages.last?.timestamp))
        let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        let look = Snapshot.chatLook(for: .conversation, colour: .calm)
        let root = HStack(spacing: 0) {
            ChatTranscriptView(project: project, chat: chat, bubbleColorName: "Blue",
                fontDesignName: "System", fontSizeName: "Default", showAllHistory: true,
                expandedTools: [], findScrollTarget: nil, isResume: false,
                onShowAllHistory: {}, actions: actions)
                .frame(width: 700, height: 620)
            Text("Owned Overview companion").frame(width: 300, height: 620)
        }.environment(\.transcriptLook, look).environment(\.colorScheme, .dark)
            .defaultAppStorage(defaults)
        let host = NSHostingView(rootView: root)
        host.frame = .init(x: 0, y: 0, width: 1000, height: 620)
        let window = OwnedWindow(contentRect: .init(x: -30000, y: -30000, width: 1000, height: 620),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        let originalFrontmost = NSWorkspace.shared.frontmostApplication?.processIdentifier
        window.contentView = host; window.orderBack(nil)
        defer {
            if originalFrontmost != getpid() {
                XCTAssertNotEqual(NSWorkspace.shared.frontmostApplication?.processIdentifier, getpid())
            }
            XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
            window.orderOut(nil); window.contentView = nil; window.close()
        }
        var scroll: NSScrollView?
        let deadline = Date().addingTimeInterval(2)
        while scroll == nil, Date() < deadline {
            host.layoutSubtreeIfNeeded()
            var queue: [NSView] = [host], index = 0
            while index < queue.count, index < 512 {
                let view = queue[index]; index += 1
                if let value = view as? NSScrollView { scroll = value; break }
                queue.append(contentsOf: view.subviews.prefix(max(0, 512 - queue.count)))
            }
            if scroll == nil { RunLoop.main.run(until: Date().addingTimeInterval(0.01)) }
        }
        let native = try XCTUnwrap(scroll, "INSTRUMENT_INVALID actual transcript scroll absent")
        XCTAssertEqual(native.bounds.width, 700, accuracy: 0.01)
        XCTAssertEqual(chat.messages.count, 10); XCTAssertFalse(chat.streaming.isEmpty)
        XCTAssertTrue(chat.messages.suffix(2).contains(where: { $0.queued }))
        XCTAssertTrue(chat.messages.suffix(2).contains(where: { $0.steering }))
        if let doc = native.documentView {
            native.contentView.scroll(to: .init(x: 0, y: max(0, doc.bounds.height - native.contentView.bounds.height)))
            native.reflectScrolledClipView(native.contentView)
        }
        let admission = TranscriptPaintNativeSampler.admission(scroll: native)
        guard admission == .eligible else {
            print("TRANSCRIPT_BLANK_EXPLORATION_V1 verdict=INCONCLUSIVE production_admission=\(admission.rawValue) pane_width=700 source_flags_delivered=true quota=zero")
            // Offscreen ownership does not authorize a hidden bypass. No model context,
            // native census, timer episode or bug reproduction is claimed on rejection.
            return
        }
        var c = TranscriptPaintDiagnostics.Context()
        c.modelMessages = chat.messages.count; c.renderedMessages = chat.messages.count
        c.streaming = true; c.busy = true; c.queuedTailCount = 1; c.steeringTailCount = 1
        c.look = "conversation"; c.colour = "calm"; c.scheme = "dark"
        var samples: [TranscriptPaintDiagnostics.Sample] = []
        for _ in 0..<4 {
            host.layoutSubtreeIfNeeded()
            if let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) {
                host.cacheDisplay(in: host.bounds, to: bitmap)
            }
            samples.append(TranscriptPaintNativeSampler.sample(scroll: native, context: c,
                at: ProcessInfo.processInfo.systemUptime))
            RunLoop.main.run(until: Date().addingTimeInterval(0.25))
        }
        XCTAssertTrue(samples.contains(where: { $0.geometry.instantiatedBodies + $0.geometry.instantiatedTails > 0 }),
            "INSTRUMENT_INVALID no actual native transcript owner delivered")
        let visible = samples.contains(where: { $0.evidence == .visibleNativeGlyphDraw })
        let verdict = visible ? "NOT_REPRODUCED_native_text_draw_delivered" : "INCONCLUSIVE_no_native_draw_receipt"
        let data = try JSONEncoder().encode(samples)
        print("TRANSCRIPT_BLANK_EXPLORATION_V1 verdict=\(verdict) quota=zero production_admission=eligible native_only=true samples=" + String(decoding: data, as: UTF8.self))
        // No expectation that this synthetic fixture reproduces the unobserved owner bug.
    }
}
