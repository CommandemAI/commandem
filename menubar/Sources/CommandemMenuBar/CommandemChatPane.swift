import AppKit
import SwiftUI
import UniformTypeIdentifiers

// ChatPaneView core: stored state, conversation identity (chatKey /
// effectiveResume), and the body. The transcript rows live in
// ChatTranscriptViews.swift, the composer + its controls in
// ChatComposerViews.swift, session/turn + attachment actions in
// ChatActions.swift, and the pref stores in ChatPrefs.swift -- a pure
// file split of the former single-file CommandemChatPane.

/// The conversation and provider the agent-change handler observes. A tab
/// switch within one project must not be mistaken for a provider change in
/// the conversation being left.
struct PaneAgentIdentity: Equatable {
    let project: String
    let namespace: String
    let agent: String
}

/// The selected pane target, not attribution for a failed provider occurrence.
/// All fields are values; presenting this target grants no sign-in authority.
private typealias ChatAgentSetupContext = AgentSetupIdentity

private struct ChatAgentSetupTarget: Identifiable {
    let id = UUID()
    let context: ChatAgentSetupContext
}

/// Keep sheet lifecycle and target ownership out of the large pane body.
/// Context changes retire retained menu actions as well as an open sheet.
private struct ChatAgentSetupSheetPresenter: View {
    let context: ChatAgentSetupContext
    @Binding var liveContext: ChatAgentSetupContext?
    @Binding var epoch: UInt64
    @Binding var target: ChatAgentSetupTarget?
    let model: CommandemModel

    var body: some View {
        Color.clear.frame(width: 0, height: 0)
            .onAppear { observe(context) }
            .onChange(of: context) { next in observe(next) }
            .onDisappear {
                epoch &+= 1
                liveContext = nil
                target = nil
            }
            .sheet(item: $target) { presented in
                AgentSetupView(identity: presented.context, commandemModel: model)
                    .id(presented.id)
            }
    }

    private func observe(_ next: ChatAgentSetupContext) {
        guard liveContext != next else { return }
        epoch &+= 1
        liveContext = next
        target = nil
    }
}

private struct ChatSavedActivityContext: Equatable {
    let chat: ObjectIdentifier
    let project: String
    let namespace: String
    let provider: String
    let account: String
    let generation: Int
    let session: String?
    let privacy: PrivacyMode
    let checkScope: String?
    let pick: SessionPick
}
private struct ChatSavedActivityTarget: Identifiable {
    let id = UUID()
    let context: ChatSavedActivityContext
    let fragment: SavedToolDetails.Fragment
}
/// Same mounted-context/epoch pattern as Agent Setup above; no global window.
private struct ChatSavedActivitySheetPresenter: View {
    let context: ChatSavedActivityContext
    @Binding var liveContext: ChatSavedActivityContext?
    @Binding var epoch: UInt64
    @Binding var target: ChatSavedActivityTarget?
    @Binding var unavailable: Bool
    var body: some View {
        Color.clear.frame(width: 0, height: 0)
            .onAppear { observe(context) }
            .onChange(of: context) { next in observe(next) }
            .onDisappear { epoch &+= 1; liveContext = nil; target = nil; unavailable = false }
            .sheet(item: $target) { presented in
                if presented.context == context {
                    SavedToolDetailsView(fragment: presented.fragment).id(presented.id)
                }
            }
            .alert("Saved details unavailable", isPresented: $unavailable) {
                Button("OK") { unavailable = false }
            } message: {
                Text("These saved records exceed the bounded details limit or lack source identities. Move to another saved window.")
            }
    }
    private func observe(_ next: ChatSavedActivityContext) {
        guard liveContext != next else { return }
        epoch &+= 1; liveContext = next; target = nil; unavailable = false
    }
}

struct ChatPaneView: View {
    let project: String
    // Stable from the first default-transcript mount, including before the
    // optional saved-history projection is ready. No per-token observation.
    @State private var savedHistoryOwner = ChatHistoryOwnerBox()
    @State private var showingMissionChecks = false
    @State private var savedHistoryPresentation: ChatHistoryPresentation? = nil
    @State private var savedActivityTarget: ChatSavedActivityTarget?
    @State private var savedActivityLiveContext: ChatSavedActivityContext?
    @State private var savedActivityEpoch: UInt64 = 0
    @State private var savedActivityUnavailable = false

    private var savedActivityContext: ChatSavedActivityContext {
        .init(chat: ObjectIdentifier(chat), project: project, namespace: chatNamespace,
            provider: chatAgent, account: agentAccount, generation: chat.generation,
            session: chat.sessionID ?? chat.savedHistory?.scope.session, privacy: privacyMode,
            checkScope: chat.checkScopeID, pick: pick)
    }
    private var openAppKitSavedActivity: ([CommandemChat.ChatMessage], UUID) -> Void {
        let expected = savedActivityContext, epoch = savedActivityEpoch
        return { rows, initialID in
            guard savedActivityLiveContext == expected, savedActivityContext == expected,
                  savedActivityEpoch == epoch, savedActivityTarget == nil,
                  privacyMode == .standard else { return }
            guard let fragment = SavedToolDetails.Fragment(messages: rows, initialRecordID: initialID) else {
                savedActivityUnavailable = true
                return
            }
            savedActivityTarget = ChatSavedActivityTarget(context: expected, fragment: fragment)
        }
    }
    private var savedActivityPresentation: some View {
        ChatSavedActivitySheetPresenter(context: savedActivityContext,
            liveContext: $savedActivityLiveContext, epoch: $savedActivityEpoch, target: $savedActivityTarget, unavailable: $savedActivityUnavailable)
    }

    #if DEBUG
    @Environment(\.matrixSuggestionHostFixture) private var matrixHostFixture

    func observeMatrixSeedOwnerForTesting(_ owner: CommandemChat) {
        matrixHostFixture?.observeBinding(owner, pane: self)
    }
    #endif

    /// The rate-limit banner's icon/label/colour.
    ///
    /// EXTRACTED, not restyled: this was an inline tuple-returning closure
    /// inside an already-enormous view body, and the file sat close enough to
    /// the type checker's budget that one more argument at the transcript call
    /// site tipped it into "unable to type-check this expression in reasonable
    /// time". Pulling the string/branch work out of the body restores the
    /// headroom -- and makes the wording testable, which it was not before.
    static func rateLimitBanner(severity: CommandemChat.RateLimit.Severity,
                                pctPrefix: String, hasPct: Bool,
                                window: String, resetStr: String)
        -> (icon: String, label: String, color: Color) {
        switch severity {
        case .blocked:
            return ("exclamationmark.triangle.fill",
                    "rate limited · \(pctPrefix)\(window)\(resetStr)", .red)
        case .warning:
            // "76% of weekly limit · resets in 1d 4h (Sun 8:00 AM)"
            let base = hasPct ? "\(pctPrefix)\(window)" : "approaching \(window)"
            return ("exclamationmark.circle", "\(base)\(resetStr)", .orange)
        default: // .overage
            return ("bolt.fill", "on overage · \(pctPrefix)\(window)\(resetStr)", .orange)
        }
    }

    /// Whether the header's `.headroom` notice ("Usage needs your attention")
    /// should appear, once the composer's own inline usage indicator is
    /// accounted for.
    ///
    /// Owner report (2026-10-3x): "the 'usage needs your attention' notice
    /// seems kinda redundant if we have usage notices within the message
    /// input area." `composerWeeklyQuotaVisible` must be computed with the
    /// EXACT SAME predicate the composer's own meter renders on
    /// (`ComposerWeeklyQuotaPresentation.select(...) != nil`, the gate
    /// `ComposerWeeklyQuotaMeter.body` itself uses) so the header and the
    /// composer can never disagree about whether a weekly-quota value is
    /// showing. The remaining legacy exclusivity (an active quota hold or a
    /// pending limit-resume already masks headroom) and the raw rate-limit
    /// read are unchanged; this only adds one more suppressing condition.
    /// EXTRACTED for the same reason as `rateLimitBanner` above: pure and
    /// testable without a live chat/usage fetch.
    static func headerHasHeadroom(hasNonSilentRateLimit: Bool, quotaHoldActive: Bool,
                                  limitResumeActive: Bool, composerWeeklyQuotaVisible: Bool) -> Bool {
        !quotaHoldActive && !limitResumeActive && !composerWeeklyQuotaVisible && hasNonSilentRateLimit
    }

    let model: CommandemModel
    // chat is owned by ProjectDetailView (persists across tab
    // switches); the view is recreated on every tab toggle but the
    // session + transcript are not.
    var chat: CommandemChat
    @Binding var mode: String
    @Binding var chatModel: String
    @Binding var chatEffort: String
    @Binding var chatAgent: String
    @Binding var chatWorkbench: Bool
    @Binding var pick: SessionPick
    // Bumped when the user explicitly asks for a session (History, the session
    // graph). Part of chatKey so re-selecting the session a project is ALREADY
    // pinned to still counts as a change and actually reloads.
    @Binding var reloadNonce: Int
    /// Bumped by the app-level Cmd+F hidden button; opens the find bar (see
    /// ProjectViewState.findRequest's doc comment for why it's a counter).
    @Binding var findRequest: Int
    /// Window-owned navigation keeps pane composition intact when another pane
    /// already shows the same project's Roadmap. Snapshot and isolated call
    /// sites may omit it and use the legacy primary-state fallback.
    var openRoadmapRef: ((TranscriptDoc.RoadmapRef) -> Void)? = nil
    /// Opens an "All projects" find result (project, source/agent, session
    /// id); nil in snapshot/test call sites, which have no window
    /// selection to switch.
    var onOpenCrossSearchResult: ((String, String, String) -> Void)? = nil

