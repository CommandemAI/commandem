import AppKit
import SwiftUI

/// A key panel so Return and Escape cannot reach the workspace composer.
/// It never becomes the main window, so project-window ownership stays put.
private final class ThemePickerPanel: NSPanel {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }
}

/// One preview transaction, independent of the workspace's SwiftUI hierarchy.
/// Reopening the picker raises the existing transaction instead of nesting it.
@MainActor
final class ThemePickerController: NSObject, NSWindowDelegate {
    static let shared = ThemePickerController()

    private var panel: ThemePickerPanel?
    private var session: ThemePreviewSession?
    private var keyMonitor: Any?
    private var ownerCloseObserver: NSObjectProtocol?
    private var onKept: (() -> Void)?
    private weak var ownerWindow: NSWindow?
    private weak var returnResponder: NSResponder?

    // Observations only: tests may inspect this owned panel, never an owner's window.
    var presentedPanel: NSPanel? { panel }

    func show(commandemPath: String?, onKept: (() -> Void)? = nil) {
        if let panel, panel.isVisible {
            panel.requestFocus(.makeKeyAndOrderFront, because: "show-theme-picker")
            return
        }

        present(session: ThemePreviewSession(dependencies: ThemeStore.previewDependencies(commandemPath: commandemPath)),
                owner: NSApp.keyWindow ?? NSApp.mainWindow, onKept: onKept)
    }

    func present(session: ThemePreviewSession, owner: NSWindow?, onKept: (() -> Void)? = nil) {
        if panel != nil { return }
        self.onKept = onKept
        ownerWindow = owner
        returnResponder = owner?.firstResponder
        self.session = session
        let panel = ThemePickerPanel(
            contentRect: NSRect(x: 0, y: 0, width: 468, height: 490),
            styleMask: [.titled, .closable, .utilityWindow],
            backing: .buffered, defer: false)
        self.panel = panel
        panel.title = "Preview themes"
        panel.identifier = NSUserInterfaceItemIdentifier("commandem.themePicker")
        panel.delegate = self
        panel.isFloatingPanel = true
        panel.level = .floating
        panel.hidesOnDeactivate = false
        panel.isReleasedWhenClosed = false
        panel.collectionBehavior = [.transient, .fullScreenAuxiliary]
        panel.contentView = NSHostingView(rootView: ThemePickerView(
            session: session,
            keep: { [weak self] in self?.keep() },
            cancel: { [weak self] in self?.cancel() },
            previewChanged: { [weak self] in self?.updatePanelAppearance() }))
        position(panel, beside: owner)
        installKeyMonitor()
        if let owner {
            ownerCloseObserver = NotificationCenter.default.addObserver(
                forName: NSWindow.willCloseNotification, object: owner, queue: .main
            ) { [weak self] _ in
                MainActor.assumeIsolated {
                    guard let self, self.session?.saving != true else { return }
                    self.finish(cancelled: true, restoreFocus: false)
                }
            }
        }
        panel.requestFocus(.makeKeyAndOrderFront, because: "show-theme-picker")
        Task { [weak self, weak session] in
            guard let session else { return }
            await session.begin()
            guard self?.session === session else { return }
            self?.updatePanelAppearance()
        }
    }

    private func position(_ panel: NSPanel, beside owner: NSWindow?) {
        let screen = owner?.screen ?? NSScreen.main
        guard let visible = screen?.visibleFrame else { panel.center(); return }
        var frame = panel.frame
        if let owner {
            frame.origin = NSPoint(x: owner.frame.maxX - frame.width - 18,
                                   y: owner.frame.maxY - frame.height - 54)
        } else {
            frame.origin = NSPoint(x: visible.midX - frame.width / 2,
                                   y: visible.midY - frame.height / 2)
        }
        frame.origin.x = max(visible.minX, min(frame.origin.x, visible.maxX - frame.width))
        frame.origin.y = max(visible.minY, min(frame.origin.y, visible.maxY - frame.height))
        panel.setFrame(frame, display: false)
    }

