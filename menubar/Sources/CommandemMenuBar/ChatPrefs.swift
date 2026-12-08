import Combine
import SwiftUI

// Chat preference stores + shared pickers, extracted verbatim from
// CommandemChatPane.swift (the per-pane split): ChatModePrefs / ModeMenu /
// ChatAppearancePrefs / ChatDraftPrefs / ChatPickPrefs / ChatModelPrefs /
// ChatEffortPrefs / SessionPick / ChatTabPrefs / ProjectViewState and the
// rate-window formatting helpers. Pure code motion; no behavior change.

// Short-time formatter for the rate-limit banner. Hoisted to file-level
// to avoid allocating a new DateFormatter every view body evaluation.
private let chatShortTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.timeStyle = .short; f.dateStyle = .none
    return f
}()

// Day + time for the reset ABSOLUTE stamp ("Sun 8:00 AM") so "which day"
// is never ambiguous on a multi-day weekly window.
private let chatResetDateTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.setLocalizedDateFormatFromTemplate("EEE h:mm a")
    return f
}()

/// Build preference keys from the resolved home namespace. A numbered tab may
/// also have a legacy key that lost the separator before "tab:".
struct NumberedChatPreferenceKey {
    let canonical: String
    private let legacyCandidate: (key: String, owner: String, project: String)?
    private let family: String

    private var legacy: String? {
        guard let candidate = legacyCandidate else { return nil }
        // A literal project named e.g. "Worktab:3" owns this key itself.
        // Wait for the tab's project to appear in the known project inventory.
        let names = TranscriptDoc.knownProjectNames
        guard names.contains(candidate.project), !names.contains(candidate.owner) else { return nil }
        return candidate.key
    }

    init(_ prefix: String, owner: String, suffix: String = "") {
        canonical = prefix + owner + suffix
        family = prefix
        if let tab = ChatRegistry.splitChatTabKey(owner),
           ChatRegistry.chatTabKey(paneKey: tab.pane, tab: tab.tab) == owner {
            let alias = tab.pane + "tab:" + String(tab.tab)
            legacyCandidate = (prefix + alias + suffix, alias,
                               tab.pane.components(separatedBy: "\u{1}")[0])
        } else {
            legacyCandidate = nil
        }
    }

    func read(_ defaults: UserDefaults, replaceDefault: Bool = false,
              valid: (String) -> Bool = { !$0.isEmpty }) -> String? {
        let current = defaults.string(forKey: canonical)
        guard defaults.object(forKey: canonical) == nil || (replaceDefault && current == "default"),
              let legacy, let old = defaults.string(forKey: legacy), valid(old) else { return current }
        defaults.set(old, forKey: canonical)
        defaults.removeObject(forKey: legacy)
        NSLog("Migrated numbered chat preference in %@", family)
        return old
    }

    func set(_ value: String, in defaults: UserDefaults) {
        defaults.set(value, forKey: canonical)
        if let legacy { defaults.removeObject(forKey: legacy) }
    }

    func clear(in defaults: UserDefaults) {
        defaults.removeObject(forKey: canonical)
        if let legacy { defaults.removeObject(forKey: legacy) }
    }
}

enum ChatModePrefs {
    // The CURATED set the UI offers, in escalating-autonomy order. claude has
    // six --permission-mode values, but two overlap confusingly: "dontAsk" is
    // effectively "bypassPermissions" once commandem's non-overridable
    // RiskyToolDenylist floor applies either way, so we don't surface it here (a
    // stored "dontAsk" gracefully falls back to "default"). The CLI's
    // `--mode` still accepts every valid claude mode for power users.
    static let all = ["plan", "default", "acceptEdits", "auto", "bypassPermissions"]
    /// Modes removed from the picker (legacy_only in contract/agent_modes.json).
    /// A tab still stored in one shows "Legacy"; the stored value is kept.
    static let legacyModes: Set<String> = ["dontAsk"]
    static let legacyLabel = "Legacy"
    static let defaultKey = "commandem.defaultChatMode"
    private static func legacyKey(_ p: String) -> String { "commandem.chatMode.\(p)" }
    private static func key(_ p: String, _ agent: String) -> NumberedChatPreferenceKey {
        .init("commandem.chatMode.", owner: p, suffix: "." + agent)
    }

    static func modes(for agent: String) -> [String] {
        switch agent {
        case "antigravity": return ["default", "acceptEdits", "plan", "bypassPermissions"]
        case "gemini", "local": return ["plan", "default", "acceptEdits", "bypassPermissions"]
        case "grok", "muse": return ["default", "bypassPermissions"]
        default: return all
        }
    }
    static func effective(_ mode: String, agent: String) -> String {
        // Grok Build and Muse: ask-everything, or Full on purpose. Any other
        // stored mode asks (launchArguments also needs the full tier for Full).
        if agent == "grok" || agent == "muse" { return mode == "bypassPermissions" ? mode : "default" }
        if agent == "antigravity" || agent == "gemini" || agent == "local" {
            return modes(for: agent).contains(mode) ? mode : "default"
        }
        return mode
    }
    /// Modes the picker lists but contract/agent_modes.json does not mark
    /// available, keyed by agent, with the contract's reason code. Asserted
    /// against the contract by ChatModeContractAvailabilityTests.
    static let contractUnavailable: [String: [String: String]] = [
        "claude": ["auto": "verification_pending"],
        "codex": ["auto": "verification_pending", "acceptEdits": "edits_still_require_approval"],
        "goose": ["auto": "no_native_judge", "plan": "read_only_not_enforced",
                  "acceptEdits": "edits_option_unsupported"],
        "gemini": ["plan": "read_only_not_enforced"],
    ]

    static func unavailableReason(for mode: String, agent: String) -> String? {
        guard let code = contractUnavailable[agent]?[mode] else { return nil }
        if agent == "gemini", mode == "plan" {
            return "Plan is unavailable for Gemini because its CLI did not reliably prevent writes and commands. Choose an agent that supports Plan."
        }
        let name = agent.prefix(1).uppercased() + agent.dropFirst()
        // "Auto (Claude decides)" reads as "Auto" inside a sentence.
        let label = providerLabel(mode, agent: agent).components(separatedBy: " (")[0]
        switch code {
        case "verification_pending":
            return "\(label) is not offered for \(name) yet: its behavior is still being verified."
        case "edits_still_require_approval":
            return "\(label) is not offered for \(name): its CLI still asks to approve edits in that mode."
        case "no_native_judge":
            return "\(label) is not offered for \(name): it has no built-in judge to decide approvals."
        case "read_only_not_enforced":
            return "\(label) is not offered for \(name): its CLI does not reliably prevent writes and commands."
        default:
            return "\(label) is not offered for \(name): its CLI has no option for this mode."
        }
    }

    static func providerLabel(_ mode: String, agent: String) -> String {
        if legacyModes.contains(mode) { return legacyLabel }
        let effectiveMode = effective(mode, agent: agent)
        if agent == "gemini" {
            switch effectiveMode {
            case "default": return "Default"
            case "acceptEdits": return "Auto Edit"
            case "bypassPermissions": return ChatModeDisplayLabel.geminiYOLO.rawValue
            default: break
            }
        }
        switch effectiveMode {
        case "acceptEdits": return "Accept edits"
        case "plan": return "Plan"
        case "auto":
            return agent == "claude" ? ChatModeDisplayLabel.claudeAuto.rawValue : "Auto"
        case "bypassPermissions":
            // Antigravity Full is a Preview whatever the tier: sandboxed,
            // behind the Commandem gate, floor enforced.
            if agent == "antigravity" { return ChatModeDisplayLabel.antigravityFullAutoPreview.rawValue }
            let tier = ChatAutonomyPrefs.isTierAgent(agent)
                ? ChatAutonomyPrefs.effective(agent: agent, defaults: TestPrefsOverride.defaults) : nil
            return tier == "guarded" ? ChatModeDisplayLabel.guardedAuto.rawValue : ChatModeDisplayLabel.fullAuto.rawValue
        default: return agent == "antigravity" ? "Default" : "Ask"
        }
    }
    static func badgeLabel(_ mode: String, agent: String) -> String {
        if legacyModes.contains(mode) { return legacyLabel }
        switch effective(mode, agent: agent) {
        case "plan": return "Plan"
        case "acceptEdits": return "Edits"
        case "auto", "bypassPermissions": return providerLabel(mode, agent: agent)
        default: return "Ask"
        }
    }
    static func providerDescription(_ mode: String, agent: String) -> String {
        if agent == "local" {
            switch effective(mode, agent: agent) {
            case "plan": return "chat only; no tool schemas are sent"
            case "default": return "project reads are confined; edits and commands ask"
            case "acceptEdits": return "confined edits apply; shell commands ask"
            case "bypassPermissions": return "confined edits auto-apply; shell follows the autonomy tier"
            default: return ""
            }
        }
        if agent == "gemini" {
            switch effective(mode, agent: agent) {
            case "plan": return unavailableReason(for: mode, agent: agent) ?? ""
            case "default": return "Gemini decides which edits and commands to ask about"
            case "acceptEdits": return "Gemini can apply edits and run trusted commands without asking"
            case "bypassPermissions": return "Gemini can act without checking your Ask and Deny rules"
            default: return ""
            }
        }
        guard agent == "antigravity" else { return description(mode, agent: agent) }
        // Default/acceptEdits/bypassPermissions all route through Commandem's
        // installed PreToolUse hook when approvals are armed for this chat
        // (internal/agents/antigravityapproval.go) -- only Plan stays a
        // native-only instruction with no hook involved.
        switch mode {
        case "plan": return "planning instruction; native tool permissions still apply"
        case "acceptEdits": return "edits auto-apply; shell commands show a Commandem approval card"
        case "bypassPermissions": return "Preview: OS sandbox on, Commandem approval gate on, guardrail floor enforced"
        default: return "Commandem approval card for each shell or file-write call; shared project grants apply"
        }
    }

    // Short display label for the compact composer trigger (the value stays the
    // raw claude --permission-mode string).
    static func label(_ m: String) -> String {
        switch m {
        case "plan": return "Plan"
        case "default": return "Ask each"
        case "acceptEdits": return "Auto-edit"
        case "auto", "bypassPermissions": return providerLabel(m, agent: "claude")
        case _ where legacyModes.contains(m): return legacyLabel
        default: return m
        }
    }

    // One-line description shown after the name in the mode menu, so the six-way
    // choice reads clearly instead of as opaque jargon.
    static func description(_ m: String, agent: String = ChatAgentPrefs.globalAgent) -> String {
        switch m {
        case "plan": return "read-only; plans, never edits or runs"
        case "default": return "prompts before every tool"
        case "acceptEdits": return "applies edits; asks before running"
        case "auto": return "\(ChatAgentPrefs.label(agent)) approves safe actions itself"
        case "bypassPermissions": return "reversible auto-approves; outward actions prompt"
        case "dontAsk": return "auto-approve; honors deny rules + hooks"
        default: return ""
        }
    }

