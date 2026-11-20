#if DEBUG
import AppKit
import SwiftUI

enum MessageInfoFixture {
    static var messages: [CommandemChat.ChatMessage] {
        let stamp = Date(timeIntervalSince1970: 1_795_168_800)
        return [
            .init(role: "user", text: "Check the sample report.", timestamp: stamp),
            .init(role: "assistant", text: "I checked the report and updated the fixture.", timestamp: stamp.addingTimeInterval(45)),
            .init(role: "assistant", text: "The follow-up test passed.", timestamp: stamp.addingTimeInterval(47)),
            .init(role: "user", text: ChatAutomaticReason.operatorNote.wirePrefix
                    + "[operator from @fixture-review] The sample is ready for verification.",
                  timestamp: stamp.addingTimeInterval(64), automaticReason: .operatorNote),
        ]
    }

    static var finalReply: CommandemChat.ChatMessage {
        .init(role: "assistant", text: "The reviewed fixture is ready.", timestamp: Date(timeIntervalSince1970: 1_795_168_899))
    }

    static var meta: ChatTurnMeta {
        .init(agent: "Codex", model: "sample-model", account: "work",
              durationSeconds: 48, promptTokens: 123, outputTokens: 42, contextPercent: 41)
    }
}

extension Snapshot {
    static func renderMessageInfoSamples(into dir: String) {
        let suite = "snapshot-message-info-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { return }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        ChatStylePreset.conversation.apply(to: defaults)
        let messages = MessageInfoFixture.messages + [MessageInfoFixture.finalReply]
        let info = MessageInfo.rows(for: MessageInfoFixture.finalReply, meta: MessageInfoFixture.meta)
        for dark in [false, true] {
            let theme = dark ? "dark" : "light"
            defaults.set(theme, forKey: ThemePrefs.modeKey)
            shot("message-info-transcript-" + theme, into: dir, size: CGSize(width: 860, height: 520)) {
                TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System", newMarker: nil)
                    .environment(\.chatAgentName, "Codex")
                    .environment(\.transcriptLook, QuestionCalloutFixture.look)
                    .padding(18)
                    .frame(width: 860, height: 520, alignment: .topLeading)
                    .defaultAppStorage(defaults)
                    .preferredColorScheme(dark ? .dark : .light)
            }
            shot("message-info-popover-" + theme, into: dir, size: CGSize(width: 390, height: 360)) {
                MessageInfoPopover(rows: info).frame(width: 390, height: 360, alignment: .topLeading)
                    .background(Color(nsColor: dark ? .underPageBackgroundColor : .windowBackgroundColor))
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}
#endif
