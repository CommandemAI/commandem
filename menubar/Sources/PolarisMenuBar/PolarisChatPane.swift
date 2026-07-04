import AppKit
import SwiftUI
import UniformTypeIdentifiers

// Short-time formatter for the rate-limit banner. Hoisted to file-level
// to avoid allocating a new DateFormatter every view body evaluation.
private let chatShortTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.timeStyle = .short; f.dateStyle = .none
    return f
}()

enum ChatModePrefs {
    // The CURATED set the UI offers, in escalating-autonomy order. claude has
    // six --permission-mode values, but two overlap confusingly: "dontAsk" is
    // effectively "bypassPermissions" once polaris's non-overridable
    // RiskyToolDenylist floor applies either way, so we don't surface it here (a
    // stored "dontAsk" gracefully falls back to "default"). The CLI's
    // `--mode` still accepts every valid claude mode for power users.
    static let all = ["plan", "default", "acceptEdits", "auto", "bypassPermissions"]
    static let defaultKey = "polaris.defaultChatMode"
    private static func key(_ p: String) -> String { "polaris.chatMode.\(p)" }

    // Short display label for the compact composer trigger (the value stays the
    // raw claude --permission-mode string).
    static func label(_ m: String) -> String {
        switch m {
        case "plan": return "Plan"
        case "default": return "Ask each"
        case "acceptEdits": return "Auto-edit"
        case "auto": return "Auto"
        case "bypassPermissions": return "Full auto"
        case "dontAsk": return "Don't-ask"
        default: return m
        }
    }

    // One-line description shown after the name in the mode menu, so the six-way
    // choice reads clearly instead of as opaque jargon.
    static func description(_ m: String) -> String {
        switch m {
        case "plan": return "read-only; plans, never edits or runs"
        case "default": return "prompts before every tool"
        case "acceptEdits": return "applies edits; asks before running"
        case "auto": return "claude approves safe actions itself"
        case "bypassPermissions": return "no prompts (denylist still applies)"
        case "dontAsk": return "auto-approve; honors deny rules + hooks"
        default: return ""
        }
    }

    static var defaultMode: String {
        let m = UserDefaults.standard.string(forKey: defaultKey) ?? "default"
        return all.contains(m) ? m : "default"
    }
    static func mode(for project: String) -> String {
        if let m = UserDefaults.standard.string(forKey: key(project)),
           all.contains(m) { return m }
        return defaultMode
    }
    static func setMode(_ m: String, for project: String) {
        UserDefaults.standard.set(m, forKey: key(project))
    }
}

// ModeMenu is the shared permission-mode picker: a compact trigger showing the
// current mode's short label, and a dropdown whose items pair each name with a
// one-line description so the six-way choice is self-explanatory rather than
// opaque. Used by the chat composer, the Actions pane, and Settings.
struct ModeMenu: View {
    @Binding var mode: String
    var body: some View {
        Menu {
            ForEach(ChatModePrefs.all, id: \.self) { m in
                Button {
                    mode = m
                } label: {
                    let title = "\(ChatModePrefs.label(m)) — \(ChatModePrefs.description(m))"
                    if m == mode {
                        Label(title, systemImage: "checkmark")
                    } else {
                        Text(title)
                    }
                }
            }
        } label: {
            Text(ChatModePrefs.label(mode))
        }
        .help("Claude permission mode")
    }
}

// ChatAppearancePrefs: GLOBAL chat look (not per-project). The
// default is deliberately simple - solid iMessage-style blue sent
// bubbles - with optional advanced color/font/size knobs surfaced in
// Settings for users who want them.
enum ChatAppearancePrefs {
    static let bubbleColors = ["Blue", "Green", "Indigo", "Purple",
                               "Pink", "Teal", "Orange", "Gray", "Accent"]
    static let fontDesigns = ["System", "Rounded", "Monospaced", "Serif"]
    // Zoom percentages (100% = the base body size). The zoom control + Settings
    // show these as "100%". Legacy "Small"/"Medium"/"Large" and the brief
    // point-size scheme still resolve via percent()/size() below.
    static let fontSizes = ["80", "90", "100", "110", "120", "130", "140", "150"]
    static let basePointSize: CGFloat = 14 // 100% == ~.body

    static let colorKey = "polaris.chatBubbleColor"
    static let designKey = "polaris.chatFontDesign"
    static let sizeKey = "polaris.chatFontSize"
    static let speedKey = "polaris.chatAnimationSpeed"

    static let animationSpeeds = ["Instant", "Fast", "Normal", "Slow"]

    static func renderNanos(_ name: String) -> UInt64 {
        switch name {
        // "Instant" is a 2ms floor, NOT 0. A true 0 bypassed the debounce and
        // published `streaming` synchronously on every stdout delta -- a token
        // burst that lands in one runloop tick fired N whole-pane re-renders
        // instead of one. 2ms (~500Hz) still reads as instant to a human but
        // coalesces same-tick bursts, so it can't drive the update-storm.
        case "Instant": return 2_000_000  // ~500Hz floor
        case "Fast":    return 4_000_000   // ~250Hz
        case "Slow":    return 33_333_333  // ~30Hz
        default:        return 8_333_333   // ~120Hz ("Normal")
        }
    }

    static func color(_ name: String) -> Color {
        switch name {
        case "Green": return .green
        case "Indigo": return .indigo
        case "Purple": return .purple
        case "Pink": return .pink
        case "Teal": return .teal
        case "Orange": return .orange
        case "Gray": return .gray
        case "Accent": return .accentColor
        default: return .blue // simple, fixed default (not the app accent)
        }
    }
    static func design(_ name: String) -> Font.Design {
        switch name {
        case "Rounded": return .rounded
        case "Monospaced": return .monospaced
        case "Serif": return .serif
        default: return .default
        }
    }
    // percent maps a stored value to a ZOOM percentage. Handles current
    // percentage values, the legacy qualitative names, and the brief point-size
    // scheme -- so any previously-stored pref keeps working.
    static func percent(_ name: String) -> Int {
        switch name {
        case "Small": return 90
        case "Medium": return 100
        case "Large": return 120
        default:
            if let n = Int(name) {
                if n >= 50 { return n } // already a percentage
                if n >= 9, n <= 40 {    // legacy point size -> % of base
                    return Int((CGFloat(n) / basePointSize * 100).rounded())
                }
            }
            return 100
        }
    }

    // size is the actual point size for rendering: the base scaled by the zoom.
    static func size(_ name: String) -> CGFloat {
        basePointSize * CGFloat(percent(name)) / 100
    }

    // chromeFont scales the chat surface's CHROME text (plan-card headers,
    // session-id monospace, banners, composer hints, the Send button) with
    // the SAME zoom pref as the message text, so the whole pane zooms
    // together instead of the chrome staying frozen at 100%. Reading the
    // pref directly is fresh by construction: the pane's parent views
    // observe the key via @AppStorage, so every child re-inits on a zoom
    // change and re-evaluates this.
    static func chromeFont(_ base: CGFloat, weight: Font.Weight = .regular,
                           design: Font.Design = .default) -> Font {
        let name = UserDefaults.standard.string(forKey: sizeKey) ?? "100"
        return .system(size: base * CGFloat(percent(name)) / 100,
                       weight: weight, design: design)
    }

    // chromeScale is the bare zoom factor, for sizes that aren't fonts here
    // (MarkdownText's heading ramp).
    static var chromeScale: CGFloat {
        let name = UserDefaults.standard.string(forKey: sizeKey) ?? "100"
        return CGFloat(percent(name)) / 100
    }
}

// ChatDraftPrefs persists the unsent composer text PER PROJECT.
// SwiftUI recreates ChatPaneView on every tab switch and recreates
// ProjectDetailView on every project switch (.id(p.name)), so a
// typed-but-unsent message held in transient @State was silently
// destroyed with no transcript to recover it from. Persisting it
// (UserDefaults, like the other per-project chat prefs) keeps it
// across tab/project switches and app relaunch.
enum ChatDraftPrefs {
    private static func key(_ p: String) -> String { "polaris.chatDraft.\(p)" }
    static func draft(for project: String) -> String {
        UserDefaults.standard.string(forKey: key(project)) ?? ""
    }
    static func setDraft(_ s: String, for project: String) {
        let k = key(project)
        if s.isEmpty { UserDefaults.standard.removeObject(forKey: k) }
        else { UserDefaults.standard.set(s, forKey: k) }
    }
}

// ChatPickPrefs persists which session a project's Chat tab is
// driving (auto / fresh / resume <id>) PER PROJECT. Without this,
// closing the window or navigating to another project + back reset
// chatPick to .auto, so a deliberately-picked older session would
// silently switch to "@latest" on next open. Serialized as a flat
// string so it lives in UserDefaults next to the other per-project
// chat prefs.
//
//   ""              -> .auto
//   "fresh"         -> .fresh
//   "resume:<id>"   -> .resume(<id>)
enum ChatPickPrefs {
    private static func key(_ p: String) -> String { "polaris.chatPick.\(p)" }

    static func pick(for project: String) -> SessionPick {
        guard let raw = UserDefaults.standard.string(forKey: key(project)),
              !raw.isEmpty else { return .auto }
        if raw == "fresh" { return .fresh }
        if raw.hasPrefix("resume:") {
            return .resume(String(raw.dropFirst("resume:".count)))
        }
        return .auto
    }

    static func setPick(_ p: SessionPick, for project: String) {
        let k = key(project)
        switch p {
        case .auto:
            UserDefaults.standard.removeObject(forKey: k)
        case .fresh:
            UserDefaults.standard.set("fresh", forKey: k)
        case .resume(let id):
            UserDefaults.standard.set("resume:" + id, forKey: k)
        }
    }
}

// ChatModelPrefs / ChatEffortPrefs mirror ChatModePrefs for the
// claude --model and --effort selections: per-project choice,
// global default fallback, "default" = let claude decide.
enum ChatModelPrefs {
    // Stored values are passed verbatim as `claude --model`. "default"
    // lets claude decide; opus/sonnet/haiku are claude's built-in short
    // aliases. Fable 5 (the new top tier, GA 2026-06-09) has NO short
    // alias in the bundled claude yet -- `--model fable` errors, only the
    // full id `claude-fable-5` resolves -- so it's stored by full id and
    // shown via label(). Re-verify the alias on a claude upgrade; if a
    // `fable` alias lands, this can switch to it.
    static let all = ["default", "claude-fable-5", "opus", "sonnet", "haiku"]
    static let defaultKey = "polaris.defaultChatModel"
    private static func key(_ p: String) -> String { "polaris.chatModel.\(p)" }
    // Friendly dropdown label for a stored --model value; the value
    // itself (the tag) is what's passed to claude.
    static func label(_ m: String) -> String {
        m == "claude-fable-5" ? "fable 5" : m
    }
    static var defaultModel: String {
        let m = UserDefaults.standard.string(forKey: defaultKey) ?? "default"
        return all.contains(m) ? m : "default"
    }
    static func model(for project: String) -> String {
        if let m = UserDefaults.standard.string(forKey: key(project)),
           all.contains(m) { return m }
        return defaultModel
    }
    static func setModel(_ m: String, for project: String) {
        UserDefaults.standard.set(m, forKey: key(project))
    }
}

