import AppKit
import SwiftUI

// Recent-project switcher (roadmap phase 165): a Cmd-Tab-style overlay that
// jumps between the 2-3 projects you are actually ALTERNATING between, most-
// recent-first. It is the RECENCY counterpart to the already-shipped
// Ctrl-Opt-Up/Down POSITIONAL stepping (stepSelection) and the ⌘[ / ⌘] sidebar
// walk (moveSelection): those walk the sidebar as PAINTED, the switcher walks
// the order you actually VISITED, which is a different motion.
//
// Modeled on VS Code's Ctrl-Tab ("Open Previous Editor in MRU"): the FIRST
// press jumps to the PREVIOUS project (so a double-tap toggles the two most-
// recent), holding the modifier and repeating the cycle key advances down the
// MRU list, and RELEASING the modifier commits the highlighted selection.
// Escape cancels back to the original.
//
// The pieces are deliberately split so the LOGIC is pure and testable without
// the UI (MRUListTests): MRUList + MRUSwitcherSession carry no SwiftUI, no
// AppKit. ProjectMRU is the app-lifetime in-memory store (O(1) splice on every
// selection change, NOT @Published -- recording a visit must never invalidate
// the window body, per the render-perf doctrine). ProjectSwitcherController
// owns the AppKit key monitor (hold-to-cycle needs key-UP, which SwiftUI's
// .keyboardShortcut cannot see). ProjectSwitcherState drives ONLY the overlay
// leaf, so activation re-renders the HUD and nothing else.

// MARK: - Pure logic (no UI)

/// An in-memory most-recent-first list, deduped and capped. Recording a name
/// moves it to the front; the oldest entries fall off past `cap`.
struct MRUList: Equatable {
    private(set) var items: [String] = []
    let cap: Int

    init(cap: Int = 10) { self.cap = cap }

    /// Move `name` to the front. O(1) when it is already most-recent (the
    /// common re-select case), so calling this on every selection change is
    /// cheap enough to sit on that hot path.
    mutating func record(_ name: String) {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !n.isEmpty else { return }
        if let i = items.firstIndex(of: n) {
            if i == 0 { return }        // already most-recent: no-op
            items.remove(at: i)
        }
        items.insert(n, at: 0)
        if items.count > cap { items.removeLast(items.count - cap) }
    }

    /// Drop a name entirely (e.g. a removed/renamed project).
    mutating func remove(_ name: String) { items.removeAll { $0 == name } }
}

/// One held-modifier switcher interaction over a FROZEN MRU snapshot. Frozen on
/// purpose: cycling must not re-order the live MRU mid-hold, or the list would
/// shuffle under the highlight. entries[0] is the CURRENT project, so the first
/// candidate is entries[1] (the previous one) -- that is why a double-tap
/// toggles between the two most-recent projects.
struct MRUSwitcherSession: Equatable {
    let entries: [String]
    private(set) var index: Int

    init(entries: [String], direction: Int = 1) {
        self.entries = entries
        // Reverse starts at the other end of the same frozen MRU order.
        self.index = entries.count >= 2 ? (direction < 0 ? entries.count - 1 : 1) : 0
    }

    /// Move through the frozen MRU order in either direction, wrapping.
    mutating func advance(by delta: Int = 1) {
        guard !entries.isEmpty else { return }
        index = (index + delta % entries.count + entries.count) % entries.count
    }

    /// The currently-highlighted candidate (nil only for an empty snapshot).
    var currentCandidate: String? {
        guard entries.indices.contains(index) else { return nil }
        return entries[index]
    }
}

// MARK: - App-lifetime store

/// The project-visit history for the running app. In-memory + app-lifetime (a
/// relaunch starts fresh, which is fine -- the point is the CURRENT alternating
/// session). Deliberately NOT an ObservableObject: `record` is called from the
/// window's selection onChange, and publishing there would re-render the whole
/// window on every project switch. The switcher reads a snapshot on demand.
final class ProjectMRU {
    static let shared = ProjectMRU()
    private var list = MRUList(cap: 10)
    private init() {}

    func record(_ name: String) { list.record(name) }
    func remove(_ name: String) { list.remove(name) }
    func snapshot() -> [String] { list.items }
}

// MARK: - Overlay-driving state

