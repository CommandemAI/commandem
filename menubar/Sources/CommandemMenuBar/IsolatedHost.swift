import AppKit
import SwiftUI

/// Renders `content` inside its OWN `NSHostingView`, cutting SwiftUI's layout
/// graph in two at this point.
///
/// ## Why
///
/// Everything in the window currently renders in a single hosting view, so one
/// expensive subtree costs the whole window. Every freeze capture today ends
/// the same way: `NSHostingView.layout()` -> `GraphHost.flushTransactions` ->
/// one enormous pass covering sidebar, detail, composer and chrome together.
/// Fixing individual leaves made each pass cheaper and never changed that
/// shape — a deep hierarchy anywhere still forced a full re-layout everywhere.
///
/// A separate `NSHostingView` gets its own layout pass and its own
/// AttributeGraph subgraph. Work inside it does not propagate outward, so a
/// slow detail pane can no longer wedge the sidebar, and vice versa.
///
/// ## Cost, stated honestly
///
/// This is not free and should not be sprinkled around:
///
/// - **SwiftUI environment does not cross the boundary automatically.** Pass
///   anything the content needs explicitly; `@Environment` values set outside
///   will not arrive. AppKit appearance normally inherits from the window,
///   but a SwiftUI-only preferredColorScheme on an outer host does not change
///   that NSAppearance; pass colorScheme when the nested host must bridge it.
/// - **Sizing is fill-only.** The host reports NO intrinsic size (see
///   `sizingOptions` below) and fills whatever frame the parent assigns. Use
///   it only where the parent already decided the geometry; content that must
///   size itself (an ideal-height row in a stack) cannot live behind it.
/// - **Animations do not coordinate across it.** A transition spanning the
///   boundary will not stay in step.
///
/// So it belongs at a small number of deliberate seams — the places where two
/// large, independent subtrees meet — and nowhere else.
///
/// ## The `key` (why updateNSView does NOT push a fresh rootView every tick)
///
/// The first version reassigned `host.rootView = content` on EVERY outer
/// update. That quietly rebuilt the isolation this type exists to provide:
/// the window body re-evaluates on each composer keystroke (chat state), so
/// every keystroke synchronously re-rendered EVERY hosted pane — including a
/// Roadmap pane holding ~30 rows of eagerly-built AppKit menus. The
/// 2026-08-09 hang capture (stall-detail:Roadmap) is that exact shape: 244
/// PlatformItemList.Item.update / 227 accessibilityEffectiveText / 100
/// SystemSymbolTextStorage samples, driven from typing.
///
/// So the boundary is now keyed: `key` names the pane's IDENTITY inputs
/// (which project, which pane composition, the theme accent — everything the
/// content closure captures BY VALUE). updateNSView reassigns rootView ONLY
/// when the key changed. Inner reactivity does not need the reassignment:
/// the hosted views observe @Observable models (CommandemModel, CommandemChat)
/// and their own @State directly, inside the host's own graph. What a stale
/// rootView WOULD freeze is exactly the by-value captures — so every value
/// the content reads from the outer view (a CommandemProject snapshot, the
/// PaneContent enum, the accent inputs) must be IN the key. Closures that
/// only WRITE outer @State stay correct stale (State storage is
/// reference-backed and bound to the window's identity, not the closure's
/// capture time).
struct IsolatedHost<Content: View>: NSViewRepresentable {
    let key: AnyHashable
    /// The key's components when the key is a component ARRAY (both window
    /// panes pass one) -- kept so a reassign can name WHICH component flipped.
    let keyComponents: [AnyHashable]
    /// Field-log identity for reassign attribution ("primary"/"second").
    /// Empty = no logging (tests, future non-pane hosts).
    let label: String
    /// Human names for keyComponents by index, for the reassign log line.
    let componentNames: [String]
    let content: Content
    /// Explicit AppKit appearance bridge for hosts nested below a SwiftUI
    /// preferredColorScheme. Nil inherits the enclosing NSWindow as before.
    let colorScheme: ColorScheme?
    /// OPT-IN height reporting, for the one case the fill-only contract cannot
    /// serve: a hosted subtree that must SIZE itself (the chat composer grows
    /// as you type). The height is measured on the AppKit side from the
    /// hosting view's own fittingSize and handed out as a NUMBER, so the outer
    /// stack applies a definite frame instead of negotiating through the
    /// boundary. Measured against the alternative (a GeometryReader +
    /// preference inside the host), which gave back half the isolation win --
    /// the plumbing is not free, and the cheaper plumbing is the AppKit one.
    /// nil = the default fill-only behaviour, unchanged.
    var onHeight: ((CGFloat) -> Void)?
    @Environment(\.renderContext) private var renderContext
    @Environment(\.splitPaneHidden) private var splitPaneHidden