    // Shipped default is bypassPermissions ("Guarded auto"): paired with the
    // "guarded" autonomy tier default (commandem.chatAutonomy), this is the
    // "Guarded auto" posture -- reversible/local work auto-approves while
    // OUTWARD/irreversible actions (git push / gh) and the hard floor still
    // gate (owner decision 2026-08-22: "default posture should be more
    // permissive"). An explicit stored mode is always honored; only the unset
    // fallback moved. NB the pairing matters: bypass with a "standard" tier
    // would run without the scoped gate, so the autonomy default moved too.
    static var defaultMode: String {
        let m = TestPrefsOverride.defaults.string(forKey: defaultKey) ?? "bypassPermissions"
        return all.contains(m) ? m : "bypassPermissions"
    }
    static func globalMode(for agent: String) -> String {
        let storageKey = agent == "claude" ? defaultKey : defaultKey + "." + agent
        if let mode = TestPrefsOverride.defaults.string(forKey: storageKey),
           modes(for: agent).contains(mode) { return mode }
        if agent == "antigravity" { return "bypassPermissions" }
        return effective(defaultMode, agent: agent)
    }
    static func setGlobalMode(_ mode: String, for agent: String) {
        TestPrefsOverride.defaults.set(mode, forKey: agent == "claude" ? defaultKey : defaultKey + "." + agent)
    }
    static func explicitMode(for project: String, agent: String) -> String? {
        key(project, agent).read(TestPrefsOverride.defaults, replaceDefault: true) { modes(for: agent).contains($0) }
    }
    static func clearMode(for project: String, agent: String) {
        key(project, agent).clear(in: TestPrefsOverride.defaults)
        if agent == "claude" { TestPrefsOverride.defaults.removeObject(forKey: legacyKey(project)) }
    }
    static func mode(for project: String, agent: String, preferenceKey: String? = nil) -> String {
        if let preferenceKey, !preferenceKey.isEmpty, preferenceKey != project,
           let m = explicitMode(for: preferenceKey, agent: agent),
           modes(for: agent).contains(m) { return m }
        if let m = explicitMode(for: project, agent: agent),
           modes(for: agent).contains(m) { return m }
        // Preserve the original Claude preference. Never inherit a generic
        // Guarded-auto value into Antigravity: there it means vendor-wide
        // --dangerously-skip-permissions rather than Commandem's scoped gate.
        if agent == "claude",
           let m = TestPrefsOverride.defaults.string(forKey: legacyKey(project)),
           all.contains(m) { return m }
        return globalMode(for: agent)
    }
    /// Gives a pane its OWN stored mode, so a later `setMode` from that pane stays
    /// on its key instead of falling through to the project's. A restored saved
    /// view calls this: it states a mode for that pane, not for the project.
    static func setExplicitMode(_ m: String, preferenceKey: String, agent: String) {
        key(preferenceKey, agent).set(m, in: TestPrefsOverride.defaults)
    }
    static func setMode(_ m: String, for project: String, agent: String, preferenceKey: String? = nil) {
        if let preferenceKey, !preferenceKey.isEmpty, preferenceKey != project,
           explicitMode(for: preferenceKey, agent: agent) != nil {
            key(preferenceKey, agent).set(m, in: TestPrefsOverride.defaults)
            return
        }
        key(project, agent).set(m, in: TestPrefsOverride.defaults)
    }
}

// ModeMenu is the shared permission-mode picker: a compact trigger showing the
// current mode's short label, and a dropdown whose items pair each name with a
// one-line description so the six-way choice is self-explanatory rather than
// opaque. Used by the chat composer, the Actions pane, and Settings.
struct ModeMenu: View {
    @Binding var mode: String
    var agent: String = "claude"
    var onOpenSettings: (() -> Void)? = nil
    var body: some View {
        // DEFERRED, not a SwiftUI Menu (2026-08-12 field wedge, build 1114):
        // this control lives inside the streaming composer, and a Menu whose
        // label is Text is an AppKitPopUpAdaptor that re-materializes its six
        // items -- each with an uncached per-item accessibility-text resolve
        // -- on every update of the hot subtree. The 16:46Z hang sample put
        // 183 main-thread samples in exactly that updateNSView chain. While
        // closed this is ONE NSButton; items build at click time (the
        // DeferredMenu doctrine: menus in hot subtrees defer).
        DeferredMenu(title: ChatModePrefs.providerLabel(mode, agent: agent),
                     symbolName: "wrench.and.screwdriver",
                     accessibilityLabel: "Tool-permission mode: \(ChatModePrefs.providerLabel(mode, agent: agent))",
                     tint: ComposerChip.foreground,
                     contextItems: onOpenSettings.map { openSettings in
                         { [.init(title: "Security Settings…", action: openSettings)] }
                     }) {
            ChatModePrefs.modes(for: agent).map { m in
                if let reason = ChatModePrefs.unavailableReason(for: m, agent: agent) {
                    return DeferredMenu.Item(title: reason, disabled: true)
                }
                return DeferredMenu.Item(
                    title: "\(ChatModePrefs.providerLabel(m, agent: agent)) (\(ChatModePrefs.providerDescription(m, agent: agent)))",
                    checked: m == ChatModePrefs.effective(mode, agent: agent)) { mode = m }
            }
        }
        .fixedSize()
        .composerChip()
        .help("Tools: \(ChatModePrefs.providerLabel(mode, agent: agent)). Execution mode for \(ChatAgentPrefs.label(agent))")
    }
}

// AgentIdentityPrefs holds the user-facing NAME of the fleet orchestration
// agent (default "Admiral" -- the fleet orchestrator, renamed from Commander by
// owner decision 2026-12-03: the name that speaks in the UI IS the orchestrator
// subagent (.claude/agents/admiral.md), not a display label over a separate
// agent; it ties to the command-robot mascot). Only the value used when nothing
// is saved changed: a saved name, including "Commander", is read as saved. This is PRODUCT
// SURFACE, not
// context tokens: the name is substituted into the copy commandem itself owns
// (the chat empty state, fleet notifications), while ENGINE attribution ("via
// claude opus", "via codex") stays honest and is never renamed, and NOTHING is
// injected into a model invocation.
//
// `name` is a DIRECT UserDefaults read (one dictionary lookup, not an
// @AppStorage subscription), so it is safe to call from a render leaf -- reading
// it does not subscribe the caller to the global defaults-write notification
// that the render-perf doctrine warns about. It is seeded from settings.toml
// `agent_name` at launch by PrefsSync so the CLI and the app agree.
enum AgentIdentityPrefs {
    static let key = "commandem.agentName"
    static let defaultName = "Admiral"

    static var name: String {
        let n = (TestPrefsOverride.defaults.string(forKey: key) ?? "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return n.isEmpty ? defaultName : n
    }

    /// Persist a chosen name. Empty or the default removes the key so the file
    /// stays minimal (the built-in default then applies).
    static func setName(_ n: String) {
        let t = n.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.isEmpty || t == defaultName {
            TestPrefsOverride.defaults.removeObject(forKey: key)
        } else {
            TestPrefsOverride.defaults.set(t, forKey: key)
        }
    }
}

// ChatAppearancePrefs: GLOBAL chat look (not per-project). The
// default is deliberately simple - solid iMessage-style blue sent
// bubbles - with optional advanced color/font/size knobs surfaced in
// Settings for users who want them.
enum ChatAppearancePrefs {
    static let bubbleColors = ["Blue", "Green", "Indigo", "Purple",
                               "Pink", "Teal", "Orange", "Gray", "Accent", "None"]
    static let fontDesigns = ["System", "Rounded", "Monospaced", "Serif"]
    // Zoom percentages (100% = the base body size). The zoom control + Settings
    // show these as "100%". Legacy "Small"/"Medium"/"Large" and the brief
    // point-size scheme still resolve via percent()/size() below.
    static let fontSizes = ["80", "90", "100", "110", "120", "130", "140", "150"]
    static let basePointSize: CGFloat = 14 // 100% == ~.body

    static let colorKey = "commandem.chatBubbleColor"
    static let designKey = "commandem.chatFontDesign"
    static let sizeKey = "commandem.chatFontSize"
    static let speedKey = "commandem.chatAnimationSpeed"
    static let longUserStyleKey = "commandem.longUserBubbleStyle"
    static var flat: Bool {
        TestPrefsOverride.defaults.string(forKey: colorKey) == "None"
    }
    /// Show the sender name on each turn. Off collapses the header to the
    /// timestamp (or removes it entirely when timestamps are off too).
    static let senderKey = "commandem.chatShowSender"
    /// Show the per-turn timestamp.
    static let stampKey = "commandem.chatShowTimestamp"

    /// Show claude's live reasoning block (the dimmed tail while it thinks).
    ///
    /// Default ON: the thinking state is the difference between a silent turn
    /// and a dead-looking window, so it stays visible unless you opt out.
    /// Ported from the perf branch rather than cherry-picked -- that commit
    /// also carried a timestamp toggle this tree already has, so taking it
    /// whole would have meant resolving five conflicts for half its value.
    static let showThinkingKey = "commandem.chatShowThinking"
    /// Injectable so a test can read this GLOBAL (not per-project) pref
    /// against an isolated suite instead of the real `.standard` domain --
    /// every `swift test` process on the machine shares ONE on-disk
    /// UserDefaults.standard domain (`com.apple.dt.xctest.tool`, keyed by
    /// the xctest runner's own bundle id, not this package's), so two
    /// concurrent test runs (two agent workbenches, or this suite plus
    /// another project's) race on the exact same key. Mirrors
    /// `ChatStylePreset.Values.read(from:)`'s existing injectable-defaults
    /// pattern for the same reason.
    static func showThinking(in defaults: UserDefaults = TestPrefsOverride.defaults) -> Bool {
        defaults.object(forKey: showThinkingKey) as? Bool ?? true
    }
    static var showThinking: Bool { showThinking(in: TestPrefsOverride.defaults) }

    /// Host the composer's bottom bar (the AppKit-popup-heavy cluster row)
    /// in its own IsolatedHost, cutting it out of the outer layout pass a
    /// stream tick drives. Probe-convicted (phase 18, quiet machine): a
    /// published tick cost 3.0x with the real chrome in-graph, and the
    /// boundary recovered 81% of that tax. Default ON; the pref is the
    /// escape hatch if the boundary ever misbehaves in the field.
    static let isolateComposerBarKey = "commandem.isolateComposerBar"
    static var isolateComposerBar: Bool {
        TestPrefsOverride.defaults.object(forKey: isolateComposerBarKey) as? Bool ?? true
    }

    /// Fold runs of consecutive tool/thinking rows into one "N steps" line.
    /// COLLAPSED is the default (the owner's call, same message that asked
    /// for the pref); off keeps every step as its own row.
    static let foldStepsKey = "commandem.chatFoldSteps"
    static var foldSteps: Bool {
        TestPrefsOverride.defaults.object(forKey: foldStepsKey) as? Bool ?? true
    }

