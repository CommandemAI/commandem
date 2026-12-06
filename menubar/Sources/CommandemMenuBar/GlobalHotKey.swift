import AppKit
import Carbon.HIToolbox

// GlobalHotKey registers system-wide hotkeys. The existing ⌃⌥⌘P chord summons
// the Commandem window from any app -- the "invoke from anywhere" affordance a
// Raycast/Spotlight/Cursor user reaches for. It uses Carbon's
// RegisterEventHotKey: dependency-free (no SPM package) and, unlike an NSEvent
// global monitor, it needs NO Accessibility permission and consumes the chord.
//
// The chosen chord uses three modifiers, so global registration is virtually
// conflict-free; it can still be turned off in Settings (GlobalHotKeyPrefs).
// On press it posts .commandemSummon; a SwiftUI view opens + activates the window
// (the hotkey callback is a bare C function pointer and can't touch SwiftUI).
final class GlobalHotKey {
    static let shared = GlobalHotKey()
    static let eventSignature: OSType = 0x504F_4C41 // POLA
    static let summonID: UInt32 = 1
    static let admiralID: UInt32 = 2

    private var admiralRef: EventHotKeyRef?
    private var hotKeyRef: EventHotKeyRef?
    private var handlerRef: EventHandlerRef?

    private init() {}

    // register installs the handler + hotkey if enabled and not already active.
    // Idempotent; a no-op under the snapshot harness (must not grab a system
    // chord during an off-screen UI-audit render).
    func register() {
        guard permitsRegistration, GlobalHotKeyPrefs.enabled, hotKeyRef == nil,
              installHandler() == noErr else { return }
        let mods = UInt32(cmdKey | optionKey | controlKey)
        RegisterEventHotKey(UInt32(kVK_ANSI_P), mods,
                            EventHotKeyID(signature: Self.eventSignature, id: Self.summonID),
                            GetApplicationEventTarget(), 0, &hotKeyRef)
    }

    @MainActor
    func registerAdmiral(_ chord: AdmiralShortcutChord?) -> String? {
        guard permitsRegistration else { return nil }
        if let admiralRef { UnregisterEventHotKey(admiralRef); self.admiralRef = nil }
        guard let chord else { return nil }
        let appBindings = KBAction.allCases.map { KeyBindingsPrefs.binding(for: $0) }
            + KBCommandAction.all.compactMap { KBCommandPrefs.binding(for: $0) }
        if appBindings.contains(where: chord.conflicts(with:)) || chord.conflicts(in: NSApp?.mainMenu) {
            return "\(chord.label) conflicts with a Commandem shortcut. Choose another shortcut."
        }
        guard installHandler() == noErr else { return "Could not install the global shortcut handler." }
        let status = Self.registerAdmiral(chord) { key, modifiers, id in
            RegisterEventHotKey(key, modifiers, id, GetApplicationEventTarget(), 0, &admiralRef)
        }
        guard status == noErr else {
            return "\(chord.label) is unavailable in macOS. Choose another shortcut."
        }
        return nil
    }

    static func registerAdmiral(_ chord: AdmiralShortcutChord,
                                using register: (UInt32, UInt32, EventHotKeyID) -> OSStatus) -> OSStatus {
        register(chord.keyCode, chord.modifier, EventHotKeyID(signature: eventSignature, id: admiralID))
    }

    static func notification(for id: EventHotKeyID) -> Notification.Name? {
        guard id.signature == eventSignature else { return nil }
        switch id.id {
        case summonID: return .commandemSummon
        case admiralID: return .commandemOpenAdmiral
        default: return nil
        }
    }

    private var permitsRegistration: Bool {
        guard NSClassFromString("XCTestCase") == nil, !SeededDemoWorkspace.active else { return false }
#if DEBUG
        guard !OperationLiveFixture.active else { return false }
#endif
        let info = ProcessInfo.processInfo
        return info.commandemEnv("SNAPSHOT") == nil && info.commandemEnv("LIVE_SNAPSHOT") == nil
    }

    private func installHandler() -> OSStatus {
        guard handlerRef == nil else { return noErr }
        var spec = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: OSType(kEventHotKeyPressed))
        return InstallEventHandler(GetApplicationEventTarget(), { _, event, _ in
            guard let event else { return OSStatus(eventNotHandledErr) }
            var id = EventHotKeyID(signature: 0, id: 0)
            guard GetEventParameter(event, OSType(kEventParamDirectObject), OSType(typeEventHotKeyID),
                                    nil, .init(MemoryLayout<EventHotKeyID>.size), nil, &id) == noErr,
                  let name = GlobalHotKey.notification(for: id) else { return OSStatus(eventNotHandledErr) }
            WindowFocusEvidence.withRoute(.named("global-hotkey")) {
                NotificationCenter.default.post(name: name, object: nil)
            }
            return noErr
        }, 1, &spec, nil, &handlerRef)
    }

    func unregister() {
        if let hotKeyRef { UnregisterEventHotKey(hotKeyRef); self.hotKeyRef = nil }
    }

    // Human-readable label for the Settings toggle.
    static let label = "⌃⌥⌘P"
}

extension Notification.Name {
    static let commandemOpenAdmiral = Notification.Name("CommandemOpenAdmiral")
    static let commandemSummon = Notification.Name("CommandemSummon")
}

// GlobalHotKeyPrefs persists the opt-out. Default ON: a three-modifier global
// chord is safe, and the "summon from anywhere" behavior is the point.
enum GlobalHotKeyPrefs {
    private static let key = "commandem.globalHotKey.enabled"
    static var enabled: Bool {
        get { UserDefaults.standard.object(forKey: key) as? Bool ?? true }
        set {
            UserDefaults.standard.set(newValue, forKey: key)
            if newValue { GlobalHotKey.shared.register() } else { GlobalHotKey.shared.unregister() }
        }
    }
}