    init(key: some Hashable, label: String = "", names: [String] = [],
         colorScheme: ColorScheme? = nil,
         onHeight: ((CGFloat) -> Void)? = nil,
         @ViewBuilder content: () -> Content) {
        self.key = AnyHashable(key)
        self.keyComponents = (key as? [AnyHashable]) ?? []
        self.label = label
        self.componentNames = names
        self.colorScheme = colorScheme
        self.onHeight = onHeight
        self.content = content()
    }

    final class Coordinator {
        var lastKey: AnyHashable?
        var lastComponents: [AnyHashable] = []
        var lastHeight: CGFloat = 0
        var renderContext = RenderWatch.Context.unknown
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    /// Which components differ, by name (index fallback). A count mismatch is
    /// a shape change (the key gained/lost a component -- a code change, not
    /// a data change) and is reported as such.
    static func changedComponents(old: [AnyHashable], new: [AnyHashable],
                                  names: [String]) -> [String] {
        guard old.count == new.count else { return ["shape"] }
        var out: [String] = []
        for i in old.indices where old[i] != new[i] {
            out.append(i < names.count ? names[i] : "#\(i)")
        }
        return out
    }

    func makeNSView(context: Context) -> NSHostingView<ModifiedContent<Content, RenderContextScope>> {
        context.coordinator.lastKey = key
        context.coordinator.lastComponents = keyComponents
        // CountingHostingView is a pure instrument: it counts the accessibility
        // requests arriving at this pane and defers to super for every one, so
        // behavior is identical to NSHostingView. This boundary is where a
        // client's traversal actually enters our tree, which is why the counter
        // lives here rather than in a synthetic probe.
        context.coordinator.renderContext = renderContext
        let host = CountingHostingView(rootView: content.modifier(RenderContextScope(context: renderContext)))
        if let splitPaneHidden { host.isHidden = splitPaneHidden }
#if DEBUG
        if DualPaneWidthProbe.enabled && (label == "primary" || label == "second") {
            host.identifier = NSUserInterfaceItemIdentifier("dual-pane." + label)
        }
#endif
        host.appearance = Self.appKitAppearance(for: colorScheme)
        host.translatesAutoresizingMaskIntoConstraints = false
        // Report NO sizing to the outer layout. Without this the hosting view
        // publishes the content's intrinsic/min/max sizes, and computing those
        // MEASURES the inner tree — so every outer width proposal (StackLayout
        // measureEstimates, the hot class in the 1.66s stall captures) would
        // re-run the very layout this boundary exists to contain. Empty
        // options means the outer graph sees a fully flexible plain NSView:
        // it takes the frame the parent assigns and inner layout runs once
        // per real bounds change, never per estimate probe.
        // Height reporting needs the hosting view to compute an intrinsic
        // height (and ONLY a height): the width still comes from the parent.
        host.sizingOptions = onHeight == nil ? [] : [.intrinsicContentSize]
        // Fill the space the parent gives us rather than negotiating an ideal
        // size through the boundary — the parent already decided the geometry,
        // and re-deriving it here is what makes a hosted subtree size badly.
        host.setContentHuggingPriority(.defaultLow, for: .horizontal)
        host.setContentHuggingPriority(.defaultLow, for: .vertical)
        host.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        host.setContentCompressionResistancePriority(.defaultLow, for: .vertical)
        return host
    }