    // Global chat-appearance prefs (Settings). @AppStorage so the
    // bubbles re-render the instant a pref changes.
    @AppStorage(ChatAppearancePrefs.colorKey) var bubbleColorName = "Blue"
    @AppStorage(ChatAppearancePrefs.designKey) var fontDesignName = "System"
    @AppStorage(ChatAppearancePrefs.sizeKey) var fontSizeName = "100"
    // U2 global transcript values (TranscriptLookPrefs): read here, handed to
    // both renderers as ONE environment value. Never written from this pane.
    @AppStorage(TranscriptLookPrefs.familyKey) var transcriptFamilyRaw = ""
    @AppStorage(TranscriptLookPrefs.lineSpacingKey) var transcriptLineSpacingRaw = ""
    @AppStorage(TranscriptLookPrefs.wrapCodeKey) var transcriptWrapCode = false
    @AppStorage(TranscriptLookPrefs.densityKey) var transcriptDensityRaw = ""
    // Design review 11/14: the structural look and the colour level. Read here
    // and handed to BOTH renderers inside the same environment value, so the
    // settled document and the live SwiftUI rows cannot disagree.
    @AppStorage(TranscriptLookPrefs.userFillKey) var transcriptUserFillRaw = ""
    @AppStorage(TranscriptLookPrefs.agentFillKey) var transcriptAgentFillRaw = ""
    @AppStorage(TranscriptLookPrefs.measureKey) var transcriptMeasure = TranscriptLookPrefs.chatDefaultMeasure
    @AppStorage(TranscriptLookPrefs.columnKey) var transcriptColumnRaw = ""
    @AppStorage(TranscriptLookPrefs.colourKey) var transcriptColourRaw = ""
    @Environment(\.colorScheme) private var paneColorScheme
    @ThemeGeneration private var paneThemeGeneration
    var transcriptLook: TranscriptLookPrefs.Values {
        .init(familyRaw: transcriptFamilyRaw, lineSpacingRaw: transcriptLineSpacingRaw,
              wrapCode: transcriptWrapCode, densityRaw: transcriptDensityRaw,
              userFillRaw: transcriptUserFillRaw, agentFillRaw: transcriptAgentFillRaw,
              measure: transcriptMeasure, columnRaw: transcriptColumnRaw,
              colourRaw: transcriptColourRaw)
    }
    /// The composer's top edge, in the chat look's own tone (a computed property: the pane body is at the
    /// type checker's ceiling).
    private var composerEdge: TranscriptComposerEdge {
        TranscriptComposerEdge(palette: transcriptLook.colour == .off ? nil : transcriptPalette)
    }
    /// Colour tokens for the live rows, resolved for this pane's appearance.
    var transcriptPalette: TranscriptPalette {
        _ = paneThemeGeneration
        return TranscriptPalette.current(dark: paneColorScheme == .dark, accentName: composerAccentName)
    }
    // Sender-name header (Settings > Chat). Threaded to the transcript so the
    // SwiftUI live rows honor it EXACTLY like the settled document renderer --
    // the fix for names showing on old messages but not the newest ~6.
    @AppStorage(ChatAppearancePrefs.senderKey) var chatShowSender = true
    // Control density (Settings > Appearance): sizes the composer controls +
    // the per-message action bars. Observed here so a change re-renders the
    // pane; the transcript/rows receive it as a threaded VALUE.
    @AppStorage(ControlDensityPrefs.key) var controlDensityName = ControlDensityPrefs.defaultName
    @AppStorage(ChatAppearancePrefs.speedKey) private var animationSpeed = "Normal"
    @AppStorage(ChatBackgroundCatalog.key) private var chatBackground = "none"
    // IsolatedHost starts a new SwiftUI environment. These values explicitly
    // bridge appearance/accent into the isolated composer so a light palette
    // cannot retain dark AppKit picker styling (caught by the theme snapshots).
    @AppStorage(ThemePrefs.modeKey) var composerAppearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) var composerAccentName = "system"
    @ThemeGeneration var composerThemeGeneration
    // Flagged-message handling (global, like claude's "switch models when a
    // message is flagged"): when on, a turn the safety system declines
    // auto-retries on the fallback model; when off, the flag banner offers
    // a one-click retry. The fallback defaults to opus (most capable).
    @AppStorage("commandem.switchModelOnFlag") var switchOnFlag = false
    @AppStorage("commandem.flagFallbackModel") var flagFallbackModel = "opus"
    // The Full-auto autonomy tier (Settings). Baked into the spawned claude's
    // --disallowedTools/--settings, so it's part of the session identity in
    // bypassPermissions mode (chatKey): changing it re-wraps EVERY live Full-
    // auto conversation (restart + resume), not just new ones.
    // Unset reads as guarded, like the launch path; the per-agent tier joins the identity below.
    @AppStorage(ChatAutonomyPrefs.key) var chatAutonomy = ChatAutonomyPrefs.defaultTier
    // The arm toggles are ALSO baked into the spawned claude's --disallowedTools/
    // --settings, so they belong in the session identity (chatKey) just like
    // autonomy: flipping either in Settings restarts+resumes the live session so
    // the new wall wraps it, instead of silently waiting for the next project
    // switch to respawn the proxy.
    @AppStorage("commandem.chatAllowElevated") var chatAllowElevated = false
    @AppStorage("commandem.chatAllowOverride") var chatAllowOverride = false

    /// Height of the isolated composer, reported from AppKit. Only used when
    /// composer isolation is armed; the fill-only IsolatedHost contract cannot
    /// serve a subtree that must size itself, so the height travels out as a
    /// NUMBER and back in as a definite frame.
    @State var composerHeight: CGFloat = 132
    // Passed as a Binding to the small background leaf, not captured in an
    // IsolatedHost key or read by the streaming pane's body.
    @State var composerFocused = false

    // didSet (not a view modifier) so this fires for every assignment site
    // below AND future ones, regardless of which composer-isolation branch
    // is active: editing the draft while an "ask"-mode demotion countdown
    // is pending cancels it (CLAUDE.md spec). A no-op the overwhelming
    // majority of the time (chat.pendingDemotion is nil unless a countdown
    // banner is actually showing), so this adds no per-keystroke cost
    // beyond the dictionary-free property read.
    @State var draft = "" {
        didSet {
            if !draft.isEmpty, chat.pendingDemotion != nil { chat.cancelPendingDemotion() }
            // A plain flag (no preference, no publish): the automatic account
            // switch must not fire while the owner has text in the composer.
            let has = !draft.isEmpty
            if chat.composerHasDraft != has { chat.composerHasDraft = has }
        }
    }
    // The exact text OptionDraftMerge last wrote into `draft` as the one
    // managed options-multi selection block (nil = nothing currently
    // managed). See applyOptionsSelection (ChatTranscriptViews.swift) and
    // OptionDraftMerge.swift for the merge itself.
    @State var optionDraftManagedBlock: String? = nil
    // Editable, opt-in replacement for a quota-held burst. The original sends
    // remain in CommandemChat until submit atomically consumes the exact ids,
    // so closing the pane, a reset firing, or cancelling can never lose work.
    @State var heldBurstPreview: CommandemChat.HeldBurstMerge?
    @State var heldBurstOriginalDraft = ""
    @State var heldBurstOriginalRewind: Int?
    @State var heldBurstSuppressedFingerprint = ""
    // Set only by the explicit Agent-menu handoff action. A normal provider
    // switch continues restoring that provider's isolated session lane.
    @State var pendingAgentHandoff: CrossAgentHandoff.Pending?
    // The reviewed Matrix bridge stays local to this pane until the user
    // either seals selected sources into an editable draft or chooses Start
    // clean. It is never persisted with the normal composer draft.
    @State var matrixBridgePreview: MatrixBridgePreview.Pending?
    @State var matrixSuggestionEvidence: SuggestionProducerEvidence?
    @State var transitionSuggestionEvidence: SuggestionProducerEvidence?
    @State var nudgeEvidence: SuggestionProducerEvidence?
    @State var qualityEvidence: SuggestionProducerEvidence?
    // Bumped whenever something LOADS the composer (an option chip, a
    // "copy to composer"). ComposerField focuses on any focusKey CHANGE,
    // so folding this into the key makes a tap leave the caret in the
    // field -- press Enter to send, no second click (owner request).
    @State var composerFocusNonce = 0
    @State var draftSaveTask: Task<Void, Never>?
    // The composer's Quick Actions popover (QuickActionsMenu.swift). Lives
    // here (not local to the button view) so typing "/" at the start of an
    // empty draft -- handled in composerBox, ChatComposerViews.swift -- can
    // open it too, the same way a tapped chip bumps composerFocusNonce.
    @State var quickActionsOpen = false
    // Cheaper-model nudge (composer): a quiet, dismissible chip that appears
    // when the FREE `commandem complexity` estimator judges the draft simpler
    // than the current model/effort. State is pane-local (no shared cross-row
    // state); draft edits debounce into ONE estimate. Toggleable via the
    // AppStorage key -- no Settings row yet (a later pass can add one).
    @AppStorage("commandem.chatModelNudge") var modelNudgeEnabled = true
    @State var modelNudge: ChatModelNudge.Suggestion?
    @State var nudgeTask: Task<Void, Never>?
    // The trimmed draft a dismiss applies to: while the live draft matches, the
    // nudge stays hidden (a dismiss sticks until the draft changes materially).
    @State var nudgeDismissedDraft: String = ""
    // Provider-neutral and local: one debounced `commandem complexity` call,
    // a quiet warning, and an exact-draft dismissal. It never disables Send.
    @State var promptQualityWarning: ChatPromptQuality.Warning?
    @State var promptQualityTask: Task<Void, Never>?
    @State var promptQualityDismissedDraft: String = ""
    // Set when the user picks "Edit & rewind to here" on a message: the
    // 1-based user-message index to rewind the session to BEFORE on the next
    // send. Cleared after that send (or a fresh compose).
    @State var rewindBeforeIndex: Int?
    // A pane-local frozen sender snapshot; paging may prepend older entries,
    // but live transcript changes never reindex an in-progress recall.
    @State var historyIndex: Int?
    @State var historyStash: String = ""
    @State var historyEntries: [ComposerRecallHistory.Entry] = []
    @State var historySnapshotBinding = ""
    @State var historyRecallRequest: UUID?
    @State var historyRecallExpectedDraft: String?
    @State var historyRecallTask: Task<Void, Never>?
    // Find-in-chat state: the visible find bar, the query, the current
    // match index, and the message id to scroll to (watched inside the
    // ScrollViewReader so navigation re-centers the match). The magnifier
    // button that opened this was dropped as collateral damage of the
    // 2026-08-19 header-telemetry extraction (3c67a91e7); restored
    // 2026-10-10 alongside the cross-conversation scopes below.
    @State var showFind = false
    @State var findQuery = ""
    // Focuses the query field the instant find opens -- by button or by
    // Cmd+F -- so a keyboard open is immediately typeable, not an extra
    // click away.
    @FocusState var findFieldFocused: Bool
    // "This conversation" (the original, local, in-memory match/scroll
    // behavior) vs. "This project" / "All projects", which shell out to
    // `chatsearch` -- the CLI's existing cross-project full-text search,
    // now reachable from inside a conversation instead of only the command
    // palette's `?` scope.
    @State var findScope: ChatFindScope = .conversation
    @State var crossSearchResults: [CommandemChatsearch.ProjectResult] = []
    @State var crossSearching = false
    @State var crossSearchTask: Task<Void, Never>?
    // "Files touched this session" popover (the differentiator vs VS Code's
    // weak file navigation from chat).
    @State var showFiles = false
    @State var findIndex = 0
    @State var findScrollTarget: UUID?
    // Tracks the project this view's @State was loaded for. With the
    // freeze fix, ChatPaneView persists across project switches (no
    // more `.id(p.name)`) instead of being torn down. So per-project
    // @State (draft text, showAllHistory toggle, expanded tool rows)
    // has to be migrated by hand when `project` changes. This anchor
    // is the OLD project — captured here so we can flush its unsent
    // draft synchronously before swapping in the new project's state.
    @State private var loadedDraftKey: String = ""
    // pendingImages now lives on `chat` (the per-project model that
    // outlives this view) so an async drop/paste completion can't be
    // lost on a tab switch. Accessed as chat.pendingImages below.
    @State var sessions: [CommandemSessions.SessionInfo] = []
    // Identity that owns `sessions`. The pane survives provider/project
    // rebinds, so the rows need their own provenance; otherwise retaining rows
    // during a refresh can briefly present Claude history in a Codex menu.
    @State private var sessionsIdentity = ""
    @State var agentAccount = "default"
    // Presentation only: active selection is separate from a failed occurrence.
    @State private var agentSetupLiveContext: ChatAgentSetupContext?
    @State private var agentSetupEpoch: UInt64 = 0
    @State private var agentSetupTarget: ChatAgentSetupTarget?
    @State private var dismissedAgentSetup: AgentSetupIdentity.Invitation?
    @State var agentAccounts: [AgentAccountProfiles.Account] = [.init(name: "default", managed: false)]
    // A Profile choice made during a live turn applies at the first idle edge.
    // Keep the running identity honest until then: changing agentAccount
    // immediately would relabel a turn that is still using the old CODEX_HOME.
    @State private var pendingAgentAccount: String?
    // Set when a TAB/PROJECT switch (not the user) moves agentAccount, so the
    // account onChange below does not re-resolve the session pick. Two tabs on
    // different Profiles (default vs a named codex account) made every switch
    // look like an in-conversation account change: the stale handler built a
    // key from the tab being left plus the new account, found nothing, fell
    // back to "New conversation" and cleared a 44-message transcript (owner
    // 2026-10-08). The arriving tab's pick is already loaded by its own state.
    @State private var accountMovedBySwitch = false
    @State private var pendingAgentAccountClearsOverride = false
    @State private var activeWorkModeID = ""
    @State private var loadoutStaging = LoadoutStaging()
    /// Agent and privacy picks made during a running turn (see PaneChangeStaging).
    @State private var paneStaging = PaneChangeStaging()
    // The (agent, model, effort) triple queueModelSwitch() last considered
    // SETTLED -- i.e. not itself the side effect of an agent switch. chatAgent's
    // own didSet (ChatPrefs.swift) reassigns chatModel AND chatEffort to the new
    // agent's own remembered values, synchronously, every time the agent changes
    // -- so `.onChange(of: chatModel)`/`.onChange(of: chatEffort)` both fire as
    // an unavoidable side effect of a plain agent switch, with no way to tell
    // "the user picked a new model" from "the agent switch just loaded one".
    // 2026-09-26: this produced a real, reproducible symptom -- switching TO
    // Codex showed "Model set to Opus" (Claude's OLD model), and the reverse
    // showed "Model set to gpt-5.6-sol" -- because the switch armed
    // pendingModelSwitch and queued a restart for a model the user never chose.
    // FIX: snapshot the full triple the first time EITHER onChange notices
    // chatAgent has moved past what was last settled; this absorbs BOTH
    // sibling properties' onChange firings for the SAME switch regardless of
    // which one SwiftUI happens to fire first (race-safe: whichever fires
    // first snapshots the full new triple, so the other sees no further
    // mismatch on its own dimension and also settles silently).
    @State var settledModelWatch: (project: String, agent: String, model: String, effort: String)?
    @State var privacyMode: PrivacyMode = .standard
    @State private var privacyPreview = PrivacyPreviewState()
    // Explicit per-pane spoken conversation. It never persists or crosses a
    // project switch; recognition only fills the draft and the user still owns
    // the Send action.
    @State var spokenTurnLoop = false
    @State var spokenListenTrigger = 0
    @State private var workbenchInfo: CommandemWorkbench.Info?
    @State private var workbenchBusy = false
    // Profile-scoped Claude usage (commandem usage --account sums that
    // Profile's history across registered projects) backing the quota chips.
    // Refreshed on identity changes and whenever that live chat reports a
    // rate-limit event.
    @State var usage: CommandemUsage.Report?
    // In-flight handle for the rate-limit-driven usage refresh, so a new
    // fetch cancels the previous one (no last-writer-wins on stale data).
    // Non-private: the on-demand exact-% refresh (ChatComposerViews extension)
    // reuses it to cancel a pending fetch.
    @State var usageFetchTask: Task<Void, Never>?
    // True while `usage --refresh` is harvesting the EXACT % (a brief self-run
    // terminal session, ~30s) so the ring menu can show progress + disable.
    @State var refreshingUsage = false
    // Whether the quota-detail popover (both windows + resets) is open.
    @State var showUsageDetail = false
    // Codex's OWN quota report (CodexQuotaReader.shared, reused unchanged --
    // see CodexQuotaIndicator.help). Mirrors `usage` above: fetched on mount/
    // identity change so the status strip's hover tooltip already has data
    // the first time the user hovers, matching Claude's own behavior rather
    // than requiring a click first. CodexQuotaIndicator keeps its OWN copy +
    // its own 30s poll while its popover is open; this is a second, lighter
    // subscriber to the SAME cached actor, not a fork of its fetch logic.
    @State var codexQuota: CodexQuotaReport?
    // Which tool rows are expanded (by message id) - collapsed by
    // default so big tool output never floods the transcript. Stays
    // pane-owned @State (the project-switch reset below clears it);
    // each row receives only its OWN membership as a Bool, so one row
    // toggling doesn't re-render the others.
    @State var expandedTools: Set<UUID> = []
    // showAllHistory clamps the rendered historical buffer (the clamp
    // logic itself lives in ChatTranscriptView's shared statics; find-in-
    // chat needs the same view of it here). User can click the banner
    // to expand. Resets per project visit -- "show all" is a
    // deliberate per-conversation action, not a global preference.
    @State var showAllHistory = false
    // Jump-to-latest pill state. chatScrolledUp flips only at the bottom
    // boundary (a rare re-render, not per-tick); bumping chatJumpToken tells the
    // AppKit transcript to scroll to the newest message.
    @State private var chatScrolledUp = false
    /// The isolated bottom bar's reported height (IsolatedHost is fill-only;
    /// the height travels out as a number -- the arm-F plumbing). 34 is the
    /// bar's resting height; the first report corrects it.
    @State var composerBarHeight: CGFloat = 34
    @State private var chatJumpToken = 0
    // displayedMessages mirrors ChatTranscriptView's painted slice for
    // findStep (which must know whether a match is clamped away).
    var displayedMessages: [CommandemChat.ChatMessage] {
        ChatTranscriptView.displayedMessages(messages: chat.messages,
                                             showAll: showAllHistory)
    }

    var models: [String] {
        ChatProviderModels.models(for: chatAgent, selected: chatModel,
                                  account: agentAccount)
    }
    // Provider-aware: codex offers the vendor's model_reasoning_effort
    // vocabulary, gemini only "default" (no verified effort control). Rides
    // composerIsolationKey, so an agent switch reassigns the menu (395.1).
    var efforts: [String] {
        ChatProviderModels.efforts(for: chatAgent, model: chatModel,
                                   account: agentAccount)
    }

    /// The chat namespace this pane is showing: the pane's own key, or a chat
    /// tab under it (Mission 662). Every per-conversation preference is keyed
    /// by this.
    var chatNamespace: String {
        chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
    }

    var activeSessionPreferenceKey: String {
        let base = chatNamespace
        return AgentAccountPrefs.sessionPreferenceKey(base, agent: chatAgent,
                                                       account: agentAccount)
    }

    // internal (not private): ChatActions' restartOnCurrentSettings resumes by it.
    var effectiveResume: String? {
        if chat.checkScopeID != nil { return nil } // the Go scope owns its actual session resume
        guard !privacyMode.usesEphemeralRetention else { return nil }
        // Shared with the launch pass; saved live sessions are provider-owned.
        return CommandemChat.resumeID(agent: chatAgent, pick: pick, project: project,
                                      preferenceKey: activeSessionPreferenceKey)
    }

    private var transcriptPresentationIdentity: ChatTranscriptPresentationIdentity {
        .init(project: project, provider: chatAgent, selection: pick, reloadNonce: reloadNonce,
              paneKey: ChatRegistry.isChatTabKey(chatNamespace) ? chatNamespace : "")
    }

    static func providerSafeSessionLabel(agent: String, pick: SessionPick,
                                         effectiveResume: String?) -> String {
        if agent.hasPrefix("api:") { return "Pane conversation" }
        switch pick {
        case .auto: return "Most recent"
        case .fresh: return "New conversation"
        case .resume(let id):
            // Legacy unqualified picks belong to Claude. If one survives a
            // provider transition, effectiveResume already refuses to send it
            // to the other provider; keep the header equally truthful.
            guard agent == "claude" else {
                return effectiveResume.map {
                    "\(ChatAgentPrefs.label(agent)) session " + $0.prefix(8)
                } ?? "Most recent"
            }
            return "Session " + id.prefix(8)
        case .providerResume(let provider, let id):
            guard provider == agent else {
                return effectiveResume.map {
                    "\(ChatAgentPrefs.label(agent)) session " + $0.prefix(8)
                } ?? "Most recent"
            }
            return "\(ChatAgentPrefs.label(provider)) session " + id.prefix(8)
        }
    }

    var sessionLabel: String {
        if chat.checkScopeID != nil { return "Isolated Mission chat" }
        if privacyMode.usesEphemeralRetention { return privacyMode.label }
        return Self.providerSafeSessionLabel(agent: chatAgent, pick: pick,
                                             effectiveResume: effectiveResume)
    }

    // Identity of the conversation this pane drives. Must be
    // REPRODUCIBLE across re-binds so the start task reattaches to
    // the registry's live chat instead of restarting it: every
    // component is either constant (project), persisted per-project
    // (mode), or a stable default (pick=.auto -> "@latest").
    // chatModel/chatEffort are deliberately NOT part of the identity:
    // a mid-session model change is applied LAZILY on the next send
    // (queueModelSwitch), because keying the start task on the model
    // meant touching the picker instantly killed + respawned claude
    // and replayed the whole session -- the "changed the model and
    // the chat reloaded with massive lag" bug.
    private var chatKey: String {
        // The autonomy tier is part of the identity ONLY in bypassPermissions
        // mode, where it changes the spawned claude's --disallowedTools/
        // --settings. Including it means switching "Full auto behavior" in
        // Settings restarts+resumes the session so the new guardrails wrap it --
        // the same reason `mode` is keyed here. Ignored in other modes (no
        // pointless restart).
        // Shared format with the launch resume pass (CommandemChat.controlKey),
        // so a session pre-started at launch reattaches here instead of restarting.
        // The nonce makes an explicit re-selection of the SAME session a real
        // identity change, so .task(id:) fires and the conversation loads.
        // A chat tab is its own conversation even when its project, pick and
        // agent match another tab's (two fresh tabs), so its namespace joins
        // the identity. Pane keys add nothing: their identities, and every
        // running chat's controlKey, stay byte-identical.
        _ = chatAutonomy // keep observing the shared tier; the identity uses this agent's effective tier
        return CommandemChat.paneControlKey(project: project, resume: effectiveResume,
            mode: mode, agent: chatAgent,
            autonomy: ChatAutonomyPrefs.effective(agent: chatAgent, defaults: TestPrefsOverride.defaults),
            allowElevated: chatAllowElevated, allowOverride: chatAllowOverride,
            workbench: chatWorkbench, account: agentAccount, privacyMode: privacyMode,
            namespace: chatNamespace, checkScopeID: chat.checkScopeID, reloadNonce: reloadNonce)
    }

    // The SwiftUI background and native text menus share the same bounded
    // global appearance source and write the same existing Settings keys.
    /// Only the default transcript has a proven memory-only pane witness.
    /// Legacy AppKit/list modes keep their existing controls; this does not
    /// invent a universal owner or inspect executable/history state in a menu.

    private var boundedHistoryTranscript: some View {
    ChatTranscriptView(project: project,
                       chat: chat,
                       bubbleColorName: bubbleColorName,
                       fontDesignName: fontDesignName,
                       fontSizeName: fontSizeName,
                       densityName: ControlDensityPrefs.effective(controlDensityName),
                       showSender: chatShowSender,
                       showAllHistory: showAllHistory,
                       expandedTools: expandedTools,
                       findScrollTarget: findScrollTarget,
                       isResume: effectiveResume != nil,
                       onShowAllHistory: { showAllHistory = true },
                       actions: transcriptRowActions,
                       history: savedHistoryPresentation,
                       navigation: savedHistoryOwner.navigation)
        .equatable()
        // Identity per project: WITHOUT this, a project switch reuses
        // the transcript view instance, so its @State fastFirstPaint
        // survives as FALSE (where the previous project's two-phase
        // paint left it) and the switch frame lays out the full
        // 60-row clamp -- the round-3 fix inverted into a triple
        // paint. Fresh identity re-seeds fastFirstPaint=true, so the
        // critical frame paints 12 rows and the rest lands +120ms
        // (the 2026-07-26 hang capture's 5.8s beacon switch is this).
        .id(project)
        // The optional chat background sits BEHIND the transcript (a
        // sibling layer, outside the Equatable boundary, so it never
        // re-runs the rows). scrollContentBackground(.hidden) lets it
        // show through the ScrollView.
        .scrollContentBackground(.hidden)
        .background(ChatBackgroundView(bg: ChatBackgroundCatalog.byID(chatBackground)))
        // Right-click the transcript to change appearance in context --
        // no trip to Settings. Same @AppStorage keys, so the change is
        // global + persists (and mirrors Settings live).
        .contextMenu { chatAppearanceMenu }
        // GREEDY frame: storm-class-2 discipline applied to the pane
        // stack. Without it, every composer height invalidation (each
        // keystroke re-measures ComposerField) made the pane VStack's
        // prioritize consult the transcript ScrollView's IDEAL length,
        // which re-measures LazyVStack rows through their full padding
        // depth -- the 2026-08-09 stall-detail:Chat capture's
        // ScrollViewLayoutComputer chain (110 samples under
        // RootGeometry). A greedy flex frame answers the stack's
        // definite proposal directly and never consults the content;
        // the transcript re-lays-out only when its bounds truly change.
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    /// One overflow menu for the header actions (ChatHeaderMenu): browse saved
    /// history and Mission checks stay reachable without two stacked links.
    private var chatHeaderOverflowMenu: some View {
        let items = ChatHeaderMenu.items(
            browseAvailable: savedHistoryPresentation?.isAvailable == true,
            browsing: savedHistoryPresentation?.isBrowsing == true,
            hasCheckScope: chat.checkScopeID != nil,
            checksDisabled: privacyMode.usesEphemeralRetention)
        return Menu {
            ForEach(items, id: \.id) { item in
                Button(item.title) {
                    if item.id == "browse" { browseSavedHistoryFromOptionalRenderer() }
                    else { showingMissionChecks = true }
                }.disabled(!item.enabled)
            }
        } label: {
            Image(systemName: "ellipsis.circle")
                .foregroundStyle(.secondary) // neutral like its neighbors; accent is for active state
        }
        .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
        .help("Chat options")
        .accessibilityLabel("Chat options")
        .accessibilityIdentifier("chat.check.open")
    }

    private func browseSavedHistoryFromOptionalRenderer() {
        savedHistoryPresentation?.browseSavedHistory()
    }

    private var chatHistoryMenuRoutes: ChatHistoryContextMenu.Routes? {
        guard (!ChatListView.enabled && !AppKitTranscriptView.enabled)
            || savedHistoryPresentation?.isBrowsing == true else { return nil }
        let capturedChat = chat
        let capturedProject = project
        let capturedGeneration = chat.generation
        let owner = savedHistoryOwner
        let findCounter = $findRequest
        return .init(scope: .init(chat: ObjectIdentifier(capturedChat),
                                  project: capturedProject, generation: capturedGeneration),
            isCurrent: { [weak capturedChat, weak owner] in
                guard let capturedChat, let owner,
                      capturedChat.generation == capturedGeneration else { return false }
                return owner.isPresented(chat: capturedChat, project: capturedProject)
            },
            find: { findCounter.wrappedValue &+= 1 }, witness: ObjectIdentifier(owner))
        // The actual jumpToLatest(proxy) callback is merged inside the child's
        // ScrollViewReader. Retiring saved history alone is not a latest jump.
    }

    private var chatAppearanceMenu: some View {
        ContextMenuItems(entries: ChatAppearanceMenu.entries(snapshot: .read()) { action in
            ChatAppearanceMenu.perform(action, openSettings: { model.openSettings(.appearance) })
        })
    }

    /// Keep long Profile identifiers useful in the header without letting one
    /// credential namespace compress the project and conversation labels into
    /// unreadable fragments. The full value remains in the menu and tooltip.
    static func compactHeaderValue(_ value: String, cap: Int = 18) -> String {
        guard value.count > cap, cap > 1 else { return value }
        return String(value.prefix(cap - 1)) + "…"
    }

    enum ProfileSwitchDecision: Equatable {
        case unchanged
        case deferUntilIdle
        case applyNow
    }

    static func profileSwitchDecision(current: String, requested: String,
                                      busy: Bool, clearOverride: Bool) -> ProfileSwitchDecision {
        if current == requested && !clearOverride { return .unchanged }
        return busy ? .deferUntilIdle : .applyNow
    }

    /// No "Profile: " prefix (owner, 2026-10-06: the label of a control
    /// sitting next to Loadout/Agent/Model/Effort already identifies itself
    /// by position; the word added nothing a bare name didn't already say).
    /// The control is hidden ENTIRELY while on the default Profile and
    /// nothing is switching (see profileHeaderControl) -- this title is only
    /// reached, for the no-pending case, once there is a non-default name
    /// actually worth showing.
    static func profileHeaderTitle(current: String, pending: String?) -> String {
        guard let pending else { return compactHeaderValue(current) }
        func transitionValue(_ value: String) -> String {
            // Generated OAuth Profile names share this non-distinguishing
            // prefix. Drop it only in the temporary transition label so the
            // scarce header width carries the part that identifies the login.
            let visible = value.hasPrefix("reg-at-") ? String(value.dropFirst(7)) : value
            return compactHeaderValue(visible, cap: 9)
        }
        return "\(transitionValue(current)) → \(transitionValue(pending))"
    }

    private var resolvedActiveWorkModeID: String {
        if !activeWorkModeID.isEmpty { return activeWorkModeID }
        let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        return WorkModeStore.activeID(project: project, paneKey: key) ?? ""
    }

    private var selectedWorkMode: WorkMode? {
        let id = resolvedActiveWorkModeID
        guard !id.isEmpty else { return nil }
        return WorkModeStore.all().first(where: { $0.id == id })
    }

    /// The Loadout trigger retains its existing item list and permission
    /// semantics, showing the active Loadout's name next to the icon when room
    /// allows and falling back to icon-only below the narrow-pane threshold.
    private func loadoutMenuItems() -> [DeferredMenu.Item] {
        var items = Self.loadoutMenuItems(
            workModes: WorkModeStore.all(), currentID: resolvedActiveWorkModeID,
            pendingID: loadoutStaging.pendingID, pane: loadoutPaneSettings) { requestWorkMode($0) }
        if let drifted = driftedWorkMode {
            items += Self.loadoutDriftItems(drifted, update: { updateLoadoutFromPane(drifted) },
                                            revert: { revertToLoadout(drifted) })
        }
        return items
    }

    /// Update and Revert rows offered once the pane drifted from its Loadout.
    static func loadoutDriftItems(_ workMode: WorkMode, update: @escaping () -> Void,
                                  revert: @escaping () -> Void) -> [DeferredMenu.Item] {
        var items: [DeferredMenu.Item] = [.separator]
        if !workMode.builtIn { items.append(.init(title: "Update \(workMode.name)…", action: update)) }
        items.append(.init(title: "Revert to \(workMode.name)", action: revert))
        return items
    }

    private var loadoutPaneSettings: LoadoutPaneSettings {
        LoadoutPaneSettings(agent: chatAgent, model: chatModel, effort: chatEffort,
                            mode: effectiveAccessMode, account: agentAccount, privacy: privacyMode)
    }

    /// The Loadout applied to THIS pane, when the pane has since drifted from it.
    private var driftedWorkMode: WorkMode? {
        let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        guard TestPrefsOverride.defaults.string(forKey: WorkModeStore.paneActiveKey(key)) != nil,
              let applied = selectedWorkMode, applied.supportsPaneApplication,
              !applied.changes(from: loadoutPaneSettings).isEmpty else { return nil }
        return applied
    }

    private func updateLoadoutFromPane(_ workMode: WorkMode) {
        let now = loadoutPaneSettings
        let changes = workMode.changes(from: now)
        guard !changes.isEmpty else { return }
        let alert = NSAlert()
        alert.messageText = "Update \(workMode.name)?"
        alert.informativeText = LoadoutDrift.updatePrompt(name: workMode.name, changes: changes)
        alert.addButton(withTitle: "Update")
        alert.addButton(withTitle: "Cancel")
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        var custom = WorkModeStore.custom()
        guard let i = custom.firstIndex(where: { $0.id == workMode.id }) else { return }
        custom[i] = workMode.updated(from: now)
        WorkModeStore.saveCustom(custom)
        NotificationCenter.default.post(name: .commandemWorkModeChanged, object: workMode.id)
        chat.notice = "\(workMode.name) updated."
    }

    private func revertToLoadout(_ workMode: WorkMode) {
        if chat.busy {
            let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            loadoutStaging.stage(workMode, key: key)
            chat.notice = "Revert to \(workMode.name) set. Applies on your next message."
        } else {
            applyWorkModeToPane(workMode)
        }
    }

    private func saveCurrentSetupAsLoadout() {
        let alert = NSAlert()
        alert.messageText = "Save current setup as a Loadout"
        alert.informativeText = "Saves this chat's agent, model, effort, access, account and privacy."
        let field = NSTextField(frame: NSRect(x: 0, y: 0, width: 260, height: 24))
        field.placeholderString = "Loadout name"
        alert.accessoryView = field
        alert.addButton(withTitle: "Save")
        alert.addButton(withTitle: "Cancel")
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        let name = field.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty else { return }
        let saved = WorkMode.saved(name: name, from: loadoutPaneSettings)
        WorkModeStore.saveCustom(WorkModeStore.custom() + [saved])
        NotificationCenter.default.post(name: .commandemWorkModeChanged, object: saved.id)
        chat.notice = "Saved Loadout \(saved.name)."
    }

    private func handleLoadoutShortcut(_ note: Notification) {
        let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        guard let info = note.userInfo, info["namespace"] as? String == key,
              let command = info["command"] as? String,
              let target = LoadoutCycle.target(
                command: command, modes: WorkModeStore.all(),
                currentID: loadoutStaging.pendingID ?? resolvedActiveWorkModeID) else { return }
        requestWorkMode(target)
        if loadoutStaging.pendingID == nil { chat.notice = "Loadout \(target.name) applied." }
    }

    /// Never disabled: a Loadout picked mid-turn is staged, not refused.
    static func loadoutMenuItems(workModes: [WorkMode], currentID: String, pendingID: String?,
                                 pane: LoadoutPaneSettings? = nil,
                                 pick: @escaping (WorkMode) -> Void) -> [DeferredMenu.Item] {
        workModes.map { workMode in
            let staged = workMode.id == pendingID
            let detail = pane.map { workMode.menuDetail(changesFrom: $0) } ?? workMode.menuDetail()
            return DeferredMenu.Item(
                title: "\(workMode.name) · \(detail)" + (staged ? " (next message)" : ""),
                checked: workMode.id == (pendingID ?? currentID)) { pick(workMode) }
        }
    }

    private func requestWorkMode(_ workMode: WorkMode) {
        let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        switch loadoutStaging.pick(workMode, currentID: resolvedActiveWorkModeID,
                                   busy: chat.busy, key: key) {
        case .applyNow: applyWorkModeToPane(workMode)
        case .staged: chat.notice = "Loadout \(workMode.name) set. Applies on your next message."
        case .unchanged: break
        case .refused:
            chat.notice = "This Loadout controls global workers. Apply it using Global defaults in Loadouts."
        }
    }

    private func settleStagedWorkMode() {
        let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        guard let id = loadoutStaging.settle(busy: chat.busy, key: key),
              let workMode = WorkModeStore.all().first(where: { $0.id == id }) else { return }
        applyWorkModeToPane(workMode)
    }

    var composerLoadoutIdentity: String {
        resolvedActiveWorkModeID + "|" + activeWorkModeName + (driftedWorkMode != nil ? "|modified" : "")
    }

    static let loadoutLabelMinAvailableWidth: CGFloat = 132

    static func loadoutChipTitle(workModeName: String?, availableWidth: CGFloat, modified: Bool = false) -> String? {
        guard let name = workModeName, !name.isEmpty, name != "Loadout",
              availableWidth >= loadoutLabelMinAvailableWidth else {
            return nil
        }
        let budget = availableWidth - 60
        let maxChars = min(24, max(6, Int((budget - 34) / 6.8)))
        guard modified else { return compactHeaderValue(name, cap: maxChars) }
        // Truncate the name, never the suffix that says the pane drifted.
        return LoadoutDrift.chipTitle(name: compactHeaderValue(name, cap: max(4, maxChars - 11)), modified: true)
    }

    @ViewBuilder func loadoutHeaderControl(availableWidth: CGFloat = 500) -> some View {
        let density = ControlDensityPrefs.effective(controlDensityName)
        let modified = driftedWorkMode != nil
        let tip = "Loadout: \(activeWorkModeName)\(modified ? " (modified)" : ""). Switch agent, model, effort, account and tool permissions together. Right-click for Loadout Settings."
        if let label = Self.loadoutChipTitle(workModeName: selectedWorkMode?.name, availableWidth: availableWidth, modified: modified) {
            DeferredMenu(
                title: label,
                symbolName: "slider.horizontal.3",
                accessibilityLabel: "Loadout: \(activeWorkModeName)",
                tint: ComposerChip.foreground,
                density: density,
                toolTip: tip,
                contextItems: {
                    [.init(title: "Save Current Setup as Loadout…") { saveCurrentSetupAsLoadout() },
                     .init(title: "Loadout Settings…") { model.openSettings(.loadouts) }]
                }) {
                loadoutMenuItems()
            }
            .fixedSize()
            .composerChip()
            .help(tip)
        } else {
            DeferredMenu.rowIcon(
                symbolName: "slider.horizontal.3",
                accessibilityLabel: "Loadout: \(activeWorkModeName)",
                tint: ComposerChip.foreground,
                density: density,
                toolTip: tip,
                contextItems: {
                    [.init(title: "Save Current Setup as Loadout…") { saveCurrentSetupAsLoadout() },
                     .init(title: "Loadout Settings…") { model.openSettings(.loadouts) }]
                }) {
                loadoutMenuItems()
            }
            .frame(width: ComposerRowIcon.hitSide(density: density),
                   height: ComposerRowIcon.hitSide(density: density))
            .help(tip)
        }
    }

    var effectiveAccessMode: String {
        chat.effectiveAccessMode(fallback: mode, agent: chatAgent)
    }

    func accessBadgeControl() -> some View {
        let density = ControlDensityPrefs.effective(controlDensityName)
        let currentMode = effectiveAccessMode
        let badge = ChatModePrefs.badgeLabel(currentMode, agent: chatAgent)
        let fullLabel = ChatModePrefs.providerLabel(currentMode, agent: chatAgent)
        let tip = "Access: \(fullLabel). Click to change tool access for this chat."
        return DeferredMenu(
            title: badge,
            symbolName: nil,
            accessibilityLabel: "Access: \(fullLabel)",
            tint: ComposerChip.foreground,
            density: density,
            toolTip: tip,
            contextItems: {
                [.init(title: "Security Settings…") {
                    model.openSettings(.security)
                }]
            }) {
            ComposerProviderPill.accessMenuItems(
                agent: chatAgent, mode: $mode, chat: chat, project: project,
                onApplied: { _ in chat.controlKey = chatKey })
        }
        .fixedSize()
        .composerChip()
        .help(tip)
    }

    private var privacyRequest: PrivacyPreviewRequest {
        PrivacyPreviewRequest(commandemPath: model.commandemPath, project: project,
                              agent: chatAgent, account: agentAccount, privacyMode: privacyMode)
    }

    /// SHOW-ONLY-WHEN-NOT-DEFAULT (composer redesign, control-count
    /// reduction item 3): on the common `.standard` privacy mode with no
    /// warning, this pill is a pure duplicate of the "/" menu's own
    /// Permissions section and Settings > Privacy -- both reachable without
    /// it. It reappears the instant there is something to actually read
    /// (a non-default mode, or a preflight warning).
    ///
    /// NEVER shown while the preflight status is unavailable/checking/
    /// failed (coordinator review, 2026-10-20: "Hide the privacy chip when
    /// its state is unavailable/unknown... an ambiguous orange chip at
    /// idle"). An unresolved check is not itself something the user needs
    /// to act on right now -- it is surfaced in full via `.help` and
    /// Privacy Settings regardless, this pill just stops treating "don't
    /// know yet" as equivalent to "needs your attention."
    var privacyHeaderControlVisible: Bool {
        let status = privacyPreview.presentation(for: privacyRequest)
        guard status.availability == .checked else { return false }
        return privacyMode != .standard || status.showsWarning(for: privacyMode)
    }

    func privacyHeaderControl(compact: Bool) -> some View {
        PrivacyPreflightHeader(status: privacyPreview.presentation(for: privacyRequest),
            mode: privacyMode, agent: chatAgent, busy: chat.busy, compact: compact,
            onSelect: { setPrivacyMode($0) }, onSettings: { model.openSettings(.security) })
    }

    /// SHOW-ONLY-WHEN-NOT-DEFAULT (coordinator review, 2026-10-20, overriding
    /// this file's own earlier draft that kept Profile always-visible to
    /// avoid reopening a documented 2026-10-06 regression -- "the owner
    /// missed it the next day" when it was hidden on default then). The
    /// coordinator's explicit instruction applies the SAME reduction here as
    /// privacy/session/workbench: visible only on a non-default account or
    /// mid-switch. The regression risk is RECORDED, not silently dropped --
    /// if it recurs, the fix is reachability (fold a Profile switcher into
    /// the "/" command menu or the merged provider pill), not reverting to
    /// always-visible.
    var profileHeaderControlVisible: Bool {
        agentAccount != "default" || pendingAgentAccount != nil
    }

    @ViewBuilder func profileHeaderControl(compact: Bool) -> some View {
        if AgentAccountProfiles.supports(chatAgent) {
            DeferredMenu(
                title: (compact && pendingAgentAccount == nil) ? ""
                    : ChatPaneView.compactHeaderValue(Self.profileHeaderTitle(
                        current: agentAccount, pending: pendingAgentAccount), cap: 18),
                symbolName: "person.crop.circle",
                accessibilityLabel: pendingAgentAccount.map {
                    "Agent account \(agentAccount), switching to \($0) after the current turn"
                } ?? "Agent account \(agentAccount)",
                tint: ComposerChip.foreground,
                density: ControlDensityPrefs.current,
                contextItems: {
                    [.init(title: "Agent Settings…") {
                        model.openSettings(.agents)
                    }]
                }) {
                    profileMenuItems()
                }
                .fixedSize()
                .composerChip()
            .help(pendingAgentAccount.map {
                "Account \(agentAccount) is running. Switches to \($0) after the current turn."
            } ?? "Account \(agentAccount). Each account has isolated authentication, sessions, settings, and provider metadata. Right-click for Agents & Models Settings.")
        }
    }

    private var agentSetupContext: ChatAgentSetupContext {
        ChatAgentSetupContext(provider: chatAgent, profile: agentAccount,
            commandemPath: model.commandemPath, scopeKey: chatNamespace,
            generation: chat.generation, ownerID: chat.contextOwnerID)
    }

    private var agentSetupPresentation: some View {
        ChatAgentSetupSheetPresenter(context: agentSetupContext,
            liveContext: $agentSetupLiveContext, epoch: $agentSetupEpoch,
            target: $agentSetupTarget, model: model)
    }

    /// Native menus can retain a closure after this view has rebound. Check
    /// live bindings/state before capturing the immutable presentation target.
    /// The scope witness comes from the presenter, never the old closure's
    /// captured project or chat namespace. Opening never applies a Profile.
    private func openAgentSetup(expected: ChatAgentSetupContext, epoch: UInt64) {
        guard agentSetupEpoch == epoch, agentSetupLiveContext == expected,
              expected.provider == chatAgent, expected.profile == agentAccount,
              expected.commandemPath == model.commandemPath,
              expected.generation == chat.generation,
              expected.ownerID == chat.contextOwnerID,
              agentSetupTarget == nil else { return }
        if ChatAgentPrefs.all.contains(expected.provider) {
            agentSetupTarget = ChatAgentSetupTarget(context: expected)
        } else {
            model.openSettings(.agents)
        }
    }

    private static func launchFailureCopy(_ error: String, agent: String) -> (title: String, cause: String)? {
        let detail = error.lowercased()
        let provider = agent == "acp:copilot" ? "Copilot" :
            (ACPPresetAgents.lookup(agent)?.shortName ?? ChatAgentPrefs.label(agent))
        let startTitle = "\(provider) couldn't start"
        if detail.contains("env: node:") && detail.contains("no such file or directory") {
            return (startTitle, "Node.js wasn't found on Commandem's search path.")
        }
        if detail.contains("was not found on commandem's search path")
            || detail.contains("not found in $path") || detail.contains("not found on path")
            || detail.contains("executable file not found") || detail.contains("executable not found") {
            return (startTitle, "The agent executable wasn't found on Commandem's search path.")
        }
        if detail.contains("disconnected during initialize") || detail.contains("failed to launch")
            || detail.contains("failed to start") || detail.contains("could not start")
            || detail.contains("failed to initialize") || detail.contains("couldn't launch")
            || detail.hasPrefix("chat spawn failed:") || detail.hasPrefix("chat: start ") {
            return (startTitle, "The agent stopped before it finished starting.")
        }
        if detail.contains("disconnected") || detail.contains("process exited without a turn result")
            || detail.trimmingCharacters(in: .whitespacesAndNewlines) == "eof" {
            return ("\(provider) disconnected", "The agent closed the connection before the reply finished.")
        }
        return nil
    }

    /// Neutral navigation: lastError alone does not prove an auth failure or
    /// identify its Profile. This action manages the current active selection.
    private func ordinaryChatError(_ error: String, canAct: @escaping () -> Bool = { true }) -> some View {
        let expected = agentSetupContext
        let epoch = agentSetupEpoch
        return VStack(alignment: .leading, spacing: Space.sm) {
            if let failure = Self.launchFailureCopy(error, agent: chatAgent) {
                Text(failure.title).font(.callout.weight(.semibold))
                Text(failure.cause).font(.caption).foregroundStyle(.secondary)
                DisclosureGroup("Details") {
                    Text(error).font(.caption.monospaced()).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .font(.caption)
                .id(error)
            } else {
                Text(error).font(.caption).foregroundStyle(.red)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityLabel("Chat error: \(error)")
            }
            HStack(spacing: Space.sm) {
                Button("Agent setup…") {
                    guard canAct() else { return }
                    openAgentSetup(expected: expected, epoch: epoch)
                }
                    .accessibilityIdentifier("chat.agent-setup")
                    .help("Manage the currently selected agent and active account. This does not retry the failed request.")
                Button("Reconnect") { guard canAct() else { return }; reconnectChat() }
                    .help("Restart the chat session, resuming the latest conversation")
            }
            .font(.caption)
            .buttonStyle(.bordered)
        }
        .padding(.horizontal, Space.sm)
    }

    /// Both the conditional chip and merged picker use the same deferred-switch actions.
    /// The Account submenu: the accounts first, then what a choice means for
    /// new chats, then the sign-in and management entry.
    private func profileMenuItems() -> [DeferredMenu.Item] {
        let expected = agentSetupContext
        let epoch = agentSetupEpoch
        var items: [DeferredMenu.Item] = agentAccounts.map { account in
            DeferredMenu.Item(
                title: account.name + (pendingAgentAccount == account.name ? " (after current turn)" : ""),
                checked: account.name == (pendingAgentAccount ?? agentAccount)) {
                requestAgentAccount(account.name)
            }
        }
        items.append(.separator)
        items.append(.init(title: "New chats", isHeader: true))
        items.append(.init(title: "Use \(agentAccount) as the default for new chats") {
            ProfileDefaultAccountSwitch.select(provider: chatAgent, account: agentAccount, model: model)
        })
        if AgentAccountPrefs.hasOverride(agent: chatAgent, for: project,
            preferenceKey: chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey) {
            let base = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            let inherited = base == project ? AgentAccountPrefs.global(agent: chatAgent)
                : ProfileDefaultAccountSwitch.account(agent: chatAgent, for: project, preferenceKey: project)
            items.append(.init(title: "Use inherited account (\(inherited))") {
                requestAgentAccount(inherited, clearOverride: true)
            })
        }
        items.append(.separator)
        items.append(.init(title: "Account & sign-in…", action: {
            openAgentSetup(expected: expected, epoch: epoch)
        }, toolTip: "Manage the active \(expected.provider) account \(expected.profile). Opening does not start sign-in."))
        return items
    }

    private func requestAgentAccount(_ name: String, clearOverride: Bool = false) {
        switch Self.profileSwitchDecision(current: agentAccount, requested: name,
                                          busy: chat.busy, clearOverride: clearOverride) {
        case .unchanged:
            pendingAgentAccount = nil
            pendingAgentAccountClearsOverride = false
        case .deferUntilIdle:
            pendingAgentAccount = name
            pendingAgentAccountClearsOverride = clearOverride
            model.flash("Account will switch to \(name) after the current turn.")
        case .applyNow:
            applyAgentAccount(name, clearOverride: clearOverride)
        }
    }

    private func applyAgentAccount(_ name: String, clearOverride: Bool = false) {
        let base = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        ProfileDefaultAccountSwitch.commitExplicitAccount(name, agent: chatAgent, project: project,
                                                          preferenceKey: base, clearOverride: clearOverride)
        agentAccount = name
        pick = ChatPickPrefs.pick(
            for: AgentAccountPrefs.sessionPreferenceKey(base, agent: chatAgent, account: name),
            agent: chatAgent)
    }

    /// One target picker above the editor; Loadout and commands share the footer.
    /// Conditional privacy/workbench controls and quiet telemetry stay here.
    /// GeometryReader reads the offered width synchronously; rare conditional
    /// chips can scroll instead of clipping. No token-rate reads belong here.
    var chatContextHeader: some View {
        GeometryReader { geo in
            let width = geo.size.width
            let compact = ComposerStripMetrics.isCompact(width: width)
            ScrollView(.horizontal, showsIndicators: false) {
                // A SAFETY NET under the priority collapse above, not the
                // primary mechanism: the collapse keeps the common case on
                // one screen with no scrolling needed at all, and this
                // guarantees that even a pathological combination (several
                // rare conditional pills visible at once in a tiny pane)
                // scrolls rather than clips -- the SAME overflow idiom this
                // app's own toolbar/tab-strip already uses (ChatTabBarHost).
                HStack(spacing: 8) {
                    AdmiralComposerIdentity(isAdmiral: AdmiralTab.isTab(namespace: chatNamespace)) {
                        ComposerProviderPill(agent: agentPickerBinding, model: $chatModel,
                                             commandemPath: model.commandemPath,
                                             account: agentAccount,
                                             profileItems: AgentAccountProfiles.supports(chatAgent)
                                                 ? { profileMenuItems() } : nil,
                                             canHandoff: chat.hasMessages,
                                             onHandoff: beginAgentHandoff,
                                             onOpenSettings: { model.openSettings(.agents) },
                                             compact: compact,
                                             mode: $mode, chat: chat, commandemModel: model,
                                             onOpenSecuritySettings: { model.openSettings(.security) },
                                             effort: $chatEffort, pendingProfile: pendingAgentAccount,
                                             accountSelection: $agentAccount,
                                             project: project)
                    }
                        .layoutPriority(1)
                    if privacyHeaderControlVisible { privacyHeaderControl(compact: compact) }
                    workbenchControls(compact: true)
                    if pendingAgentAccount != nil {
                        Text("Account queued")
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .help("The selected account will apply after this turn. Open the agent selector to review it.")
                    }
                    if !paneStaging.isEmpty {
                        Text("Change queued")
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .help("The agent or privacy change applies after this turn.")
                    }
                    ComposerChips(
                        chat: chat, model: model,
                        identity: SquadronChatIdentity(address: chat.announceAddress, session: chat.sessionID,
                                                       workbench: chatWorkbench ? workbenchInfo?.dir : nil))
                        .equatable()
                    ComposerControlsCluster(chat: chat, model: model, mode: $mode, pick: $pick,
                                            sessions: sessions.filter { ($0.provider ?? "claude") == chatAgent },
                                            sessionLabel: sessionLabel, chatAgent: chatAgent,
                                            onOpenHistory: {
                                                let key = chat.registryPreferenceKey.isEmpty
                                                    ? project : chat.registryPreferenceKey
                                                ChatRegistry.shared.viewState(project: project, key: key).tab = .history
                                            },
                                            compact: compact)
                        .equatable()
                    // Chat options sits in the chip row, not a corner overlay (a pane banner's trailing
                    // button and the scrollbar collided with it in the live capture).
                    chatHeaderOverflowMenu
                    Spacer(minLength: 6)
                    if !compact {
                        if SeededDemoWorkspace.active {
                            Text("Demo · no provider usage")
                                .font(.caption2).foregroundStyle(.secondary)
                        } else {
                            ComposerWeeklyQuotaMeter(chat: chat, agent: chatAgent,
                                                     claudeUsage: usage, codexQuota: codexQuota,
                                                     claudeDetail: { AnyView(usageDetailPopover) },
                                                     model: model)
                        }
                    }
                    // Quota, text size/zoom, and find all fold into the SAME
                    // glyph's popover (ChatHeaderTelemetry's `extra`) -- the
                    // strip itself shows only the live connection dot + the
                    // compact ctx%/cost readout.
                    ChatHeaderTelemetry(chat: chat, compact: true, extra: { AnyView(overflowDetail) },
                                        agent: chatAgent, claudeUsage: usage, codexQuota: codexQuota)
                }
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .frame(minWidth: width, alignment: .leading)
            }
        }
        .frame(height: ComposerStripMetrics.stripHeight)
        // Cmd+F reaches this chat through FindShortcutController (a local
        // key monitor routing to findRequest). A hidden Button here never
        // fired in the running app, so it was removed rather than kept as
        // dead code.
    }

    /// The telemetry glyph's overflow content (composer redesign, coordinator
    /// review 2026-10-20): quota/usage, the text-size (zoom) control, and
    /// "Find in conversation" -- each previously its own always-visible top-
    /// strip icon, now reachable only via the ONE glyph's click-to-open
    /// popover. Built lazily (only when the popover is open), so this never
    /// adds a subscription to the hot streaming path.
    @ViewBuilder private var overflowDetail: some View {
        Divider()
        Text("Quota").font(.caption.weight(.semibold)).foregroundStyle(.secondary)
        if chatAgent == "claude" {
            usageIndicator
        } else if chatAgent == "codex" {
            CodexQuotaIndicator(commandemPath: model.commandemPath,
                                inputTokens: chat.promptTokens, outputTokens: chat.outputTokens,
                                tokensReported: chat.tokenUsageReported,
                                account: agentAccount, model: model)
        } else {
            Text(ChatHeaderTelemetry.otherAgentTokenLine(agent: chatAgent, input: chat.promptTokens,
                                                         output: chat.outputTokens, reported: chat.tokenUsageReported))
                .font(.caption2).foregroundStyle(.secondary)
                .help("Tokens reported for the latest turn. Subscription quota is not available from this chat connection.")
        }
        Divider()
        HStack {
            Text("Text size").font(.caption).foregroundStyle(.secondary)
            Spacer(minLength: 8)
            appearanceMenu
        }
        Divider()
        Button {
            showFind.toggle()
            if showFind { DispatchQueue.main.async { findFieldFocused = true } } else { findQuery = "" }
        } label: {
            Label("Find in conversation", systemImage: "magnifyingglass")
        }
        .buttonStyle(.plain)
        .help("Find in conversation (⌘F)")
    }

    // Source reads retain the legacy exclusive recovery chain; this does not
    // make previously masked recovery actions eligible.
    private var noticeHeaderSources: [ChatNoticeHeaderEligibility.Source] {
        // Preserve the legacy chain's Observation reads: lower error/generic
        // sources and headroom remain unread while an earlier state masks them.
        // Quota presence was already read independently by the headroom gate.
        let headerHasReconnect = chat.reconnectStatus != nil
        let headerHasLimitResume = !headerHasReconnect && chat.limitResumeController?.pending != nil
        let headerHasQuotaHold = !headerHasLimitResume && chat.quotaHold != nil
        let headerHasError = !headerHasReconnect && !headerHasLimitResume && !headerHasQuotaHold && chat.lastError != nil
        let headerHasGeneric = !headerHasReconnect && !headerHasLimitResume && !headerHasQuotaHold
            && !headerHasError && chat.paneNoticeOccurrence != nil
        // Same windows + the same `select` the composer's own meter renders
        // on (ComposerWeeklyQuotaMeter.body), so the two can never disagree
        // about whether a weekly-quota value is visible in the input area.
        let claudeWindowsForHeadroom = chatAgent == "claude"
            ? ClaudeQuotaPresentation.windows(usage: usage, rateLimit: chat.rateLimit) : []
        let codexWindowsForHeadroom = codexQuota?.presentationWindows(now: Date()) ?? []
        let composerWeeklyQuotaVisible = ComposerWeeklyQuotaPresentation.select(
            agent: chatAgent, claudeWindows: claudeWindowsForHeadroom,
            codexWindows: codexWindowsForHeadroom, hasCodexReport: codexQuota != nil) != nil
        let headerHasHeadroom = Self.headerHasHeadroom(
            hasNonSilentRateLimit: chat.rateLimit.map { $0.severity != .silent } ?? false,
            quotaHoldActive: headerHasQuotaHold, limitResumeActive: headerHasLimitResume,
            composerWeeklyQuotaVisible: composerWeeklyQuotaVisible)
        return ChatNoticeHeaderEligibility.legacySources(.init(
            flaggedRefusal: chat.flaggedTurn != nil,
            restoredUnsent: !chat.restoredUnsent.isEmpty,
            interrupted: chat.interruptedNotice,
            pendingPeerNote: chat.pendingAnnounceNote != nil,
            privacyIssue: chat.privacyIssue != nil,
            privacyOverride: chat.privacyOverrideUse != nil,
            reconnect: headerHasReconnect,
            limitResume: headerHasLimitResume,
            quotaHold: headerHasQuotaHold,
            error: headerHasError,
            generic: headerHasGeneric,
            headroom: headerHasHeadroom,
            vscode: model.projects.first(where: { $0.name == project })?.vscodeOpen == true))
    }

    /// The row shapes only a short headline; original full text stays in Details.
    private func noticeHeadline(_ text: String) -> String {
        let prefix = text.prefix(161)
        let headline = String(prefix.prefix(160)).split(whereSeparator: \.isWhitespace).joined(separator: " ")
        return headline + (prefix.count > 160 ? "…" : "")
    }

    /// "Blank tab after relaunch": a tab selected after launch that has a recorded
    /// session but nothing loaded (launch restore covers only the selected tab and
    /// a few more, and a start that returns early leaves it empty) shows its first
    /// history page. Passive and asynchronous: nothing here blocks the render path,
    /// connects a provider or resumes a turn.
    private func loadHistoryForSelectionIfNeeded() {
        let key = chat.registryPreferenceKey.isEmpty ? nil : chat.registryPreferenceKey
        let project = project, agent = chatAgent
        // In-memory gate: a tab that shows rows costs nothing, and the recorded session
        // preference is read at most once per chat, never per appear.
        let out = chat.selectionHistoryGate.evaluate(
            hasMessages: chat.hasMessages, hasSavedHistory: chat.savedHistory != nil,
            observedTurn: chat.busy || chat.turnStartedAt != nil,
            readRecorded: { ChatLiveSessionPrefs.id(for: project, agent: agent, preferenceKey: key) })
        if out.shouldTrace {
            // Off the render path: the trace is a file append.
            let line = "HISTORY-SELECTION-LOAD decision=\(out.decision.action == .none ? "skipped" : "fired") reason=\(out.decision.reason) provider=\(agent) started=\(chat.everStarted) running=\(chat.isRunning)"
            Task.detached(priority: .utility) { ChatTrace.note(line) }
        }
        guard case .load = out.decision.action, let path = model.commandemPath else { return }
        let chat = chat, namespace = chatNamespace
        Task { @MainActor in
            guard let executable = ChatHistoryExecutableIdentity.inspect(path),
                  let candidate = ChatStartupHistory.candidate(forNamespace: namespace) else {
                Task.detached(priority: .utility) { ChatTrace.note("HISTORY-SELECTION-LOAD decision=skipped reason=candidate_unavailable") }
                return
            }
            await chat.restoreStartupHistory(candidate, executable: executable, afterStart: true) { !Task.isCancelled }
        }
    }

    private var noticeSetupIsEligible: Bool {
        // A tab that is reconnecting after a relaunch shows "Reconnecting" instead
        // of the setup card (ChatBlankState.resolve: reconnecting wins).
        ChatSetupCardEligibility.showsCard(reconnecting: chat.relaunchReconnectingSince != nil,
                                           eligible: setupCardEligibleIgnoringReconnect)
    }

    /// Release-compiler workaround: both the enum-compare form and a closure form
    /// of this check crashed the Swift 6.4.2 release optimizer (SIL SimplifyCFG,
    /// signal 5) in ChatPaneView. The check is a few comparisons plus one
    /// preferences read, so it is left unoptimized; debug and release behave the same.
    @_optimize(none)
    private func setupCardEligibleIgnoringReconnect() -> Bool {
        guard !chat.hasMessages, !chat.loading, !chat.busy else { return false }
        let expected = agentSetupContext
        return ChatSetupCardEligibility.isEligible(
            project: project, agent: chatAgent,
            preferenceKey: chat.registryPreferenceKey.isEmpty ? nil : chat.registryPreferenceKey,
            hasMessages: false, loading: false, busy: false,
            dismissed: dismissedAgentSetup == expected.invitation)
    }

    /// Length-delimited in-memory identity, never raw notice text or a hash.
    /// Invitation owner intentionally excludes process generation/path discovery.
    private func noticeOwnerKey(_ context: ChatAgentSetupContext) -> String {
        [context.provider, context.profile, context.scopeKey, context.ownerID]
            .map { "\($0.utf8.count):\($0)" }.joined()
    }

    private func noticeSetupID(_ context: ChatAgentSetupContext) -> String {
        "setup:" + noticeOwnerKey(context)
    }

    private func noticeRevisionKind(_ source: ChatNoticeHeaderEligibility.Source)
        -> ChatNoticeOccurrenceRevisions.Kind? {
        switch source {
        case .flaggedRefusal: return .flaggedTurn
        case .restoredUnsent: return .restoredUnsent
        case .interrupted: return .interrupted
        case .pendingPeerNote: return .pendingAnnounceNote
        case .reconnect: return .reconnect
        case .quotaHold: return .quotaHold
        case .error: return .lastError
        case .headroom: return .rateLimit
        case .privacyIssue, .privacyOverride, .generic, .vscode, .limitResume: return nil
        }
    }

    private func noticeID(_ source: ChatNoticeHeaderEligibility.Source,
                          context: ChatAgentSetupContext) -> String {
        let prefix = noticeOwnerKey(context) + ":generation:\(context.generation):"
        if let kind = noticeRevisionKind(source) {
            if let stamp = chat.noticeOccurrenceRevisions.current(kind) {
                return prefix + "revision:\(kind.rawValue):\(stamp.revision)"
            }
            // Preserve source visibility even if an identity cannot be minted.
            // All business callbacks refuse this unsupported token below.
            return prefix + "unsupported-revision:\(kind.rawValue)"
        }
        switch source {
        case .privacyIssue:
            return prefix + "privacy-issue:" + (chat.privacyIssue?.id.uuidString ?? "absent")
        case .privacyOverride:
            return prefix + "privacy-override:" + (chat.privacyOverrideUse?.id ?? "absent")
        case .generic:
            return prefix + "information:" + (chat.paneNoticeOccurrence?.id.uuidString ?? "absent")
        case .limitResume:
            // ChatLimitResumeController.Pending.episode is already a stable
            // per-resume-attempt identity; enrichment (a phase transition
            // like staging -> cancelling) does not need a new identity, the
            // same "enrichment never rotates identity" contract the revision
            // system holds elsewhere.
            return prefix + "limit-resume:" + (chat.limitResumeController?.pending?.episode ?? "absent")
        case .vscode:
            // Source-only episode: observed false removes the item and the
            // reducer forgets its hidden ID. An unobserved false/true edge
            // cannot be reconstructed from the existing boolean source.
            return noticeOwnerKey(context) + ":vscode"
        default: return prefix + "unsupported-source"
        }
    }

    private func noticeItems(sources: [ChatNoticeHeaderEligibility.Source],
                             context: ChatAgentSetupContext) -> [ChatNoticeItem] {
        var result: [ChatNoticeItem] = sources.map { source in
            let id = noticeID(source, context: context)
            var item: ChatNoticeItem
            switch source {
            case .flaggedRefusal:
                item = .init(id: id, kind: .flaggedTurn,
                    title: "\(ChatAgentPrefs.label(chatAgent)) declined a turn",
                    primaryActionTitle: "Review", hasDetails: true,
                    hasAvailableDetailAction: true)
            case .restoredUnsent:
                item = .init(id: id, kind: .restoredUnsent,
                    title: "\(chat.restoredUnsent.count) messages unsent from before quit",
                    primaryActionTitle: "Review", hasDetails: true,
                    hasAvailableDetailAction: true)
            case .interrupted:
                item = .init(id: id, kind: .interrupted,
                    title: "A previous chat may have been interrupted",
                    primaryActionTitle: "Continue", hasDetails: true,
                    hasAvailableDetailAction: true)
            case .pendingPeerNote:
                item = .init(id: id, kind: .peerNote, title: "A staged note is ready",
                    primaryActionTitle: "Review", hasDetails: true,
                    hasAvailableDetailAction: true)
            case .privacyIssue:
                item = .init(id: id, kind: .privacyIssue, title: "Privacy needs your attention",
                    primaryActionTitle: "Review", hasDetails: true,
                    hasAvailableDetailAction: true)
            case .privacyOverride:
                item = .init(id: id, kind: .privacyOverride,
                    title: "Project privacy override", hasDetails: true)
            case .reconnect:
                item = .init(id: id, kind: .reconnect, title: "Connection lost. Reconnecting…",
                    primaryActionTitle: "Retry now", hasDetails: true,
                    hasAvailableDetailAction: true)
            case .limitResume:
                item = .init(id: id, kind: .limitResume, title: "Resume after this usage limit",
                    primaryActionTitle: "Review", hasDetails: true,
                    hasAvailableDetailAction: true)
            case .quotaHold:
                // Attribute the refusal to the started child, never a pending picker selection.
                let started = chat.startedAccount
                if let hold = chat.quotaHold {
                    item = ChatQuotaHoldNotice.item(
                        id: id, providerLabel: ChatAgentPrefs.label(started?.agent ?? chatAgent),
                        account: started?.account, hold: hold, offer: chat.accountSwitchOffer(), now: Date())
                } else {
                    item = .init(id: id, kind: .quotaHold,
                        title: ChatUsageLimitPresentation.title(
                            provider: ChatAgentPrefs.label(started?.agent ?? chatAgent),
                            account: started?.account),
                        primaryActionTitle: "Open Usage", hasDetails: true,
                        hasAvailableDetailAction: true)
                }
            case .error:
                let capacity = chat.lastError.map(ChatCapacityError.isModelCapacity) ?? false
                let limited = chat.modelLimit
                item = .init(id: id, kind: capacity || limited != nil ? .modelCapacity : .chatError,
                    title: limited.map { $0.bannerTitle(agent: chatAgent) }
                        ?? (capacity ? "Model temporarily at capacity" : "Chat needs your attention"),
                    primaryActionTitle: limited.map { $0.primaryActionTitle(agent: chatAgent) } ?? "Review",
                    hasDetails: true,
                    hasAvailableDetailAction: true)
            case .generic:
                item = .init(id: id, kind: .information,
                    title: noticeHeadline(chat.paneNoticeOccurrence?.text ?? "Chat notice"), hasDetails: true)
            case .headroom:
                item = .init(id: id, kind: .headroom, title: "Usage needs your attention",
                    hasDetails: true)
            case .vscode:
                item = .init(id: id, kind: .editorSession, title: "Project is open in VS Code",
                    primaryActionTitle: "View sessions", hasDetails: true,
                    hasAvailableDetailAction: true)
            }
            item.primaryOpensDetails = item.primaryActionTitle == "Review"
            if let kind = noticeRevisionKind(source),
               chat.noticeOccurrenceRevisions.current(kind) == nil {
                item.primaryActionEnabled = false
                item.hasAvailableDetailAction = false
                item.dismissible = false
            }
            return item
        }
        if noticeSetupIsEligible {
            result.append(.init(id: noticeSetupID(context), kind: .firstChatSetup,
                title: "Set up \(ChatAgentPrefs.label(context.provider)) for this chat",
                primaryActionTitle: "Review setup", hasDetails: true,
                hasAvailableDetailAction: true))
        }
        return result
    }

    /// @State-backed presenter values are the installed-host witness. In
    /// particular, onDisappear clears liveContext and advances epoch; retaining
    /// a captured old chat object cannot pass these guards on its own.
    private func noticeOwnerIsCurrent(_ owner: String,
        expected: ChatAgentSetupContext, epoch: UInt64) -> Bool {
        agentSetupEpoch == epoch && agentSetupLiveContext == expected
            && agentSetupContext == expected && owner == noticeOwnerKey(expected)
    }

    private func noticePresentationIsCurrent(_ owner: String, id: String,
        expected: ChatAgentSetupContext, epoch: UInt64) -> Bool {
        guard noticeOwnerIsCurrent(owner, expected: expected, epoch: epoch) else { return false }
        if id == noticeSetupID(expected) { return noticeSetupIsEligible }
        return noticeHeaderSources.contains { noticeID($0, context: expected) == id }
    }

    private func noticeActionIsCurrent(_ owner: String, id: String,
        expected: ChatAgentSetupContext, epoch: UInt64) -> Bool {
        guard noticePresentationIsCurrent(owner, id: id, expected: expected, epoch: epoch) else { return false }
        if id == noticeSetupID(expected) { return true }
        guard let source = noticeHeaderSources.first(where: {
            noticeID($0, context: expected) == id
        }) else { return false }
        if let kind = noticeRevisionKind(source) {
            return chat.noticeOccurrenceRevisions.current(kind) != nil
        }
        return true
    }

    private func performNoticePrimary(_ owner: String, id: String,
        expected: ChatAgentSetupContext, epoch: UInt64) {
        guard noticeActionIsCurrent(owner, id: id, expected: expected, epoch: epoch) else { return }
        if id == noticeSetupID(expected) {
            openAgentSetup(expected: expected, epoch: epoch)
            return
        }
        guard let source = noticeHeaderSources.first(where: {
            noticeID($0, context: expected) == id
        }) else { return }
        switch source {
        case .interrupted: chat.continueFromInterruption()
        case .reconnect: chat.retryReconnectNow()
        case .vscode: pick = .auto
        case .quotaHold:
            if let offer = chat.accountSwitchOffer() {
                chat.switchAccountAfterUsageLimit(to: offer.account, reportsUsage: offer.reportsUsage)
            } else {
                model.openUsage(for: project)
            }
        case .error:
            if let limit = chat.modelLimit, limit.requested != nil {
                if let otherAccount = limit.availableOnAccount, !otherAccount.isEmpty, otherAccount != limit.account {
                    switchAccountAfterModelLimit(to: otherAccount)
                } else {
                    let target = limit.closestModel ?? limit.others.first ?? "default"
                    retryAfterModelLimit(on: target)
                }
            }
        default: break // Review actions open lazy Details in the shared row.
        }
    }

    @ViewBuilder private func currentNoticeDetails(_ owner: String, id: String,
        expected: ChatAgentSetupContext, epoch: UInt64) -> some View {
        if noticePresentationIsCurrent(owner, id: id, expected: expected, epoch: epoch) {
            if id == noticeSetupID(expected) {
                AgentSetupFirstChatCard(provider: expected.provider,
                    onSetup: {
                        guard noticeActionIsCurrent(owner, id: id, expected: expected, epoch: epoch) else { return }
                        openAgentSetup(expected: expected, epoch: epoch)
                    }, onLater: {
                        guard noticeActionIsCurrent(owner, id: id, expected: expected, epoch: epoch) else { return }
                        dismissedAgentSetup = expected.invitation
                    })
            } else if let source = noticeHeaderSources.first(where: {
                noticeID($0, context: expected) == id
            }) {
                noticeDetails(for: source, canAct: {
                    noticeActionIsCurrent(owner, id: id, expected: expected, epoch: epoch)
                })
            }
        }
    }

    // Lazy source-specific original rows. The caller MUST separately resolve
    // captured owner + occurrence against its current installed owner before
    // requesting this builder. Every business callback also validates at click time.
    // This helper itself adds no identity, dismissal, routing or source lifetime.
    @ViewBuilder
    private func noticeDetails(for source: ChatNoticeHeaderEligibility.Source,
                       canAct: @escaping () -> Bool) -> some View {
        if source == .flaggedRefusal, let flagged = chat.flaggedTurn {
            flaggedBanner(flagged, canAct: canAct)
        }

        if source == .restoredUnsent, !chat.restoredUnsent.isEmpty {
            ChatRestoredUnsentBanner(
                items: chat.restoredUnsent,
                onSend: {
                    guard canAct() else { return }
                    leaveSavedHistoryForOwnSend()
                    chat.sendRestoredUnsent()
                },
                onDiscard: { guard canAct() else { return }; chat.discardRestoredUnsent() })
        }

        if source == .interrupted, chat.interruptedNotice, let relaunch = chat.relaunchResume {
            ChatRelaunchResumeBanner(
                state: relaunch,
                onUndo: { guard canAct() else { return }; chat.undoRelaunchResume() },
                onContinue: {
                    guard canAct() else { return }
                    chat.relaunchResume = nil
                    chat.continueFromInterruption()
                },
                onDismiss: { guard canAct() else { return }; chat.relaunchResume = nil; chat.dismissInterruptedNotice() },
                onReopen: chat.relaunchReopenAction.map { reopen in { guard canAct() else { return }; reopen() } },
                onVisible: { LiveChatRelaunchRecovery.active?.promote(namespace: chat.registryPreferenceKey) })
        } else if source == .interrupted, chat.interruptedNotice {
            ChatInterruptedBanner(
                onContinue: { guard canAct() else { return }; chat.continueFromInterruption() },
                onDismiss: { guard canAct() else { return }; chat.dismissInterruptedNotice() })
        }

        if source == .pendingPeerNote, let note = chat.pendingAnnounceNote {
            PendingAnnounceCard(
                note: note,
                onSend: { guard canAct() else { return }; sendPendingAnnounceNote(note) },
                onDiscard: { guard canAct() else { return }; chat.pendingAnnounceNote = nil })
        }

        if source == .privacyIssue, let issue = chat.privacyIssue {
            if let warning = chat.recoveryCoverageWarning {
                Text(warning).font(.caption).foregroundStyle(StatusPalette.warn)
            }
            ChatPrivacyIssueBanner(
                issue: issue,
                onSettings: { guard canAct() else { return }; model.openSettings(.security) },
                onDismiss: { guard canAct() else { return }; chat.dismissPrivacyIssue(id: issue.id) },
                onStartOwnerSession: { guard canAct() else { return }; chat.startProjectPrivacyOwnerSession() },
                canStartOwnerSession: chat.canStartProjectPrivacyOwnerSession,
                ownerSessionUnavailableReason: chat.projectPrivacyOwnerSessionUnavailableReason,
                onSendAnyway: { guard canAct() else { return }; chat.acknowledgePrivacyIssue(id: issue.id) },
                onEdit: { guard canAct() else { return }; chat.editPrivacyRefusedMessage(id: issue.id) })
                .equatable()
        }

        if source == .privacyOverride, let use = chat.privacyOverrideUse {
            ChatPrivacyOverrideBanner(use: use,
                onDismiss: { guard canAct() else { return }; chat.dismissPrivacyOverrideUse(id: use.id) })
                .equatable()
        }

        if source == .reconnect, let reconnect = chat.reconnectStatus {
            // A Transient network failure (DNS/connection/timeout/5xx) is
            // being recovered without tearing down this pane's process --
            // see ChatReconnectingBanner's doc comment. Checked before
            // quotaHold/lastError: a network blip and a provider quota
            // limit are different failure classes with different
            // recoveries, and this one is actively in progress, not an
            // error to dismiss.
            ChatReconnectingBanner(
                status: reconnect,
                onRetryNow: { guard canAct() else { return }; chat.retryReconnectNow() },
                onCancel: { guard canAct() else { return }; chat.stop() })
                .equatable()
        }

        if source == .error, chat.reconnectStatus == nil, chat.quotaHold == nil, let err = chat.lastError {
            if let limit = chat.modelLimit {
                ChatModelLimitBanner(
                    limit: limit, agent: chatAgent,
                    onRetry: { guard canAct() else { return }; retryAfterModelLimit(on: $0) },
                    onUsage: { guard canAct() else { return }; model.openUsage(for: project) },
                    onSwitchAccount: { account in
                        guard canAct() else { return }
                        switchAccountAfterModelLimit(to: account)
                    })
                    .equatable()
            } else if ChatCapacityError.isModelCapacity(err) {
                ChatModelCapacityBanner(
                    detail: err,
                    alternatives: models.filter { $0 != chatModel },
                    agent: chatAgent,
                    onRetry: { guard canAct() else { return }; retryAfterModelCapacity(on: $0) },
                    onReconnect: { guard canAct() else { return }; reconnectChat() })
            } else {
                ordinaryChatError(err, canAct: canAct)
            }
        }

        if source == .generic, chat.reconnectStatus == nil, chat.quotaHold == nil, chat.lastError == nil,
           let n = chat.paneNoticeOccurrence {
            ChatNoticeBanner(notice: n, onDismiss: { guard canAct() else { return }; chat.dismissNotice(n) },
                             onStartFresh: { guard canAct() else { return }; startFreshAfterRefusal() })
                .equatable()
        }

        if source == .headroom, chat.quotaHold == nil, let rl = chat.rateLimit, rl.severity != .silent {
            let window = humanRateWindow(rl.type)
            let resetStr: String = rl.resetsAt.map {
                " · resets \(formatRateReset($0))"
            } ?? ""
            // Real % for THIS exact window from `commandem statusline`
            // (Claude's own /usage), when harvested -- the concrete "how
            // close am I" number, not just "approaching".
            let pct: Int? = {
                let up: Double?
                switch rl.type {
                case "five_hour": up = usage?.real?.fiveHour?.usedPercentage
                case "seven_day": up = usage?.real?.sevenDay?.usedPercentage
                case "seven_day_opus", "seven_day_oauth_opus": up = usage?.real?.sevenDayOpus?.usedPercentage
                case "seven_day_sonnet": up = usage?.real?.sevenDaySonnet?.usedPercentage
                default: up = usage?.real?.sevenDay?.usedPercentage
                }
                return up.map { Int($0.rounded()) }
            }()
            let pctPrefix: String = pct.map { "\($0)% of " } ?? ""
            let banner = Self.rateLimitBanner(severity: rl.severity,
                                              pctPrefix: pctPrefix,
                                              hasPct: pct != nil,
                                              window: window,
                                              resetStr: resetStr)
            let icon: String = banner.icon
            let label: String = banner.label
            let color: Color = banner.color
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

        if source == .vscode, let proj = model.projects.first(where: { $0.name == project }),
           proj.vscodeOpen == true {
            HStack(spacing: 6) {
                Image(systemName: "chevron.left.forwardslash.chevron.right")
                    .accessibilityHidden(true)
                Text("Open in VS Code. A \(ChatAgentPrefs.label(chatAgent)) session there may edit the same files.")
                Spacer()
                Button("View sessions") {
                    guard canAct() else { return }
                    pick = .auto
                }
                .font(.caption)
            }
            .font(.caption)
            .foregroundStyle(.secondary)
            .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
            .background(Color.blue.opacity(0.08))
            .accessibilityElement(children: .combine)
            .accessibilityLabel("Project is open in VS Code. A \(ChatAgentPrefs.label(chatAgent)) session there may edit the same files.")
        }
    }


    /// The usage-limit status, resume controls and held-message actions, docked
    /// directly above the composer instead of in the top notice row. Same
    /// precedence as the header chain: a reconnect masks it, a staged resume
    /// outranks the plain hold.
    @ViewBuilder private var limitDock: some View {
        if chat.reconnectStatus == nil {
            if let pending = chat.limitResumeController?.pending {
                ChatLimitDock(status: ChatLimitDockPresentation.status(pending: pending, now: Date())) {
                    ChatLimitResumeCard(pending: pending,
                        onCancel: { chat.cancelLimitResume() },
                        onDisableForTab: { chat.cancelLimitResume(disableForTab: true) },
                        compact: true)
                }
            } else if let hold = chat.quotaHold {
                let merge = chat.heldBurstMerge
                let started = chat.startedAccount
                let now = Date()
                let status = ChatLimitDockPresentation.status(
                    hold: hold, heldCount: chat.heldCount,
                    title: ChatUsageLimitPresentation.title(
                        provider: ChatAgentPrefs.label(started?.agent ?? chatAgent), account: started?.account),
                    resumeDetail: chat.limitResumeHoldDetail, now: now)
                ChatLimitDock(status: status) {
                    ChatQuotaHoldBanner(
                        hold: hold, heldCount: chat.heldCount, currentAgent: chatAgent,
                        window: chat.rateLimit?.type, now: now,
                        combineCount: chat.pendingImages.isEmpty
                            && merge?.fingerprint != heldBurstSuppressedFingerprint ? merge?.count : nil,
                        resumeDetail: chat.limitResumeHoldDetail,
                        compact: true,
                        switchOffer: chat.accountSwitchOffer(),
                        onSwitchAccount: { offer in
                            chat.switchAccountAfterUsageLimit(to: offer.account, reportsUsage: offer.reportsUsage)
                        },
                        onOpenUsage: { model.openUsage(for: project) },
                        onSendAtReset: { chat.armSendAtReset($0) },
                        onCombine: { beginHeldBurstPreview() },
                        onSendNow: {
                            cancelHeldBurstPreview(keepSeparate: true)
                            chat.releaseQuotaHold(dispatch: true)
                        },
                        onSwitchAgent: { agent in
                            // The agent binding change restarts the session (the
                            // chatKey .task); the held messages ride the new one.
                            chat.prepareHeldDispatchAfterSwitch()
                            chatAgent = agent
                        },
                        onDismiss: { chat.releaseQuotaHold(dispatch: false) })
                }
            }
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatPaneView[\(project)]")
        let noticeContext = agentSetupContext
        let noticeEpoch = agentSetupEpoch
        let noticeOwner = noticeOwnerKey(noticeContext)
        // Limit status lives in the bottom dock (limitDock), not the top row.
        let headerItems = noticeItems(
            sources: noticeHeaderSources.filter { $0 != .limitResume && $0 != .quotaHold },
            context: noticeContext)
        VStack(spacing: 0) {
            // PANE-ROOT structural beacon (wedge 43): the chat pane's own
            // VStack chain, between the split level and the scroll/leaf
            // levels. Names `paneRoot:` when the recursion is in the pane's
            // own scaffolding (header bar / banners / composer box chain).
            Color.clear.frame(width: 0, height: 0)
                .background(LayoutBeaconProbe(sub: .paneRoot))

            ChatNoticeRow(items: headerItems, owner: noticeOwner,
                routingRevision: noticeEpoch,
                onPrimaryAction: { owner, id in
                    performNoticePrimary(owner, id: id,
                        expected: noticeContext, epoch: noticeEpoch)
                }, details: { owner, id in
                    currentNoticeDetails(owner, id: id,
                        expected: noticeContext, epoch: noticeEpoch)
                })
                .equatable()
                .id(noticeOwner)


            if showFind { findBar }


            // The transcript list behind its own Equatable boundary: a
            // composer keystroke (draft @State) re-runs THIS body, but the
            // transcript's == sees identical inputs and SwiftUI skips the
            // whole subtree -- rows, ForEach diffing, scroll logic. Chat
            // publishes (messages/streaming/...) reach it directly through
            // its own @ObservedObject subscription; the Equatable rows
            // inside then skip everything that didn't change.
            // STAGE 1 of the AppKit chat spike (phase 171). Branching HERE,
            // at the call site, rather than inside ChatTranscriptView.body:
            // wrapping that body in AnyView ERASED the view type and broke the
            // .equatable() row-skip boundary (ChatMessageRowBodyEvalTests caught
            // it -- the row body ran 2x instead of 1x on an unrelated parent
            // change). An if/else in a ViewBuilder keeps concrete types via
            // _ConditionalContent, so the shipped path is byte-identical.
            if (ChatListView.enabled || AppKitTranscriptView.enabled),
               savedHistoryPresentation?.isBrowsing != true,
               let history = savedHistoryPresentation,
               history.isAvailable || history.failure != nil {
                ChatSavedHistoryControls(history: history, onLatest: { history.jumpLatest() })
            }
            if (ChatListView.enabled || AppKitTranscriptView.enabled), savedHistoryPresentation?.isBrowsing == true {
                boundedHistoryTranscript
            } else if ChatListView.enabled {
                // THE VIRTUALIZED LIST (the VS Code shape): real
                // ChatMessageRows, each hosted in its own layout root, only the
                // viewport's worth realized. 6.6x cheaper to scroll than the
                // LazyVStack at 40 rows (ChatRowHostProbeTests) WITHOUT giving
                // up the per-message controls the document path cannot carry.
                ChatListView(project: project,
                             messages: chat.messages,
                             historyTruncated: chat.historyTruncated,
                             userIndex: chat.userIndexByID,
                             style: ChatListStyle(
                                bubbleColorName: bubbleColorName,
                                fontDesignName: fontDesignName,
                                fontSizeName: fontSizeName,
                                densityName: ControlDensityPrefs.effective(controlDensityName),
                                busy: chat.busy),
                             expandedTools: expandedTools,
                             showAllHistory: showAllHistory,
                             findScrollTarget: findScrollTarget,
                             onShowAllHistory: { showAllHistory = true },
                    // A roadmap reference in prose: show the Roadmap tab and
                    // hand it the row to focus. The roadmap owns the scroll +
                    // selection (it already does that for the pulse stats), so
                    // this only has to name the target.
                             actions: transcriptRowActions)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if AppKitTranscriptView.enabled {
                // STAGE 2: the document carries the per-message actions as
                // LINK RUNS (the DiffDoc precedent). This is what makes the
                // 229x renderer a real choice instead of a trade -- Copy,
                // Reply, Edit, Resend, Retry, tool expansion and
                // open-file all work, and a click rebuilds the text storage in
                // place rather than re-rendering this pane.
                AppKitTranscriptView(
                    // The FULL history, with the budgeted window passed
                    // alongside: the renderer paints the window and grows it
                    // itself as you scroll. Slicing here would put growth back
                    // in SwiftUI state, which re-rendered this whole pane on
                    // every page and froze scrolling.
                    messages: showAllHistory ? chat.messages
                        : ChatTranscriptView.displayedMessages(messages: chat.messages,
                                                               showAll: true),
                    presentationIdentity: transcriptPresentationIdentity,
                    fontSizeName: fontSizeName,
                    fontDesignName: fontDesignName,
                    newMarker: nil,
                    actions: transcriptRowActions,
                    canRetry: !chat.busy,
                    // Same two-condition gate editAndRewind (ChatActions.swift)
                    // uses before it degrades to a plain resend: an ephemeral
                    // privacy mode or an agent without "fork" cannot branch the
                    // session, so the action label should say "resend" rather
                    // than imply a true rewind that will not happen.
                    canRewind: canEditWithRewind,
                    windowBase: showAllHistory ? chat.messages.count
                        : ChatTranscriptView.visibleCount(chat.messages, compactSavedActivities: ChatAppearancePrefs.foldSteps),
                    onShowAllHistory: { showAllHistory = true },
                    onBrowseSavedHistory: savedHistoryPresentation?.isAvailable == true ? browseSavedHistoryFromOptionalRenderer : nil,
                    onOpenSavedActivity: openAppKitSavedActivity,
                    findScrollTarget: findScrollTarget,
                    needsYouMessage: NeedsYouChatMarkers.shared.visibleMessage(for: project, session: chat.sessionID, in: chat.messages), // YourSteps.swift
                    bubbleColorName: bubbleColorName,
                    // Jump-to-latest: the callback flips only at the bottom
                    // boundary (not per scroll tick), and the token bump scrolls
                    // to the newest message. Restores the pill the SwiftUI
                    // transcript had before the 229x document conversion.
                    // DEFERRED on purpose (convicted 2026-10-28): this callback
                    // can fire SYNCHRONOUSLY from inside updateNSView (its own
                    // tail call to reportScrolledUp, and scrollToLatest's
                    // direct call) and from an NSView bounds-changed
                    // notification posted during the hosting view's own AppKit
                    // layout pass -- both "during a view update" from SwiftUI's
                    // perspective. Writing @State there triggers SwiftUI's own
                    // "Modifying state during view update, this will cause
                    // undefined behavior" warning, and the practical effect
                    // (reproduced live: a real on-screen scroll away from the
                    // bottom, and in ChatJumpPillPaneWiringTests hosting the
                    // real pane) is that the write never reaches a subsequent
                    // render -- chatScrolledUp keeps reading false forever,
                    // which is why the pill "isn't appearing consistently".
                    // Hopping to the next run-loop tick moves the write
                    // outside any in-flight update, same as the documented fix
                    // for this exact SwiftUI warning. Still at most one flip
                    // per scroll-boundary crossing (Coordinator.reportScrolledUp
                    // only calls back on an actual up/down transition), so
                    // this adds no new per-scroll-tick cost.
                    onScrolledUpChanged: { v in
                        DispatchQueue.main.async {
                            chatScrolledUp = v
                        }
                    },
                    scrollToLatestToken: chatJumpToken,
                    agentName: AdmiralTab.isTab(namespace: chatNamespace) ? AdmiralBranding.name : ChatAgentPrefs.label(chatAgent))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .modifier(NeedsYouJumpModifier(project: project, messages: chat.messages, target: $findScrollTarget, onBranch: { branchFromAskingMessage($0) })) // YourSteps.swift
                    // The optional background shows through. Native text
                    // composes appearance into its own AppKit edit menu.
                    .background(ChatBackgroundView(bg: ChatBackgroundCatalog.byID(chatBackground)))
                    // Bottom-CENTER (owner, 2026-09-13): the trailing corner is
                    // where the hover bar and scrollbar live; centered matches
                    // the jump-to-latest affordance in every messaging app.
                    .overlay(alignment: .bottom) {
                        if chatScrolledUp {
                            // SIZE PARITY with the composer's primary action
                            // button (owner report, 2026-10-28: "it should be
                            // made bigger like the size of the send button").
                            // The send button is a density-scaled 32pt circle
                            // (composerActionButton, ChatComposerViews.swift);
                            // this pill now uses the SAME
                            // ControlDensityPrefs.scaled(32, ...) frame instead
                            // of a content-sized padding box (12pt icon + 8pt
                            // padding, ~28pt and never density-scaled), so the
                            // two primary circular actions in the pane read as
                            // the same control, not a smaller cousin.
                            let density = ControlDensityPrefs.effective(controlDensityName)
                            let jumpSize = ControlDensityPrefs.scaled(32, for: density)
                            let jumpIconSize = ControlDensityPrefs.scaled(14, for: density)
                            Button { chatJumpToken &+= 1 } label: {
                                Image(systemName: "chevron.down")
                                    .font(.system(size: jumpIconSize, weight: .bold))
                                    .frame(width: jumpSize, height: jumpSize)
                                    .background(.thinMaterial, in: Circle())
                                    .overlay(Circle().stroke(Color.secondary.opacity(0.25)))
                                    .contentShape(Circle())
                            }
                            .buttonStyle(.plain)
                            .help("Jump to the latest message")
                            // Explicit label (not just .help's tooltip/AX-help
                            // text) so VoiceOver announces it and so this
                            // control is reliably discoverable in tests --
                            // the icon alone (chevron.down) carries no label.
                            .accessibilityLabel("Jump to the latest message")
                            .padding(Space.md)
                            .transition(.opacity)
                        }
                    }
                // The live token stream. In the SwiftUI path this leaf lives
                // INSIDE the transcript's LazyVStack; the document cannot host
                // a SwiftUI view, so it anchors directly below instead --
                // always visible, never scrolled away mid-turn (arguably the
                // better placement; the in-list tail could park off-screen).
                // Same leaf, same @Observable containment: only THIS view
                // subscribes to the hot token-rate properties.
                StreamingTail(chat: chat,
                              fontDesignName: fontDesignName,
                              fontSizeName: fontSizeName)
                    .padding(.horizontal, Space.md)
            } else {
                boundedHistoryTranscript
            }

            limitDock
            composerEdge
            ChatSpeechTurnDriver(chat: chat, project: project, loopArmed: $spokenTurnLoop) {
                spokenListenTrigger &+= 1
            }
            SpeechPlaybackControlBar()
                .padding(.horizontal, Space.sm)
            SpokenTurnControlBar(isArmed: $spokenTurnLoop) {
                spokenListenTrigger &+= 1
            }
            .padding(.horizontal, Space.sm)
            // Leafed (ChatGateLeaf): reading chat.pendingConfirm HERE
            // subscribed the whole pane to the fastest-changing property it
            // shows, so every gated tool call re-rendered the transcript and
            // composer too.
            ChatGateLeaf(chat: chat)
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
                        // Rendered markdown, not raw ## and ``` (field
                        // report); plans are agent-authored markdown. Layout
                        // bounded: plans are KB-scale and the card scrolls.
                        MarkdownText(text: plan)
                            .linkOpenRouted(flash: { model.flash($0) })
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: 200)  // bounded-scroller: KB-scale plan markdown, card chrome (not inside a scroller)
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
                            // The owner approved; the plan text is the agent's.
                            chat.pendingResendAuthorship = .ownerRelayed
                            chat.pendingResendRoadmapRef = nil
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
            ComposerPendingImageChips(chat: chat, namespace: chatNamespace)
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
            // The animated "replying" indicator lives in its OWN leaf view. The
            // indeterminate ProgressView and Text(_, style: .timer) are both
            // continuous animations; inlined in ChatPaneView.body they re-
            // evaluated the WHOLE pane + transcript ~40x/s (a measured render
            // storm, independent of streaming). Isolated here, their animation
            // invalidations stay contained to this ~nothing view.
            // `show` reads busy+streaming+thinking -- hot properties, so the
            // reads live INSIDE the leaf's body (under @Observable a body read
            // is a subscription; this pane body must never read token state).
            ReplyingIndicatorBar(chat: chat)
            defaultReplyChips
            // Reactive smart-replies to the agent's last message, or (once you
            // type) draft-aware next-message suggestions. Extracted to a
            // property to keep the body's type-check tractable.
            if ChatPaneView.isolateComposer {
                // COMPOSER ISOLATION (measured: the chrome below the transcript
                // taxes every transcript scroll pass 41-61%, because the pane's
                // VStack re-proposes sizes to ALL its children on every tick and
                // the composer answers again -- Pickers included, each an
                // AppKit control doing constraint solving. A hosting boundary
                // is the only lever measured to recover any of it (~20-50%);
                // swapping the AppKit controls for plain text recovers less.
                //
                // WHY `draft` IS IN THE KEY, which looks wrong and is not: a
                // hosted closure captures this view BY VALUE, so a stale
                // rootView freezes every value-typed read -- and composerBox
                // reads `draft` 40 times (canSend alone). The alternative is
                // moving draft ownership into the composer, a real refactor of
                // this file. Keying on draft reassigns the rootView per
                // keystroke, which is what the pane body already does today, so
                // it costs nothing new on the typing path while still cutting
                // the SCROLL path -- the key does not change while scrolling.
                IsolatedHost(key: composerIsolationKey,
                             colorScheme: composerColorScheme,
                             onHeight: { h in
                                 if abs(h - composerHeight) > 0.5 { composerHeight = h }
                             }) {
                    VStack(spacing: 0) {
                        chipBar
                        composerBox
                    }
                    .themedForeground()
                    .tint(composerAccent)
                    .preferredColorScheme(composerColorScheme)
                    #if DEBUG
                    // Explicit XCTest/owned-driver store; hosting boundaries
                    // do not inherit the outer defaultAppStorage environment.
                    .defaultAppStorage(TestPrefsOverride.defaults)
                    #endif
                }
                .frame(height: composerHeight)
            } else {
                chipBar
                composerBox
            }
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
        .onAppear {
            // A tab selected after launch that stayed blank (the .task below runs only
            // when chatKey changes, so a re-selection would otherwise do nothing).
            loadHistoryForSelectionIfNeeded()
        }
        .task(id: chatKey) {
            // Demo providers are disabled. Do not retire a loaded fictional
            // transcript before the lower-level explicit-start gate refuses.
            guard !SeededDemoWorkspace.active else { return }
            loadHistoryForSelectionIfNeeded()
            // Selecting a pane that still shows a turn in progress: if the provider's transcript already ended it,
            // recover now (read-only; nothing is resent).
            if chat.busy { Task { await chat.checkStuckTurn(trigger: "select") } }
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
            // Debounce the SPAWN: starting a chat shells `commandem chat` ->
            // claude (a real process, seconds of cold start). Rapidly switching
            // projects must not spawn one per fly-by. .task(id: chatKey) cancels
            // this task the instant chatKey changes, so a project you pass
            // through never reaches start(); only one you LAND on (350ms) does.
            // Already-running projects reattach above, before this wait, so
            // switching among open chats stays instant.
            try? await Task.sleep(nanoseconds: 350_000_000)
            guard !Task.isCancelled else { return }
            // Re-check the reattach guard after the wait -- state may have moved.
            if chat.controlKey == chatKey && chat.everStarted
                && chat.isRunning { return }
            // Don't tear down a turn that's IN FLIGHT: changing mode while a
            // message is being processed would kill claude before its reply
            // lands, and the message you just sent would be lost ("send a
            // message then change mode -> my message is no longer processed",
            // 2026-08-22). Wait for the turn to finish, then restart with the
            // new mode (the in-flight message completes and persists to the
            // session first). Another mode change cancels this task via
            // chatKey, so we never wait on a stale target. There is no cap: the
            // old 30s cap stopped a still-running reply. Stop is the only way
            // to cut a turn; pickers stage their change instead (PaneChangeStaging).
            var waited = 0
            while !IdentityRestartPolicy.mayRestartNow(chatBusy: chat.busy, waitedTicks: waited)
                    && !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 200_000_000)
                waited += 1
            }
            guard !Task.isCancelled else { return }
            // On a restart of an ALREADY-ESTABLISHED conversation (a mode or
            // autonomy flip changes chatKey), resume the LIVE session id so the
            // conversation survives. effectiveResume is only the PICKER's choice
            // -- nil for a fresh chat -- so without this, changing the mode
            // spawned a brand-new session and the current one "disappeared"
            // (field report 2026-08-22). Captured BEFORE stop() in case teardown
            // clears it; a fresh chat with no turn yet has no id and falls back.
            let resumeTarget = privacyMode.usesEphemeralRetention ? nil
                : chat.checkScopeID != nil ? chat.sessionID : chat.restartResume(agent: chatAgent, pick: pick, project: project,
                                     account: agentAccount)
            let restart = PaneRestartClassifier.classify(
                oldKey: chat.controlKey, newKey: chatKey,
                isRunning: chat.isRunning, stagedResume: chat.hasStagedLimitResume)
            let restartLine = PaneRestartClassifier.traceLine(
                restart, oldKey: chat.controlKey, newKey: chatKey, account: agentAccount,
                agent: chatAgent, mode: mode)
            Task.detached(priority: .utility) { ChatTrace.note(restartLine) }
            // A passive remount (same key) during a limit hold must not stop() the chat:
            // stop() cancels the staged resume. A real binding change keeps stop + start.
            if restart.decision == .keepStagedResume { return }
            chat.stop()
            chat.controlKey = chatKey
            if let handoff = pendingAgentHandoff, handoff.targetAgent == chatAgent,
               let delivery = handoff.matrixBridgeDelivery {
                chat.armMatrixBridgeDelivery(delivery)
            }
            chat.start(commandemPath: model.commandemPath, project: project,
                       mode: mode, resume: resumeTarget,
                       model: chatModel, effort: chatEffort, agent: chatAgent,
                       account: agentAccount,
                       workbench: chatWorkbench,
                       privacyMode: privacyMode,
                       handoffFromSession: pendingAgentHandoff?.targetAgent == chatAgent
                           ? pendingAgentHandoff?.sourceSession : nil,
                       handoffFromAgent: pendingAgentHandoff?.targetAgent == chatAgent
                           ? pendingAgentHandoff?.sourceAgent : nil)
            if model.commandemPath != nil, pendingAgentHandoff?.targetAgent == chatAgent {
                pendingAgentHandoff = nil
            }
            if model.commandemPath != nil {
                ProfileDefaultAccountSwitch.persistStartedAccount(
                    agentAccount, agent: chatAgent, project: project,
                    preferenceKey: chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey)
            }
        }
        // COLD-START RESUME RETRY: at app launch the chat pane can appear
        // before the stream's first snapshot resolves the commandem binary, so
        // the .task above calls start(nil) -- which marks everStarted, posts
        // "Connecting… (resolving the commandem binary)", and returns without
        // spawning. Nothing re-fired when the path arrived (the task's id
        // hadn't changed), so the chat sat "connecting" forever and the last
        // session never auto-resumed. When the path resolves, retry the same
        // start; start()'s `process == nil` guard makes this spawn-once-safe.
        .onChange(of: model.commandemPath) { path in
            guard !SeededDemoWorkspace.active else { return }
            guard path != nil, chat.controlKey == chatKey,
                  chat.everStarted, !chat.isRunning else { return }
            if let handoff = pendingAgentHandoff, handoff.targetAgent == chatAgent,
               let delivery = handoff.matrixBridgeDelivery {
                chat.armMatrixBridgeDelivery(delivery)
            }
            chat.start(commandemPath: path, project: project,
                       mode: mode, resume: effectiveResume,
                       model: chatModel, effort: chatEffort, agent: chatAgent,
                       account: agentAccount,
                       workbench: chatWorkbench,
                       privacyMode: privacyMode,
                       handoffFromSession: pendingAgentHandoff?.targetAgent == chatAgent
                           ? pendingAgentHandoff?.sourceSession : nil,
                       handoffFromAgent: pendingAgentHandoff?.targetAgent == chatAgent
                           ? pendingAgentHandoff?.sourceAgent : nil)
            if pendingAgentHandoff?.targetAgent == chatAgent { pendingAgentHandoff = nil }
        }
        .task(id: CommandemSessions.cacheKey(commandemPath: model.commandemPath, project: project, agent: chatAgent, account: agentAccount, workbench: chatWorkbench)) {
            let requestedAgent = chatAgent
            let requestedAccount = agentAccount
            let requestedWorkbench = chatWorkbench
            let requestedPreferenceKey = activeSessionPreferenceKey
            let requestedKey = CommandemSessions.cacheKey(
                commandemPath: model.commandemPath, project: project,
                agent: requestedAgent, account: requestedAccount,
                workbench: requestedWorkbench)
            let cached = CommandemSessions.cachedList(
                commandemPath: model.commandemPath, project: project,
                agent: requestedAgent, account: requestedAccount,
                workbench: requestedWorkbench)
            sessions = CommandemSessions.visibleAtRefreshStart(
                current: sessions, currentKey: sessionsIdentity,
                requestedKey: requestedKey, cachedForRequestedKey: cached)
            sessionsIdentity = requestedKey
            // Picker menu only - no longer on the chat-start path, so
            // a slow full session scan never delays opening a chat.
            let loaded = await CommandemSessions.list(
                commandemPath: model.commandemPath, project: project, agent: requestedAgent,
                account: requestedAccount, workbench: requestedWorkbench)
            // A superseded task may finish after cancellation if its subprocess
            // ignored cancellation. Never let that older identity overwrite the
            // currently selected provider/account's menu.
            guard !Task.isCancelled, sessionsIdentity == requestedKey else { return }
            sessions = CommandemSessions.visibleAfterRefresh(current: sessions,
                                                              loaded: loaded)
            // Phase 417 repair: older provider switches could cross-save an ID,
            // and Gemini init IDs were persisted before a turn succeeded.
            if let loaded, requestedAgent != "claude",
               let saved = ChatLiveSessionPrefs.id(for: project, agent: requestedAgent,
                                                   preferenceKey: requestedPreferenceKey),
               !loaded.contains(where: { $0.id == saved }) {
                let foreignOwner = await CommandemSessions.conflictingProvider(
                    commandemPath: model.commandemPath, project: project,
                    currentProvider: requestedAgent, id: saved, currentSessions: loaded,
                    workbench: requestedWorkbench)
                // Re-check after the async scans so a newly established session
                // cannot be erased by stale work.
                guard !Task.isCancelled, sessionsIdentity == requestedKey,
                      ChatLiveSessionPrefs.id(for: project, agent: requestedAgent,
                                              preferenceKey: requestedPreferenceKey) == saved,
                      chat.sessionID != saved else { return }
                // Gemini exact resume is backed by its local transcript. A
                // successful Gemini archive scan that cannot find this UUID is
                // enough to reject a legacy provisional pointer; other agents
                // still require positive ownership by a foreign archive.
                let reason = foreignOwner ?? (requestedAgent == "gemini" ? "missing-gemini-archive" : "")
                guard !reason.isEmpty else { return }
                if let newest = loaded.first?.id, !newest.isEmpty {
                    ChatLiveSessionPrefs.set(newest, for: project, agent: requestedAgent,
                                             preferenceKey: requestedPreferenceKey)
                    ChatTrace.note("PROVIDER-POINTER-REPAIRED \(project) selected=\(requestedAgent) reason=\(reason) id=\(saved.prefix(8)) replacement=\(newest.prefix(8))")
                } else {
                    ChatLiveSessionPrefs.clear(for: project, agent: requestedAgent,
                                               preferenceKey: requestedPreferenceKey)
                    ChatTrace.note("PROVIDER-POINTER-REPAIRED \(project) selected=\(requestedAgent) reason=\(reason) id=\(saved.prefix(8)) replacement=<fresh>")
                }
            }
        }
        // An account list refreshed elsewhere (app activation, the add flow)
        // reaches this pane's menu without waiting for a task id to change.
        .onReceive(NotificationCenter.default.publisher(for: AgentAccountProfiles.didChange)) { note in
            guard (note.object as? String) == chatAgent else { return }
            let fresh = AgentAccountProfiles.accounts(for: chatAgent)
            if fresh != agentAccounts { agentAccounts = fresh }
        }
        .task(id: "agent-account-catalog|\(chatAgent)|\(model.commandemPath ?? "")|\(agentAccount)") {
            guard AgentAccountProfiles.supports(chatAgent) else { return }
            await AgentAccountProfiles.refresh(chatAgent, commandemPath: model.commandemPath)
            agentAccounts = AgentAccountProfiles.accounts(for: chatAgent)
            // Fall back ONLY for this session, and only once the catalog has
            // really loaded. This used to persist "default" whenever the saved
            // account was absent -- including at every cold start, when the
            // pane appears before the commandem path resolves, the refresh
            // fails, and accounts(for:) returns just the [default] placeholder.
            // Every relaunch silently reset a project's saved account
            // (owner report 2026-09-26: Commandem's Codex account read
            // acct-b earlier, then default). The saved choice is
            // the owner's; a missing profile is shown, never written over.
            if AgentAccountProfiles.isLoaded(chatAgent),
               !agentAccounts.contains(where: { $0.name == agentAccount }) {
                chat.notice = "Account \(agentAccount) isn't available; using default for now. Your saved choice is kept."
                agentAccount = "default"
            }
            if chatAgent == "codex" {
                await ChatProviderModels.refreshCodex(commandemPath: model.commandemPath,
                                                      account: agentAccount)
            }
        }
        .task(id: privacyRequest) {
            let request = privacyRequest
            let ticket = privacyPreview.begin(request)
            let result = await PrivacyPreflight.fetch(
                commandemPath: request.commandemPath, project: request.project,
                agent: request.agent, account: request.account, privacyMode: request.privacyMode)
            privacyPreview.finish(result, for: request, ticket: ticket, cancelled: Task.isCancelled)
        }
        .task(id: "workbench|\(project)|\(chatAgent)") {
            await refreshWorkbench()
        }
        .task(id: "usage|\(project)|\(chatAgent)|\(agentAccount)") {
            guard chatAgent == "claude" else { usage = nil; return }
            usage = nil
            // Seed the composer usage ring (estimate). The live color
            // escalation comes from chat.rateLimit, refreshed below.
            let report = await CommandemUsage.fetch(commandemPath: model.commandemPath,
                                                     account: agentAccount)
            guard !Task.isCancelled else { return }
            usage = report
        }
        // Codex's quota mirror of the `usage` task above: loads once on
        // mount/identity change so the strip's hover tooltip (compactGlyph
        // in ChatHeaderTelemetry) has real data on the FIRST hover, rather
        // than only after the click popover (CodexQuotaIndicator) has been
        // opened once. CodexQuotaReader.shared's own 25s cache + per-key
        // task dedup means this never doubles the actual `commandem usage`
        // spawn count when the popover is also open.
        .task(id: "codexQuota|\(project)|\(chatAgent)|\(agentAccount)") {
            guard chatAgent == "codex" else { codexQuota = nil; return }
            codexQuota = nil
            let report = await CodexQuotaReader.shared.fetch(path: model.commandemPath, account: agentAccount)
            guard !Task.isCancelled else { return }
            codexQuota = report
        }
        .onChange(of: chat.rateLimit) { _ in
            guard chatAgent == "claude" else { return }
            // A real rate-limit event just arrived (mid/post-turn) - the
            // estimate has likely moved too, so re-pull it. Cancel any
            // in-flight fetch first so two rapid distinct events can't
            // resolve out of order and write stale data.
            usageFetchTask?.cancel()
            usageFetchTask = Task {
                // Usage actually moved -> bypass the TTL cache.
                let report = await CommandemUsage.fetch(commandemPath: model.commandemPath,
                                                         account: agentAccount, force: true)
                guard !Task.isCancelled else { return }
                usage = report
            }
        }
        .onChange(of: chat.flaggedTurn) { newValue in
            // A turn was just flagged. If "switch model when flagged" is on,
            // auto-retry on the fallback model (mirrors claude). Otherwise
            // the banner offers a manual retry. retryFlaggedOnFallback() is
            // a no-op if we're already on the fallback, so it can't loop.
            guard newValue != nil, switchOnFlag, chatAgent == "claude" else { return }
            retryFlaggedOnFallback(automaticReason: .providerRetry)
        }
        // A model/effort change mid-session is DEFERRED to the next send
        // (no instant restart + history replay). The flagged-retry flow
        // (pendingResend set) restarts immediately to deliver the retry.
        .environment(\.chatAgentName, ChatAgentPrefs.label(chatAgent))
        .environment(\.transcriptLook, transcriptLook)
        .environment(\.transcriptPalette, transcriptPalette)
        .environment(\.transcriptMediaRoot, TranscriptMedia.root(model: model, project: project))
        .environment(\.openChatAppearanceSettings, { model.openSettings(.appearance) })
        .environment(\.chatHistoryContextMenuRoutes, chatHistoryMenuRoutes)
        .onChange(of: chatModel) { _ in queueModelSwitch() }
        .onChange(of: chat.modelFallbackApplied) { applied in
            // The chat already restarted itself on this model after a
            // per-model limit. Settle the watch first so the picker change
            // below is not read as a fresh owner switch (a second restart).
            guard let applied, applied.model != chatModel else { return }
            // Only this tab's own fallback: never another agent's or tab's.
            if let agent = applied.agent, agent != chatAgent {
                ChatModelOwnership.traceForeignAdoption(model: applied.model, agent: chatAgent, key: chatNamespace)
                return
            }
            if let key = applied.key, !key.isEmpty, key != chatNamespace {
                ChatModelOwnership.traceForeignAdoption(model: applied.model, agent: chatAgent, key: chatNamespace)
                return
            }
            settledModelWatch = (project, chatAgent, applied.model, chatEffort)
            chatModel = applied.model
        }
        .onChange(of: chat.accountFallbackApplied) { applied in
            guard let applied, applied.account != agentAccount else { return }
            let base = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            ProfileDefaultAccountSwitch.commitExplicitAccount(
                applied.account, agent: chatAgent, project: project, preferenceKey: base)
            accountMovedBySwitch = true
            agentAccount = applied.account
        }
        .onChange(of: chatEffort) { _ in queueModelSwitch() }
        .onChange(of: PaneAgentIdentity(project: project, namespace: chatNamespace,
                                       agent: chatAgent)) { next in
            // onChange captures the previous render's chat and pick binding.
            // Switching tabs between Codex and Claude changed only the agent
            // under the old project-only guard: it looked up Claude in the
            // departing Codex namespace, fell back to fresh, and overwrote
            // that Codex tab's saved pin. The conversation-switch handler
            // owns project AND namespace changes; this handler owns a provider
            // change inside the same conversation.
            guard next.project == project, next.namespace == chatNamespace else { return }
            let newAgent = next.agent
            let base = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            pendingAgentAccount = nil
            pendingAgentAccountClearsOverride = false
            cancelHeldBurstPreview(keepSeparate: false)
            if let handoff = pendingAgentHandoff, handoff.targetAgent == newAgent {
                agentAccount = handoff.targetAccount ?? (AgentAccountPrefs.supports(newAgent)
                    ? ProfileDefaultAccountSwitch.account(agent: newAgent, for: project, preferenceKey: base)
                    : "default")
                if let targetModel = handoff.targetModel { chatModel = targetModel }
                if let targetEffort = handoff.targetEffort { chatEffort = targetEffort }
                if let targetWorkbench = handoff.targetWorkbench { chatWorkbench = targetWorkbench }
                pick = .fresh
                // The target provider may already have a live `.fresh` proxy in
                // this pane's registry slot. Make the handoff a distinct chat
                // identity so the start task cannot reattach to that old run.
                reloadNonce &+= 1
                draft = handoff.capsule
                composerFocusNonce &+= 1
                let source = ChatAgentPrefs.label(handoff.sourceAgent)
                let target = ChatAgentPrefs.label(newAgent)
                model.flash(handoff.capsule.isEmpty
                    ? "Started a fresh \(target) chat with no prior context."
                    : "Prepared reviewed Matrix context from \(source) → \(target). Review it, then Send.")
                return
            }
            // A second provider choice before the handoff process starts is a
            // cancellation; never let stale source metadata ride a later switch.
            pendingAgentHandoff = nil
            matrixBridgePreview = nil
            guard AgentAccountPrefs.supports(newAgent) else { agentAccount = "default"; return }
            agentAccount = ProfileDefaultAccountSwitch.account(agent: newAgent, for: project, preferenceKey: base)
            pick = ChatPickPrefs.pickAfterSwitch(project: project, base: base, agent: newAgent, account: agentAccount)
        }
        .onChange(of: agentAccount) { newAccount in
            if accountMovedBySwitch {
                accountMovedBySwitch = false
                return
            }
            guard AgentAccountPrefs.supports(chatAgent) else { return }
            if pendingAgentHandoff?.targetAgent == chatAgent {
                pick = .fresh
                return
            }
            let base = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            pick = ChatPickPrefs.pickAfterSwitch(project: project, base: base, agent: chatAgent, account: newAccount)
        }
        .onChange(of: chat.busy) { isBusy in
            if isBusy { cancelHistoryRecallFetch() }
            settleStagedWorkMode()
            settleStagedPaneChanges()
            if !isBusy, chat.settlePendingAccessSwitchIfIdle() { chat.controlKey = chatKey }
            guard !isBusy, let pending = pendingAgentAccount else { return }
            let clearOverride = pendingAgentAccountClearsOverride
            pendingAgentAccount = nil
            pendingAgentAccountClearsOverride = false
            applyAgentAccount(pending, clearOverride: clearOverride)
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
            #if DEBUG
            matrixHostFixture?.observe(self)
            #endif
            let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            privacyMode = PrivacyModePrefs.effective(project: project, paneKey: key)
            if loadedDraftKey != key {
                draft = privacyMode.usesEphemeralRetention ? "" : ChatDraftPrefs.draft(for: key)
                optionDraftManagedBlock = nil
                loadedDraftKey = key
            }
            consumePendingDraft()
            if let personaLoadout = ChatTabPersonaLoadout.consume(namespace: key) { applyWorkModeToPane(personaLoadout) }
            agentAccount = AgentAccountPrefs.supports(chatAgent)
                ? ProfileDefaultAccountSwitch.account(
                    agent: chatAgent, for: project, preferenceKey: key,
                    startedOn: ProfileDefaultAccountSwitch.startedAccount(
                        agent: chatAgent, project: project, preferenceKey: key)) : "default"
            activeWorkModeID = WorkModeStore.activeID(project: project, paneKey: key) ?? ""
            // Seed the model-switch settle-guard so the pane's first-ever
            // genuine model/effort change (with no prior agent switch to
            // absorb) is not itself swallowed as "unsettled". See
            // settledModelWatch's declaration.
            if settledModelWatch == nil {
                settledModelWatch = (project, chatAgent, chatModel, chatEffort)
            }
            Task {
                guard AgentAccountProfiles.supports(chatAgent) else { return }
                await AgentAccountProfiles.refresh(chatAgent, commandemPath: model.commandemPath)
                agentAccounts = AgentAccountProfiles.accounts(for: chatAgent)
            }
        }
        .onChange(of: ChatPaneIdentity(project: project, namespace: chatNamespace)) { next in
            // Fires on a project switch AND on a chat-tab switch (Mission 662):
            // either one swaps the conversation under this persistent view.
            let newProject = next.project
            // Flush the OLD project's debounced draft synchronously
            // before swapping, then load the new project's draft and
            // reset the transient per-conversation UI state. Tool-row
            // expansion is keyed by message UUID, which won't collide
            // across projects, so leaving expandedTools intact is safe
            // — but clear it anyway to match the pre-freeze behavior
            // (each project visit starts with collapsed tools).
            draftSaveTask?.cancel()
            exitHistory(restoreDraft: false)
            pendingAgentHandoff = nil
            matrixBridgePreview = nil
            pendingAgentAccount = nil
            pendingAgentAccountClearsOverride = false
            cancelHeldBurstPreview(keepSeparate: false)
            // A tab being closed has already had its preferences purged; do
            // not write its draft back.
            if !loadedDraftKey.isEmpty, ChatTabStore.isOpen(namespace: loadedDraftKey) {
                if !privacyMode.usesEphemeralRetention {
                    ChatDraftPrefs.setDraft(draft, for: loadedDraftKey)
                }
            }
            // `chat`, `project`, and the `chatAgent` binding in this closure are
            // the conversation being LEFT (an onChange action is the previous
            // render's closure). The new namespace arrives in `next` directly.
            let key = next.namespace
            let newAgent = ChatRegistry.shared.viewState(project: newProject, key: key).chatAgent
            let nextPrivacyMode = PrivacyModePrefs.effective(project: newProject, paneKey: key)
            draft = nextPrivacyMode.usesEphemeralRetention ? "" : ChatDraftPrefs.draft(for: key)
            // The managed block's recorded text belongs to the OLD draft;
            // carrying it forward would misread the new project's own draft
            // as "hand-edited" on the next toggle. Not an edit -- a switch.
            optionDraftManagedBlock = nil
            showAllHistory = false
            expandedTools.removeAll()
            spokenTurnLoop = false
            SpeechPlaybackController.shared.stop()
            loadedDraftKey = key
            consumePendingDraft()
            let switchedAccount = AgentAccountPrefs.supports(newAgent)
                ? ProfileDefaultAccountSwitch.account(
                    agent: newAgent, for: newProject, preferenceKey: key,
                    startedOn: ProfileDefaultAccountSwitch.startedAccount(
                        agent: newAgent, project: newProject, preferenceKey: key)) : "default"
            if switchedAccount != agentAccount { accountMovedBySwitch = true }
            agentAccount = switchedAccount
            // Read side of the account trace (writes trace in AgentAccountPrefs):
            // which agent + key a switch resolved, so a wrong account on
            // switch shows whether the value or the lookup was wrong.
            ChatTrace.note("ACCOUNT-RESOLVE switch project=\(newProject) agent=\(newAgent) key=\(key) -> \(agentAccount)")
            activeWorkModeID = WorkModeStore.activeID(project: newProject, paneKey: key) ?? ""
            privacyMode = nextPrivacyMode
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemAgentAccountChanged)) { _ in
            guard AgentAccountPrefs.supports(chatAgent) else { return }
            pendingAgentAccount = nil
            pendingAgentAccountClearsOverride = false
            let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            agentAccount = ProfileDefaultAccountSwitch.account(agent: chatAgent, for: project, preferenceKey: key)
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemWorkModeChanged)) { note in
            // Loadout shortcuts ride this notification (the body is at its type-check ceiling).
            handleLoadoutShortcut(note)
            let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            if let personaLoadout = ChatTabPersonaLoadout.consume(namespace: key) { applyWorkModeToPane(personaLoadout) }
            activeWorkModeID = WorkModeStore.activeID(project: project, paneKey: key) ?? ""
            privacyMode = PrivacyModePrefs.effective(project: project, paneKey: key)
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemPrivacyModeChanged)) { _ in
            let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            privacyMode = PrivacyModePrefs.effective(project: project, paneKey: key)
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemPromptQualityChanged)) { _ in
            schedulePromptQualityReview()
        }
        // Profile and project are both preference scopes. Re-evaluate when
        // either identity changes so a warning from the prior scope cannot
        // remain visible and a newly enabled scope can review the live draft.
        .onChange(of: chatAgent) { _ in schedulePromptQualityReview() }
        .onChange(of: agentAccount) { _ in schedulePromptQualityReview() }
        .onChange(of: agentAccount) { newAccount in
            // Owner bug 2026-11-21: the picker kept the previous account's
            // models and the selected model, which the new account may not offer.
            guard AgentAccountProfiles.supports(chatAgent) else { return }
            // A usage-limit switch already refreshed and reconciled this account.
            if chat.takeAccountReconcile(for: newAccount) { return }
            let agent = chatAgent, selected = chatModel, path = model.commandemPath
            Task { @MainActor in
                await chat.reconcileModelAfterAccountSwitch(
                    agent: agent, model: selected, account: newAccount, commandemPath: path)
            }
        }
        .onChange(of: project) { _ in schedulePromptQualityReview() }
        .onChange(of: draft) { v in
            draftSaveTask?.cancel()
            let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            draftSaveTask = Task { [key] in
                try? await Task.sleep(nanoseconds: 400_000_000)
                if Task.isCancelled { return }
                if !privacyMode.usesEphemeralRetention {
                    ChatDraftPrefs.setDraft(v, for: key)
                }
            }
            scheduleNudge()
            schedulePromptQualityReview()
        }
        // Another surface (the roadmap's "work on this in chat" buttons) queued
        // text to tee up in the composer -- load it for review (append, never
        // clobber what the user was typing), then clear the one-shot signal. It
        // is NOT auto-sent: passing an action to chat hands it over for the user
        // to edit and send, it doesn't fire an agent turn behind their back.
        .onChange(of: chat.pendingDraft) { _ in consumePendingDraft() }
        .onChange(of: chat.quotaHold) { hold in
            // A timer, account switch, or explicit release can dispatch the
            // originals while this preview is open. Restore the pre-preview
            // draft immediately so the stale combined text cannot be sent as
            // an accidental duplicate.
            if hold == nil { cancelHeldBurstPreview(keepSeparate: false) }
        }
        // The app-level Cmd+F hidden button bumps this (it targets the
        // PRIMARY pane's selected tab, like Cmd+T/the tab cycle -- see
        // ProjectViewState.findRequest); a local click on the header's
        // magnifier button never touches it, so both paths converge on the
        // same showFind/focus behavior without double-toggling each other.
        .onChange(of: findRequest) { _ in
            showFind = true
            // Next runloop turn: the find bar is not mounted until this
            // change renders, and focus on an unmounted field is dropped.
            DispatchQueue.main.async { findFieldFocused = true }
        }
        // The auto-continue menu's "Edit continue text..." flips this flag; present
        // the scoped (This chat / All chats) editor. Reads one non-hot @Observable
        // property, so it costs nothing until the sheet is opened.
        .background(agentSetupPresentation)
        .background(missionChecksPresentation)
        .background(savedActivityPresentation)
        .background(ChatHistoryPaneBinding(
            chat: chat, project: project,
            enabled: true,
            owner: savedHistoryOwner, presentation: $savedHistoryPresentation))
        .sheet(isPresented: Binding(
            get: { chat.showContinueEditor },
            set: { chat.showContinueEditor = $0 }
        )) {
            ContinueTextEditor(chat: chat, project: project)
        }
        .onDisappear {
            cancelHistoryRecallFetch()
            draftSaveTask?.cancel()
            let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
            if privacyMode.usesEphemeralRetention {
                ChatDraftPrefs.setDraft("", for: key)
            } else {
                ChatDraftPrefs.setDraft(draft, for: key)
            }
        }
    }

    private var missionChecksPresentation: some View {
        EmptyView()
        // A click on a message's privacy chip (document link or live row).
        .onReceive(NotificationCenter.default.publisher(for: ChatPrivacyLabel.openSettingsNotification)) { _ in
            model.openSettings(.security)
        }
        .onChange(of: pick) { old, new in
            if old != new, chat.checkScopeID != nil {
                chat.checkScopeID = nil
                chat.notice = "Conversation selection left the checked workspace. New chat work is Unverified; the previous workspace is retained."
            }
        }
        .onChange(of: reloadNonce) { old, new in
            if old != new, chat.checkScopeID != nil {
                chat.checkScopeID = nil
                chat.notice = "Conversation selection left the checked workspace. New chat work is Unverified; the previous workspace is retained."
            }
        }
        .onChange(of: privacyMode) { _, mode in
            if mode.usesEphemeralRetention { chat.checkScopeID = nil }
        }
        .sheet(isPresented: $showingMissionChecks) {
            ChatChecksPane(commandemPath: model.commandemPath, project: project,
                provider: chatAgent, account: agentAccount, chat: chat,
                ephemeral: privacyMode.usesEphemeralRetention) { scope in
                    guard showingMissionChecks, !chat.hasMessages, chat.sessionID == nil, !chat.busy else { return }
                    chat.stop()
                    chat.checkScopeID = scope.id
                    chat.controlKey = chatKey
                    reconnectChat()
                }
        }
    }

    // One compact checkout control in the pane toolbar. Claude's archive is
    // cwd-keyed, so only turn-based providers expose it; their resumed turns
    // accept an explicit cwd and preserve the conversation while moving work.
    func workbenchControls(compact: Bool) -> some View {
        ChatWorkbenchControls(
            agent: chatAgent, info: workbenchInfo, active: chatWorkbench,
            workbenchBusy: workbenchBusy, chatBusy: chat.busy,
            commandemAvailable: model.commandemPath != nil,
            onEnable: { Task { await enableWorkbench() } },
            onLand: { Task { await landWorkbench() } },
            onMain: { chatWorkbench = false },
            compact: compact)
    }

    /// Explicit pane action only. A newly received unhistorical row is not
    /// proof of a user's navigation intent. A retained old composer closure
    /// cannot retire a different chat/project now presented in this pane.
    func leaveSavedHistoryForOwnSend() {
        guard savedHistoryOwner.isPresented(chat: chat, project: project) else { return }
        if savedHistoryPresentation?.hasPagedWindow == true {
            savedHistoryPresentation?.jumpLatest()
        } else {
            savedHistoryOwner.navigation.latest()
        }
    }

    private func consumePendingDraft() {
        guard let queued = chat.pendingDraft, !queued.isEmpty else { return }
        chat.pendingDraft = nil
        draft = ChatDraftPrefs.appendingDraft(queued, to: draft)
    }

    func beginHeldBurstPreview() {
        guard chat.pendingImages.isEmpty, let candidate = chat.heldBurstMerge else { return }
        heldBurstOriginalDraft = draft
        heldBurstOriginalRewind = rewindBeforeIndex
        heldBurstPreview = candidate
        exitHistory(restoreDraft: false)
        draft = candidate.combinedText
        composerFocusNonce &+= 1
    }

    func cancelHeldBurstPreview(keepSeparate: Bool) {
        guard let preview = heldBurstPreview else { return }
        if keepSeparate { heldBurstSuppressedFingerprint = preview.fingerprint }
        draft = heldBurstOriginalDraft
        rewindBeforeIndex = heldBurstOriginalRewind
        heldBurstOriginalDraft = ""
        heldBurstOriginalRewind = nil
        heldBurstPreview = nil
    }

    private var activeWorkModeName: String {
        selectedWorkMode?.name ?? "Loadout"
    }

    /// Pane scope deliberately changes only conversation-owned settings. App
    /// chrome, audio, shortcuts, Guardrails (security persona), and fleet role mappings are
    /// left alone; those require the explicit scope control in Settings.
    private func applyWorkModeToPane(_ workMode: WorkMode) {
        guard workMode.supportsPaneApplication else {
            chat.notice = "This Loadout controls global workers. Apply it using Global defaults in Loadouts."
            return
        }
        let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        pendingAgentAccount = nil
        pendingAgentAccountClearsOverride = false
        chatAgent = workMode.agent
        chatModel = workMode.model
        chatEffort = workMode.effort
        mode = ChatModePrefs.effective(workMode.permissionMode, agent: workMode.agent)
        if AgentAccountPrefs.supports(workMode.agent) {
            let known = AgentAccountProfiles.accounts(for: workMode.agent)
            let account = known.contains(where: { $0.name == workMode.account }) ? workMode.account : "default"
            ProfileDefaultAccountSwitch.commitExplicitAccount(account, agent: workMode.agent, project: project,
                                                              preferenceKey: key)
            agentAccount = account
        } else {
            agentAccount = "default"
        }
        TestPrefsOverride.defaults.set(workMode.integrations, forKey: WorkModeStore.integrationPaneKey(key))
        TestPrefsOverride.defaults.set(workMode.id, forKey: WorkModeStore.paneActiveKey(key))
        if privacyMode.usesEphemeralRetention && !workMode.privacyMode.usesEphemeralRetention {
            chat.endRecoveryLifetime(reason: "private-mode-ended")
        }
        PrivacyModePrefs.set(workMode.privacyMode, paneKey: key)
        privacyMode = workMode.privacyMode
        activeWorkModeID = workMode.id
        NotificationCenter.default.post(name: .commandemWorkModeChanged, object: workMode.id)
    }

    private func setPrivacyMode(_ value: PrivacyMode) {
        guard value.isSupported(agent: chatAgent) else {
            chat.notice = "\(value.label) is unavailable for \(ChatAgentPrefs.label(chatAgent)); no verified ephemeral adapter exists."
            return
        }
        let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        switch paneStaging.requestPrivacy(value, current: privacyMode, busy: chat.busy, key: key) {
        case .staged:
            chat.notice = "Privacy set to \(value.label). Applies on your next message."
            return
        case .unchanged: return
        case .applyNow: break
        }
        applyPrivacyMode(value)
    }

    private var agentPickerBinding: Binding<String> {
        Binding(get: { chatAgent }, set: { requestAgentChange($0) })
    }

    private func requestAgentChange(_ new: String) {
        let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        switch paneStaging.requestAgent(new, current: chatAgent, busy: chat.busy, key: key) {
        case .applyNow: chatAgent = new
        case .staged: chat.notice = "Agent set to \(ChatAgentPrefs.label(new)). Applies on your next message."
        case .unchanged: break
        }
    }

    private func settleStagedPaneChanges() {
        let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        guard let settled = paneStaging.settle(busy: chat.busy, key: key) else { return }
        // Privacy first: the agent change swaps the pane's chat object.
        if let privacy = settled.privacy { applyPrivacyMode(privacy) }
        if let agent = settled.agent { chatAgent = agent }
    }

    private func applyPrivacyMode(_ value: PrivacyMode) {
        let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey
        if value.usesEphemeralRetention {
            pick = .fresh
            ChatDraftPrefs.setDraft("", for: key)
        }
        if privacyMode.usesEphemeralRetention && !value.usesEphemeralRetention {
            chat.endRecoveryLifetime(reason: "private-mode-ended")
        }
        PrivacyModePrefs.set(value, paneKey: key)
        privacyMode = value
    }

    @MainActor private func refreshWorkbench() async {
        workbenchInfo = nil
        guard let all = await CommandemWorkbench.list(
            commandemPath: model.commandemPath, project: project) else { return }
        workbenchInfo = all.first { $0.agent == chatAgent }
        if chatWorkbench && workbenchInfo == nil {
            chatWorkbench = false
            chat.notice = "The \(ChatAgentPrefs.label(chatAgent)) workbench no longer exists; using the main checkout."
        }
    }

    @MainActor private func enableWorkbench() async {
        guard !chat.busy else { return }
        workbenchBusy = true
        defer { workbenchBusy = false }
        if workbenchInfo == nil {
            let result = await CommandemWorkbench.create(
                commandemPath: model.commandemPath, project: project, agent: chatAgent)
            guard result.ok else {
                chat.notice = "Could not create workbench: \(result.combined)"
                return
            }
            await refreshWorkbench()
        }
        guard var info = workbenchInfo else {
            chat.notice = "The workbench was created but could not be resolved."
            return
        }
        // A clean workbench with no commits of its own can be caught up without
        // integrating or stashing user work. Do this before the first routed
        // turn so an old dormant workbench never starts against stale source.
        if info.behind > 0 && info.ahead == 0 && !info.dirty {
            let sync = await CommandemWorkbench.land(
                commandemPath: model.commandemPath, project: project, agent: chatAgent)
            guard sync.ok else {
                chat.notice = "Could not sync workbench: \(sync.combined)"
                return
            }
            await refreshWorkbench()
            guard let refreshed = workbenchInfo else {
                chat.notice = "The synced workbench could not be resolved."
                return
            }
            info = refreshed
        }
        chatWorkbench = true
        chat.notice = "Using \(info.branch). This agent now has its own files, index, and chat slot."
    }

    @MainActor private func landWorkbench() async {
        guard !chat.busy, let info = workbenchInfo else { return }
        workbenchBusy = true
        defer { workbenchBusy = false }
        let result = await CommandemWorkbench.land(
            commandemPath: model.commandemPath, project: project, agent: info.agent)
        chat.notice = result.ok ? result.output : "Workbench land failed: \(result.combined)"
        await refreshWorkbench()
    }

    // fmtTokens renders a token count compactly: 18342 -> "18k".
    private func fmtTokens(_ n: Int) -> String {
        n >= 1000 ? "\(n / 1000)k" : "\(n)"
    }

    // Banner shown when the safety system flags/declines a turn. Offers a
    // one-click retry on the fallback model (hidden when already on it).
    @ViewBuilder
    // filesTouchedPopover lists every file the session read or edited, newest
    // first, each a click-to-open row. An edited file (pencil) is visually
    // distinct from a read-only one (eye), and edited files sort implicitly
    // higher only by recency -- the list is the session's file footprint at a
    // glance, the thing you can't get from VS Code's Claude chat.
    private var filesTouchedPopover: some View {
        let files = chat.filesTouched
        return VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Files this session")
                    .font(.caption.weight(.semibold))
                Spacer()
                Text("\(files.count)")
                    .font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
            }
            .padding(.horizontal, Space.sm).padding(.vertical, 6)
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(files) { f in
                        Button {
                            FileLinkOpen.open(absPath: f.path, project: project, model: model,
                                                              paneKey: chatNamespace)
                            showFiles = false
                        } label: {
                            HStack(spacing: 6) {
                                Image(systemName: f.edited ? "pencil" : "eye")
                                    .font(.system(size: 10))
                                    .foregroundStyle(f.edited ? Color.accentColor : .secondary)
                                    .frame(width: 14)
                                Text(f.name)
                                    .font(.caption)
                                    .lineLimit(1).truncationMode(.middle)
                                Spacer(minLength: 8)
                                Image(systemName: "arrow.up.forward.square")
                                    .font(.system(size: 9)).foregroundStyle(.tertiary)
                            }
                            .contentShape(Rectangle())
                            .padding(.horizontal, Space.sm).padding(.vertical, 5)
                        }
                        .buttonStyle(.plain)
                        .help(f.path)
                    }
                }
            }
            .frame(maxHeight: 280)  // bounded-scroller: cheap file rows, own popover host
        }
        .frame(width: 300)
    }

    // A refusal used to be a one-line wall: "flagged by Claude's safety
    // system", plus a model-switch that doesn't help when the trigger is
    // carried context rather than the model. Claude names no cause by design,
    // so the proxy records what WE sent (resume id, the invisible seed, the
    // turn) and this banner turns that into named next steps -- the
    // no-dead-ends rule applied to a failure we don't control.
    private func flaggedBanner(_ flagged: CommandemChat.FlaggedTurn,
                               canAct: @escaping () -> Bool = { true }) -> some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: Space.sm) {
                Image(systemName: "exclamationmark.shield.fill").foregroundStyle(.orange)
                Text(flagged.hasCarriedContext
                     ? "\(ChatAgentPrefs.label(chatAgent)) declined this turn. It may be reacting to context carried in, not what you typed."
                     : "\(ChatAgentPrefs.label(chatAgent)) declined this turn.")
                    .font(.caption)
                Spacer(minLength: Space.sm)
                Button { guard canAct() else { return }; chat.flaggedTurn = nil } label: {
                    Image(systemName: "xmark")
                }
                .buttonStyle(HoverFillButtonStyle())
                .foregroundStyle(.secondary)
                .accessibilityLabel("Dismiss")
            }
            // Recovery actions, ordered by what most often fixes it. Each is
            // only offered when it would actually change what gets sent.
            HStack(spacing: Space.sm) {
                if flagged.hasCarriedContext {
                    Button("Retry without carried context") { guard canAct() else { return }; retryFlaggedClean() }
                        .font(.caption)
                        .help("Resend on a fresh session with no resumed transcript and no carried summary -- only what you typed.")
                }
                Button("Start a fresh session") { guard canAct() else { return }; startFreshAfterRefusal() }
                    .font(.caption)
                    .help("A retry normally reattaches to the same transcript, so it refuses identically.")
                if chatAgent == "claude", flagFallbackModel != chatModel {
                    Button("Retry on \(ChatModelPrefs.label(flagFallbackModel))") {
                        guard canAct() else { return }
                        retryFlaggedOnFallback()
                    }
                    .font(.caption)
                }
                if let path = flagged.diagnosticPath {
                    Button("Show what was sent") {
                        guard canAct() else { return }
                        NSWorkspace.shared.selectFile(path, inFileViewerRootedAtPath: "")
                    }
                    .font(.caption)
                    .help(path)
                }
            }
            if let detail = flagged.detail, !detail.isEmpty {
                Text(detail)
                    .font(.system(size: 10))
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
                    .textSelection(.enabled)
            }
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.orange.opacity(0.12))
    }
}