    static var showSender: Bool {
        (TestPrefsOverride.defaults.object(forKey: senderKey) as? NSNumber)?.boolValue ?? true
    }
    static var showTimestamp: Bool {
        (TestPrefsOverride.defaults.object(forKey: stampKey) as? NSNumber)?.boolValue ?? true
    }

    /// Bubble corner radius, ONE number for both renderers (the settled
    /// document drew 12 beside the live tail's 16, and the seam read as
    /// boxy -- the "rectangular chat boxes" report). Slider in Settings.
    static let bubbleRadiusKey = "commandem.chatBubbleRadius"
    static var bubbleRadius: CGFloat {
        guard let v = TestPrefsOverride.defaults.object(forKey: bubbleRadiusKey) as? NSNumber,
              v.doubleValue.isFinite else { return 14 }
        return CGFloat(min(max(v.doubleValue, 0), 24))
    }

    /// The old always-visible action line under each message. OFF by default
    /// since the hover bar landed (the owner's ask verbatim: "a menu that
    /// appears on mouseover instead of the row of text below each message").
    static let inlineActionsKey = "commandem.chatInlineActions"
    static var inlineActions: Bool {
        TestPrefsOverride.defaults.object(forKey: inlineActionsKey) as? Bool ?? false
    }

    /// The thinking/replying indicator's glyph. Empty = the system spinner;
    /// anything else renders as text (an emoji, a symbol, a word).
    static let thinkingIconKey = "commandem.chatThinkingIcon"
    static let thinkingIcons = ["", "\u{2726}", "\u{1F9E0}", "\u{1F914}", "\u{26A1}", "\u{25D0}"]
    static var thinkingIcon: String {
        TestPrefsOverride.defaults.string(forKey: thinkingIconKey) ?? ""
    }

    /// Where the hover action bar sits, as an offset in points from the chat
    /// pane's TOP-RIGHT corner (owner's chosen default, 2026-08-21). Persisted
    /// because a floating control you positioned once should stay where you
    /// put it -- dragging it is the customization.
    static let hoverBarDXKey = "commandem.chatHoverBarDX"
    static let hoverBarDYKey = "commandem.chatHoverBarDY"
    /// The offset is a small FINE-TUNE around the per-message anchor. It was
    /// originally corner-relative (pre 2026-08-29), so a legacy value can be
    /// enormous -- one stored DY of 1979 pinned the bar to the pane corner on
    /// every hover (the clamp ate the anchor; owner report 2026-09-13). Any
    /// component beyond the band is a corner-era value with no meaning under
    /// anchor semantics: self-heal to zero rather than clamp, because a
    /// clamped 1979 is still an arbitrary 60pt shove nobody asked for.
    static let hoverBarFineTuneBand: CGFloat = 60
    /// Injectable for the same cross-process reason as
    /// `showThinking(in:)`: a GLOBAL (non-per-project) key on plain
    /// `UserDefaults.standard` collides with every other `swift test`
    /// process on the machine via the shared `com.apple.dt.xctest.tool`
    /// domain.
    static func hoverBarOffset(in defaults: UserDefaults = TestPrefsOverride.defaults) -> CGPoint {
        let p = CGPoint(x: defaults.double(forKey: hoverBarDXKey), y: defaults.double(forKey: hoverBarDYKey))
        if abs(p.x) > hoverBarFineTuneBand || abs(p.y) > hoverBarFineTuneBand {
            setHoverBarOffset(.zero, in: defaults)
            return .zero
        }
        return p
    }
    static var hoverBarOffset: CGPoint { hoverBarOffset(in: TestPrefsOverride.defaults) }
    static func setHoverBarOffset(_ p: CGPoint, in defaults: UserDefaults = TestPrefsOverride.defaults) {
        let clamp: (CGFloat) -> Double = {
            Double(min(max($0, -hoverBarFineTuneBand), hoverBarFineTuneBand))
        }
        defaults.set(clamp(p.x), forKey: hoverBarDXKey)
        defaults.set(clamp(p.y), forKey: hoverBarDYKey)
    }

    static let animationSpeeds = ["Instant", "Fast", "Normal", "Slow"]

    static func renderNanos(_ name: String) -> UInt64 {
        switch name {
        // This is the debounce for publishing the streaming buffer -- i.e. how
        // often the WHOLE ChatPaneView + transcript re-evaluate during a live
        // turn. The old values were tuned to display-refresh rates (120Hz
        // "Normal", 500Hz "Instant"), which measurably drove a render storm:
        // RenderWatch caught ChatPaneView/ChatTranscript re-rendering ~52x/s
        // during streaming, pegging the main thread and making the whole app
        // (project switches included) lag. Streaming text reads as perfectly
        // smooth at 15-30Hz -- a human cannot distinguish 33ms from 8ms token
        // latency -- so we cap the publish rate there. Larger nanos = fewer
        // whole-pane re-evals = less CPU; each step just batches a few more
        // tokens per publish. 30Hz is the perceptual+perf ceiling; nothing
        // faster buys smoothness, it only burns renders.
        case "Instant": return 40_000_000  // 25Hz (was ~500Hz)
        case "Fast":    return 55_000_000  // ~18Hz (was ~250Hz)
        case "Slow":    return 150_000_000 // ~7Hz
        default:        return 80_000_000  // ~12Hz ("Normal", was ~120Hz)
        }
    }

    static func color(_ name: String) -> Color {
        switch name {
        case "None": return .clear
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
        let name = TestPrefsOverride.defaults.string(forKey: sizeKey) ?? "100"
        return .system(size: base * CGFloat(percent(name)) / 100,
                       weight: weight, design: design)
    }

    // chromeScale is the bare zoom factor, for sizes that aren't fonts here
    // (MarkdownText's heading ramp).
    static var chromeScale: CGFloat {
        let name = TestPrefsOverride.defaults.string(forKey: sizeKey) ?? "100"
        return CGFloat(percent(name)) / 100
    }
}

// ChatDraftPrefs persists the unsent composer text per chat namespace. The
// primary pane uses the project; the secondary pane uses its registry key.
// SwiftUI recreates ChatPaneView on every tab switch and recreates
// ProjectDetailView on every project switch (.id(p.name)), so a
// typed-but-unsent message held in transient @State was silently
// destroyed with no transcript to recover it from. Persisting it
// (UserDefaults, like the other per-project chat prefs) keeps it
// across tab/project switches and app relaunch.
enum ChatDraftPrefs {
    static func appendingDraft(_ queued: String, to existing: String) -> String {
        let trimmed = existing.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? queued : trimmed + "\n" + queued
    }


    private static func key(_ p: String) -> String { "commandem.chatDraft.\(p)" }
    static func draft(for project: String) -> String {
        TestPrefsOverride.defaults.string(forKey: key(project)) ?? ""
    }
    static func setDraft(_ s: String, for project: String) {
        let k = key(project)
        if s.isEmpty { TestPrefsOverride.defaults.removeObject(forKey: k) }
        else { TestPrefsOverride.defaults.set(s, forKey: k) }
    }
}

// ChatLifecyclePrefs: the three graceful pause/resume preferences filed as
// commandem.toml mission m-1066c30f (owner, 2026-09-25, after a night of
// rebuild/relaunch churn: "can we get agents to pause their work then resume
// when the client comes back" / "we can make that a preference"). Flat
// UserDefaults strings/bool, the same shape as ChatAutoContinuePrefs -- read
// at quit time (CommandemChat.pauseForQuit) and at a chat's `ready` boundary
// (applyRestoredUnsentIfAny), never in a hot render path.
enum ChatLifecyclePrefs {
    // How long to let a BUSY turn finish before the app tears its proxy down
    // on quit/relaunch. Default: a bounded ~8s wait, then stop like today
    // (owner decision -- not the design agent's unbounded-drain default).
    enum PauseOnQuit: String, CaseIterable {
        case bounded  // wait up to boundedWaitSeconds, then stop (DEFAULT)
        case drain    // wait until the turn finishes, unbounded
        case never    // stop immediately (pre-mission behavior)
    }
    static let pauseOnQuitKey = "commandem.chatPauseOnQuit"
    static let boundedWaitSeconds: TimeInterval = 8
    static var pauseOnQuit: PauseOnQuit {
        PauseOnQuit(rawValue: TestPrefsOverride.defaults.string(forKey: pauseOnQuitKey) ?? "") ?? .bounded
    }

    // What happens to text that was UNSENT (a queued resend mid-flight) or
    // HELD (a quota hold's frozen sends) once its chat's session is live
    // again after a relaunch. Owner OVERRODE the design agent's chip
    // recommendation (the design agent's stated reasoning: resending
    // unconfirmed turns risks spending quota on stale intent) -- the owner
    // wants held/unsent messages to fire automatically by default; the chip
    // stays available as the other setting for anyone who wants the confirm
    // step.
    enum ResumeUnsent: String, CaseIterable {
        case autoResend  // fire automatically once the session is live (DEFAULT)
        case chip        // surface a tappable "resume?" affordance instead
    }
    static let resumeUnsentKey = "commandem.chatResumeUnsent"
    static var resumeUnsent: ResumeUnsent {
        ResumeUnsent(rawValue: TestPrefsOverride.defaults.string(forKey: resumeUnsentKey) ?? "") ?? .autoResend
    }

    // A per-model limit ("You've reached your Fable limit") leaves the rest of
    // the account usable. ON (default): the chat resends the same turn once on
    // the next model down the same provider and says so in the transcript.
    // OFF: the chat shows a banner and the owner picks the model. Written only
    // when the owner flips the setting, never per message.
    static let modelLimitFallbackKey = "commandem.chatModelLimitFallback"
    static var modelLimitFallback: Bool {
        TestPrefsOverride.defaults.object(forKey: modelLimitFallbackKey) as? Bool ?? true
    }

    // An account-wide usage limit with another account of the same provider
    // available: ON (default) switches the tab to that account and resends the
    // interrupted message once. OFF: the notice offers the switch instead.
    // Written only when the owner flips the setting, never per message.
    static let autoSwitchAccountOnLimitKey = "commandem.chatAutoSwitchAccountOnLimit"
    static var autoSwitchAccountOnLimit: Bool {
        TestPrefsOverride.defaults.object(forKey: autoSwitchAccountOnLimitKey) as? Bool ?? true
    }

    // SLICE 1 of the mission: stored + readable only. App-started
    // non-detached unattended runs do NOT yet auto-detach on this
    // preference -- wiring that up is the next slice (see the mission
    // note's "Later" line). Default on, matching the owner's stated
    // preference for once it IS wired.
    static let detachUnattendedKey = "commandem.detachUnattendedOnQuit"
    static var detachUnattended: Bool {
        TestPrefsOverride.defaults.object(forKey: detachUnattendedKey) as? Bool ?? true
    }