enum ChatEffortPrefs {
    static let all = ["default", "low", "medium", "high"]
    static let defaultKey = "polaris.defaultChatEffort"
    private static func key(_ p: String) -> String { "polaris.chatEffort.\(p)" }
    static var defaultEffort: String {
        let e = UserDefaults.standard.string(forKey: defaultKey) ?? "default"
        return all.contains(e) ? e : "default"
    }
    static func effort(for project: String) -> String {
        if let e = UserDefaults.standard.string(forKey: key(project)),
           all.contains(e) { return e }
        return defaultEffort
    }
    static func setEffort(_ e: String, for project: String) {
        UserDefaults.standard.set(e, forKey: key(project))
    }
}

// Which conversation the Chat tab drives. Lives in ProjectDetailView
// (which persists across tab switches) so the selection - and the
// live session - survive leaving and returning to the Chat tab.
// .auto = "not chosen yet": resolve to the project's most recently
// modified session (or fresh if it has none). .fresh / .resume are
// explicit user choices that override the default.
enum SessionPick: Equatable { case auto, fresh, resume(String) }
// (LastSession removed: .auto -> "@latest" resolves the most-recent
// session server-side by mtime - that already restores "the last
// conversation" across app restarts, and keeps chatKey stable so a
// project round-trip reattaches the live chat.)

// Per-project view state (tab choice, chat mode/model/effort, picked
// session). Owned by ChatRegistry — survives ProjectDetailView being
// re-bound to a different project, so the expensive ChatPaneView no
// longer needs `.id(p.name)` to scope its state. The previous .id-
// driven teardown rebuilt the LazyVStack + 30-markdown-bubble subtree
// (and its sibling pane, when split) on EVERY project switch; during
// rapid switching + an active streaming turn that flooded the main-
// thread layout queue and presented as a frozen window.
//
// didSet observers persist each change back to UserDefaults. Swift
// guarantees didSet does NOT fire during init's initial assignment, so
// the registry-init reads in init() don't write-back-loop.
// humanRateWindow turns claude's raw rate_limit_event type ("five_hour",
// "seven_day", ...) into a readable label, so the usage banner reads "weekly
// limit" instead of the raw "seven_day". An unknown future type degrades to its
// underscores-spaced form rather than showing a bare token.
func humanRateWindow(_ type: String) -> String {
    switch type {
    case "five_hour": return "5-hour limit"
    case "seven_day": return "weekly limit"
    case "seven_day_opus", "seven_day_oauth_opus": return "weekly Opus limit"
    case "": return "usage limit"
    default: return type.replacingOccurrences(of: "_", with: " ") + " limit"
    }
}

// formatRateReset renders a reset time helpfully: a wall-clock time when it's
// within the day ("3:00 PM"), but a relative day count when it's further out
// ("in 6 days") -- because a bare time for a weekly limit ("resets 3:00 PM")
// leaves out WHICH day, which was the confusing part.
func formatRateReset(_ date: Date) -> String {
    let s = date.timeIntervalSinceNow
    if s <= 0 { return "soon" }
    if s < 86_400 { return chatShortTimeFmt.string(from: date) }
    let days = Int((s / 86_400).rounded())
    return "in \(days) day" + (days == 1 ? "" : "s")
}

// ChatTabPrefs persists which detail TAB a (project, pane) was last on, keyed by
// the registry's viewState key -- so the primary and secondary panes of the same
// project remember their tabs independently AND each survives a relaunch. This
// replaces a single global "polaris.lastTab" that made every project reopen on
// whatever tab was last used anywhere (and let the auto-Diff pane clobber it).
enum ChatTabPrefs {
    private static func storeKey(_ k: String) -> String { "polaris.tab.\(k)" }
    static func tab(forKey k: String) -> String? {
        UserDefaults.standard.string(forKey: storeKey(k))
    }
    static func setTab(_ t: String, forKey k: String) {
        UserDefaults.standard.set(t, forKey: storeKey(k))
    }
}

@MainActor
final class ProjectViewState: ObservableObject {
    let project: String
    // The registry key (project, or project+"secondary"); scopes the tab pref so
    // the two panes don't share -- and persists it per project across relaunch.
    let prefKey: String
    @Published var tab: ProjectDetailView.Tab {
        didSet { ChatTabPrefs.setTab(tab.rawValue, forKey: prefKey) }
    }
    @Published var chatMode: String {
        didSet { ChatModePrefs.setMode(chatMode, for: project) }
    }
    @Published var chatModel: String {
        didSet { ChatModelPrefs.setModel(chatModel, for: project) }
    }
    @Published var chatEffort: String {
        didSet { ChatEffortPrefs.setEffort(chatEffort, for: project) }
    }
    @Published var chatPick: SessionPick {
        didSet { ChatPickPrefs.setPick(chatPick, for: project) }
    }

    init(project: String, prefKey: String? = nil) {
        self.project = project
        let pk = prefKey ?? project
        self.prefKey = pk
        // Per-(project, pane) tab memory; fall back to the legacy global "last
        // tab" for a first visit (one-time migration), then .chat.
        let saved = ChatTabPrefs.tab(forKey: pk)
            ?? UserDefaults.standard.string(forKey: "polaris.lastTab")
        self.tab = ProjectDetailView.Tab(rawValue: saved ?? "") ?? .chat
        self.chatMode = ChatModePrefs.mode(for: project)
        self.chatModel = ChatModelPrefs.model(for: project)
        self.chatEffort = ChatEffortPrefs.effort(for: project)
        self.chatPick = ChatPickPrefs.pick(for: project)
    }
}

struct ChatPaneView: View {
    let project: String
    @ObservedObject var model: PolarisModel
    // chat is owned by ProjectDetailView (persists across tab
    // switches); the view is recreated on every tab toggle but the
    // session + transcript are not.
    @ObservedObject var chat: PolarisChat
    @Binding var mode: String
    @Binding var chatModel: String
    @Binding var chatEffort: String
    @Binding var pick: SessionPick

    // Global chat-appearance prefs (Settings). @AppStorage so the
    // bubbles re-render the instant a pref changes.
    @AppStorage(ChatAppearancePrefs.colorKey) private var bubbleColorName = "Blue"
    @AppStorage(ChatAppearancePrefs.designKey) private var fontDesignName = "System"
    @AppStorage(ChatAppearancePrefs.sizeKey) private var fontSizeName = "100"
    @AppStorage(ChatAppearancePrefs.speedKey) private var animationSpeed = "Normal"
    // Flagged-message handling (global, like claude's "switch models when a
    // message is flagged"): when on, a turn the safety system declines
    // auto-retries on the fallback model; when off, the flag banner offers
    // a one-click retry. The fallback defaults to opus (most capable).
    @AppStorage("polaris.switchModelOnFlag") private var switchOnFlag = false
    @AppStorage("polaris.flagFallbackModel") private var flagFallbackModel = "opus"

    @State private var draft = ""
    @State private var draftSaveTask: Task<Void, Never>?
    // Set when the user picks "Edit & rewind to here" on a message: the
    // 1-based user-message index to rewind the session to BEFORE on the next
    // send. Cleared after that send (or a fresh compose).
    @State private var rewindBeforeIndex: Int?
    // Find-in-chat state: the visible find bar, the query, the current
    // match index, and the message id to scroll to (watched inside the
    // ScrollViewReader so navigation re-centers the match).
    @State private var showFind = false
    @State private var findQuery = ""
    @State private var findIndex = 0
    @State private var findScrollTarget: UUID?
    // Tracks the project this view's @State was loaded for. With the
    // freeze fix, ChatPaneView persists across project switches (no
    // more `.id(p.name)`) instead of being torn down. So per-project
    // @State (draft text, showAllHistory toggle, expanded tool rows)
    // has to be migrated by hand when `project` changes. This anchor
    // is the OLD project — captured here so we can flush its unsent
    // draft synchronously before swapping in the new project's state.
    @State private var loadedProject: String = ""
    // pendingImages now lives on `chat` (the per-project model that
    // outlives this view) so an async drop/paste completion can't be
    // lost on a tab switch. Accessed as chat.pendingImages below.
    @State private var sessions: [PolarisSessions.SessionInfo] = []
    // GLOBAL Claude usage (polaris usage --json sums across all registered
    // projects -- it takes no project arg) backing the color-coded quota
    // ring in the composer bar. The ring shows global quota because that is
    // the only smooth percentage obtainable; refreshed opportunistically on
    // project switch and whenever a rate-limit event arrives mid/post-turn.
    @State private var usage: PolarisUsage.Report?
    // In-flight handle for the rate-limit-driven usage refresh, so a new
    // fetch cancels the previous one (no last-writer-wins on stale data).
    @State private var usageFetchTask: Task<Void, Never>?
    // Which tool rows are expanded (by message id) - collapsed by
    // default so big tool output never floods the transcript.
    @State private var expandedTools: Set<UUID> = []
    // Throttle streaming scroll-to-bottom: chat.streaming/thinking publish
    // at the 120Hz render throttle, and an unconditional scrollTo on each
    // forced up to ~120 layout passes/sec on the main actor -- the
    // dominant render cost of a streaming turn. Cap to ~10Hz; turn
    // boundaries (messages.count / final message) still scroll immediately.
    @State private var lastStreamScrollAt = Date.distantPast
    // showAllHistory clamps the rendered historical buffer to the
    // last historyVisibleCap by default; user can click the banner
    // to expand. Resets per project visit -- "show all" is a
    // deliberate per-conversation action, not a global preference.
    @State private var showAllHistory = false
    private let historyVisibleCap = 30
    // displayedMessages is the slice we actually paint. Live messages
    // ALWAYS render in full; only the historical PREFIX is clamped.
    // SwiftUI lays out everything in the ForEach (the LazyVStack's
    // scrollTo-to-last forces top-to-bottom), so cutting the count
    // is what wins the perf -- not lazy realization.
    private var hiddenHistoryCount: Int {
        if showAllHistory { return 0 }
        let histCount = chat.messages.prefix(while: { $0.historical }).count
        return max(0, histCount - historyVisibleCap)
    }
    private var displayedMessages: [PolarisChat.ChatMessage] {
        if hiddenHistoryCount == 0 { return chat.messages }
        return Array(chat.messages.dropFirst(hiddenHistoryCount))
    }