// ConfirmCard is the inline per-tool approval prompt: a gated tool waiting on
// the user's Allow/Deny. Deny is the safe choice -- Esc denies; Allow is
// click-only (no Return binding) so a reflexive keypress can't auto-approve;
// the Go proxy fails closed on its own timeout if the window never answers.
// An ELEVATED prompt (a normally-denied tool the session lifted to a human
// decision) renders a heightened red variant so it can never be mistaken for
// an ordinary approval. Extracted from the pane body as a self-contained value
// view so it renders in isolation (the snapshot harness) and stays cheap.
struct ConfirmCard: View {
    let pc: CommandemChat.PendingConfirm
    let onAllow: () -> Void
    let onDeny: () -> Void
    // Always-allow with scope (no dead ends): session | project | global.
    // nil hides the menu (callers that can't route scope, e.g. fixtures).
    var onAlways: ((String) -> Void)? = nil
    @State private var permissionScope = ""

    static func allow(scope: String, once: () -> Void, remember: ((String) -> Void)?) {
        if scope.isEmpty { once() } else { remember?(scope) }
    }

    /// The proxy refuses durable saves for restricted commands. Keep
    /// the existing one-time and conversation choices visible.
    static func offersStandingScopes(floor: Bool, elevated: Bool) -> Bool {
        !floor && !elevated
    }