    // What a NEW quota hold does by default: wait for the reset and send the
    // held messages automatically ("Wait, then send"), or keep them queued
    // for an explicit Send ("Queue for me"). Owner decision 2026-09-27
    // ("turn the queuing across multiple 5-hour windows on by default"):
    // default WAIT. The hold banner's menu still flips it per episode, and
    // that choice is persisted here so it sticks for the next hold too.
    static let sendAtResetKey = "commandem.chatSendAtReset"
    static var sendAtReset: Bool {
        TestPrefsOverride.defaults.object(forKey: sendAtResetKey) as? Bool ?? true
    }
}

// ChatUnsentPrefs persists a chat's UNSENT text (CommandemChat.pendingResend,
// a queued resend the model-switch/flag-retry flow was about to fire) and
// HELD text (heldSends, a quota hold's frozen queue) across a quit -- both
// were in-memory only, so a quit mid-turn or mid-hold silently dropped them
// (mission m-1066c30f). Keyed per pane+agent the same way ChatRegistry scopes
// a live chat instance (chatStorageKey), so a restore lands back in exactly
// the lane it left from and never crosses into a different project/agent's
// composer. State, not a preference -- kept (not reset) via
// SettingsWindowView.resetKeepPrefixes' "commandem.chatUnsent." entry.
enum ChatUnsentPrefs {
    struct Item: Codable, Equatable {
        let text: String
        let images: [String]
        let wire: String?
        let roadmapRef: String?
        let automaticReason: ChatAutomaticReason?

        init(text: String, images: [String], wire: String?, roadmapRef: String?,
             automaticReason: ChatAutomaticReason? = nil) {
            self.text = text; self.images = images; self.wire = wire
            self.roadmapRef = roadmapRef; self.automaticReason = automaticReason
        }
        private enum CodingKeys: String, CodingKey { case text, images, wire, roadmapRef, automaticReason }
        init(from decoder: Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            text = try values.decode(String.self, forKey: .text)
            images = try values.decode([String].self, forKey: .images)
            wire = try values.decodeIfPresent(String.self, forKey: .wire)
            roadmapRef = try values.decodeIfPresent(String.self, forKey: .roadmapRef)
            // Future reasons must not discard an otherwise valid saved queue.
            let raw = try? values.decode(String.self, forKey: .automaticReason)
            automaticReason = raw.flatMap(ChatAutomaticReason.init(rawValue:))
        }
    }
    struct Snapshot: Codable, Equatable {
        var pendingResend: Item?
        var held: [Item]
        // The quota hold the held items were waiting on (owner 2026-10-09,
        // "relaunching got rid of all the messages queued to send after
        // reset"). Only the QUEUE used to persist, so a relaunch restored
        // four held messages with no hold, auto-resent them into a limit
        // still in effect (reset 05:20Z, relaunch 04:31Z), the provider
        // rejected each one, and the reset had nothing left to deliver.
        // Additive: records written before this decode with these nil.
        var holdResetsAt: Date? = nil
        var holdSendAtReset: Bool? = nil
        var holdCredits: Bool? = nil
        var holdReason: String? = nil
        // What the hold refused (additive; nil on a hold saved before this).
        var holdAgent: String? = nil
        var holdAccount: String? = nil
        var holdFamily: String? = nil
        var holdMidTurn: Bool? = nil
        var holdStartedAt: Date? = nil
        var holdSessionID: String? = nil
        var holdModel: String? = nil
        var holdResetSource: String? = nil
        var holdRequiresUsageGate: Bool? = nil
        var isEmpty: Bool { pendingResend == nil && held.isEmpty && holdResetsAt == nil }
    }

    private static func key(_ storageKey: String) -> String {
        "commandem.chatUnsent.\(storageKey)"
    }

    static func load(for storageKey: String) -> Snapshot? {
        guard let data = TestPrefsOverride.defaults.data(forKey: key(storageKey)),
              let snap = try? JSONDecoder().decode(Snapshot.self, from: data),
              !snap.isEmpty
        else { return nil }
        return snap
    }

    static func save(_ snap: Snapshot, for storageKey: String) {
        guard !snap.isEmpty else { clear(for: storageKey); return }
        guard let data = try? JSONEncoder().encode(snap) else { return }
        TestPrefsOverride.defaults.set(data, forKey: key(storageKey))
    }

    static func clear(for storageKey: String) {
        TestPrefsOverride.defaults.removeObject(forKey: key(storageKey))
    }
}

// ChatInterruptedPrefs marks one pane+agent lane (the same storageKey shape
// ChatUnsentPrefs/ChatLiveSessionPrefs use) whose provider subprocess was
// found STILL ALIVE -- and reconciled as a crash orphan -- at the launch
// right after a kill -9 / OS-killed wedge / power loss skipped the graceful
// quit path entirely (session-restore reliability, 2026-10-12).
//
// ChatProcessLedger.reconcileOrphansFromPreviousLaunch() is the only writer
// (it is the only place that can observe "this lane's subprocess outlived
// its owning app"), called once at launch before any chat exists. The
// ledger tracks pid LIVENESS only, never turn state, so this is a
// conservative "plausibly mid-response" signal, not a certainty -- which is
// exactly why it surfaces as a dismissible banner with a manual Continue
// action rather than ever auto-sending anything.
//
// Consumed (read-and-cleared, so it fires at most once) from
// CommandemChat.applyInterruptedNoticeIfAny at the SAME `ready` boundary
// ChatUnsentPrefs restores at -- the lane's session has to be live again
// before "continue" means anything.
enum ChatInterruptedPrefs {
    private static func key(_ storageKey: String) -> String {
        "commandem.chatInterrupted.\(storageKey)"
    }

    static func mark(for storageKey: String) {
        TestPrefsOverride.defaults.set(true, forKey: key(storageKey))
    }

    /// True at most once per interruption: reading clears the mark.
    static func consume(for storageKey: String) -> Bool {
        let k = key(storageKey)
        guard TestPrefsOverride.defaults.bool(forKey: k) else { return false }
        TestPrefsOverride.defaults.removeObject(forKey: k)
        return true
    }

    /// Non-consuming check, for tests and diagnostics.
    static func isMarked(for storageKey: String) -> Bool {
        TestPrefsOverride.defaults.bool(forKey: key(storageKey))
    }

    static func clear(for storageKey: String) {
        TestPrefsOverride.defaults.removeObject(forKey: key(storageKey))
    }
}

// ChatLiveSessionPrefs records, per pane and provider, the session id the app's
// OWN chat last had live -- written on every `session` event, so it follows a
// fork chain (claude --resume can mint a new id that continues the history).
//
// WHY (owner 2026-09-10, "when I reboot it goes to a different session"):
// the Auto pick used to resolve to the proxy's "@latest", whose step-1 record
// (agents.json last_chat_session) is a single per-project slot that ANY claude
// process for the repo overwrites -- a terminal/IDE session in the same repo
// clobbers it, and the chat-event log showed the app's resumed id drifting
// across restarts (44235611 -> f7acf522 -> bf5c4ead -> 41699f31 -> b730dc5a).
// This pref is the app's own, uncontested record: Auto now means "the session
// THIS app was in here", falling back to "@latest" only when none is recorded
// (true cold start). Cleared when that session proves unresumable twice (the
// retry in the hello handler), so a deleted session can't be retried forever.
enum ChatLiveSessionPrefs {
    static func key(_ p: String, agent: String, preferenceKey: String?) -> String {
        let owner = (preferenceKey?.isEmpty == false) ? preferenceKey! : p
        if owner != p {
            return "commandem.chatLiveSessionByPane.\(agent).\(owner)"
        }
        // Preserve the existing Claude record; never migrate it into Codex.
        return agent == "claude" ? "commandem.chatLiveSession.\(p)" : "commandem.chatLiveSessionByProvider.\(agent).\(p)"
    }

    static func id(for project: String, agent: String = "claude",
                   preferenceKey: String? = nil) -> String? {
        guard let v = TestPrefsOverride.defaults.string(
            forKey: key(project, agent: agent, preferenceKey: preferenceKey)), !v.isEmpty
        else { return nil }
        return v
    }

    /// The tab's recorded session under ANOTHER account, for a tab whose own
    /// account has none: the unqualified (default account) record, else the
    /// only other account's. The proxy copies it into the tab's account and forks
    /// it, so a relaunch after an account switch keeps the conversation instead
    /// of starting blind (mission m-ee802714). nil when the key is not
    /// account-qualified, or the other records disagree.
    static func siblingAccountID(for project: String, agent: String = "claude",
                                 preferenceKey: String?) -> String? {
        let marker = "#\(agent)-account:"
        guard let pk = preferenceKey, let r = pk.range(of: marker) else { return nil }
        let base = String(pk[..<r.lowerBound])
        if let plain = id(for: project, agent: agent, preferenceKey: base) { return plain }
        let prefix = key(project, agent: agent, preferenceKey: base) + marker
        let own = key(project, agent: agent, preferenceKey: pk)
        var found = Set<String>()
        for (k, v) in TestPrefsOverride.defaults.dictionaryRepresentation()
        where k.hasPrefix(prefix) && k != own {
            if let id = v as? String, !id.isEmpty { found.insert(id) }
        }
        return found.count == 1 ? found.first : nil
    }

    static func set(_ id: String, for project: String, agent: String = "claude",
                    preferenceKey: String? = nil) {
        let storageKey = key(project, agent: agent, preferenceKey: preferenceKey)
        // An unchanged id is not rewritten: each write notifies every defaults observer.
        if TestPrefsOverride.defaults.string(forKey: storageKey) == id { return }
        TestPrefsOverride.defaults.set(id, forKey: storageKey)
    }

    static func clear(for project: String, agent: String = "claude",
                      preferenceKey: String? = nil) {
        TestPrefsOverride.defaults.removeObject(
            forKey: key(project, agent: agent, preferenceKey: preferenceKey))
    }

    /// Whether a conversation is recorded for a session-preference SLOT
    /// (`ChatPickPrefs`' key: a project, pane or tab namespace, optionally
    /// account-qualified) without knowing which project owns it -- the slot
    /// is either its own project key or a pane-scoped one, so check both.
    static func isRecorded(slot: String, agent: String) -> Bool {
        guard !slot.isEmpty else { return false }
        return [key("", agent: agent, preferenceKey: slot), key(slot, agent: agent, preferenceKey: nil)]
            .contains { !(TestPrefsOverride.defaults.string(forKey: $0) ?? "").isEmpty }
    }
}

/// Gemini's session ID is committed to `ChatLiveSessionPrefs` only at a successful result (a rejected turn
/// must never become "the last session"). A hard kill mid-turn therefore left no ID to continue. Trigger:
/// the cut-off Gemini restart flow logged `UNPLANNED-RESUME ... noSession`. This provisional record is written
/// when the ID is first announced and is trusted only when Gemini's own session file for it exists on disk,
/// which a rejected turn never writes. A committed ID always wins and clears it.
enum GeminiPendingSessionPrefs {
    private static func key(_ project: String, preferenceKey: String?) -> String {
        "commandem.chatGeminiPendingSession." + ((preferenceKey?.isEmpty == false) ? preferenceKey! : project)
    }
    static func set(_ id: String, for project: String, preferenceKey: String?) {
        TestPrefsOverride.defaults.set(id, forKey: key(project, preferenceKey: preferenceKey))
    }
    static func clear(for project: String, preferenceKey: String?) {
        TestPrefsOverride.defaults.removeObject(forKey: key(project, preferenceKey: preferenceKey))
    }
    /// The pending ID, only when Gemini's saved session file for it exists.
    static func resumable(for project: String, preferenceKey: String?,
                          home: URL = FileManager.default.homeDirectoryForCurrentUser) -> String? {
        guard let id = TestPrefsOverride.defaults.string(forKey: key(project, preferenceKey: preferenceKey)),
              !id.isEmpty, StuckTurnLocator.geminiSession(sessionID: id, home: home) != nil else { return nil }
        return id
    }
}

// ChatPickPrefs persists which session a pane/provider slot is driving
// (auto / fresh / resume <id>) in that slot's preference namespace. Without this,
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
    private static func key(_ p: String, agent: String?) -> String {
        guard let agent else { return "commandem.chatPick.\(p)" }
        return "commandem.chatPickByProvider.\(agent).\(p)"
    }