    private let models = ChatModelPrefs.all
    private let efforts = ChatEffortPrefs.all

    private var effectiveResume: String? {
        switch pick {
        case .fresh: return nil
        case .resume(let id): return id
        case .auto:
            // "@latest": the proxy resolves the project's newest
            // session cheaply (file mtime, no parse) so chat starts
            // immediately - instead of blocking here on a full
            // session-list scan just to learn the recent id.
            return "@latest"
        }
    }

    private var sessionLabel: String {
        switch pick {
        case .auto: return "Most recent"
        case .fresh: return "New conversation"
        case .resume(let id): return "Session " + id.prefix(8)
        }
    }

    // Identity of the conversation this pane drives. Must be
    // REPRODUCIBLE across re-binds so the start task reattaches to
    // the registry's live chat instead of restarting it: every
    // component is either constant (project), persisted per-project
    // (mode/model/effort), or a stable default (pick=.auto ->
    // "@latest"). Used to be hashed with a `seeded` bool to suppress
    // the pre-seeding transient default; now mode/model/effort/pick
    // arrive pre-seeded from ProjectViewState (registry-init reads
    // from prefs), so the gate is gone.
    private var chatKey: String {
        "\(project)|\(effectiveResume ?? "")|\(mode)|\(chatModel)|\(chatEffort)"
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatPaneView")
        VStack(spacing: 0) {
            HStack(spacing: Space.sm) {
                // Upper bar (claude-chat style): the conversation title on
                // the left, then status + appearance/actions on the right.
                // Mode/Model/Effort/session live in the composer bar now.
                Image(systemName: "bubble.left.and.bubble.right")
                    .font(.caption).foregroundStyle(.secondary)
                Text(project)
                    .font(.callout.weight(.semibold))
                    .lineLimit(1).truncationMode(.tail)
                Text(sessionLabel)
                    .font(.caption).foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.tail)
                Spacer()
                if chat.contextWindow > 0 {
                    let pct = Int((Double(chat.promptTokens) / Double(chat.contextWindow) * 100).rounded())
                    Text("\(fmtTokens(chat.promptTokens))/\(fmtTokens(chat.contextWindow)) · \(pct)%")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(pct >= 80 ? .orange : .secondary)
                        .help("Context: \(chat.promptTokens) of \(chat.contextWindow) tokens used. Last turn ↑\(chat.promptTokens) in, ↓\(chat.outputTokens) out.\nCondense it via the / menu → Compact conversation (or send /compact).")
                }
                if chat.costUSD > 0 {
                    Text(String(format: "$%.4f", chat.costUSD))
                        .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                }
                Button {
                    showFind.toggle()
                    if !showFind { findQuery = "" }
                } label: {
                    Image(systemName: "magnifyingglass")
                }
                // ⌘F toggles find; only registered while the chat pane is on
                // screen, so it doesn't clash with the source editor's own find.
                .keyboardShortcut("f", modifiers: .command)
                .help("Find in conversation (⌘F)")
                // "End session" moved off the header into the / menu (Chat
                // section): it's a niche teardown (the session also tears down
                // on window/app close) and was crowding the header. Stop-while-
                // busy still lives on the composer's send/stop square.
                // The live resolved Claude session id (authoritative for
                // --resume), selectable/copyable. sessionLabel reflects the
                // *pick* (e.g. "Most recent"), not the actual running id, so
                // without this the default @latest case showed no real id.
                if let sid = chat.sessionID, !sid.isEmpty {
                    Text(sid.prefix(8))
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .help("Claude session \(sid)")
                }
                Circle()
                    .fill(chat.connected ? Color.green : Color.secondary)
                    .frame(width: 8, height: 8)
                    .accessibilityLabel(chat.connected ? "Chat connected" : "Chat disconnected")
            }
            .padding(Space.sm)

            if let flagged = chat.flaggedTurn {
                flaggedBanner(flagged)
            }

            if let err = chat.lastError {
                HStack(spacing: Space.sm) {
                    Text(err).font(.caption).foregroundStyle(.red)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .accessibilityLabel("Chat error: \(err)")
                    Button("Reconnect") { reconnectChat() }
                        .font(.caption)
                        .help("Restart the chat session, resuming the latest conversation")
                }
                .padding(.horizontal, Space.sm)
            } else if let n = chat.notice {
                Text(n).font(.caption).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Space.sm)
                    .accessibilityLabel("Notice: \(n)")
            }

