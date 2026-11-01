/// Presentation of existing dictation operations. Recording, permissions,
/// device routing and confirmation remain owned by VoiceInputButton/VoiceInput.
enum DictationContextMenu {
    enum Action: ContextMenuActionID {
        case toggleDictation
        case startSpokenConversation
        case endSpokenConversation
        case useSystemDefaultInput
        case selectInputDevice(Int)
        case refreshInputDevices
        case openAudioSettings
        case toggleSpokenCommandConfirmation

        var menuIdentifier: String {
            switch self {
            case .toggleDictation: return "dictation.toggle"
            case .startSpokenConversation: return "dictation.spokenConversation.start"
            case .endSpokenConversation: return "dictation.spokenConversation.end"
            case .useSystemDefaultInput: return "dictation.input.systemDefault"
            case .selectInputDevice(let index): return "dictation.input.choice.\(index)"
            case .refreshInputDevices: return "dictation.input.refresh"
            case .openAudioSettings: return "dictation.settings"
            case .toggleSpokenCommandConfirmation: return "dictation.confirmation"
            }
        }
    }

    /// A control-lifetime presentation cache, not a second device preference.
    /// Keep the selected input representable when a large catalog is sliced.
    struct Catalog {
        static let maximumChoices = 64
        let devices: [MicDevice]
        let truncated: Bool

        init(devices: [MicDevice], selectedUID: String = "") {
            var choices = Array(devices.prefix(Self.maximumChoices))
            if !selectedUID.isEmpty, !choices.contains(where: { $0.uid == selectedUID }),
               let selected = devices.first(where: { $0.uid == selectedUID }) {
                if choices.count == Self.maximumChoices { choices.removeLast() }
                choices.append(selected)
            }
            self.devices = choices
            truncated = devices.count > choices.count
        }
    }

    struct Snapshot {
        let listening: Bool
        let finishing: Bool
        let spokenLoopArmed: Bool
        let selectedUID: String
        let handsFreeConfirmation: Bool
        let catalog: Catalog
    }

    struct Content {
        let primary: [ContextMenuEntry<Action>]
        let inputTitle: String
        let inputDisabledReason: String?
        let inputs: [ContextMenuEntry<Action>]
        let catalogNotice: String?
        let settings: [ContextMenuEntry<Action>]
    }

    static let cachedInputsHelp = "Input devices are cached for this control. Refresh while dictation is idle to update connected inputs."

    static func content(snapshot: Snapshot, dispatch: @escaping (Action) -> Void) -> Content {
        func row(_ action: Action, _ title: String, checked: Bool? = nil,
                 disabledReason: String? = nil) -> ContextMenuEntry<Action> {
            .action(ContextMenuAction(id: action, title: title, checked: checked,
                                      disabledReason: disabledReason) { dispatch(action) })
        }
        let finishingReason = snapshot.finishing ? "Dictation is finishing." : nil
        let inputReason = snapshot.listening || snapshot.finishing
            ? "Input devices cannot be changed or refreshed while dictation is active." : nil
        let inputName = snapshot.selectedUID.isEmpty ? "System Default"
            : snapshot.catalog.devices.first(where: { $0.uid == snapshot.selectedUID })?.name ?? "Unavailable Device"
        let spoken: ContextMenuEntry<Action> = snapshot.spokenLoopArmed
            ? row(.endSpokenConversation, "End Spoken Conversation")
            : row(.startSpokenConversation, "Start Spoken Conversation", disabledReason: finishingReason)
        let inputs = [row(.useSystemDefaultInput, "System Default",
                          checked: snapshot.selectedUID.isEmpty, disabledReason: inputReason)]
            + snapshot.catalog.devices.enumerated().map { index, device in
                row(.selectInputDevice(index), device.name,
                    checked: snapshot.selectedUID == device.uid, disabledReason: inputReason)
            }
        return Content(
            primary: [row(.toggleDictation, snapshot.listening ? "Stop Dictation" : "Start Dictation",
                          disabledReason: finishingReason), spoken],
            inputTitle: "Input: " + inputName,
            inputDisabledReason: inputReason,
            inputs: inputs,
            catalogNotice: snapshot.catalog.truncated
                ? "More input devices are available in Audio Settings…" : nil,
            settings: [
                row(.refreshInputDevices, "Refresh Input Devices", disabledReason: inputReason),
                row(.openAudioSettings, "Audio Settings…"),
                row(.toggleSpokenCommandConfirmation, "Spoken Command Confirmation",
                    checked: snapshot.handsFreeConfirmation)
            ])
    }
}