    /// The pick a pane starts with. A pane (not the project's primary) with no
    /// recorded session of its own starts a new conversation, so two panes never
    /// attach to one transcript. Mission m-ee802714: a record under ANOTHER
    /// account (the tab was recorded before an account switch) is still this
    /// pane's conversation, so it must stay Auto and resume (copied and forked
    /// into the active account); "fresh" there persisted a blank start on every
    /// relaunch (the Admiral, 2026-11-28).
    /// The pick a pane takes when its agent or account changes. It follows
    /// the same rule as `initialPick`: a pane counts a recorded session under
    /// this or a sibling account as its own conversation. The old inline rule
    /// (`base == project ? .auto : .fresh`) ignored recorded sessions. Because
    /// Auto is stored by removing the key, every non-primary tab, the Admiral
    /// included, was set to fresh on opening and lost its history
    /// (chat_events.log 2026-11-28 18:01:53 and 2026-11-29 01:54:35).
    static func pickAfterSwitch(project: String, base: String, agent: String, account: String) -> SessionPick {
        initialPick(project: project, prefKey: base,
                    sessionPref: AgentAccountPrefs.sessionPreferenceKey(base, agent: agent, account: account),
                    agent: agent)
    }

    static func initialPick(project: String, prefKey: String, sessionPref: String,
                            agent: String) -> SessionPick {
        let hasOwn = ChatLiveSessionPrefs.id(
            for: project, agent: agent, preferenceKey: sessionPref) != nil
            || ChatLiveSessionPrefs.siblingAccountID(
                for: project, agent: agent, preferenceKey: sessionPref) != nil
        return pick(for: sessionPref, agent: agent,
             fallback: prefKey != project && !hasOwn ? .fresh : .auto)
    }

    static func pick(for project: String, agent: String? = nil,
                     fallback: SessionPick = .auto) -> SessionPick {
        // Claude adopts the historical pane key once. Other providers must
        // never inherit an unqualified legacy pick, because it is Claude-owned.
        let raw = TestPrefsOverride.defaults.string(forKey: key(project, agent: agent))
            ?? (agent == "claude"
                ? TestPrefsOverride.defaults.string(forKey: key(project, agent: nil)) : nil)
        guard let raw,
              !raw.isEmpty else { return fallback }
        if raw == "fresh" {
            return freshIsLive(key(project, agent: agent), slot: project, agent: agent)
                ? .fresh : .auto
        }
        if raw.hasPrefix("provider:") {
            let parts = raw.split(separator: ":", maxSplits: 2).map(String.init)
            if parts.count == 3, (["codex", "gemini", "antigravity", "local"].contains(parts[1])), !parts[2].isEmpty {
                return .providerResume(parts[1], parts[2])
            }
            return .auto
        }
        if raw.hasPrefix("resume:") {
            return .resume(String(raw.dropFirst("resume:".count)))
        }
        return .auto
    }

    // "New conversation" is a ONE-SHOT: it asks THIS launch for a blank
    // session. A "fresh" persisted by an earlier launch outlived that intent
    // (the app quit before the fresh session reported an id, or a pane's
    // computed fallback was written back as an explicit pick), and honoring it
    // opened a blank chat on every relaunch while the slot's recorded
    // conversation sat unused -- what a tab dragged between panes showed
    // (owner 2026-10-08). Keys written "fresh" this launch keep their meaning.
    nonisolated(unsafe) private static var freshThisLaunch = Set<String>()
    private static let freshLock = NSLock()

    /// A persisted "fresh" is honored if written this launch, or when the slot
    /// has nothing recorded to resume, or when the slot's privacy mode keeps no
    /// conversation (an Incognito tab must never be steered into a resume).
    private static func freshIsLive(_ k: String, slot: String, agent: String?) -> Bool {
        freshLock.lock()
        let thisLaunch = freshThisLaunch.contains(k)
        freshLock.unlock()
        if thisLaunch { return true }
        let paneKey = slot.components(separatedBy: "#").first ?? slot
        let project = paneKey.components(separatedBy: "\u{1}").first ?? paneKey
        if PrivacyModePrefs.effective(project: project, paneKey: paneKey).usesEphemeralRetention {
            return true
        }
        return !ChatLiveSessionPrefs.isRecorded(slot: slot, agent: agent ?? "claude")
    }

    static func setPick(_ p: SessionPick, for project: String, agent: String? = nil,
                        callerFile: String = #fileID, callerLine: Int = #line) {
        let k = key(project, agent: agent)
        // Every CHANGE names its writer in chat_events.log (2026-10-08): a tab
        // switch replaced a pinned Codex conversation with "fresh" and the
        // stored value carried no origin, so the writer had to be inferred
        // from which keys changed. The next unexpected flip names itself.
        let previous = TestPrefsOverride.defaults.string(forKey: k) ?? ""
        let next: String
        switch p {
        case .auto: next = ""
        case .fresh: next = "fresh"
        case .resume(let id): next = "resume:" + id
        case .providerResume(let owner, let id): next = "provider:\(owner):" + id
        }
        if previous != next {
            ChatTrace.note("PICK-SET key=\(k) \(previous.isEmpty ? "auto" : previous)->\(next.isEmpty ? "auto" : next) via=\(callerFile):\(callerLine)")
        }
        freshLock.lock()
        if p == .fresh { freshThisLaunch.insert(k) } else { freshThisLaunch.remove(k) }
        freshLock.unlock()
        switch p {
        case .auto:
            TestPrefsOverride.defaults.removeObject(forKey: k)
        case .fresh:
            TestPrefsOverride.defaults.set("fresh", forKey: k)
        case .resume(let id):
            TestPrefsOverride.defaults.set("resume:" + id, forKey: k)
        case .providerResume(let agent, let id):
            TestPrefsOverride.defaults.set("provider:" + agent + ":" + id, forKey: k)
        }
    }
}

// ChatAutoContinuePrefs persists whether a project's chat had full-auto
// (auto-continue) ARMED, per project, so the arm survives an app relaunch /
// reboot -- otherwise full auto silently reset to off and a resumed session
// just sat idle. On resume the arm is restored and, if the global
// "continue full-auto after restart" setting is on, one continuation fires
// (bounded by the cap + the no-work halt).
enum ChatAutoContinuePrefs {
    private static func key(_ p: String) -> String { "commandem.chatAutoContinue.\(p)" }

    static func isArmed(for project: String) -> Bool {
        TestPrefsOverride.defaults.bool(forKey: key(project))
    }

    static func setArmed(_ armed: Bool, for project: String) {
        // Persist an EXPLICIT false too (not remove), so a per-project disarm
        // survives and outranks the global default-on below. Absent key = never
        // touched = follow the default.
        TestPrefsOverride.defaults.set(armed, forKey: key(project))
    }

    // hasExplicitSetting: the user has toggled auto-continue for this project at
    // least once (so their per-project choice wins over the global default).
    static func hasExplicitSetting(for project: String) -> Bool {
        TestPrefsOverride.defaults.object(forKey: key(project)) != nil
    }

    // defaultOn: arm auto-continue on EVERY newly-opened chat that the user
    // hasn't explicitly set (owner request 2026-09-06: "enabled by default in all
    // chat sessions"). Defaults to ON; toggle from the chat auto-continue button's
    // context menu. A per-project explicit on/off still wins.
    static let defaultOnKey = "commandem.chatAutoContinueDefaultOn"
    static var defaultOn: Bool {
        TestPrefsOverride.defaults.object(forKey: defaultOnKey) as? Bool ?? true
    }
    static func setDefaultOn(_ on: Bool) {
        TestPrefsOverride.defaults.set(on, forKey: defaultOnKey)
    }

    // Should a freshly-opened chat for `project` arm auto-continue? Explicit
    // per-project setting wins; otherwise follow the global default.
    static func shouldArmOnOpen(for project: String) -> Bool {
        hasExplicitSetting(for: project) ? isArmed(for: project) : defaultOn
    }

    // Every project whose chat currently has full auto armed (enumerated from
    // the UserDefaults keyspace, so it doesn't depend on the snapshot being
    // loaded yet). Used by the launch-time "resume ALL" pass.
    static func armedProjects() -> [String] {
        let prefix = "commandem.chatAutoContinue."
        return TestPrefsOverride.defaults.dictionaryRepresentation().keys
            .filter { $0.hasPrefix(prefix) && TestPrefsOverride.defaults.bool(forKey: $0) }
            .map { String($0.dropFirst(prefix.count)) }
            .sorted()
    }