    private func installKeyMonitor() {
        keyMonitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
            MainActor.assumeIsolated {
                guard let self else { return event }
                return self.handle(event)
            }
        }
    }

    /// App-local events only, and only those addressed to this panel. Modified
    /// keys and events belonging to another window retain their usual meaning.
    func handle(_ event: NSEvent) -> NSEvent? {
        guard let panel, event.window === panel, let session else { return event }
        let modifiers = event.modifierFlags.intersection([.command, .control, .option, .shift])
        guard modifiers.isEmpty else { return event }
        switch event.keyCode {
        case 123, 124: // left / right
            if session.hasCatalog && !session.saving && !session.closed {
                let delta = event.keyCode == 123 ? -1 : 1
                Task { [weak self, weak session] in
                    guard let session else { return }
                    session.cycle(delta)
                    guard self?.session === session else { return }
                    self?.updatePanelAppearance()
                }
            }
            return nil
        case 36, 76: // Return / keypad Enter
            keep()
            return nil
        case 53: // Escape
            cancel()
            return nil
        default:
            return event
        }
    }

    private func keep() {
        guard let session, !session.loading, !session.saving else { return }
        Task { [weak self, weak session] in
            guard let session else { return }
            let kept = await session.keep()
            guard let self, self.session === session else { return }
            if kept {
                let onKept = self.onKept
                self.finish(cancelled: false)
                onKept?()
            }
            else { self.updatePanelAppearance() }
        }
    }

    private func cancel() {
        guard session?.saving != true else { return }
        finish(cancelled: true)
    }

    private func finish(cancelled: Bool, closeWindow: Bool = true, restoreFocus: Bool = true) {
        guard let panel else { return }
        let shouldRestoreFocus = restoreFocus && panel.isKeyWindow && NSApp.isActive
        let owner = ownerWindow
        let responder = returnResponder
        if cancelled { session?.cancel() }
        if let keyMonitor { NSEvent.removeMonitor(keyMonitor) }
        keyMonitor = nil
        if let ownerCloseObserver { NotificationCenter.default.removeObserver(ownerCloseObserver) }
        ownerCloseObserver = nil
        self.panel = nil
        session = nil
        onKept = nil
        ownerWindow = nil
        returnResponder = nil
        panel.delegate = nil
        panel.orderOut(nil)
        if closeWindow { panel.close() }
        if shouldRestoreFocus, let owner, owner.isVisible {
            owner.requestFocus(.makeKeyAndOrderFront, because: "return-from-theme-picker")
            if let responder { owner.makeFirstResponder(responder) }
        }
    }

    private func updatePanelAppearance() {
        if let palette = ThemeStore.current {
            panel?.appearance = NSAppearance(named: palette.isDark ? .darkAqua : .aqua)
        } else {
            switch AppearanceMode(rawValue: UserDefaults.standard.string(forKey: ThemePrefs.modeKey) ?? "system") {
            case .dark: panel?.appearance = NSAppearance(named: .darkAqua)
            case .light: panel?.appearance = NSAppearance(named: .aqua)
            default: panel?.appearance = nil
            }
        }
    }

    func windowShouldClose(_ sender: NSWindow) -> Bool { session?.saving != true }

    func windowWillClose(_ notification: Notification) {
        guard let closing = notification.object as? NSWindow, closing === panel else { return }
        finish(cancelled: true, closeWindow: false)
    }
}

/// A compact catalogue beside the real workspace, rather than a second mock
/// workspace that could conceal a mismatch in the actual app.
struct ThemePickerView: View {
    @ObservedObject var session: ThemePreviewSession
    let keep: () -> Void
    let cancel: () -> Void
    let previewChanged: () -> Void
    @ThemeGeneration private var generation