    func updateNSView(_ host: NSHostingView<ModifiedContent<Content, RenderContextScope>>, context: Context) {
        // Width-only collapse preserves the host and its editor. A hidden
        // secondary composer must release keyboard input while it is hidden.
        if let splitPaneHidden, host.isHidden != splitPaneHidden {
            host.isHidden = splitPaneHidden
            if splitPaneHidden {
                DispatchQueue.main.async { [weak host] in
                    guard let host, host.isHidden, let window = host.window,
                          let responder = window.firstResponder as? NSView,
                          responder.isDescendant(of: host) else { return }
                    window.makeFirstResponder(nil)
                }
            }
        }
        // This is AppKit state, independent of rootView reassignment. Clear the
        // explicit appearance when the caller returns to system mode.
        host.appearance = Self.appKitAppearance(for: colorScheme)
        // Reassign ONLY when the identity key changed. An unconditional
        // assignment here re-rendered every hosted pane on every outer body
        // eval — i.e. per composer KEYSTROKE — which is the 2026-08-09
        // Roadmap-pane freeze (see the type doc). Skipping is safe because
        // inner reactivity flows through @Observable/@State inside the
        // host's own graph; only by-value captures need the reassignment,
        // and those are what the key covers.
        // Height reporting runs on EVERY update, not only on a key change: the
        // composer's height is content-driven (a wrapped line, an attached
        // image) and has nothing to do with pane identity. It is one
        // fittingSize read, and it publishes only on a real change, so it
        // cannot feed itself.
        if let onHeight {
            let h = host.fittingSize.height
            if h > 0, abs(h - context.coordinator.lastHeight) > 0.5 {
                context.coordinator.lastHeight = h
                DispatchQueue.main.async { onHeight(h) }
            }
        }
        guard context.coordinator.lastKey != key || context.coordinator.renderContext != renderContext else {
            #if DEBUG
            IsolatedHostStats.skips += 1
            #endif
            return
        }
        // ATTRIBUTION (field wedges 27+, 2026-08-13): a reassign is a FULL
        // pane remount, and the day's freeze-restart loop was a reassign
        // landing seconds after every switch (the chatID creation echo). The
        // wedge log could see the effect but never the trigger; this names
        // the exact key component that flipped, durably, so the next field
        // wedge line correlates (or exonerates) a remount in one read.
        if !label.isEmpty {
            var changed = Self.changedComponents(old: context.coordinator.lastComponents,
                                                 new: keyComponents,
                                                 names: componentNames)
            if context.coordinator.renderContext != renderContext { changed.append("renderContext") }
            HostReassignLog.note(label: label, changed: changed)
        }
        context.coordinator.lastKey = key
        context.coordinator.lastComponents = keyComponents
        context.coordinator.renderContext = renderContext
        host.rootView = content.modifier(RenderContextScope(context: renderContext))
        #if DEBUG
        IsolatedHostStats.reassigns += 1
        #endif
    }

    static func appKitAppearance(for scheme: ColorScheme?) -> NSAppearance? {
        switch scheme {
        case .light: return NSAppearance(named: .aqua)
        case .dark: return NSAppearance(named: .darkAqua)
        case nil: return nil
        @unknown default: return nil
        }
    }
}

/// The durable record of pane-host rootView reassigns (remounts). Written at
/// each keyed reassign (rare by contract -- a reassign storm would itself be
/// the bug this log exists to catch) and read by RenderWatch's wedge lines so
/// every STALL/HANG line carries "lastReassign=<label>[<component>] <age>".
/// Lock-guarded: noted on main (render path -- the note itself is two field
/// stores; the file write is deferred off-main by RenderWatch), read from the
/// background sampler.
enum HostReassignLog {
    private static let lock = NSLock()
    private static var last: (date: Date, desc: String)?
    /// Per-descriptor tally. The wedge line names the MOST RECENT reassign,
    /// which answers "did a remount precede this wedge?" but not "how often is
    /// this pane remounting at all?" -- and a remount rate is the thing that
    /// separates a coincidental neighbour from a driver. Read by the soak
    /// summary, where an A/B over a knob can put a number on it.
    private static var tally: [String: Int] = [:]
    /// Short rolling window of recent reassigns (newest last), bounded so
    /// this stays the same O(1)-ish cost class as `last`/`tally` on the
    /// render path. Feeds the BLANK-transcript detector's "which hosts
    /// reassigned in the preceding ~500ms" context field -- `last` alone
    /// only names the SINGLE most recent one, which cannot say "none" vs
    /// "one, a while ago" vs "several, right now".
    private static var recent: [(date: Date, desc: String)] = []
    private static let recentCap = 20