    // Previously live open tabs reattach to exact sessions independently of
    // arming. "all" continues interrupted turns, "current" only the visible
    // interrupted chats, and "off" reattaches without a continuation. Fresh,
    // idle, closed, private, stopped and quota-blocked tabs do not gain a start.
    static let restartModeKey = "commandem.fullAutoRestartMode"
    static var restartMode: String {
        TestPrefsOverride.defaults.string(forKey: restartModeKey) ?? "off"
    }
    // Fire a continuation on resume unless the user chose resume-only.
    static var shouldContinueOnRestart: Bool { restartMode != "off" }
    // Legacy armed-launch selector; production uses the live snapshot plan.
    static var shouldResumeAllOnLaunch: Bool { restartMode == "all" }
}

// ChatModelPrefs / ChatEffortPrefs mirror ChatModePrefs for the
// claude --model and --effort selections: per-project choice,
// global default fallback, "default" = let claude decide.
enum ChatModelPrefs {
    // Choices come from the Go declaration/discovery catalog. Keep stored
    // selections verbatim; the preference overlay preserves explicit custom IDs.
    static var all: [String] { ClaudeModelCatalog.choices }
    static let defaultKey = "commandem.defaultChatModel"
    private static func key(_ owner: String, agent: String = "claude") -> NumberedChatPreferenceKey {
        .init(agent == "claude" ? "commandem.chatModel." : "commandem.chatModel." + agent + ".", owner: owner)
    }
    // Friendly dropdown label for a stored --model value; the value
    // itself (the tag) is what's passed to claude. "default" means we
    // pass no --model and let claude choose, so say that rather than
    // showing a bare "default" the user can't interpret.
    // A short alias remains latest; an absent cache cannot claim an old version.
    static let aliasVersion: [String: String] = [
        "fable": "Fable (latest)", "opus": "Opus (latest)",
        "sonnet": "Sonnet (latest)", "haiku": "Haiku (latest)",
    ]
    static func label(_ m: String, account: String = "default") -> String {
        switch m {
        case "default": return "Claude's default"
        case "claude-fable-5": return "Fable 5 (pinned)"
        default:
            return ClaudeModelCatalog.label(m, account: account) ?? aliasVersion[m] ?? m
        }
    }
    static var defaultModel: String {
        globalModel(for: "claude")
    }
    static func globalModel(for agent: String) -> String {
        let stored = TestPrefsOverride.defaults.string(forKey: agent == "claude" ? defaultKey : defaultKey + "." + agent)
            ?? "default"
        return ChatModelOwnership.check(stored, agent: agent, site: "pref-read-global", key: "") ? stored : "default"
    }
    static func setGlobalModel(_ model: String, for agent: String) {
        // Another agent's model never becomes this agent's default.
        guard ChatModelOwnership.check(model, agent: agent, site: "pref-write-global", key: "") else { return }
        TestPrefsOverride.defaults.set(model, forKey: agent == "claude" ? defaultKey : defaultKey + "." + agent)
    }
    static func explicitModel(for project: String, agent: String = "claude") -> String? {
        // A stored id from another agent's catalogue is ignored, never returned.
        key(project, agent: agent).read(TestPrefsOverride.defaults).flatMap {
            ChatModelOwnership.check($0, agent: agent, site: "pref-read", key: project) ? $0 : nil
        }
    }
    static func clearModel(for project: String, agent: String = "claude") {
        key(project, agent: agent).clear(in: TestPrefsOverride.defaults)
    }
    static func model(for project: String, agent: String = "claude", preferenceKey: String? = nil) -> String {
        if let preferenceKey, preferenceKey != project,
           let model = explicitModel(for: preferenceKey, agent: agent) { return model }
        if agent != "claude" {
            return explicitModel(for: project, agent: agent) ?? globalModel(for: agent)
        }
        if let m = explicitModel(for: project), !m.isEmpty { return m }
        return defaultModel
    }
    static func setModel(_ m: String, for project: String, agent: String = "claude", preferenceKey: String? = nil) {
        let owner = preferenceKey ?? project
        guard ChatModelOwnership.check(m, agent: agent, site: "pref-write", key: owner) else { return }
        key(owner, agent: agent).set(m, in: TestPrefsOverride.defaults)
    }
}

// ChatAgentPrefs persists which coding agent a project pane is showing.
// "claude" is the default (the full persistent stream proxy);
// "codex"/"gemini" route to the resume-per-turn proxy (`commandem chat --agent`).
// Model and live-session preferences are isolated by provider; switching agents
// restores that provider's own conversation, or starts fresh if it has none.
enum ChatAgentPrefs {
    // "local" is the open-source-models agent (phase 412): a model on the
    // machine's own OpenAI-compatible server (ollama / LM Studio / llama.cpp),
    // with Commandem-owned gated tools; unattended remains unavailable.
    static let builtIn = ["claude", "codex", "antigravity", "gemini", "local", "grok"]
    static var all: [String] { builtIn + ACPPresetAgents.ids + yourDayExtraAgents + AgentModelPreferences.apiAgentIDs() }
    // Agents the CLI can chat with that the picker does not offer (muse, goose,
    // acp:<name>). Only the your-day suite names them, through
    // COMMANDEM_YOUR_DAY_AGENTS under the same two-variable gate as YourDayHook;
    // empty (a no-op) in every other launch.
    private static let yourDayExtraAgents: [String] = {
        let env = ProcessInfo.processInfo.environment
        guard env["COMMANDEM_YOUR_DAY"] == "1", !(env["COMMANDEM_LIVE_SNAPSHOT"] ?? "").isEmpty else { return [] }
        return (env["COMMANDEM_YOUR_DAY_AGENTS"] ?? "").split(separator: ",").map(String.init)
    }()
    // Global default (audit quick-win #1): the agent a NEW project's chat
    // uses -- parity with model/mode/effort, which always had one. A
    // per-project pick still wins. PrefsSync reconciles this with
    // settings.toml `agent` (TOML wins at rest), so the desktop's default
    // and the CLI's can no longer silently disagree (395.1).
    static let defaultKey = "commandem.defaultChatAgent"
    private static func key(_ p: String) -> String { "commandem.chatAgent.\(p)" }
    // The project manifest's `agent =` field, mirrored from the snapshot by
    // CommandemModel.projects.didSet (change-gated -- ~never a write). Kept
    // in defaults so this resolver stays a synchronous render-leaf-safe read.
    static func manifestKey(_ p: String) -> String { "commandem.manifestAgent.\(p)" }
    static func label(_ a: String) -> String {
        if let preset = ACPPresetAgents.label(for: a) { return preset }
        if a.hasPrefix("api:") { return String(a.dropFirst("api:".count)) + " API" }
        if let named = AgentDisplay.label(for: a) { return named }
        return a.prefix(1).uppercased() + a.dropFirst()
    }
    static var globalAgent: String {
        let value = TestPrefsOverride.defaults.string(forKey: defaultKey) ?? "claude"
        return all.contains(value) ? value : "claude"
    }
    static func setGlobalAgent(_ agent: String) {
        TestPrefsOverride.defaults.set(agent, forKey: defaultKey)
    }
    static func explicitAgent(for project: String) -> String? {
        TestPrefsOverride.defaults.string(forKey: key(project))
    }
    static func clearAgent(for project: String) {
        TestPrefsOverride.defaults.removeObject(forKey: key(project))
    }
    // Resolution matches cmdChat's documented precedence so the picker shows
    // what an omitted --agent would actually launch (provider-audit finding 3):
    //   explicit per-project pick > project manifest agent > global default
    //   (synced with settings.toml) > claude.
    // The explicit pick outranks the manifest on purpose: it is the user's
    // newer, in-app word for THIS project.
    static func agent(for project: String, preferenceKey: String? = nil) -> String {
        let owner = preferenceKey ?? project
        if let a = TestPrefsOverride.defaults.string(forKey: key(owner)), all.contains(a) { return a }
        // A new secondary pane inherits the project's current provider once,
        // then writes its own pane key when the user changes it.
        if owner != project,
           let a = TestPrefsOverride.defaults.string(forKey: key(project)), all.contains(a) { return a }
        if let m = TestPrefsOverride.defaults.string(forKey: manifestKey(project)), all.contains(m) { return m }
        return globalAgent
    }
    static func setAgent(_ a: String, for project: String) {
        TestPrefsOverride.defaults.set(a, forKey: key(project))
    }

    /// Mirror manifest agents into defaults, writing ONLY on change (and only
    /// recognized agent names; an unroutable `agent = "aider"` stays out of
    /// CHAT resolution -- `commandem open` handles those CLIs, chat cannot).
    static func syncManifestMirrors(_ projects: [(name: String, agentCli: String?)]) {
        let d = TestPrefsOverride.defaults
        for p in projects {
            let k = manifestKey(p.name)
            let want = p.agentCli.flatMap { all.contains($0.lowercased()) ? $0.lowercased() : nil }
            let have = d.string(forKey: k)
            if want != have {
                if let want { d.set(want, forKey: k) } else { d.removeObject(forKey: k) }
            }
        }
    }
}

enum ChatEffortPrefs {
    static let all = ["default", "low", "medium", "high", "xhigh", "max"]
    static let defaultKey = "commandem.defaultChatEffort"
    private static func key(_ owner: String, agent: String = "claude") -> NumberedChatPreferenceKey {
        .init(agent == "claude" ? "commandem.chatEffort." : "commandem.chatEffort." + agent + ".", owner: owner)
    }
    // Friendly labels matching Claude Code's own effort presentation. "default"
    // = pass no --effort (claude picks). The top tier is branded "Ultracode"
    // (Claude Code's name for its highest effort), so commandem reads the same.
    static func label(_ e: String) -> String {
        switch e {
        case "default": return "Claude's default"
        case "low": return "Low"
        case "medium": return "Medium"
        case "high": return "High"
        case "xhigh": return "Extra high"
        case "max": return "Ultracode"
        default: return e
        }
    }
    static var defaultEffort: String {
        globalEffort(for: "claude")
    }
    static func globalEffort(for agent: String) -> String {
        let key = agent == "claude" ? defaultKey : defaultKey + "." + agent
        let effort = TestPrefsOverride.defaults.string(forKey: key) ?? "default"
        return all(for: agent).contains(effort) ? effort : "default"
    }
    static func setGlobalEffort(_ effort: String, for agent: String) {
        let key = agent == "claude" ? defaultKey : defaultKey + "." + agent
        TestPrefsOverride.defaults.set(effort, forKey: key)
    }
    static func explicitEffort(for project: String, agent: String = "claude") -> String? {
        key(project, agent: agent).read(TestPrefsOverride.defaults) { all(for: agent).contains($0) }
    }
    static func clearEffort(for project: String, agent: String = "claude") {
        key(project, agent: agent).clear(in: TestPrefsOverride.defaults)
    }
    // Codex reasoning effort has the VENDOR's own vocabulary
    // (model_reasoning_effort: minimal/low/medium/high). Provider-isolated
    // storage (the ChatModelPrefs pattern) so the Claude-only tiers
    // (xhigh/max) can never silently become a Codex setting -- the
    // provider-audit finding-7 sliver closed under 395.1. Gemini has no
    // verified effort control, so it offers only "default".
    static let codexAll = ["default", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"]
    static func all(for agent: String) -> [String] {
        switch agent {
        case "claude": return all
        case "antigravity": return ["default", "low", "medium", "high"]
        case "codex": return codexAll
        default: return ["default"]
        }
    }
    static func effort(for project: String, agent: String = "claude", preferenceKey: String? = nil) -> String {
        if let preferenceKey, preferenceKey != project,
           let effort = explicitEffort(for: preferenceKey, agent: agent) {
            return all(for: agent).contains(effort) ? effort : "default"
        }
        if agent != "claude" {
            let e = explicitEffort(for: project, agent: agent) ?? globalEffort(for: agent)
            return all(for: agent).contains(e) ? e : "default"
        }
        if let e = explicitEffort(for: project),
           all.contains(e) { return e }
        return defaultEffort
    }
    static func setEffort(_ e: String, for project: String, agent: String = "claude", preferenceKey: String? = nil) {
        let owner = preferenceKey ?? project
        key(owner, agent: agent).set(e, in: TestPrefsOverride.defaults)
    }
}

// Which conversation the Chat tab drives. Lives in ProjectDetailView
// (which persists across tab switches) so the selection - and the
// live session - survive leaving and returning to the Chat tab.
// .auto = "not chosen yet": resolve to the project's most recently
// modified session (or fresh if it has none). .fresh / .resume are
// explicit user choices that override the default.
enum SessionPick: Equatable, Hashable {
    case auto, fresh, resume(String) // legacy unqualified IDs belong to Claude
    case providerResume(String, String)
}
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
    if s <= 0 { return "now" }
    // Precise relative time (days+hours, or hours+minutes when under a day)...
    let rel: String
    if s >= 86_400 {
        let d = Int(s / 86_400)
        let h = Int(s.truncatingRemainder(dividingBy: 86_400) / 3_600)
        rel = h > 0 ? "\(d)d \(h)h" : "\(d)d"
    } else if s >= 3_600 {
        let h = Int(s / 3_600)
        let m = Int(s.truncatingRemainder(dividingBy: 3_600) / 60)
        rel = m > 0 ? "\(h)h \(m)m" : "\(h)h"
    } else {
        rel = "\(max(1, Int(s / 60)))m"
    }
    // ...plus the absolute stamp so "which day/time" is unambiguous.
    return "in \(rel) (\(chatResetDateTimeFmt.string(from: date)))"
}

// ChatTabPrefs persists which detail TAB a (project, pane) was last on, keyed by
// the registry's viewState key -- so the primary and secondary panes of the same
// project remember their tabs independently AND each survives a relaunch. This
// replaces a single global "commandem.lastTab" that made every project reopen on
// whatever tab was last used anywhere (and let the auto-Diff pane clobber it).
enum ChatTabPrefs {
    private static func storeKey(_ k: String) -> String { "commandem.tab.\(k)" }
    static func tab(forKey k: String, defaults: UserDefaults = TestPrefsOverride.defaults) -> String? {
        defaults.string(forKey: storeKey(k))
    }
    static func setTab(_ t: String, forKey k: String) {
        TestPrefsOverride.defaults.set(t, forKey: storeKey(k))
    }

