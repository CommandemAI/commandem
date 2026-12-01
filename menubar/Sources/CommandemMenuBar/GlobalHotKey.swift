import AppKit
import Carbon.HIToolbox

// GlobalHotKey registers ONE system-wide hotkey (⌃⌥⌘P by default) that summons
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
    private var hotKeyRef: EventHotKeyRef?
    private var handlerRef: EventHandlerRef?

    private init() {}

    // register installs the handler + hotkey if enabled and not already active.
    // Idempotent; a no-op under the snapshot harness (must not grab a system
    // chord during an off-screen UI-audit render).
    func register() {
        guard !SeededDemoWorkspace.active else { return }
#if DEBUG
        guard !OperationLiveFixture.active else { return }
#endif
        guard GlobalHotKeyPrefs.enabled, hotKeyRef == nil else { return }
        guard ProcessInfo.processInfo.commandemEnv("SNAPSHOT") == nil else { return }

        if handlerRef == nil {
            var spec = EventTypeSpec(eventClass: OSType(kEventClassKeyboard),
                                     eventKind: OSType(kEventHotKeyPressed))
            InstallEventHandler(GetApplicationEventTarget(), { _, _, _ in
                WindowFocusEvidence.withRoute(.named("global-hotkey")) {
                    NotificationCenter.default.post(name: .commandemSummon, object: nil)
                }
                return noErr
            }, 1, &spec, nil, &handlerRef)
        }

        let mods = UInt32(cmdKey | optionKey | controlKey)
        let id = EventHotKeyID(signature: OSType(0x504F_4C41 /* 'POLA' */), id: 1)
        RegisterEventHotKey(UInt32(kVK_ANSI_P), mods, id,
                            GetApplicationEventTarget(), 0, &hotKeyRef)
    }

    func unregister() {
        if let hotKeyRef { UnregisterEventHotKey(hotKeyRef); self.hotKeyRef = nil }
    }

    // Human-readable label for the Settings toggle.
    static let label = "⌃⌥⌘P"
}

extension Notification.Name {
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