    private let columns = [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10),
                           GridItem(.flexible(), spacing: 10)]

    private var selectedChoice: ThemeStore.Choice? {
        session.choices.first { $0.id == session.selectedID }
    }

    private var selectedName: String { selectedChoice?.name ?? "Appearance & accent" }

    private var scheme: ColorScheme? {
        _ = generation
        if let palette = ThemeStore.current { return palette.isDark ? .dark : .light }
        return AppearanceMode(rawValue: UserDefaults.standard.string(forKey: ThemePrefs.modeKey) ?? "system")?.colorScheme
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(spacing: 10) {
                VStack(alignment: .leading, spacing: 3) {
                    Text("Find your theme").font(.title3.weight(.semibold))
                    Text("Preview live in your open workspace.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer(minLength: 4)
                cycleButton("Previous theme", image: "chevron.left", delta: -1)
                cycleButton("Next theme", image: "chevron.right", delta: 1)
            }
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVGrid(columns: columns, spacing: 12) {
                        themeCard(nil)
                        ForEach(session.choices.filter { !$0.id.isEmpty }) { choice in themeCard(choice) }
                    }
                    .padding(2)
                }
                // Expose one semantic button per palette without depending on
                // the AppKit lazy-scroll provider's virtual child publication.
                .accessibilityRepresentation {
                    VStack {
                        accessibleThemeChoice(nil)
                        ForEach(session.choices) { choice in accessibleThemeChoice(choice) }
                    }
                }
                .onChange(of: session.selectedID) { _, id in
                    proxy.scrollTo(id, anchor: .center)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            Divider()
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 3) {
                    Text(selectedName).font(.headline).lineLimit(2)
                    Text(selectedChoice.map { $0.isBuiltin ? "Included palette" : "Imported palette" }
                         ?? "Uses your current appearance and accent preferences")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                if session.loading || session.saving { ProgressView().controlSize(.small) }
            }
            if let error = session.error, !error.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text(error).font(.caption).foregroundStyle(StatusPalette.bad)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityIdentifier("themePicker.error")
                    if !session.hasCatalog {
                        Button("Try again") { Task { await session.retryCatalog() } }
                            .disabled(session.loading || session.saving)
                    }
                }
            }
            HStack(alignment: .bottom) {
                Text("← → Browse · Return to keep\nEscape restores your original theme.")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer(minLength: 8)
                Button("Cancel", action: cancel)
                    .disabled(session.saving)
                    .accessibilityIdentifier("themePicker.cancel")
                Button(session.saving ? "Saving…" : "Keep theme", action: keep)
                    .buttonStyle(.borderedProminent)
                    .disabled(!session.canKeep)
                    .accessibilityIdentifier("themePicker.keep")
            }
        }
        .padding(18)
        .frame(minWidth: 468, maxWidth: .infinity, minHeight: 490, maxHeight: .infinity)
        .themedSurface(.surface, fallback: Color(nsColor: .windowBackgroundColor))
        .themedForeground()
        .tint(ThemeStore.current.map { Color(hex: $0.accent) } ?? .accentColor)
        .preferredColorScheme(scheme)
        .onChange(of: generation) { _, _ in session.validateOwnership(); previewChanged() }
        .environment(\.accessibilityEnabled, true)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("themePicker.content")
    }

    private func cycleButton(_ title: String, image: String, delta: Int) -> some View {
        Button {
            Task { session.cycle(delta) }
        } label: {
            Image(systemName: image).frame(width: 18, height: 20)
        }
        .help(title)
        .accessibilityIdentifier(delta < 0 ? "themePicker.previous" : "themePicker.next")
        .accessibilityLabel(title)
        .disabled(!session.hasCatalog || session.saving || session.closed)
    }

    private func accessibleThemeChoice(_ choice: ThemeStore.Choice?) -> some View {
        let id = choice?.id ?? ""
        return Button(choice?.name ?? "Appearance and accent") { session.select(id) }
            .disabled(!session.hasCatalog || session.saving || session.closed)
            .accessibilityValue(session.selectedID == id ? (session.previewReady ? "Previewing" : "Selected") : "")
            .accessibilityIdentifier("themePicker.choice.\(id.isEmpty ? "preferences" : id)")
    }

    private func themeCard(_ choice: ThemeStore.Choice?) -> some View {
        let id = choice?.id ?? ""
        let selected = session.selectedID == id
        return Button {
            Task { session.select(id) }
        } label: {
            VStack(alignment: .leading, spacing: 7) {
                HStack(spacing: 4) {
                    if let choice {
                        // These are catalogue accent swatches, not invented
                        // editor/background previews. The actual workspace is
                        // the full-palette preview.
                        RoundedRectangle(cornerRadius: 5)
                            .fill(Color(hex: choice.accent))
                            .frame(width: 26, height: 26)
                        Text(choice.appearance.capitalized)
                            .font(.caption2).foregroundStyle(.secondary)
                    } else {
                        Image(systemName: "circle.lefthalf.filled")
                            .font(.title3).frame(width: 26, height: 26)
                        Text("Preferences").font(.caption2).foregroundStyle(.secondary)
                    }
                    Spacer(minLength: 0)
                    Image(systemName: selected ? "checkmark.circle.fill" : "circle")
                        .foregroundStyle(selected ? Color.accentColor : Color.secondary.opacity(0.4))
                }
                Text(choice?.name ?? "Appearance & accent")
                    .font(.caption.weight(.medium)).lineLimit(2)
                    .frame(maxWidth: .infinity, minHeight: 30, alignment: .topLeading)
            }
            .padding(10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.secondary.opacity(selected ? 0.12 : 0.05), in: RoundedRectangle(cornerRadius: 10))
            .overlay(RoundedRectangle(cornerRadius: 10)
                .stroke(selected ? Color.accentColor : Color.secondary.opacity(0.2), lineWidth: selected ? 2 : 1))
            .contentShape(RoundedRectangle(cornerRadius: 10))
        }
        .buttonStyle(.plain)
        .disabled(!session.hasCatalog || session.saving || session.closed)
        .id(id)
        .accessibilityLabel(choice?.name ?? "Appearance and accent")
        .accessibilityValue(selected ? (session.previewReady ? "Previewing" : "Selected") : "")
        .accessibilityIdentifier("themePicker.choice.\(id.isEmpty ? "preferences" : id)")
    }
}