    /// One-time sweep (2026-08-14, owner feedback: Diff over-prioritized).
    /// toggleSecondPane historically FORCED every pinned pane's tab to Diff,
    /// so a persisted "Diff" here is almost always that old default, not a
    /// choice -- and this pref cannot tell the two apart. Reset them once
    /// (key removed, so the next mint falls through the normal default
    /// chain); a user who picks Diff after the sweep persists it normally
    /// and is never reset again. Explicit per-project default views
    /// (ProjectDefaultViewPrefs) are choices by construction and untouched.
    static let diffMigrationFlag = "commandem.diffTabMigrated"
    @discardableResult
    static func migrateAwayFromDiffOnce(defaults: UserDefaults = TestPrefsOverride.defaults) -> Int {
        guard !defaults.bool(forKey: diffMigrationFlag) else { return 0 }
        defaults.set(true, forKey: diffMigrationFlag)
        var reset = 0
        for (k, v) in defaults.dictionaryRepresentation()
        where k.hasPrefix("commandem.tab.") && (v as? String) == "Diff" {
            defaults.removeObject(forKey: k)
            reset += 1
        }
        if reset > 0 {
            FileHandle.standardError.write(Data(
                "commandem: reset \(reset) persisted Diff tab(s) to the default (one-time; Diff is no longer the pin default)\n".utf8))
        }
        return reset
    }
}

// ChatLastRead tracks, per project, the timestamp of the newest message the
// user has actually SEEN (they were pinned at the transcript bottom when it
// was visible). Message timestamps are stable across resume replays (replay
// carries the original ts), unlike the per-replay UUID ids -- so the "New"
// divider survives restarts. Backs the Slack-style new-messages marker.
enum ChatLastRead {
    private static func key(_ p: String) -> String { "commandem.chatLastRead.\(p)" }

    // COALESCED, and this is a render fix rather than an I/O one.
    //
    // markRead() runs on every message that arrives while you sit at the
    // transcript bottom, and it used to write UserDefaults each time: 63
    // writes in a 45s soak across four streaming chats. @AppStorage observes
    // UserDefaults' GLOBAL change notification, so EVERY such write
    // invalidated all eighteen @AppStorage properties in CommandemWindowView
    // -- the app's most expensive body (sidebar List, both pane hosts' key
    // computations, ~6 Pickers and 7 Menus). A per-chat read bookmark was
    // re-rendering the whole window at ~1.4/s.
    //
    // The bookmark only has to survive a relaunch, so sub-second precision
    // buys nothing. Latest value lives in memory (reads prefer it, so
    // behaviour is unchanged within a session) and reaches disk at most once
    // per flushInterval per project, plus a flushAll() at terminate.
    private static var pending: [String: Date] = [:]
    private static var lastWrite: [String: Date] = [:]
    static let flushInterval: TimeInterval = 5

    static func get(_ project: String) -> Date? {
        if let p = pending[project] { return p }
        let t = TestPrefsOverride.defaults.double(forKey: key(project))
        return t > 0 ? Date(timeIntervalSince1970: t) : nil
    }

    static func set(_ project: String, _ d: Date) {
        pending[project] = d
        let now = Date()
        if let w = lastWrite[project], now.timeIntervalSince(w) < flushInterval { return }
        writeThrough(project, d, at: now)
    }

    /// Force the pending value to disk (pane teardown, app terminate).
    static func flush(_ project: String) {
        guard let d = pending[project] else { return }
        writeThrough(project, d, at: Date())
    }

    static func flushAll() {
        let now = Date()
        for (proj, d) in pending { writeThrough(proj, d, at: now) }
    }

    private static func writeThrough(_ project: String, _ d: Date, at now: Date) {
        TestPrefsOverride.defaults.set(d.timeIntervalSince1970, forKey: key(project))
        lastWrite[project] = now
    }

    #if DEBUG
    static func resetForTesting() { pending.removeAll(); lastWrite.removeAll() }
    static func pendingForTesting(_ p: String) -> Date? { pending[p] }
    #endif
}

// Per-project DEFAULT landing view (right-click a project row > Default
// view). When set, the project OPENS on this tab -- it outranks the
// last-used tab memory at ProjectViewState mint -- so "beacon always opens
// on Roadmap" is one setting, not a habit. Unset (the default) keeps the
// long-standing reopen-on-last-used behavior. Primary pane only: the
// secondary pane's whole point is ad-hoc side-by-side, so it keeps pure
// last-used memory.
enum ProjectDefaultViewPrefs {
    private static func storeKey(_ p: String) -> String { "commandem.defaultView.\(p)" }
    static func tab(for project: String) -> ProjectDetailView.Tab? {
        TestPrefsOverride.defaults.string(forKey: storeKey(project))
            .flatMap(ProjectDetailView.Tab.init(rawValue:))
    }
    static func set(_ t: ProjectDetailView.Tab?, for project: String) {
        if let t {
            TestPrefsOverride.defaults.set(t.rawValue, forKey: storeKey(project))
        } else {
            TestPrefsOverride.defaults.removeObject(forKey: storeKey(project))
        }
    }
}

/// An action-time preference, independent of a project's opening view. The
/// store still backfills a fresh namespace; only what the vacated pane shows
/// is configurable. An absent/unknown value preserves the shipped fallback.
enum ChatTabFallbackPrefs {
    static let key = "commandem.lastChatTabFallback"
    static let defaultMode = Mode.roadmap.rawValue

    enum Mode: String, CaseIterable {
        case roadmap, chat

        // The stored value stays `roadmap` (persisted); it now lands on
        // the project Overview, which took over the old Roadmap home.
        var tab: ProjectDetailView.Tab { self == .roadmap ? .overview : .chat }
        var label: String { self == .roadmap ? "Show Overview" : "Stay on Chat" }
    }

    static func mode(in defaults: UserDefaults = TestPrefsOverride.defaults) -> Mode {
        defaults.string(forKey: key).flatMap(Mode.init(rawValue:)) ?? .roadmap
    }
}

// Checkout choice is pane- and provider-scoped. A Codex workbench in the
// primary pane must not move Claude, or the secondary pane, away from main.
// The base project remains the conversation/preference identity; this bit only
// asks the CLI to resolve the selected provider's durable worktree.
enum ChatWorkbenchPrefs {
    private static func key(project: String, prefKey: String, agent: String) -> String {
        "commandem.chatWorkbench.\(project).\(prefKey).\(agent)"
    }

    static func enabled(for project: String, prefKey: String, agent: String) -> Bool {
        TestPrefsOverride.defaults.bool(forKey: key(project: project, prefKey: prefKey, agent: agent))
    }

    static func setEnabled(_ enabled: Bool, for project: String, prefKey: String, agent: String) {
        TestPrefsOverride.defaults.set(enabled, forKey: key(project: project, prefKey: prefKey, agent: agent))
    }
}

@MainActor
final class ProjectViewState: ObservableObject {
    let project: String
    // The registry key (project, or project+"secondary"); scopes the tab pref so
    // the two panes don't share -- and persists it per project across relaunch.
    let prefKey: String
    private var hasSessionTabSelection = false
    private var applyingFollowDefault = false

    /// A saved tab belongs to the last launch. Following starts at the pin
    /// default until an explicit tab assignment (including Diff review) in this
    /// session. Automatic presentation must never rewrite the saved preference.
    func prepareForFollowingSelection(defaultTab: ProjectDetailView.Tab) {
        guard !hasSessionTabSelection, tab != defaultTab else { return }
        applyingFollowDefault = true
        defer { applyingFollowDefault = false }
        tab = defaultTab
    }