            // Live headroom from claude's own rate_limit_event. Only
            // shown when actionable; the normal "allowed, no overage"
            // state is silent (see RateLimit.Severity for why
            // allowed_warning is NOT "rate limited").
            if let rl = chat.rateLimit, rl.severity != .silent {
                let window = humanRateWindow(rl.type)
                let resetStr: String = rl.resetsAt.map {
                    " · resets \(formatRateReset($0))"
                } ?? ""
                let (icon, label, color): (String, String, Color) = {
                    switch rl.severity {
                    case .blocked:
                        return ("exclamationmark.triangle.fill", "rate limited\(resetStr)", .red)
                    case .warning:
                        return ("exclamationmark.circle", "approaching \(window)\(resetStr)", .orange)
                    default: // .overage
                        return ("bolt.fill", "on overage · \(window)\(resetStr)", .orange)
                    }
                }()
                HStack(spacing: 6) {
                    Image(systemName: icon)
                        .accessibilityHidden(true)
                    Text(label)
                }
                .font(.caption)
                .foregroundStyle(color)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, Space.sm)
                .accessibilityElement(children: .combine)
                .accessibilityLabel(label)
            }

            if let proj = model.projects.first(where: { $0.name == project }),
               proj.vscodeOpen == true {
                HStack(spacing: 6) {
                    Image(systemName: "chevron.left.forwardslash.chevron.right")
                        .accessibilityHidden(true)
                    Text("Open in VS Code. A Claude session there may edit the same files.")
                    Spacer()
                    Button("View sessions") {
                        pick = .auto
                    }
                    .font(.caption)
                }
                .font(.caption)
                .foregroundStyle(.secondary)
                .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
                .background(Color.blue.opacity(0.08))
                .accessibilityElement(children: .combine)
                .accessibilityLabel("Project is open in VS Code. A Claude session there may edit the same files.")
            }

            if showFind { findBar }

            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 10) {
                        // Earlier-history expander: rendering 150
                        // historical messages on initial load was the
                        // user's "still laggy for certain projects"
                        // complaint. Clamp to last N visible by
                        // default; the rest are one click away. claude
                        // still has full server-side context.
                        if hiddenHistoryCount > 0 {
                            Button {
                                showAllHistory = true
                            } label: {
                                Label("Show \(hiddenHistoryCount) earlier message\(hiddenHistoryCount == 1 ? "" : "s")",
                                      systemImage: "arrow.up")
                                    .font(.caption)
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, 6)
                            }
                            .buttonStyle(.borderless)
                            .foregroundStyle(.secondary)
                        }
                        ForEach(Array(displayedMessages.enumerated()), id: \.element.id) { idx, m in
                            if m.role == "tool" {
                                toolRow(m).id(m.id)
                            } else {
                                bubble(role: m.role, text: m.text,
                                       historical: m.historical,
                                       timestamp: m.timestamp,
                                       queued: m.queued, message: m).id(m.id)
                            }
                            if m.historical,
                               idx + 1 < displayedMessages.count,
                               !displayedMessages[idx + 1].historical {
                                Label("resumed session - earlier messages above",
                                      systemImage: "arrow.uturn.backward")
                                    .font(.caption2)
                                    .foregroundStyle(.secondary)
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, Space.xs)
                                    .accessibilityLabel("Resumed session. Earlier messages are above.")
                            }
                        }
                        if !chat.thinking.isEmpty {
                            // Live reasoning - distinct dimmed/italic
                            // block so the user plainly sees the command
                            // IS being processed (not the final answer).
                            VStack(alignment: .leading, spacing: Space.xs) {
                                Label("thinking", systemImage: "brain")
                                    .font(.caption2)
                                    .foregroundStyle(.secondary)
                                Text(chat.thinking)
                                    .font(.caption).italic()
                                    .foregroundStyle(.secondary)
                                    .textSelection(.enabled)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(10)
                            .background(Color.secondary.opacity(0.08))
                            .clipShape(RoundedRectangle(cornerRadius: Radius.lg))
                            .accessibilityElement(children: .combine)
                            .accessibilityLabel("Claude is thinking")
                            .id("thinking")
                        }
                        if !chat.streaming.isEmpty {
                            streamingBubble(text: chat.streaming)
                                .id("streaming")
                        }
                        // The in-list "thinking" indicator was moved
                        // out to the composer area (see below the
                        // ScrollView), where it's always visible.
                    }
                    .padding(Space.md)
                }
                .onChange(of: chat.messages.count) { _ in
                    // History now arrives as ONE batch (PolarisChat
                    // buffers it until "ready"), so this fires once.
                    // Defer the scroll a tick so the LazyVStack has
                    // laid out the new rows - otherwise it lands short
                    // and visibly corrects (the "awkward jump").
                    let id = chat.messages.last?.id
                    Task { @MainActor in proxy.scrollTo(id, anchor: .bottom) }
                }
                .onChange(of: chat.streaming) { _ in
                    throttledScroll(proxy, "streaming")
                }
                .onChange(of: chat.thinking) { _ in
                    throttledScroll(proxy, "thinking")
                }
                .onChange(of: findScrollTarget) { target in
                    if let target { withAnimation(Motion.animation(.default)) { proxy.scrollTo(target, anchor: .center) } }
                }
                .onChange(of: chat.busy) { _ in
                    // Defer a tick: the "thinking" row is added in the
                    // same state mutation, so a synchronous scrollTo
                    // would target a not-yet-realized LazyVStack row and
                    // no-op (same lesson as the messages.count scroll).
                    guard chat.busy else { return }
                    DispatchQueue.main.async {
                        proxy.scrollTo("thinking", anchor: .bottom)
                    }
                }
                .onAppear {
                    // Returning to the Chat tab with a loaded
                    // transcript: jump straight to the newest message
                    // (after layout, so it lands exactly at bottom).
                    let id = chat.messages.last?.id
                    DispatchQueue.main.async {
                        proxy.scrollTo(id, anchor: .bottom)
                    }
                }
                .overlay {
                    // Initial load: spawn + connect + (on resume) replay
                    // the transcript. Covers the otherwise-blank pane
                    // until the proxy's `ready` boundary.
                    if chat.loading && chat.messages.isEmpty
                        && chat.streaming.isEmpty {
                        VStack(spacing: 10) {
                            ProgressView()
                            Text(effectiveResume == nil
                                 ? "Starting Claude…"
                                 : "Loading conversation…")
                                .font(.callout)
                                .foregroundStyle(.secondary)
                        }
                        .accessibilityElement(children: .combine)
                        .accessibilityLabel(effectiveResume == nil
                                            ? "Starting Claude" : "Loading conversation")
                    } else if !chat.loading && chat.messages.isEmpty
                                && chat.streaming.isEmpty && chat.thinking.isEmpty
                                && chat.lastError == nil {
                        // Ready, but no messages yet: invite the first turn so a
                        // fresh session doesn't read as broken/blank.
                        VStack(spacing: Space.sm) {
                            Image(systemName: "bubble.left.and.bubble.right")
                                .font(.largeTitle).foregroundStyle(.tertiary)
                            Text("Start a conversation with \(project)")
                                .font(.callout).foregroundStyle(.secondary)
                            Text("Type below. Use / for commands, or drag an image to attach.")
                                .font(.caption).foregroundStyle(.tertiary)
                        }
                        .accessibilityElement(children: .combine)
                        .accessibilityLabel("Start a conversation with \(project)")
                    }
                }
            }

            Divider()
            if let pc = chat.pendingConfirm {
                // A gated tool is waiting on the user. Deny is the safe
                // choice: Esc denies; Allow is click-only (no Return
                // binding) so a reflexive keypress can't auto-approve.
                // The Go proxy fails closed on its own timeout if the
                // window never answers.
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 6) {
                        Image(systemName: "hand.raised.fill")
                            .foregroundStyle(.orange)
                            .accessibilityHidden(true)
                        Text("Allow \(pc.tool)?")
                            .font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                        Spacer()
                    }
                    .accessibilityElement(children: .combine)
                    .accessibilityLabel("Permission request: allow \(pc.tool)?")
                    if !pc.preview.isEmpty {
                        Text(pc.preview)
                            .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(pc.diff.isEmpty ? 3 : 1)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    if !pc.diff.isEmpty {
                        DiffPreview(diff: pc.diff)
                            .frame(maxHeight: 150)
                    }
                    HStack {
                        Spacer()
                        Button("Deny") { chat.decide(pc.id, allow: false) }
                            .keyboardShortcut(.cancelAction)
                        Button("Allow") { chat.decide(pc.id, allow: true) }
                    }
                }
                .padding(10)
                .background(Color.orange.opacity(0.08))
                .overlay(RoundedRectangle(cornerRadius: Radius.md)
                    .stroke(Color.orange.opacity(0.4)))
                .padding(.horizontal, Space.sm).padding(.top, 6)
            }
            if let plan = chat.pendingPlan {
                // A plan-mode turn finished (ExitPlanMode). "Approve &
                // proceed" switches the chat to acceptEdits and prefills
                // the composer with the plan inline, so the next turn has
                // both write permission AND the plan (robust regardless of
                // whether the restart resumes the plan session). You still
                // press Return to send, keeping the final call yours.
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 6) {
                        Image(systemName: "checklist")
                            .foregroundStyle(.blue)
                            .accessibilityHidden(true)
                        Text("Plan ready")
                            .font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                        Spacer()
                    }
                    ScrollView {
                        Text(plan)
                            .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: 160)
                    HStack {
                        Spacer()
                        Button("Keep planning") { chat.pendingPlan = nil }
                            .keyboardShortcut(.cancelAction)
                        Button("Approve & proceed") {
                            // Auto-send: queue the plan as the next turn, then flip
                            // to acceptEdits. Changing mode restarts the proxy
                            // resuming the session (chatKey includes mode), and
                            // pendingResend fires on the new session's `ready` -- so
                            // the plan is sent WITH write permission, no mode-switch
                            // race, no manual Return.
                            chat.pendingPlan = nil
                            chat.pendingResend = "Approved. Proceed with implementing this plan:\n\n" + plan
                            mode = "acceptEdits"
                        }
                        .buttonStyle(.borderedProminent)
                    }
                }
                .padding(10)
                .background(Color.blue.opacity(0.06))
                .overlay(RoundedRectangle(cornerRadius: Radius.md)
                    .stroke(Color.blue.opacity(0.4)))
                .padding(.horizontal, Space.sm).padding(.top, 6)
            }
            if !chat.pendingImages.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: Space.sm) {
                        ForEach(Array(chat.pendingImages.enumerated()),
                                id: \.offset) { idx, b64 in
                            if let data = Data(base64Encoded: b64),
                               let img = NSImage(data: data) {
                                ZStack(alignment: .topTrailing) {
                                    Image(nsImage: img)
                                        .resizable().scaledToFill()
                                        .frame(width: 56, height: 56)
                                        .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
                                    Button {
                                        chat.pendingImages.remove(at: idx)
                                    } label: {
                                        Image(systemName: "xmark.circle.fill")
                                            .font(.caption)
                                    }
                                    .buttonStyle(.plain)
                                    .offset(x: 4, y: -4)
                                    .accessibilityLabel("Remove image \(idx + 1)")
                                }
                            }
                        }
                        Text("\(chat.pendingImages.count) image\(chat.pendingImages.count == 1 ? "" : "s")")
                            .font(.caption).foregroundStyle(.secondary)
                        Button("Clear all") { chat.pendingImages.removeAll() }
                            .font(.caption)
                    }
                    .padding(.horizontal, Space.sm)
                }
                .padding(.top, 6)
            }
            // Always-visible 'claude is replying' indicator. The
            // version that lived at the bottom of the LazyVStack was
            // OFTEN OFF-SCREEN after a send (the auto-scroll to the
            // just-sent user bubble parks the viewport above it), so
            // the user perceived dead air. Anchoring it to the
            // composer instead means it's visible the instant
            // chat.busy flips, regardless of scroll position.
            //
            // Render UNCONDITIONALLY and toggle opacity instead of
            // gating with `if`. The `if` form added/removed a child of
            // the outer VStack on every busy flip, which forced the
            // ScrollView (and, with the secondary pane open, the
            // sibling ProjectDetailView) to re-measure on every turn
            // boundary. Under rapid project-switching + a streaming
            // turn the main-thread layout queue could fall behind
            // unboundedly and the window appeared frozen. Keeping the
            // tree shape constant is the standard SwiftUI fix.
            HStack(spacing: 6) {
                ProgressView().controlSize(.small)
                Text("claude is replying…")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                // Live elapsed counter: proves the wait is moving (not frozen)
                // and, since Opus 4.8 hides thinking text, that a silent turn is
                // still genuinely in flight. A long count is the cue to Stop.
                if let started = chat.turnStartedAt {
                    Text(started, style: .timer)
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(.tertiary)
                }
                Spacer()
            }
            .padding(.horizontal, Space.sm)
            .padding(.top, 6)
            .opacity(chat.busy && chat.streaming.isEmpty
                     && chat.thinking.isEmpty ? 1 : 0)
            .accessibilityElement(children: .combine)
            .accessibilityLabel("Claude is replying")
            .accessibilityHidden(!(chat.busy && chat.streaming.isEmpty
                                   && chat.thinking.isEmpty))
            .allowsHitTesting(false)
            // Reactive smart-replies to the agent's last message, or (once you
            // type) draft-aware next-message suggestions. Extracted to a
            // property to keep the body's type-check tractable.
            chipBar
            composerBox
        }
        // Finder drag-drop: drop image files anywhere on the chat
        // pane -> attached (non-image files ignored). Uses AppKit
        // NSItemProvider via .onDrop, NOT .dropDestination(for:
        // URL.self) - the latter does not reliably receive Finder
        // file drops (Finder delivers public.file-url / file
        // promises that the URL Transferable path drops). Item loads
        // run on a background queue; @State is mutated on main only.
        .onDrop(of: [.fileURL, .image], isTargeted: nil) { providers in
            handleChatDrop(providers)
        }
        // ⌘V / Edit>Paste: pull image(s) off the clipboard. Best-
        // effort - a focused TextField consumes ⌘V for text, so the
        // paperclip button stays the reliable clipboard route and
        // drag-drop the reliable drop route.
        .onPasteCommand(of: [UTType.image, UTType.fileURL]) { _ in
            _ = addClipboardImages()
        }
        .task(id: chatKey) {
            // Reattach, don't restart: the chat is owned by
            // ChatRegistry and survives tab AND project switches. If
            // it's already the same conversation running, leave it
            // (that teardown is what dropped messages). Restart only
            // on a real change (mode / model / effort / picked
            // session / New). mode/model/effort/pick now arrive
            // pre-seeded from ProjectViewState's init, so there's no
            // transient-default phase to gate against.
            if chat.controlKey == chatKey && chat.everStarted
                && chat.isRunning { return }
            chat.stop()
            chat.controlKey = chatKey
            chat.start(polarisPath: model.polarisPath, project: project,
                       mode: mode, resume: effectiveResume,
                       model: chatModel, effort: chatEffort)
        }
        .task(id: project) {
            // Picker menu only - no longer on the chat-start path, so
            // a slow full session scan never delays opening a chat.
            let loaded = await PolarisSessions.list(
                polarisPath: model.polarisPath, project: project)
            guard !Task.isCancelled else { return }
            sessions = loaded ?? []   // picker convenience; nil (failure) -> empty
        }
        .task(id: project) {
            // Seed the composer usage ring (estimate). The live color
            // escalation comes from chat.rateLimit, refreshed below.
            let report = await PolarisUsage.fetch(polarisPath: model.polarisPath)
            guard !Task.isCancelled else { return }
            usage = report
        }
        .onChange(of: chat.rateLimit) { _ in
            // A real rate-limit event just arrived (mid/post-turn) - the
            // estimate has likely moved too, so re-pull it. Cancel any
            // in-flight fetch first so two rapid distinct events can't
            // resolve out of order and write stale data.
            usageFetchTask?.cancel()
            usageFetchTask = Task {
                let report = await PolarisUsage.fetch(polarisPath: model.polarisPath)
                guard !Task.isCancelled else { return }
                usage = report
            }
        }
        .onChange(of: chat.flaggedTurn) { newValue in
            // A turn was just flagged. If "switch model when flagged" is on,
            // auto-retry on the fallback model (mirrors claude). Otherwise
            // the banner offers a manual retry. retryFlaggedOnFallback() is
            // a no-op if we're already on the fallback, so it can't loop.
            guard newValue != nil, switchOnFlag else { return }
            retryFlaggedOnFallback()
        }
        // Persistence of mode/chatModel/chatEffort/chatPick to
        // UserDefaults now lives in ProjectViewState's didSet
        // observers (set there because it co-locates per-project view
        // state with its persistence). The .onChange writes that used
        // to live here are gone — double-writing the same value to
        // UserDefaults is harmless but redundant.
        // Restore the per-project draft when this view (re)appears OR
        // when the project changes (this view used to be recreated per
        // project via .id; now it persists across switches, so we have
        // to migrate the per-project @State by hand). Persist DEBOUNCED
        // (~400ms) instead of per-keystroke so typing doesn't hammer
        // UserDefaults on the chat actor; flush immediately on a
        // project swap (and on disappear) so a switch can't lose it.
        .onAppear {
            if loadedProject != project {
                draft = ChatDraftPrefs.draft(for: project)
                loadedProject = project
            }
        }
        .onChange(of: project) { newProject in
            // Flush the OLD project's debounced draft synchronously
            // before swapping, then load the new project's draft and
            // reset the transient per-conversation UI state. Tool-row
            // expansion is keyed by message UUID, which won't collide
            // across projects, so leaving expandedTools intact is safe
            // — but clear it anyway to match the pre-freeze behavior
            // (each project visit starts with collapsed tools).
            draftSaveTask?.cancel()
            if !loadedProject.isEmpty {
                ChatDraftPrefs.setDraft(draft, for: loadedProject)
            }
            draft = ChatDraftPrefs.draft(for: newProject)
            showAllHistory = false
            expandedTools.removeAll()
            loadedProject = newProject
        }
        .onChange(of: draft) { v in
            draftSaveTask?.cancel()
            draftSaveTask = Task { [project] in
                try? await Task.sleep(nanoseconds: 400_000_000)
                if Task.isCancelled { return }
                ChatDraftPrefs.setDraft(v, for: project)
            }
        }
        .onDisappear {
            draftSaveTask?.cancel()
            ChatDraftPrefs.setDraft(draft, for: project)
        }
    }

    // fmtTokens renders a token count compactly: 18342 -> "18k".
    private func fmtTokens(_ n: Int) -> String {
        n >= 1000 ? "\(n / 1000)k" : "\(n)"
    }

    // throttledScroll caps streaming scroll-to-bottom to ~10Hz so a fast
    // token stream doesn't drive ~120 layout passes/sec. The final
    // message append and turn-boundary changes scroll immediately on
    // their own onChange, so the bottom is always reached when the turn
    // settles.
    private func throttledScroll(_ proxy: ScrollViewProxy, _ id: String) {
        let now = Date()
        guard now.timeIntervalSince(lastStreamScrollAt) >= 0.1 else { return }
        lastStreamScrollAt = now
        proxy.scrollTo(id, anchor: .bottom)
    }

    // projectWorkingDir backs @-file completion in the composer (its git
    // ls-files listing). Derived from the live project list.
    private var projectWorkingDir: String {
        model.projects.first(where: { $0.name == project })?.workingDir ?? ""
    }

    // lastUserText is the most recent user turn's text, for Retry.
    private func lastUserText() -> String? {
        chat.messages.last(where: { $0.role == "user" })?.text
    }

    // lastUserExchange is the last user turn's (1-based user index, text), for
    // Regenerate -- rewind to before it, then resend, so the prior answer is
    // replaced in a branched session rather than a new turn appended.
    private func lastUserExchange() -> (index: Int, text: String)? {
        var n = 0
        var result: (index: Int, text: String)?
        for m in chat.messages where m.role == "user" {
            n += 1
            result = (index: n, text: m.text)
        }
        return result
    }

    // exportConversation renders the transcript to Markdown and writes it via
    // a save panel. Pure client-side; skips empty/whitespace-only bubbles.
    private func exportConversation() {
        let body = chat.messages.compactMap { m -> String? in
            let t = m.text.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !t.isEmpty else { return nil }
            let who: String
            switch m.role {
            case "user": who = "You"
            case "system": who = "System"
            default: who = "Claude"
            }
            return "**\(who):**\n\n\(t)"
        }.joined(separator: "\n\n---\n\n")
        let md = "# \(project): conversation\n\n\(body)\n"
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "\(project)-chat.md"
        if let mdType = UTType(filenameExtension: "md") { panel.allowedContentTypes = [mdType] }
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            try md.write(to: url, atomically: true, encoding: .utf8)
            model.flash("Exported conversation")
        } catch {
            model.flash("Export failed: \(error.localizedDescription)")
        }
    }

    // findMatches are the message ids containing the (lowercased) query.
    // Searches the FULL transcript (chat.messages), not just the painted
    // window -- a match in clamped-away history is still findable (findStep
    // expands the history so it can scroll into view).
    private var findMatches: [UUID] {
        let q = findQuery.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return [] }
        return chat.messages.filter { $0.text.lowercased().contains(q) }.map { $0.id }
    }

    private func findStep(_ delta: Int) {
        let m = findMatches
        guard !m.isEmpty else { return }
        findIndex = ((findIndex + delta) % m.count + m.count) % m.count
        let target = m[findIndex]
        // If the match sits in the clamped-away historical prefix, expand the
        // history so the scroll target actually exists in the rendered list.
        if !displayedMessages.contains(where: { $0.id == target }) {
            showAllHistory = true
        }
        findScrollTarget = target
    }

    // Claude-chat composer: ONE clean rounded box. The text input spans the
    // full width on top; below a hairline divider sits the action bar --
    // LEFT: attach (+), the / command menu, and the color-coded usage ring;
    // RIGHT: the mode/model/effort/session controls (moved down out of the
    // old header row) and the send/stop button.
    // The chip row above the composer. Right after the agent replies (composer
    // empty, replies available), show tap-to-send SMART REPLIES to what it just
    // said -- the Messages-style reactive suggestions. The moment you start
    // typing (or after you send), fall back to the draft-aware NEXT-message
    // suggestion bar. One row at a time, never both -- avoids a stacked clutter.
    @ViewBuilder private var chipBar: some View {
        if showReplyBar {
            replyBar
        } else {
            suggestionBar
        }
    }

    private var showReplyBar: Bool {
        rewindBeforeIndex == nil
            && !chat.smartReplies.isEmpty
            && draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    // Smart-reply chips: tap loads the reply into the composer (editable before
    // sending, the safe default for steering real work) and clears the row.
    private var replyBar: some View {
        ChatReplyBar(replies: chat.smartReplies,
                     onPick: { picked in
                         draft = picked
                         chat.clearSmartReplies()
                     })
    }

    // Draft-aware suggestion chips: adapt to what you're typing (the draft
    // becomes the retrieval query) and step aside during a rewind edit.
    private var suggestionBar: some View {
        ChatSuggestionBar(project: project, polarisPath: model.polarisPath,
                          draft: draft, active: rewindBeforeIndex == nil,
                          onPick: { picked in draft = picked },
                          onNotice: { model.flash($0) })
    }

    private var composerBox: some View {
        let canSend = !((draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                         && chat.pendingImages.isEmpty) || !chat.connected
                        || chat.pendingConfirm != nil)
        return VStack(spacing: 0) {
            rewindBar
            ComposerField(text: $draft, placeholder: "Message \(project)…",
                          isEnabled: chat.pendingConfirm == nil,
                          slashCommands: chat.slashCommands,
                          workingDir: projectWorkingDir,
                          onSend: submit,
                          onRecall: recallLastUserMessage)
                .frame(minHeight: 24, maxHeight: 120)
                .padding(.horizontal, 10)
                .padding(.top, Space.sm)
                .padding(.bottom, Space.xs)

            Divider().opacity(0.6)

            HStack(spacing: 6) {
                attachButton
                commandMenu
                usageRing
                Spacer(minLength: 8)
                // The text-size (zoom) control lives with the bottom-bar
                // controls (where utility buttons belong), left of mode/
                // session; Send stays in the actual bottom-right corner.
                appearanceMenu
                composerControls
                composerActionButton(canSend: canSend)
            }
            .padding(.horizontal, Space.sm)
            .padding(.vertical, 6)
        }
        .background(
            RoundedRectangle(cornerRadius: Radius.lg)
                .fill(Color(nsColor: .textBackgroundColor))
                .overlay(
                    RoundedRectangle(cornerRadius: Radius.lg)
                        .strokeBorder(.secondary.opacity(0.25))
                )
        )
        .padding(Space.sm)
    }

    // rewindBar sits atop the composer. In edit-rewind mode it shows which
    // message will be branched, with a Cancel. Otherwise, when the last turn
    // is a finished assistant reply, it surfaces the two inline actions Cursor
    // users expect -- Regenerate, and a hint that Up edits your last message --
    // so they aren't buried in the right-click menu.
    @ViewBuilder
    private var rewindBar: some View {
        if let n = rewindBeforeIndex {
            HStack(spacing: Space.sm) {
                Image(systemName: "pencil.and.outline")
                Text("Editing message \(n) — send to rewind the conversation to here")
                    .lineLimit(1)
                Spacer(minLength: 4)
                Button("Cancel") {
                    rewindBeforeIndex = nil
                    draft = ""
                }
                .buttonStyle(.borderless)
            }
            .font(.caption)
            .foregroundStyle(.orange)
            .padding(.horizontal, Space.md)
            .padding(.vertical, 5)
        } else if !chat.busy, let ex = lastUserExchange(),
                  chat.messages.last(where: { !$0.historical && $0.role != "system" })?.role == "assistant" {
            HStack(spacing: 10) {
                Button {
                    editAndRewind(text: ex.text, beforeUserIndex: ex.index)
                } label: {
                    Label("Regenerate", systemImage: "arrow.clockwise")
                }
                .buttonStyle(.borderless)
                Text("↑ to edit your last message")
                    .foregroundStyle(.secondary)
                Spacer(minLength: 4)
            }
            .font(.caption)
            .padding(.horizontal, Space.md)
            .padding(.vertical, Space.xs)
        }
    }

    // The + attach button (clipboard image, else file picker; drag/paste
    // also work). Extracted so composerBox stays under the type-checker's
    // complexity budget.
    private var attachButton: some View {
        Button {
            attachImage()
        } label: {
            Image(systemName: "plus")
                .font(ChatAppearancePrefs.chromeFont(15, weight: .medium))
                .frame(width: 26, height: 26)
                .contentShape(Rectangle())
        }
        .buttonStyle(HoverFillButtonStyle())
        .foregroundStyle(.secondary)
        .accessibilityLabel("Attach image")
        .help("Attach an image; clipboard image if there is one, else pick a file. You can also drag image files onto the chat or paste (⌘V).")
    }

    // The / command menu: chat actions on top, then project commands that
    // dispatch the polaris CLI verbs we already support (open/run/stop/
    // ack/snooze) against this project. Real actions, no dead buttons.
    private var commandMenu: some View {
        Menu {
            Section("Chat") {
                Button { attachImage() } label: { Label("Attach image…", systemImage: "paperclip") }
                Button { pick = .fresh } label: { Label("New conversation", systemImage: "square.and.pencil") }
                // claude's /compact: condense the running conversation to free
                // context. Sends the slash command on the live session (same as
                // typing /compact); only when connected + idle.
                Button { chat.send("/compact") } label: {
                    Label("Compact conversation", systemImage: "arrow.down.right.and.arrow.up.left")
                }
                .disabled(!chat.connected || chat.busy)
                // Branch the current conversation into a new session, leaving
                // the original intact (claude --fork-session). Explore a
                // different direction without losing where you were.
                Button { forkConversation() } label: {
                    Label("Fork conversation", systemImage: "arrow.triangle.branch")
                }
                .disabled((chat.sessionID ?? "").isEmpty || chat.busy)
                // Save the whole transcript to Markdown (client-side -- the
                // messages are already in memory).
                Button { exportConversation() } label: {
                    Label("Export conversation…", systemImage: "square.and.arrow.up")
                }
                .disabled(chat.messages.isEmpty)
                // Disconnect the claude proxy for this project. Niche -- the
                // session also tears down on window/app close -- so it lives
                // here rather than crowding the header. NOT the same as Stop
                // (which interrupts the current reply but keeps chatting); this
                // ends the session entirely.
                Button(role: .destructive) { chat.stop() } label: {
                    Label("End session", systemImage: "xmark.circle")
                }
                .disabled(!chat.connected)
            }
            // The live slash commands claude advertises (built-in + this
            // project's custom .claude/commands), in a submenu so the list
            // doesn't crowd the menu. Sends the command as a turn.
            if !chat.slashCommands.isEmpty {
                Menu("Slash commands") {
                    ForEach(chat.slashCommands.sorted(), id: \.self) { cmd in
                        Button("/\(cmd)") { chat.send("/\(cmd)") }
                            .disabled(!chat.connected || chat.busy)
                    }
                }
            }
            Section("Model") {
                Picker("Model", selection: $chatModel) {
                    ForEach(models, id: \.self) { Text(ChatModelPrefs.label($0)).tag($0) }
                }
                Picker("Effort", selection: $chatEffort) {
                    ForEach(efforts, id: \.self) { Text($0).tag($0) }
                }
            }
            Section("When flagged") {
                Toggle("Switch model when flagged", isOn: $switchOnFlag)
                Picker("Fallback model", selection: $flagFallbackModel) {
                    // "default" excluded: a flagged turn already ran on the
                    // session's model, so falling back to "default" is a no-op.
                    ForEach(models.filter { $0 != "default" }, id: \.self) {
                        Text(ChatModelPrefs.label($0)).tag($0)
                    }
                }
            }
            Section("Project commands") {
                Button { PolarisDispatch.openCode(polarisPath: model.polarisPath, project: project) } label: {
                    Label("Open in VS Code", systemImage: "chevron.left.forwardslash.chevron.right")
                }
                Button { PolarisDispatch.openTerminal(polarisPath: model.polarisPath, project: project) } label: {
                    Label("Open in Terminal", systemImage: "terminal")
                }
                Button { PolarisDispatch.runJob(polarisPath: model.polarisPath, project: project) } label: {
                    Label("Run", systemImage: "play")
                }
                Button { PolarisDispatch.stopJob(polarisPath: model.polarisPath, project: project) } label: {
                    Label("Stop", systemImage: "stop")
                }
                Button { PolarisDispatch.ack(polarisPath: model.polarisPath, project: project) } label: {
                    Label("Ack (mute attention)", systemImage: "bell.slash")
                }
                Button { PolarisDispatch.snooze(polarisPath: model.polarisPath, project: project, duration: "24h") } label: {
                    Label("Snooze 24h", systemImage: "moon.zzz")
                }
            }
        } label: {
            // A "/" inside a rounded-square outline, matching claude's
            // command button (the old slash.circle read as a different
            // shape from everything else in the bar).
            Text("/")
                .font(ChatAppearancePrefs.chromeFont(13, weight: .semibold))
                .frame(width: 21, height: 21)
                .hoverFill(cornerRadius: Radius.sm) // fill the rounded square on hover
                .overlay(
                    RoundedRectangle(cornerRadius: Radius.sm)
                        .stroke(Color.secondary.opacity(0.5), lineWidth: 1.2)
                )
                .frame(width: 26, height: 26)
                .contentShape(Rectangle())
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .foregroundStyle(.secondary)
        .help("Commands: chat actions + project commands (polaris CLI)")
        .accessibilityLabel("Command menu")
    }

    // Color-coded subscription-usage ring. The FILL is polaris's
    // observed-activity estimate (the only source of a smooth percentage --
    // claude's real /usage numbers are not exposed to the CLI), while the
    // COLOR escalates off the AUTHORITATIVE rate_limit_event the claude
    // stream delivers (chat.rateLimit), so a real warning/overage turns the
    // ring amber/red even when the estimate lags. The tooltip is explicit
    // about which number is an estimate.
    // The 5-hour usage % the ring shows: the REAL number from
    // `polaris statusline` (Claude's own /usage) when present, else
    // polaris's activity-derived estimate.
    private var ringPct: Double {
        if let real = usage?.real?.fiveHour?.usedPercentage { return real }
        return Double(usage?.window?.pctUsed ?? 0)
    }
    private var ringIsReal: Bool { usage?.real?.fiveHour != nil }

    private var usageRing: some View {
        let frac = min(max(ringPct / 100.0, 0), 1)
        return ZStack {
            Circle().stroke(Color.secondary.opacity(0.22), lineWidth: 2.5)
            Circle()
                .trim(from: 0, to: max(frac, 0.001))
                .stroke(usageColor, style: StrokeStyle(lineWidth: 2.5, lineCap: .round))
                .rotationEffect(.degrees(-90))
        }
        .frame(width: 15, height: 15)
        .opacity(usage?.real == nil && usage?.window == nil && chat.rateLimit == nil ? 0.35 : 1)
        .help(usageHelp)
        .accessibilityLabel("Claude usage \(Int(ringPct)) percent")
    }

    private var usageColor: Color {
        switch chat.rateLimit?.severity {
        case .blocked?: return .red
        case .overage?: return .orange
        case .warning?: return .yellow
        case .silent?, .none: break
        }
        if usage?.window?.overage == true { return .orange }
        let pct = ringPct
        if pct >= 85 { return .orange }
        if pct >= 60 { return .yellow }
        return .green
    }

    private var usageHelp: String {
        // Lead by disambiguating from claude's VS Code ring (which is the
        // conversation-context/compact meter). This ring is subscription quota.
        var parts: [String] = ["Subscription quota; NOT the conversation context (that's the token meter, top-right)."]
        if let r = usage?.real {
            if let f = r.fiveHour { parts.append("Claude usage 5h: \(Int(f.usedPercentage))% (live, from /usage)") }
            if let d = r.sevenDay { parts.append("Claude usage 7d: \(Int(d.usedPercentage))%") }
        } else if let w = usage?.window {
            let pct = w.pctUsed ?? 0
            parts.append("Claude usage ~\(pct)% of the current window "
                         + "(estimate; install `polaris statusline` for the real number)")
        }
        if let rl = chat.rateLimit {
            parts.append("Live limit: \(rl.status)" + (rl.overage ? " (on overage)" : ""))
        }
        return parts.isEmpty ? "Claude usage: no data yet" : parts.joined(separator: "\n")
    }

    // Inline composer controls: just Mode (the Edit-automatically analog)
    // and the session menu. Model + Effort moved into the / command menu's
    // Model section to keep this right cluster from crowding the send button
    // on a narrow window.
    private var composerControls: some View {
        HStack(spacing: 6) {
            ModeMenu(mode: $mode)
                .fixedSize()
            sessionMenu
        }
        .font(.caption)
        .controlSize(.small)
    }

    // Banner shown when the safety system flags/declines a turn. Offers a
    // one-click retry on the fallback model (hidden when already on it).
    @ViewBuilder
    private func flaggedBanner(_ flagged: PolarisChat.FlaggedTurn) -> some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "exclamationmark.shield.fill").foregroundStyle(.orange)
            Text("This message was flagged by Claude's safety system.")
                .font(.caption)
            Spacer()
            if flagFallbackModel != chatModel {
                Button("Retry on \(ChatModelPrefs.label(flagFallbackModel))") {
                    retryFlaggedOnFallback()
                }
                .font(.caption)
            }
            Button { chat.flaggedTurn = nil } label: {
                Image(systemName: "xmark")
            }
            .buttonStyle(HoverFillButtonStyle())
            .foregroundStyle(.secondary)
            .accessibilityLabel("Dismiss flag")
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.orange.opacity(0.12))
    }

    // Switch to the fallback model and re-ask the flagged prompt. Changing
    // chatModel restarts the proxy on that model (resuming the session);
    // the chat drains pendingResend on `ready`. No-op when already on the
    // fallback, so a fallback that also refuses cannot loop.
    private func retryFlaggedOnFallback() {
        guard let flagged = chat.flaggedTurn, flagFallbackModel != chatModel else { return }
        chat.flaggedTurn = nil
        chat.pendingResend = flagged.text
        chatModel = flagFallbackModel
    }

    // Upper-bar text-size (zoom) control: shows the current size, scroll
    // over it to step, click to pick. Bound to the same per-app @AppStorage
    // the Settings sheet uses, so the two stay in lockstep. (Font DESIGN
    // stays in Settings -- the composer control is just the zoom the user
    // reaches for.)
    private var appearanceMenu: some View {
        ZoomControl(sizeName: $fontSizeName, sizes: ChatAppearancePrefs.fontSizes)
            .fixedSize()
            .accessibilityLabel("Chat text size")
    }

    private var sessionMenu: some View {
        Menu {
            Button("New conversation") { pick = .fresh }
            if !sessions.isEmpty {
                Divider()
                Section("Resume a session") {
                    ForEach(sessions) { s in
                        Button {
                            pick = .resume(s.id)
                        } label: {
                            Text("\(s.displayTitle)  ·  \(s.lastActivity.prefix(16))  ·  \(s.messages) msgs")
                        }
                    }
                }
            }
        } label: {
            // Icon-only to declutter the composer bar: the resolved session id
            // already shows in the header, so the text label here was
            // redundant. The current pick stays available on hover.
            Label(sessionLabel, systemImage: "bubble.left.and.bubble.right")
                .labelStyle(.iconOnly)
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .help("Session: \(sessionLabel)")
    }

    // The primary composer button: a filled rounded square that sends when
    // idle and morphs into a stop square while a turn is in flight. This is
    // the SOLE stop control while busy (the duplicate header Stop was
    // removed in c543132; the upper bar only shows "End" when connected and
    // idle). The filled square with a knocked-out glyph mirrors claude.
    @ViewBuilder
    private func composerActionButton(canSend: Bool) -> some View {
        if chat.busy {
            Button {
                stopGenerating()
            } label: {
                Image(systemName: "stop.fill")
                    .font(ChatAppearancePrefs.chromeFont(11))
                    .foregroundStyle(Color(nsColor: .textBackgroundColor))
                    .frame(width: 26, height: 26)
                    .background(RoundedRectangle(cornerRadius: Radius.md).fill(Color.primary))
                    .contentShape(RoundedRectangle(cornerRadius: Radius.md))
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Stop generating")
            .help("Stop generating (keeps the session; the current reply is abandoned).")
        } else {
            // A clearly-labeled "Send" button (not a bare icon): always
            // visible, dimmed until there's something to send so the affordance
            // is obvious even on an empty composer.
            let glyph: Color = canSend ? Color.white : Color.secondary
            let fill: AnyShapeStyle = canSend
                ? AnyShapeStyle(Color.accentColor)
                : AnyShapeStyle(Color.secondary.opacity(0.20))
            Button(action: submit) {
                HStack(spacing: Space.xs) {
                    Text("Send").font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                    Image(systemName: "arrow.up").font(ChatAppearancePrefs.chromeFont(11, weight: .bold))
                }
                .foregroundStyle(glyph)
                .frame(height: 26)
                .padding(.horizontal, 10)
                .background(RoundedRectangle(cornerRadius: Radius.md).fill(fill))
                .contentShape(RoundedRectangle(cornerRadius: Radius.md))
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Send message")
            .help("⏎ send · ⇧⏎ newline")
            .keyboardShortcut(.return, modifiers: .command)
            .disabled(!canSend)
        }
    }

    // findBar is the in-conversation search strip (toggled by the header
    // magnifier). Match navigation re-centers the current hit.
    private var findBar: some View {
        let matches = findMatches
        return HStack(spacing: Space.sm) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
            TextField("Find in conversation", text: $findQuery)
                .textFieldStyle(.plain)
                .onChange(of: findQuery) { _ in
                    findIndex = 0
                    findScrollTarget = matches.first
                }
                .onSubmit { findStep(1) }
            if !findQuery.isEmpty {
                Text(matches.isEmpty ? "no matches" : "\(findIndex + 1)/\(matches.count)")
                    .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
            }
            Button { findStep(-1) } label: { Image(systemName: "chevron.up") }
                .disabled(matches.isEmpty)
                .help("Previous match")
            Button { findStep(1) } label: { Image(systemName: "chevron.down") }
                .disabled(matches.isEmpty)
                .help("Next match")
            Button { showFind = false; findQuery = "" } label: { Image(systemName: "xmark") }
                .help("Close find")
        }
        .buttonStyle(.borderless)
        .padding(.horizontal, 10).padding(.vertical, 6)
        .background(.bar)
    }

    // stopGenerating halts the current turn but keeps the conversation:
    // it ends the claude process (abandoning the in-flight reply), then
    // restarts resuming this project's own last session (@latest). A
    // brief delay lets the stopped session flush so the resume succeeds.
    // reconnectChat respawns the proxy after a session-ended error, resuming the
    // latest conversation -- the recovery path the error message promises but had
    // no button for.
    private func reconnectChat() {
        chat.lastError = nil
        chat.start(polarisPath: model.polarisPath, project: project,
                   mode: mode, resume: "@latest",
                   model: chatModel, effort: chatEffort)
    }

    private func stopGenerating() {
        // Fast path: cancel the turn in-band, keeping the session alive (no
        // kill + respawn). The terminal event clears `busy`.
        chat.interrupt()
        // Fallback: if claude doesn't terminate the turn shortly (interrupt
        // ignored / older CLI), hard-stop the old way so stop is never a
        // no-op. When the interrupt worked, busy has cleared and this is a
        // no-op -- so the common case pays no respawn cost at all.
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 1_800_000_000)
            guard chat.busy else { return }
            chat.stop()
            try? await Task.sleep(nanoseconds: 300_000_000)
            chat.start(polarisPath: model.polarisPath, project: project,
                       mode: mode, resume: "@latest",
                       model: chatModel, effort: chatEffort)
        }
    }

    // forkConversation branches the live session into a new one
    // (claude --fork-session): stop the current proxy, then restart resumed
    // from this session's id with fork=true. The original session is left on
    // disk untouched; the chat continues in the new branch.
    private func forkConversation() {
        guard let sid = chat.sessionID, !sid.isEmpty else { return }
        chat.stop()
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 300_000_000)
            chat.start(polarisPath: model.polarisPath, project: project,
                       mode: mode, resume: sid, fork: true,
                       model: chatModel, effort: chatEffort)
            model.flash("Forked conversation; original kept")
        }
    }

    // recallLastUserMessage loads the most recent user turn into the composer
    // and arms an edit-rewind to before it -- so pressing Up on an empty
    // composer, then editing and sending, branches the session at that turn
    // (the shell/Cursor "up to edit" idiom). No-op while a reply is streaming
    // or if there's a non-empty draft to protect.
    private func recallLastUserMessage() {
        guard !chat.busy, draft.isEmpty else { return }
        guard let last = chat.messages.last(where: { $0.role == "user" && !$0.historical }),
              let n = userIndex(of: last) else { return }
        draft = last.text
        rewindBeforeIndex = n
        model.flash("Editing your last message (↑); edit and send to rewind, or Cancel above")
    }

    private func submit() {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty || !chat.pendingImages.isEmpty else { return }
        if let n = rewindBeforeIndex {
            rewindBeforeIndex = nil
            editAndRewind(text: text, beforeUserIndex: n)
        } else {
            chat.send(text, images: chat.pendingImages)
        }
        draft = ""
        // Clear the persisted draft synchronously: a crash/quit right
        // after sending must not resurrect the just-sent text.
        draftSaveTask?.cancel()
        ChatDraftPrefs.setDraft("", for: project)
        chat.pendingImages.removeAll()
    }

    // userIndex returns the 1-based position of `message` among the user
    // messages in the full conversation (the order the session's user records
    // are in), or nil if it isn't a user message. This is the index the
    // rewind engine truncates BEFORE.
    private func userIndex(of message: PolarisChat.ChatMessage) -> Int? {
        guard message.role == "user" else { return nil }
        var n = 0
        for m in chat.messages {
            if m.role == "user" { n += 1 }
            if m.id == message.id { return n }
        }
        return nil
    }

    // editAndRewind rewinds the live session to before the edited message,
    // then resumes the branched session and re-sends the edited text. The
    // original session is untouched; on any failure it degrades to a normal
    // send so the message is never lost.
    private func editAndRewind(text: String, beforeUserIndex: Int) {
        guard let sid = chat.sessionID, !sid.isEmpty else {
            chat.send(text); return
        }
        let polarisPath = model.polarisPath
        Task { @MainActor in
            guard let newID = await PolarisRewind.rewind(
                polarisPath: polarisPath, project: project,
                session: sid, before: beforeUserIndex) else {
                model.flash("Couldn't rewind; sent as a new message instead")
                chat.send(text)
                return
            }
            chat.stop()
            // pendingResend is drained once the resumed session is ready.
            chat.pendingResend = text
            try? await Task.sleep(nanoseconds: 300_000_000)
            chat.start(polarisPath: polarisPath, project: project,
                       mode: mode, resume: newID,
                       model: chatModel, effort: chatEffort)
            model.flash("Rewound to message \(beforeUserIndex); original kept")
        }
    }

    // handleChatDrop is the Finder/app drop entry point. NSItemProvider
    // loads are async on a background queue, so every @State mutation
    // (addImages / pendingImages) is hopped to the main actor.
    //
    // Image-ness is decided SYNCHRONOUSLY (registeredContentTypes /
    // canLoadObject(NSImage)) before `accepted` is set, so the OS
    // accept-vs-reject cursor is honest: image files & in-app image
    // drags accept; folders, PDFs, text, etc. reject (their registered
    // UTIs - public.folder/com.adobe.pdf/public.plain-text - do not
    // conform to .image). Conservative edge: a Finder image delivered
    // ONLY as public.file-url with no concrete type would also reject
    // (under-accept), which is the honest failure direction - never
    // accept-then-silently-drop. addImages is a second image-only guard.
    private func providerIsImage(_ p: NSItemProvider) -> Bool {
        if p.registeredContentTypes.contains(where: { $0.conforms(to: .image) }) {
            return true
        }
        return p.canLoadObject(ofClass: NSImage.self)
    }

    private func handleChatDrop(_ providers: [NSItemProvider]) -> Bool {
        var accepted = false
        for p in providers where providerIsImage(p) {
            accepted = true
            if p.canLoadObject(ofClass: URL.self) {
                _ = p.loadObject(ofClass: URL.self) { url, _ in
                    guard let url, url.isFileURL else { return }
                    DispatchQueue.main.async { _ = addImages(from: [url]) }
                }
            } else if p.canLoadObject(ofClass: NSImage.self) {
                _ = p.loadObject(ofClass: NSImage.self) { obj, _ in
                    guard let img = obj as? NSImage,
                          let b64 = Self.pngBase64(img) else { return }
                    DispatchQueue.main.async { chat.pendingImages.append(b64) }
                }
            }
        }
        return accepted
    }

    // attachImage grabs an image off the clipboard if present, else
    // opens a file picker; encodes it to base64 PNG for the next send.
    // addImages appends every loadable IMAGE among `urls` (non-image
    // files are silently skipped - chat attachments are image-only,
    // see claudeUserMessage). Shared by the file picker and Finder
    // drag-drop. Returns how many it added.
    @discardableResult
    private func addImages(from urls: [URL]) -> Int {
        var n = 0
        for url in urls {
            if let img = NSImage(contentsOf: url),
               let b64 = Self.pngBase64(img) {
                chat.pendingImages.append(b64)
                n += 1
            }
        }
        return n
    }

    // addClipboardImages appends image OBJECTS on the general
    // pasteboard (a copied screenshot) plus any image FILE urls on it.
    // Shared by the paperclip button and the ⌘V paste command.
    @discardableResult
    private func addClipboardImages() -> Bool {
        let pb = NSPasteboard.general
        var added = false
        if let imgs = pb.readObjects(
            forClasses: [NSImage.self], options: nil) as? [NSImage] {
            for img in imgs {
                if let b64 = Self.pngBase64(img) {
                    chat.pendingImages.append(b64)
                    added = true
                }
            }
        }
        if let urls = pb.readObjects(
            forClasses: [NSURL.self], options: nil) as? [URL],
            addImages(from: urls) > 0 {
            added = true
        }
        return added
    }

    private func attachImage() {
        if addClipboardImages() { return }
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = true
        panel.allowedContentTypes = [.png, .jpeg, .tiff, .gif, .image]
        if panel.runModal() == .OK {
            addImages(from: panel.urls)
        }
    }

    private static func pngBase64(_ image: NSImage) -> String? {
        guard let tiff = image.tiffRepresentation,
              let rep = NSBitmapImageRep(data: tiff),
              let png = rep.representation(using: .png, properties: [:])
        else { return nil }
        return png.base64EncodedString()
    }

    // A resolved tool call: a compact header (name + input preview +
    // status) that expands to the result. Collapsed by default so a
    // huge tool output never floods the pane (the Go side already
    // caps the body; "expand" reveals up to that cap).
    @ViewBuilder
    private func toolRow(_ m: PolarisChat.ChatMessage) -> some View {
        let expanded = expandedTools.contains(m.id)
        let hasResult = m.toolResult != nil
        VStack(alignment: .leading, spacing: Space.xs) {
            Button {
                if expanded { expandedTools.remove(m.id) }
                else { expandedTools.insert(m.id) }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "gearshape.2")
                        .font(.caption).foregroundStyle(.secondary)
                    Text(m.toolName)
                        .font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                    if !m.toolInput.isEmpty {
                        Text(m.toolInput)
                            .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.middle)
                    }
                    Spacer()
                    if hasResult {
                        Image(systemName: m.toolError
                              ? "xmark.circle.fill" : "checkmark.circle")
                            .foregroundStyle(m.toolError ? .red : .green)
                            .font(.caption)
                            .accessibilityLabel(m.toolError ? "Tool failed" : "Tool succeeded")
                    } else {
                        ProgressView().controlSize(.mini)
                            .accessibilityLabel("Tool running")
                    }
                    Image(systemName: expanded ? "chevron.down" : "chevron.right")
                        .font(.caption2).foregroundStyle(.secondary)
                        .accessibilityHidden(true)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Tool: \(m.toolName), \(hasResult ? (m.toolError ? "failed" : "succeeded") : "running")")
            .accessibilityHint(expanded ? "Collapse to hide output" : "Expand to show output")
            if expanded, let r = m.toolResult {
                ScrollView {
                    Text(r.isEmpty ? "(no output)" : r)
                        .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 220)
                .padding(Space.sm)
                .background(Color.secondary.opacity(0.08),
                            in: RoundedRectangle(cornerRadius: Radius.sm))
            }
        }
        .padding(Space.sm)
        .background(
            (m.toolError ? Color.red.opacity(0.06)
                : Color.secondary.opacity(0.05)),
            in: RoundedRectangle(cornerRadius: Radius.md))
        .opacity(m.historical ? 0.85 : 1)
    }

    // Short time for same-day messages, abbreviated date+time for
    // older (resumed transcripts span days).
    private func chatTimestamp(_ d: Date) -> String {
        Calendar.current.isDateInToday(d)
            ? d.formatted(date: .omitted, time: .shortened)
            : d.formatted(date: .abbreviated, time: .shortened)
    }

    // Apple-Messages-style bubbles: the user is a solid accent bubble
    // hard-right; claude a gray bubble hard-left; alignment + color
    // (not a label) carries "who said it". A small timestamp sits
    // under each, aligned to its side. timestamp == nil for the
    // in-progress streaming bubble (no time until it lands).
    private func bubble(role: String, text: String, historical: Bool,
                        timestamp: Date?, queued: Bool,
                        message: PolarisChat.ChatMessage? = nil) -> some View {
        let isUser = role == "user"
        let isSystem = role == "system"
        // Prefs-driven look: solid blue by default; font design/size
        // apply to prose (MarkdownText inherits the ambient font; code
        // blocks stay monospaced by their own design, which is correct).
        let chatFont = Font.system(size: ChatAppearancePrefs.size(fontSizeName),
                                   design: ChatAppearancePrefs.design(fontDesignName))
        let sentColor = ChatAppearancePrefs.color(bubbleColorName)
        return HStack {
            if isUser { Spacer(minLength: 48) }
            VStack(alignment: isUser ? .trailing : .leading, spacing: 2) {
                Group {
                    if isSystem {
                        Text(text)
                            .textSelection(.enabled)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .padding(6)
                    } else if isUser {
                        MarkdownText(text: text, scale: ChatAppearancePrefs.chromeScale)
                            .font(chatFont)
                            .foregroundStyle(.white)
                            .padding(.horizontal, Space.md)
                            .padding(.vertical, Space.sm)
                            .background(sentColor,
                                        in: RoundedRectangle(cornerRadius: 16))
                    } else {
                        MarkdownText(text: text, scale: ChatAppearancePrefs.chromeScale)
                            .font(chatFont)
                            .padding(.horizontal, Space.md)
                            .padding(.vertical, Space.sm)
                            .background(Color.gray.opacity(0.22),
                                        in: RoundedRectangle(cornerRadius: 16))
                    }
                }
                .contextMenu {
                    messageMenuItems(role: role, text: text, message: message)
                }
                messageFooter(role: role, text: text, message: message,
                              timestamp: timestamp, queued: queued)
            }
            // Dim replayed history (context, not the live thread) and
            // queued turns (held by the proxy, not sent yet) so both
            // read as "not the active conversation".
            .opacity(historical || queued ? 0.55 : 1)
            .accessibilityElement(children: .combine)
            .accessibilityLabel("\(isUser ? "You" : (isSystem ? "System" : "Claude")): \(text)")
            .accessibilityHint(historical ? "Earlier message from history" : (queued ? "Queued, not yet sent" : ""))
            if !isUser { Spacer(minLength: 48) }
        }
    }

    // messageMenuItems is the shared action set for a message, used by BOTH the
    // right-click context menu and the hover-revealed ellipsis button (so the
    // menu is discoverable without a right-click). Actions are gated by role,
    // identical to the prior inline context menu.
    @ViewBuilder
    private func messageMenuItems(role: String, text: String,
                                  message: PolarisChat.ChatMessage?) -> some View {
        let isUser = role == "user"
        let isSystem = role == "system"
        Button("Copy") { copyMessage(text) }
        if !isSystem {
            Button("Reply") { replyTo(text) }
        }
        if isUser {
            // True edit + rewind: load the text to edit, mark this message as the
            // rewind point; the next send branches the session to before here and
            // re-sends the edit.
            if let m = message, let n = userIndex(of: m), !chat.busy {
                Button("Edit & rewind to here") {
                    draft = text
                    rewindBeforeIndex = n
                    model.flash("Editing message \(n); send to rewind the conversation to here")
                }
            }
            Button("Copy to composer") { draft = text }
            Button("Resend") { chat.send(text) }
        } else if !isSystem {
            Button("Retry") {
                if let last = lastUserText() { chat.send(last) }
            }
            // Regenerate: rewind to before the last user turn and resend it, so
            // this answer is replaced (in a branched session) rather than a fresh
            // turn appended. Reuses the edit/rewind engine.
            if !chat.busy, let ex = lastUserExchange() {
                Button("Regenerate") {
                    editAndRewind(text: ex.text, beforeUserIndex: ex.index)
                }
            }
        }
    }

    // copyMessage puts a message's full text on the clipboard (the one-click
    // "grab the agent's output" path) and confirms it.
    private func copyMessage(_ text: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        model.flash("Copied to clipboard")
    }

    // replyTo quotes a message (capped) into the composer as a markdown
    // blockquote so you can respond to a specific earlier message; your reply
    // goes below the quote, and sent inline the quote gives claude the context.
    private func replyTo(_ text: String) {
        let snippet = text.count > 400 ? String(text.prefix(400)) + "…" : text
        let quoted = snippet
            .split(separator: "\n", omittingEmptySubsequences: false)
            .map { "> \($0)" }
            .joined(separator: "\n")
        draft = draft.isEmpty ? quoted + "\n\n" : quoted + "\n\n" + draft
        model.flash("Quoted; type your reply below the quote")
    }

    // actionBarButton is one visible icon action in the message action bar.
    private func actionBarButton(_ label: String, _ icon: String,
                                 _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: icon).font(.caption)
        }
        .buttonStyle(.plain)
        .foregroundStyle(.secondary)
        .help(label)
    }

    // messageFooter is the row under a bubble: an ALWAYS-VISIBLE action bar
    // (Claude-chat style -- Copy / Reply / a primary action as distinct icon
    // buttons, plus an overflow menu) and the timestamp. Deliberately NOT
    // hover-gated: a shared hovered-message @State forced every row in the
    // message ForEach to re-evaluate on each hover, and an implicit
    // .animation(value:) on that, inside a recycling LazyVStack, self-
    // perpetuated into a 100%-CPU render storm when scrolling chat history with
    // several chats live. A fixed low opacity keeps the bar quiet-but-visible
    // with ZERO per-hover invalidation.
    @ViewBuilder
    private func messageFooter(role: String, text: String,
                               message: PolarisChat.ChatMessage?,
                               timestamp: Date?, queued: Bool) -> some View {
        let isSystem = role == "system"
        let isUser = role == "user"
        HStack(spacing: 6) {
            if !isSystem {
                HStack(spacing: Space.sm) {
                    actionBarButton("Copy", "doc.on.doc") { copyMessage(text) }
                    actionBarButton("Reply", "arrowshape.turn.up.left") { replyTo(text) }
                    if isUser {
                        if let m = message, let n = userIndex(of: m), !chat.busy {
                            actionBarButton("Edit & rewind to here", "pencil") {
                                draft = text
                                rewindBeforeIndex = n
                                model.flash("Editing message \(n); send to rewind the conversation to here")
                            }
                        }
                    } else {
                        actionBarButton("Retry", "arrow.clockwise") {
                            if let last = lastUserText() { chat.send(last) }
                        }
                    }
                    Menu {
                        messageMenuItems(role: role, text: text, message: message)
                    } label: {
                        Image(systemName: "ellipsis").font(.caption).foregroundStyle(.secondary)
                    }
                    .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
                    .help("More actions")
                }
                .opacity(0.5)
            }
            if queued {
                Label("queued", systemImage: "clock")
                    .font(.caption2).foregroundStyle(.secondary)
            } else if let timestamp, !isSystem {
                Text(chatTimestamp(timestamp))
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
        .padding(.horizontal, Space.xs)
    }

    /// Lightweight streaming bubble: plain Text (no markdown parse) while
    /// tokens are arriving at 120Hz. The full MarkdownText render happens
    /// once when the message is committed to chat.messages. This avoids
    /// re-parsing an ever-growing AttributedString on every frame.
    private func streamingBubble(text: String) -> some View {
        let chatFont = Font.system(size: ChatAppearancePrefs.size(fontSizeName),
                                   design: ChatAppearancePrefs.design(fontDesignName))
        return HStack {
            Text(text)
                .font(chatFont)
                .textSelection(.enabled)
                .padding(.horizontal, Space.md)
                .padding(.vertical, Space.sm)
                .background(Color.gray.opacity(0.22),
                            in: RoundedRectangle(cornerRadius: 16))
            Spacer(minLength: 48)
        }
    }
}