    private var accent: Color { pc.elevated ? .red : .orange }
    private var title: String {
        pc.elevated
            ? "Allow elevated: \(pc.elevatedNote.isEmpty ? pc.tool : pc.elevatedNote)?"
            : "Allow \(pc.tool)?"
    }

    // The full single-line action row (Deny, the optional duration picker,
    // Allow) -- ViewThatFits's first, preferred candidate. Extracted so the
    // narrow-width fallback below can reuse the exact same Deny/Allow buttons
    // rather than a second, driftable copy.
    @ViewBuilder private var actionRow: some View {
        HStack {
            Spacer()
            Button("Deny", action: onDeny)
                .keyboardShortcut(.cancelAction)
            durationPicker
            Button("Allow") {
                Self.allow(scope: permissionScope, once: onAllow, remember: onAlways)
            }
        }
    }

    @ViewBuilder private var durationPicker: some View {
        if onAlways != nil, !pc.pattern.isEmpty {
            Picker("Permission duration", selection: $permissionScope) {
                Text("Once").tag("")
                Text("Conversation").tag("session")
                if Self.offersStandingScopes(floor: pc.floor, elevated: pc.elevated) {
                    Text("Project").tag("project")
                    Text("All projects").tag("global")
                }
            }
            .labelsHidden().pickerStyle(.menu).fixedSize()
            .accessibilityLabel("Permission duration and scope")
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: pc.elevated ? "exclamationmark.shield.fill" : "hand.raised.fill")
                    .foregroundStyle(accent)
                    .accessibilityHidden(true)
                Text(title)
                    .font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                    .lineLimit(2)
                    .truncationMode(.middle)
                Spacer(minLength: 0)
            }
            .accessibilityElement(children: .combine)
            .accessibilityLabel(pc.elevated
                ? "Elevated permission request: allow normally-blocked \(pc.elevatedNote.isEmpty ? pc.tool : pc.elevatedNote)?"
                : "Permission request: allow \(pc.tool)?")
            if pc.elevated {
                Text("Normally blocked for agents. You're supervising this chat, so you can allow it this once.")
                    .font(ChatAppearancePrefs.chromeFont(11))
                    .foregroundStyle(.red)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if !pc.preview.isEmpty {
                Text(pc.preview)
                    .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(pc.diff.isEmpty ? 3 : 1)
                    .truncationMode(.middle)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if !pc.diff.isEmpty {
                // DiffPreview owns its FIXED-height box (150pt ceiling here).
                // This card renders as a transcript LazyVStack row, so an
                // outer .frame(maxHeight:) made every transcript estimate
                // pass content-probe the nested scroller -- the 2026-08-10
                // 23:40 field wedge (see DiffPreview's doc comment).
                DiffPreview(diff: pc.diff, maxBoxHeight: 150)
            }
            if pc.pattern.isEmpty {
                Text("This request supports one-time approval only.").font(.caption2).foregroundStyle(.secondary)
            }
            if !permissionScope.isEmpty, !pc.pattern.isEmpty {
                Text(pc.pattern).font(.caption2.monospaced()).lineLimit(2)
                    .help("Remember this permission at the selected scope. Sandbox restrictions and explicit deny rules still apply.")
            }
            // ViewThatFits over two candidates, not one HStack (owner report
            // 2026-08-22: "tool approval is going beyond the pane width...
            // messages can't be sent" -- a narrow companion pane squeezed this
            // row below its natural width, and SwiftUI's own overflow
            // response was to TRUNCATE THE BUTTON LABELS ("Deny" -> "D..."),
            // not to wrap or shrink the Picker. A clipped Deny/Allow is worse
            // than the long-preview-text overflow the outer
            // `.frame(maxWidth: .infinity)` already fixed: those two buttons
            // are the one thing on this card that must never become
            // illegible or unreachable. Mirrors the established house
            // pattern (`MissionApprovalRow`'s 35-approval-narrow guard:
            // "the content column truncates, the action cluster keeps its
            // width") by giving the DURATION PICKER -- not the actions -- a
            // row of its own when the full single-line layout doesn't fit.
            ViewThatFits(in: .horizontal) {
                actionRow
                VStack(alignment: .trailing, spacing: 4) {
                    HStack(spacing: 0) { Spacer(minLength: 0); durationPicker }
                    HStack {
                        Spacer()
                        Button("Deny", action: onDeny).keyboardShortcut(.cancelAction)
                        Button("Allow") {
                            Self.allow(scope: permissionScope, once: onAllow, remember: onAlways)
                        }
                    }
                }
            }
        }
        .onChange(of: pc.id) { _ in permissionScope = "" }
        .padding(10)
        // Fill the pane width so a long, unbreakable preview token (a long
        // command/path with no spaces) truncates WITHIN the card instead of
        // widening it past the pane. Without this the VStack sizes to its
        // widest child's intrinsic width and the card overflows horizontally.
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(accent.opacity(0.08))
        .overlay(RoundedRectangle(cornerRadius: Radius.md)
            .stroke(accent.opacity(0.4)))
        .padding(.horizontal, Space.sm).padding(.top, 6)
    }
}