    static func note(label: String, changed: [String]) {
        let desc = "\(label)[\(changed.joined(separator: ","))]"
        let now = Date()
        lock.lock()
        last = (now, desc)
        tally[desc, default: 0] += 1
        recent.append((now, desc))
        if recent.count > recentCap { recent.removeFirst(recent.count - recentCap) }
        lock.unlock()
        RenderWatch.noteHostReassign(desc)
        if changed.contains("chatgen"),
           let count = chatGenTripwire.note(at: now.timeIntervalSinceReferenceDate) {
            RenderWatch.reportChatGenStorm(desc, recent: count)
        }
    }

    /// More than 20 chatgen remounts in 5s is the storm that preceded both
    /// 2026-12-10 crashes; it logs STORM once and takes one sample.
    private static let chatGenTripwire = ChatGenStormTripwire(threshold: 20, window: 5)

    /// recentWithin for the crash path: nil instead of blocking when the
    /// lock is held (the trap may have interrupted a holder).
    static func tryRecentWithin(seconds: TimeInterval, now: Date = Date()) -> [String]? {
        guard lock.try() else { return nil }
        defer { lock.unlock() }
        let cutoff = now.addingTimeInterval(-seconds)
        return recent.filter { $0.date >= cutoff }.map { $0.desc }
    }

    /// Descriptions of every reassign within `seconds` of now, oldest first.
    /// Safe from any thread.
    static func recentWithin(seconds: TimeInterval, now: Date = Date()) -> [String] {
        lock.lock(); defer { lock.unlock() }
        let cutoff = now.addingTimeInterval(-seconds)
        return recent.filter { $0.date >= cutoff }.map { $0.desc }
    }

    /// "second[content,fields] x14, primary[selection,fields] x4" (busiest
    /// first), or "none". Safe from any thread.
    static func tallyReport() -> String {
        lock.lock(); defer { lock.unlock() }
        guard !tally.isEmpty else { return "none" }
        return tally.sorted { $0.value == $1.value ? $0.key < $1.key : $0.value > $1.value }
            .map { "\($0.key) x\($0.value)" }
            .joined(separator: ", ")
    }

    static func resetTally() { lock.lock(); tally.removeAll(); lock.unlock() }

    /// "primary[chatgen] 3.2s ago" or "none". Safe from any thread.
    static func describeRecent() -> String {
        lock.lock(); defer { lock.unlock() }
        guard let l = last else { return "none" }
        return String(format: "%@ %.1fs ago", l.desc, Date().timeIntervalSince(l.date))
    }

    #if DEBUG
    static func resetForTesting() {
        lock.lock(); last = nil; recent.removeAll(); lock.unlock()
    }
    static var lastForTesting: String? {
        lock.lock(); defer { lock.unlock() }
        return last?.desc
    }
    #endif
}

#if DEBUG
/// Debug-only counters proving the keyed-update contract (a static on the
/// generic struct would be per-specialization, so they live here). Read by
/// IsolatedHostKeyTests; never compiled into release.
enum IsolatedHostStats {
    static var reassigns = 0
    static var skips = 0
    static func reset() { reassigns = 0; skips = 0 }
}
#endif
