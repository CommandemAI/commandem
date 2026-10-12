import SwiftUI
import GestureContract

/// Mounted in Settings -> Input, between "Gesture feedback" and "Gesture
/// binding files" (SettingsWindow.swift). Opt-in (default OFF), independent
/// of the stroke/middle-drag gesture profile above it: binds the two side
/// ("extra") mouse buttons AppKit reports as buttonNumber 3/4 (back,
/// forward) directly to one of the same six existing actions. An unbound,
/// disabled, or unrecognized button is never touched by this feature --
/// see DesktopExtraButtonGestures.swift's DesktopExtraButtonController.
struct DesktopExtraButtonSettings: View {
    @ObservedObject var profile: DesktopExtraButtonProfile = .shared
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Toggle("Enable extra mouse buttons", isOn: Binding(get: { profile.enabled }, set: { profile.setEnabled($0) }))
                .accessibilityIdentifier("desktop-extra-buttons-enable")
            Text("Back and forward side buttons run the action below, anywhere in the window -- they always act on the primary pane, never the pinned second pane. Off until enabled above; an unbound, disabled, or unrecognized button is untouched, so e.g. a web view's own back/forward still works when this is off.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            ForEach(profile.bindings, id: \.button) { binding in
                HStack {
                    Toggle(isOn: Binding(
                        get: { binding.enabled },
                        set: { profile.setButtonEnabled(binding.button, $0) })) {
                        Text(binding.button.rawValue.capitalized).frame(width: 70, alignment: .leading)
                    }
                    .accessibilityIdentifier("desktop-extra-button-enable-\(binding.button.rawValue)")
                    Picker("", selection: Binding(
                        get: { binding.action },
                        set: { profile.assign($0, to: binding.button) })) {
                        ForEach(DesktopGestureAction.allCases) { action in Text(action.title).tag(action) }
                    }
                    .labelsHidden()
                    .accessibilityIdentifier("desktop-extra-button-action-\(binding.button.rawValue)")
                }
            }
            if !profile.notice.isEmpty { Text(profile.notice).font(.caption).accessibilityLabel(profile.notice) }
            Button("Reset default button actions") { profile.reset() }
                .accessibilityIdentifier("desktop-extra-buttons-reset")
            Text("Middle button: already covered by Mouse gestures above -- holding and drawing it dispatches a gesture, and a plain middle click intentionally does nothing (so it is not offered again here).")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            Divider()
            Text("Trackpad gestures (multi-finger swipe, pinch): evidence-pending. This build has not been able to script-verify that a discrete trackpad swipe or magnify event actually reaches the app in this environment (no real multi-touch trackpad to probe against here), so none is enabled or claimed. Ordinary trackpad scrolling, pinch-zoom, and system gestures are completely unaffected either way.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("desktop-trackpad-evidence-pending")
        }
    }
}