/// Drives ONLY the transient overlay leaf. The window body never reads this, so
/// arming/advancing the switcher invalidates the HUD and nothing else.
final class ProjectSwitcherState: ObservableObject {
    static let shared = ProjectSwitcherState()
    @Published private(set) var isActive = false
    @Published private(set) var session = MRUSwitcherSession(entries: [])
    private init() {}

    func open(entries: [String], direction: Int = 1) {
        session = MRUSwitcherSession(entries: entries, direction: direction)
        isActive = true
    }

    /// Mutating the @Published value-type session republishes, so the overlay
    /// re-highlights.
    func advance(by delta: Int = 1) {
        guard isActive else { return }
        session.advance(by: delta)
    }

    var currentCandidate: String? { session.currentCandidate }

    func close() { isActive = false }
}

// MARK: - Key monitor

/// Owns the AppKit local key monitor that implements hold-to-cycle. A local
/// monitor (not a global one) needs no Accessibility permission and fires for
/// this app's own key events. It reads the binding from the KeybindingRegistry
/// every event, so a rebind in Settings takes effect immediately.
@MainActor
final class ProjectSwitcherController {
    static let shared = ProjectSwitcherController()
    private weak var model: CommandemModel?
    private var monitor: Any?
    private let state = ProjectSwitcherState.shared

    private init() {}

    /// Install the monitor once (idempotent). Skipped under the snapshot
    /// harness, which must never grab keys during an off-screen render.
    func start(model: CommandemModel) {
        self.model = model
        guard monitor == nil else { return }
        guard ProcessInfo.processInfo.commandemEnv("SNAPSHOT") == nil else { return }
        // A local monitor's callback is delivered on the main run loop, so
        // assuming main-actor isolation is sound (and required to touch the
        // main-actor-isolated model + state).
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .flagsChanged]) { event in
            MainActor.assumeIsolated { ProjectSwitcherController.shared.handle(event) }
        }
    }

    /// Returns nil to SWALLOW the event, or the event to pass it through.
    // Internal event seam; the installed monitor calls this exact handler.
    func handle(_ event: NSEvent) -> NSEvent? {
        let binding = KeyBindingsPrefs.binding(for: .projectSwitcher)
        switch event.type {
        case .keyDown:
            if binding.matchesKey(event) {
                // Shift reverses Tab cycling unless it already belongs to the
                // configured binding. Other rebound keys keep their behavior.
                let direction = binding.key == "tab" && !binding.shift
                    && event.modifierFlags.contains(.shift) ? -1 : 1
                if state.isActive { state.advance(by: direction) }
                else { activate(binding, direction: direction) }
                return nil
            }
            if state.isActive, event.keyCode == 53 /* escape */ {
                cancel()
                return nil
            }
            return event
        case .flagsChanged:
            // Commit the instant the HELD modifier is released.
            guard state.isActive, let hold = binding.holdFlag else { return event }
            if !event.modifierFlags.contains(hold) {
                commit()
                return nil
            }
            return event
        default:
            return event
        }
    }

    private func activate(_ binding: KeyBinding, direction: Int = 1) {
        let entries = ProjectMRU.shared.snapshot()
        guard !entries.isEmpty else { return }
        // No held modifier (a user rebound to a bare key): there is no "release"
        // to commit on, so behave as a one-shot jump to the previous project.
        guard binding.holdFlag != nil else {
            let session = MRUSwitcherSession(entries: entries, direction: direction)
            if let name = session.currentCandidate { switchTo(name) }
            return
        }
        state.open(entries: entries, direction: direction)
    }

    private func commit() {
        let name = state.currentCandidate
        state.close()
        if let name { switchTo(name) }
    }

    private func cancel() { state.close() }

    /// Route the commit through the same one-shot the app menu uses, so the
    /// selection change lands in CommandemWindowView without this controller
    /// touching the window's @SceneStorage selection directly.
    private func switchTo(_ name: String) {
        model?.pendingWindowCommand = "switchProject:\(name)"
    }
}

// MARK: - KeyBinding event matching

extension KeyBinding {
    /// The character this binding's key produces with modifiers ignored, for
    /// matching an NSEvent's `charactersIgnoringModifiers`.
    var eventCharacter: String {
        switch key {
        case "tab":    return "\t"
        case "return": return "\r"
        case "space":  return " "
        default:       return key.lowercased()
        }
    }

