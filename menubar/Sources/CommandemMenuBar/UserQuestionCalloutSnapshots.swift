#if DEBUG
import AppKit
import SwiftUI

/// Synthetic component evidence only. No chat controller or provider is started.
enum QuestionCalloutFixture {
    static let question = "OWNED_SAME_QUESTION Should this fixture keep a question mark?"
    static let names = ["question-callout-light.png", "question-callout-dark.png"]
    static let messages: [CommandemChat.ChatMessage] = {
        func row(_ index: Int, _ role: String, _ text: String) -> CommandemChat.ChatMessage {
            var result = CommandemChat.ChatMessage(role: role, text: text)
            result.id = UUID(uuidString: String(format: "C0110A70-0000-4000-8000-%012d", index))!
            result.timestamp = Date(timeIntervalSince1970: 1_800_000_000 + Double(index * 20))
            return result
        }
        var steering = row(4, "user", "OWNED_STEERING_QUESTION Does steering remain ordinary user prose?")
        steering.steering = true
        var note = row(5, "user", ChatAutomaticReason.operatorNote.wirePrefix +
            "[operator from @fixture-lane] OWNED_NOTE_QUESTION Is this fixture note awaiting a reply?")
        note.automaticReason = .operatorNote
        return [row(1, "user", question), row(2, "assistant", question),
                row(3, "user", "OWNED_LITERAL_PIPE This | is plain user text."), steering, note,
                row(6, "user", "> [!WARNING]\n> OWNED_EXPLICIT_ALERT Keep this authored alert.")]
    }()
    static var look: TranscriptLookPrefs.Values {
        let values = ChatStylePreset.conversation.values
        var result = TranscriptLookPrefs.Values(familyRaw: "", lineSpacingRaw: values.lineSpacing,
            wrapCode: false, densityRaw: values.density, userFillRaw: "solid", agentFillRaw: values.agentFill,
            measure: values.measure, columnRaw: values.column)
        result.colour = .vivid
        return result
    }
}

extension Snapshot {
    static func renderUserQuestionCallouts(into dir: String) {
        let suite = "snapshot-user-question-callout-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { return }
        let beforeDefaults = TestPrefsOverride.active
        let beforeNote = HarnessLookSwitch.note, beforeThink = HarnessLookSwitch.think
        TestPrefsOverride.active = defaults
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped
        defer {
            TestPrefsOverride.active = beforeDefaults
            HarnessLookSwitch.note = beforeNote; HarnessLookSwitch.think = beforeThink
            defaults.removePersistentDomain(forName: suite)
        }
        ChatStylePreset.conversation.apply(to: defaults)
        defaults.set("solid", forKey: TranscriptLookPrefs.userFillKey)
        defaults.set(ChatColourLevel.vivid.rawValue, forKey: TranscriptLookPrefs.colourKey)
        defaults.set("standard", forKey: StatusPalette.styleKey)
        defaults.set("purple", forKey: ThemePrefs.accentKey)
        for dark in [false, true] {
            defaults.set(dark ? "dark" : "light", forKey: ThemePrefs.modeKey)
            shot("question-callout-\(dark ? "dark" : "light")", into: dir,
                 size: CGSize(width: 1600, height: 1100)) {
                UserQuestionCalloutSheet(dark: dark)
                    .defaultAppStorage(defaults)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}

private struct UserQuestionCalloutSheet: View {
    let dark: Bool
    private let messages = QuestionCalloutFixture.messages
    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text("Actual transcript components · Conversation structure · solid user bubbles · Vivid")
                .font(.headline)
            Text("Fictional text. Compare question emphasis in user, assistant, steering, note and explicit alert bodies. The note-card rail is a separate decoration.")
                .font(.caption).foregroundStyle(.secondary)
            HStack(alignment: .top, spacing: 24) {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Settled document").font(.subheadline)
                    TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                        newMarker: nil, bubbleColorName: "Blue")
                }.frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                VStack(alignment: .leading, spacing: 8) {
                    Text("Actual live-tail fragment hosts").font(.subheadline)
                    ForEach(Array(messages.enumerated()), id: \.element.id) { index, message in
                        TranscriptFragmentHost(messages: [message], fontSizeName: "100", fontDesignName: "System",
                            bubbleColorName: "Blue", single: .init(grouped:
                                ChatTranscriptView.tailGrouped(messages, at: index, boundary: nil)))
                    }
                    Spacer(minLength: 0)
                }.frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            }
            .environment(\.chatAgentName, "Codex")
            .environment(\.transcriptLook, QuestionCalloutFixture.look)
            Text("Owned native components only; not an assembled app window or provider output.")
                .font(.caption).foregroundStyle(.secondary)
        }
        .padding(24).frame(width: 1600, height: 1100, alignment: .topLeading)
        .background(Color(nsColor: TranscriptPalette(.init(dark: dark, accent: .systemPurple, status: .standard, theme: nil)).background))
    }
}
#endif