extension ChatPaneView {
    /// Composer isolation: off by default until it is measured on BOTH hot
    /// paths. Env wins either way (the per-invocation hatch a probe needs),
    /// then the persisted preference.
    static var isolateComposer: Bool {
        switch ProcessInfo.processInfo.commandemEnv("ISOLATE_COMPOSER") {
        case "1": return true
        case "0": return false
        default: return TestPrefsOverride.defaults.bool(forKey: "commandem.isolateComposer")
        }
    }

    /// Everything the hosted composer reads BY VALUE from this view. A missing
    /// entry is a silently STALE control, which is worse than a slow one -- so
    /// this list IS the safety contract, and it is a pure function precisely so
    /// the contract can be tested without mounting a pane.
    ///
    /// What is deliberately NOT here: anything reached through an @Observable
    /// (chat, model) or a Binding, because those stay live inside the host's
    /// own graph, and `projectWorkingDir`, which is derived from `project`.
    static func composerKey(project: String, draft: String, mode: String,
                            chatModel: String, chatEffort: String, chatAgent: String,
                            sessionLabel: String, sessionIDs: [String],
                            models: [String], efforts: [String],
                            switchOnFlag: Bool, flagFallbackModel: String,
                            modelNudgeEnabled: Bool, nudge: ChatModelNudge.Suggestion?,
                            promptQualityWarning: ChatPromptQuality.Warning?,
                            fontSizeName: String, controlDensityName: String,
                            bubbleColorName: String, fontDesignName: String,
                            chatAutonomy: String, appearanceMode: String,
                            accentName: String, themeGeneration: Int,
                            stripCompact: Bool = false,
                            suggestionEvidenceIDs: [String] = []) -> [AnyHashable] {
        [AnyHashable(project), AnyHashable(draft), AnyHashable(mode),
         AnyHashable(chatModel), AnyHashable(chatEffort), AnyHashable(chatAgent),
         AnyHashable(sessionLabel), AnyHashable(sessionIDs),
         AnyHashable(models), AnyHashable(efforts),
         AnyHashable(switchOnFlag), AnyHashable(flagFallbackModel),
         AnyHashable(modelNudgeEnabled), AnyHashable(nudge?.tier ?? ""),
         AnyHashable(nudge?.model ?? ""), AnyHashable(nudge?.effort ?? ""),
         AnyHashable(promptQualityWarning?.score ?? 0),
         AnyHashable(promptQualityWarning?.reason ?? ""),
         AnyHashable(fontSizeName), AnyHashable(controlDensityName),
         AnyHashable(bubbleColorName), AnyHashable(fontDesignName),
         AnyHashable(chatAutonomy), AnyHashable(appearanceMode),
         AnyHashable(accentName), AnyHashable(themeGeneration),
         AnyHashable(stripCompact),
         AnyHashable(suggestionEvidenceIDs)]
    }