    @Published var tab: ProjectDetailView.Tab {
        didSet {
            guard !applyingFollowDefault else { return }
            hasSessionTabSelection = true
            ChatTabPrefs.setTab(tab.rawValue, forKey: prefKey)
            if tab != oldValue {
                AppResponsivenessEvidence.beginPaneLoad(
                    project: project, paneKey: prefKey, pane: tab.rawValue)
                // ROOT of "a click on a lit toolbar button never changes the
                // pane": the Plan / Monitor / Review memory follows whatever a
                // section DISPLAYS, however the tab was set (the bar, the cycle
                // shortcut, a notification, a deep link). This is a state
                // mutation, never a render path.
                ProjectSectionNav.noteOpened(tab: tab, project: project)
            }
        }
    }
    /// A roadmap row to focus once the Roadmap tab is showing -- set when a
    /// reference in chat ("mission 4", "#4.2", "C2") is clicked. The roadmap
    /// consumes and clears it, so a focus request fires ONCE rather than
    /// re-selecting that row on every later render.
    @Published var roadmapFocus: TranscriptDoc.RoadmapRef?
    @Published var chatMode: String {
        didSet { ChatModePrefs.setMode(chatMode, for: project, agent: chatAgent, preferenceKey: prefKey) }
    }
    /// One line for the pane to show when a model was refused; the host shows
    /// it on the tab's chat and clears it.
    @Published var modelNotice: String?
    @Published var chatModel: String {
        didSet {
            // Never hold, persist or run another agent's model: restore the
            // agent's own saved choice (or its default) and say so.
            guard ChatModelOwnership.check(chatModel, agent: chatAgent, site: "state-set", key: prefKey) else {
                modelNotice = ChatModelOwnership.notice(rejected: chatModel, agent: chatAgent)
                chatModel = ChatModelPrefs.model(for: project, agent: chatAgent, preferenceKey: prefKey)
                return
            }
            ChatModelPrefs.setModel(chatModel, for: project, agent: chatAgent, preferenceKey: prefKey)
        }
    }
    @Published var chatEffort: String {
        didSet { ChatEffortPrefs.setEffort(chatEffort, for: project, agent: chatAgent, preferenceKey: prefKey) }
    }
    @Published var chatAgent: String {
        didSet {
            ChatAgentPrefs.setAgent(chatAgent, for: prefKey)
            chatMode = ChatModePrefs.mode(for: project, agent: chatAgent, preferenceKey: prefKey)
            chatModel = ChatModelPrefs.model(for: project, agent: chatAgent, preferenceKey: prefKey)
            // Effort is provider-isolated like the model: switching agents
            // restores THAT provider's effort (395.1), so a Claude "Ultracode"
            // can never ride into a codex session.
            chatEffort = ChatEffortPrefs.effort(for: project, agent: chatAgent, preferenceKey: prefKey)
            chatWorkbench = ChatWorkbenchPrefs.enabled(
                for: project, prefKey: prefKey, agent: chatAgent)
            let account = AgentAccountPrefs.supports(chatAgent)
                ? AgentAccountPrefs.account(agent: chatAgent, for: project, preferenceKey: prefKey) : "default"
            let sessionPref = AgentAccountPrefs.sessionPreferenceKey(
                prefKey, agent: chatAgent, account: account)
            chatPick = ChatPickPrefs.initialPick(
                project: project, prefKey: prefKey, sessionPref: sessionPref, agent: chatAgent)
        }
    }
    @Published var chatWorkbench: Bool {
        didSet {
            ChatWorkbenchPrefs.setEnabled(
                chatWorkbench, for: project, prefKey: prefKey, agent: chatAgent)
        }
    }
    private var revertingRefusedPick = false
    /// Set when a resume was refused because another tab holds the session.
    @Published var resumeRefusal: ChatResumeGuard.Refusal?
    /// Running lanes, read from the in-app registry. Injectable for tests.
    var liveLanes: () -> [ChatResumeGuard.Lane] = {
        ChatRegistry.shared.liveLanes()
    }
    @Published var chatPick: SessionPick {
        didSet {
            // A redundant re-assignment (a SwiftUI binding round-trip, a picker
            // re-rendering with its current selection) must never re-persist a
            // value that is already current -- and, load-bearing, must never
            // re-persist a value that is STALE because something updated the
            // on-disk pin without updating this in-memory property (repinPick;
            // see its 2026-10-09 doc comment). Guarding on no-op reassignment
            // closes that whole class at the one place every write passes
            // through, regardless of which caller forgot to update live state.
            guard chatPick != oldValue else { return }
            // The revert below re-enters this observer (the @Published
            // wrapper's setter fires it again); that call changes nothing.
            if revertingRefusedPick { return }
            // Never run one conversation in two tabs: a resume of a session a
            // running chat in ANOTHER tab holds is undone before anything is
            // persisted or any process is requested (see ChatResumeGuard).
            if let id = ChatResumeGuard.resumeID(of: chatPick),
               let refusal = SessionPickerOwnership.refusal(for: id, excluding: prefKey, lanes: liveLanes()) {
                ChatTrace.note("PICK-REFUSED ns=\(prefKey.debugDescription) session=\(refusal.sessionID) heldBy=\(refusal.namespace.debugDescription)")
                resumeRefusal = refusal
                revertingRefusedPick = true
                chatPick = oldValue
                revertingRefusedPick = false
                return
            }
            resumeRefusal = nil
            let account = AgentAccountPrefs.supports(chatAgent)
                ? AgentAccountPrefs.account(agent: chatAgent, for: project, preferenceKey: prefKey) : "default"
            let sessionPref = AgentAccountPrefs.sessionPreferenceKey(
                prefKey, agent: chatAgent, account: account)
            ChatPickPrefs.setPick(chatPick, for: sessionPref, agent: chatAgent)
        }
    }
    // Bumped whenever the user EXPLICITLY asks for a session (History, the
    // session graph, the composer's session menu). It rides chatKey, so the
    // pane reloads even when the chosen session is the one already pinned.
    //
    // Without it those clicks were DEAD: chatKey is derived from the pick, so
    // selecting the session a project was already pinned to produced no
    // change, .task(id: chatKey) never fired, and the pane sat on whatever it
    // had -- usually the empty "Start a conversation" state. Every pinned
    // project behaved this way, which read as "I select a session and nothing
    // happens".
    @Published var chatReloadNonce: Int = 0

    /// Bumped by the app-level Cmd+F hidden button (owner request,
    /// 2026-10-10) to open this tab's find bar from the keyboard. Not a
    /// Bool: a Bool toggled true while find is ALREADY open would be a
    /// no-op change (SwiftUI publishes on actual value change), so a second
    /// Cmd+F while the bar is open would silently fail to refocus it. A
    /// monotonic counter always publishes.
    @Published var findRequest: Int = 0

    /// Used by both last-tab move and sole-tab close. Read the current choice
    /// only when that action happens, not on preference writes or pane mount.
    func showLastChatTabFallback(in defaults: UserDefaults = TestPrefsOverride.defaults) {
        tab = ChatTabFallbackPrefs.mode(in: defaults).tab
    }

    /// Open a session because the user asked for it. Always (re)loads.
    func selectSession(_ id: String, agent: String? = nil, account: String? = nil) {
        let targetAgent = agent ?? chatAgent
        // Refuse before any account, agent, tab or reload change: a refused
        // pick must leave this tab exactly as it was.
        if let refusal = SessionPickerOwnership.refusal(for: id, excluding: prefKey, lanes: liveLanes()) {
            ChatTrace.note("PICK-REFUSED ns=\(prefKey.debugDescription) session=\(id) heldBy=\(refusal.namespace.debugDescription)")
            resumeRefusal = refusal
            return
        }
        resumeRefusal = nil
        if let account, AgentAccountPrefs.supports(targetAgent) {
            AgentAccountPrefs.set(account, agent: targetAgent, for: project,
                                  preferenceKey: prefKey)
        }
        if chatAgent != targetAgent { chatAgent = targetAgent }
        chatPick = targetAgent != "claude" ? .providerResume(targetAgent, id) : .resume(id)
        chatReloadNonce &+= 1
        tab = .chat
    }

    /// Resolve the first tab without letting the primary pane's legacy global
    /// memory leak into a newly visited secondary project. A full secondary
    /// project pane is the roadmap-with-toolbar surface by default; once the
    /// user chooses another tab for that project/pane, its own saved value wins.
    static func initialTab(isSecondary: Bool, projectDefault: String?,
                           savedPaneTab: String?, legacyGlobalTab: String?)
        -> ProjectDetailView.Tab {
        if isSecondary {
            return savedPaneTab.flatMap(ProjectDetailView.Tab.init(rawValue:)) ?? .overview
        }
        let saved = projectDefault ?? savedPaneTab ?? legacyGlobalTab
        return ProjectDetailView.Tab(rawValue: saved ?? "") ?? .chat
    }

    /// A restored Roadmap tab whose remembered sub-tab is one the Roadmap no
    /// longer has (the old Overview sub-tab) opens the top-level Overview
    /// instead. Only a RESTORE does this: explicit navigation to Roadmap (a
    /// mission link, the Missions menu row) sets the tab directly and, for a
    /// stored retired value, the Roadmap view itself resolves to Missions.
    static func restoringRetiredSubTab(_ tab: ProjectDetailView.Tab, project: String)
        -> ProjectDetailView.Tab {
        guard tab == .roadmap else { return tab }
        let defaults = TestPrefsOverride.defaults
        let landing = RoadmapTabPrefs.landingSubTab(
            project: project,
            mapRaw: defaults.string(forKey: RoadmapTabPrefs.perProjectKey) ?? "",
            defaultRaw: defaults.string(forKey: RoadmapTabPrefs.defaultTabKey) ?? "")
        return landing == .overview ? .overview : tab
    }

    init(project: String, prefKey: String? = nil) {
        self.project = project
        let pk = prefKey ?? project
        self.prefKey = pk
        // Tab precedence: an explicit per-project DEFAULT view (primary pane
        // only) > per-(project, pane) last-used memory > the legacy global
        // "last tab" (one-time migration) > .chat.
        let isSecondary = pk != project
        self.tab = Self.restoringRetiredSubTab(Self.initialTab(
            isSecondary: isSecondary,
            projectDefault: isSecondary ? nil : ProjectDefaultViewPrefs.tab(for: project)?.rawValue,
            savedPaneTab: ChatTabPrefs.tab(forKey: pk),
            legacyGlobalTab: isSecondary ? nil
                : TestPrefsOverride.defaults.string(forKey: "commandem.lastTab")),
            project: project)
        let agent = ChatAgentPrefs.agent(for: project, preferenceKey: pk)
        self.chatMode = ChatModePrefs.mode(for: project, agent: agent, preferenceKey: pk)
        self.chatModel = ChatModelPrefs.model(for: project, agent: agent, preferenceKey: pk)
        self.chatEffort = ChatEffortPrefs.effort(for: project, agent: agent, preferenceKey: pk)
        self.chatAgent = agent
        self.chatWorkbench = ChatWorkbenchPrefs.enabled(
            for: project, prefKey: pk, agent: agent)
        // A second pane with no prior selection starts a new conversation.
        // Falling back to @latest here can attach both panes to the same
        // provider transcript before either has a pane-owned session pointer.
        let account = AgentAccountPrefs.supports(agent)
            ? AgentAccountPrefs.account(agent: agent, for: project, preferenceKey: pk) : "default"
        let sessionPref = AgentAccountPrefs.sessionPreferenceKey(
            pk, agent: agent, account: account)
        // Auto is persisted by removing the pick key. On relaunch, a pane
        // with its own saved session must resume it, even without a pick key.
        self.chatPick = ChatPickPrefs.initialPick(
            project: project, prefKey: pk, sessionPref: sessionPref, agent: agent)
        AppResponsivenessEvidence.beginPaneLoad(
            project: project, paneKey: pk, pane: tab.rawValue)
        // "Use for all <Agent> chats" changed saved models; an open chat of
        // that agent reloads its own and uses it from its next turn.
        bulkModelObserver = NotificationCenter.default
            .publisher(for: .commandemChatModelBulkApplied)
            .sink { [weak self] note in
                guard let self, (note.object as? String) == self.chatAgent else { return }
                let current = ChatModelPrefs.model(for: self.project, agent: self.chatAgent, preferenceKey: self.prefKey)
                if current != self.chatModel { self.chatModel = current }
            }
    }
    private var bulkModelObserver: AnyCancellable?
}