    /// Are all of this binding's required modifiers held (extras allowed)?
    func requiredModifiersPresent(_ event: NSEvent) -> Bool {
        let f = event.modifierFlags
        if cmd && !f.contains(.command) { return false }
        if opt && !f.contains(.option) { return false }
        if ctrl && !f.contains(.control) { return false }
        if shift && !f.contains(.shift) { return false }
        return true
    }

    /// Does this keyDown event match the binding (key + all required modifiers)?
    func matchesKey(_ event: NSEvent) -> Bool {
        guard let chars = event.charactersIgnoringModifiers?.lowercased() else { return false }
        if key == "tab" {
            // AppKit preserves Shift in charactersIgnoringModifiers and emits
            // NSBackTabCharacter (U+0019), rather than U+0009, for Shift+Tab.
            guard event.keyCode == 48,
                  chars == "\t" || (event.modifierFlags.contains(.shift) && chars == "\u{19}") else {
                return false
            }
        } else {
            guard chars == eventCharacter else { return false }
        }
        return requiredModifiersPresent(event)
    }

    /// The modifier held DURING cycling whose release commits the selection.
    /// Prefer ctrl (the VS Code model), then cmd / opt / shift.
    var holdFlag: NSEvent.ModifierFlags? {
        if ctrl { return .control }
        if cmd { return .command }
        if opt { return .option }
        if shift { return .shift }
        return nil
    }
}

// MARK: - Overlay UI

/// The transient HUD. Always present in the view tree (so the window body never
/// conditionally reads the switcher state) but renders an inert clear layer when
/// inactive. Keyboard-driven, so it never takes hit-testing.
struct ProjectSwitcherOverlay: View {
    @ObservedObject var state: ProjectSwitcherState
    let model: CommandemModel

    var body: some View {
        ZStack {
            if state.isActive {
                let entries = state.session.entries
                let current = state.session.index
                VStack(alignment: .leading, spacing: Space.xs) {
                    Text("Recent projects")
                        .font(.caption).foregroundStyle(.secondary)
                        .padding(.horizontal, Space.sm)
                        .padding(.top, Space.xs)
                    ForEach(Array(entries.enumerated()), id: \.offset) { idx, name in
                        ProjectSwitcherRow(entry: entryFor(name), highlighted: idx == current)
                    }
                }
                .padding(Space.sm)
                .frame(width: 340)
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: Radius.lg))
                .overlay(RoundedRectangle(cornerRadius: Radius.lg).strokeBorder(.secondary.opacity(0.25)))
                .shadow(radius: 20, y: 8)
                .transition(.opacity)
            } else {
                Color.clear
            }
        }
        .allowsHitTesting(false)
        .animation(Motion.animation(.easeOut(duration: 0.12)), value: state.isActive)
    }

    /// Build the display snapshot for one project name, reusing the same avatar
    /// + status derivation the sidebar rows use (icon + name + last action)
    /// rather than re-deriving them.
    private func entryFor(_ name: String) -> SwitcherEntry {
        let p = model.projects.first { $0.name == name }
        let detail = p?.lastActionSummary ?? p?.suggest ?? ""
        let dot: Color = {
            guard let p else { return .secondary }
            if model.attentionNames.contains(p.name) { return .orange }
            if p.claude?.waitingInput == true { return .yellow }
            if model.activeNames.contains(p.name) { return .blue }
            return .secondary
        }()
        return SwitcherEntry(name: name, detail: detail, dotColor: dot,
                             avatar: p.map { ProjectAvatar($0) })
    }
}

/// A value snapshot of the row data, so the row is a pure Equatable child.
struct SwitcherEntry: Equatable {
    let name: String
    let detail: String
    let dotColor: Color
    let avatar: ProjectAvatar?
}

/// One overlay row: the shipped ProjectRow (icon + name + last action) inside a
/// highlight background for the current candidate. Equatable child per the
/// render doctrine (no closures, == over value data).
struct ProjectSwitcherRow: View, Equatable {
    let entry: SwitcherEntry
    let highlighted: Bool

    static func == (a: Self, b: Self) -> Bool {
        a.entry == b.entry && a.highlighted == b.highlighted
    }

    var body: some View {
        ProjectRow(name: entry.name, detail: entry.detail, dotColor: entry.dotColor,
                   avatar: entry.avatar)
            .padding(.horizontal, Space.sm)
            .padding(.vertical, Space.xs)
            .background(
                RoundedRectangle(cornerRadius: Radius.md)
                    .fill(highlighted ? Color.accentColor.opacity(0.22) : Color.clear)
            )
    }
}