    var composerIsolationKey: [AnyHashable] {
        Self.composerKey(project: project, draft: draft, mode: mode,
                         chatModel: chatModel, chatEffort: chatEffort,
                         chatAgent: chatAgent, sessionLabel: sessionLabel,
                         sessionIDs: sessions.map(\.id), models: models,
                         efforts: efforts, switchOnFlag: switchOnFlag,
                         flagFallbackModel: flagFallbackModel,
                         modelNudgeEnabled: modelNudgeEnabled, nudge: modelNudge,
                         promptQualityWarning: promptQualityWarning,
                         fontSizeName: fontSizeName,
                         controlDensityName: controlDensityName,
                         bubbleColorName: bubbleColorName,
                         fontDesignName: fontDesignName,
                         chatAutonomy: chatAutonomy,
                         appearanceMode: composerAppearanceMode,
                         accentName: composerAccentName,
                         themeGeneration: composerThemeGeneration,
                         suggestionEvidenceIDs: [nudgeEvidence?.id ?? "",
                            qualityEvidence?.id ?? "", matrixSuggestionEvidence?.id ?? "",
                            transitionSuggestionEvidence?.id ?? ""] + matrixSuggestionPresentationKey)
    }

    private var matrixSuggestionPresentationKey: [String] {
        guard let pending = matrixBridgePreview else { return [] }
        let phase: String
        switch pending.phase {
        case .loading: phase = "loading"
        case .ready: phase = "ready"
        case .sealing: phase = "sealing"
        case .blocked(let message): phase = "blocked:" + message
        }
        return [phase, pending.preview?.previewRevision ?? "",
                pending.selectedIDs.sorted().joined(separator: "\u{0}"),
                pending.expandedIDs.sorted().joined(separator: "\u{0}")]
    }
}


/// Classifies why the pane's start task fired when the chat is not running.
/// A passive remount (view identity change, same chatKey) while a limit
/// resume is staged must leave the chat alone: stop() cancels the staged
/// resume. A key change (account, agent, mode, session...) is a real binding
/// change and keeps today's stop + start.
enum PaneRestartClassifier {
    enum Decision: Equatable { case keepStagedResume, restart }
    enum Reason: String, Equatable { case keyChange = "key_change", viewIdentity = "view_identity" }
    struct Result: Equatable { let decision: Decision; let reason: Reason }

    static func classify(oldKey: String, newKey: String, isRunning: Bool, stagedResume: Bool) -> Result {
        let reason: Reason = oldKey == newKey ? .viewIdentity : .keyChange
        if reason == .viewIdentity, !isRunning, stagedResume {
            return Result(decision: .keepStagedResume, reason: reason)
        }
        return Result(decision: .restart, reason: reason)
    }

    static func traceLine(_ r: Result, oldKey: String, newKey: String, account: String,
                          agent: String, mode: String) -> String {
        "PANE-RESTART reason=\(r.reason.rawValue) decision=\(r.decision == .restart ? "restart" : "keep_staged_resume") "
            + "agent=\(agent) account=\(account) mode=\(mode) oldKey=\(oldKey) newKey=\(newKey)"
    }
}
