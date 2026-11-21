import Foundation
import Observation

/// EXTERNAL adapter proposal only. No compile, application or UI acceptance.
/// Root owns actual lifecycle, binary verification, renderer and navigation.
@MainActor @Observable
final class ChatHistoryPresentation {
    struct Owner {
        let chat: CommandemChat
        let project: String // presented UI identity; may differ from CLI workbench project
        let presentationGeneration: Int
        let executable: String
        let commandemIdentity: String
        let placement: HistoryOrderedEviction.Placement
        init(chat: CommandemChat, project: String, presentationGeneration: Int,
             executable: String, commandemIdentity: String,
             placement: HistoryOrderedEviction.Placement = .unqualified) {
            self.chat = chat; self.project = project
            self.presentationGeneration = presentationGeneration
            self.executable = executable; self.commandemIdentity = commandemIdentity
            self.placement = placement
        }
    }
    struct SettledDocument {
        let messages: [CommandemChat.ChatMessage]
        let newMarker: Date?
        let foldSteps: Bool
    }
    let navigation: ChatHistoryNavigationGate
    let viewport = ChatHistoryViewport()
    private struct State {
        var bindingID: UUID?
        var hasPagedWindow = false
        var pagesInPlace = false
        var preservesFoldedRuns = false
        var readingReserve: ChatHistoryViewport.ReadingReserve?
        var isAvailable = false
        var canRetryOlder = false // semantic refresh only, never a body query
        var publication: UInt64 = 0
        var displayedMessages: [CommandemChat.ChatMessage] = []
        var batch: ChatHistoryPaging.Batch?
        var failure: String?
    }
    private var state = State()
    var bindingID: UUID? { state.bindingID }
    /// Paging keeps a bounded native window and a follow veto even when the
    /// owner did not open the explicit Saved messages reader.
    var isBrowsing: Bool { state.hasPagedWindow && !state.pagesInPlace }
    var hasPagedWindow: Bool { state.hasPagedWindow }
    var pagesInPlace: Bool { state.hasPagedWindow && state.pagesInPlace }
    private var canAdvanceInline: Bool {
        pagesInPlace && (batch?.hasCachedAfter == true || batch?.hasUnloadedAfter == true)
    }
    var preservesFoldedRuns: Bool { state.preservesFoldedRuns }
    var readingReserve: ChatHistoryViewport.ReadingReserve? { state.hasPagedWindow ? state.readingReserve : nil }
    var isAvailable: Bool { state.isAvailable }
    var canRetryOlder: Bool { state.canRetryOlder } // pure body-safe published value
    var publication: UInt64 { state.publication }
    var displayedMessages: [CommandemChat.ChatMessage] { state.displayedMessages }
    var batch: ChatHistoryPaging.Batch? { state.batch }
    var failure: String? { state.failure }

    @ObservationIgnored private let currentOwner: @MainActor () -> Owner?
    @ObservationIgnored private let validateExecutable: @MainActor () -> Bool
    private struct InstalledDocument {
        let document: SettledDocument
        let token: HistoryReadingWindow.Token
    }
    @ObservationIgnored private var installedDocument: InstalledDocument?
    @ObservationIgnored private weak var chat: CommandemChat?
    @ObservationIgnored private var presentedProject = ""
    @ObservationIgnored private var scope: HistoryPageStore.Scope?
    @ObservationIgnored private var executable = ""
    @ObservationIgnored private var controller: ChatHistoryPaging?
    @ObservationIgnored private var controllerID: UUID?
    @ObservationIgnored private var retryOlderIntent = false
    private struct ReadingBinding: Equatable {
        let scope: HistoryPageStore.Scope
        let presentation: UUID
    }
    private enum BindingFailure {
        case source, executable
        var message: String {
            switch self {
            case .source: return "Saved history is unavailable because this session's source binding changed. Jump to latest."
            case .executable: return "Saved history stopped because the selected CLI changed. Jump to latest or reopen the session."
            }
        }
    }
    @ObservationIgnored private var unavailableScope: HistoryPageStore.Scope?
    @ObservationIgnored private var unavailableReason: String?
    @ObservationIgnored private var retiring: ChatHistoryPaging?
    @ObservationIgnored private var lastSnapshot: ChatHistoryViewport.Snapshot?
    @ObservationIgnored private var handoffSnapshot: ChatHistoryViewport.Snapshot?
    #if DEBUG
    var responseQualificationForTesting: String { controller?.responseQualificationForTesting ?? "controllerMissing" }
    @ObservationIgnored private(set) var nativeViewportQualificationForTesting = "notAttempted"
    #endif
    @ObservationIgnored private var parentPayloads: [UUID: CommandemChat.ChatMessage] = [:]
    @ObservationIgnored private var protectedHeldIDs: Set<UUID> = []
    @ObservationIgnored private var payloadKey: [String] = []
    @ObservationIgnored private var payloadIDs: [UUID] = []

    init(navigation: ChatHistoryNavigationGate? = nil,
         currentOwner: @escaping @MainActor () -> Owner?,
         validateExecutable: @escaping @MainActor () -> Bool = { false }) {
        if let navigation {
            self.navigation = navigation
        } else {
            self.navigation = ChatHistoryNavigationGate()
        }
        self.currentOwner = currentOwner
        self.validateExecutable = validateExecutable
    }

    /// Semantic lifecycle only. Repeated configuration of the SAME source
    /// binding never reinstalls a controller or snapshots the live transcript.
    func configure(chat: CommandemChat, project: String) {
        guard let owner = currentOwner() else {
            bindingLostDuringConfigure(chat: chat, project: project, failure: .source)
            return
        }
        guard owner.chat === chat, owner.project == project,
              owner.executable == chat.historyCommandemPath,
              owner.executable.hasPrefix("/"), !owner.executable.contains("\0"),
              !owner.commandemIdentity.isEmpty,
              let next = chat.savedHistoryScope(presentationGeneration: owner.presentationGeneration,
                                                commandemIdentity: owner.commandemIdentity),
              chat.savedHistory != nil else {
            bindingLostDuringConfigure(chat: chat, project: project, failure: .source)
            return
        }
        if unavailableScope == next {
            // A cached owner cannot silently reauthorize a failed binding.
            self.chat = chat; presentedProject = project; scope = next; executable = owner.executable
            if !state.hasPagedWindow { publishUnavailableLatest() }
            return
        }
        if self.chat === chat, presentedProject == project, scope == next,
           executable == owner.executable, bindingID != nil, isAvailable { return }
        guard validateExecutable() else {
            if let binding = readingBinding, self.chat === chat, presentedProject == project {
                latchUnavailable(binding, failure: .executable)
            } else {
                clearLatestBinding()
                if unavailableScope == nil {
                    unavailableScope = next; unavailableReason = BindingFailure.executable.message
                }
                self.chat = chat; presentedProject = project; scope = next; executable = owner.executable
                publishUnavailableLatest()
            }
            return
        }
        unavailableScope = nil; unavailableReason = nil // different, validated lifecycle binding
        retireController()
        navigation.activateLatest()
        self.chat = chat; presentedProject = project; scope = next; executable = owner.executable
        parentPayloads = [:]; protectedHeldIDs = []; payloadKey = []; payloadIDs = []
        lastSnapshot = nil; handoffSnapshot = nil; installedDocument = nil
        let presentation = UUID()
        activate(presentation: presentation, browsing: false)
        var nextState = State()
        nextState.bindingID = presentation // root forces a REAL normal-doc update/remount
        nextState.isAvailable = true
        state = nextState
        resumeReadingPlaceIfRemembered()
    }

    /// A tab switch tears the pager down, so only the reader's PLACE is kept on
    /// the chat: how many older pages were read, and the anchor row.
    private func rememberReadingPlace() {
        guard isBrowsing, let chat, let memo = controller?.readingMemo() else { return }
        chat.historyReadingMemo = memo
    }

    /// Returning to the tab: once the new transcript has mounted, re-enter
    /// browsing and re-read older pages up to the remembered depth (bounded,
    /// off the main thread). The position is approximate, not the old offset.
    private func resumeReadingPlaceIfRemembered() {
        guard let chat, let memo = chat.historyReadingMemo else { return }
        chat.historyReadingMemo = nil
        Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 700_000_000)
            guard let self, self.chat === chat, self.state.isAvailable, !self.hasPagedWindow else { return }
            self.browseSavedHistory()
            guard let controller = self.controller else { return }
            await controller.resume(memo)
            self.refresh(controller)
        }
    }

    /// Called only AFTER actual native storage/ranges/key installation, with
    /// the exact payload and effective fold policy used by that native build.
    func recordInstalledDocument(messages: [CommandemChat.ChatMessage], newMarker: Date?, foldSteps: Bool) {
        guard let token = viewport.currentToken else { installedDocument = nil; return }
        installedDocument = InstalledDocument(
            document: .init(messages: messages, newMarker: newMarker, foldSteps: foldSteps), token: token)
    }

    func deactivate() {
        rememberReadingPlace()
        retireController(); viewport.deactivate(); navigation.deactivate()
        clearValues()
    }
    func jumpLatest() {
        chat?.historyReadingMemo = nil // the reader chose the latest: nothing to return to
        let oldChat = chat, oldProject = presentedProject
        retireController(); viewport.deactivate(); navigation.latest()
        clearValues()
        if unavailableScope != nil { publishUnavailableLatest(); return }
        if let oldChat { configure(chat: oldChat, project: oldProject) }
    }
    func requestOlder() {
        guard state.isAvailable, admitReading(readingBinding) else { return }
        if let controller, controller.batch.browsing,
           controller.batch.windowIDs.isEmpty, controller.batch.cachedRows.isEmpty {
            controller.older(); refresh(controller); return
        }
        viewport.requestOlder()
    }
    func retryOlder() {
        guard state.canRetryOlder, state.isAvailable, isBrowsing, controller != nil,
              !retryOlderIntent, admitReading(readingBinding) else { return }
        retryOlderIntent = true
        defer { retryOlderIntent = false } // admitted callback is synchronous
        viewport.requestOlder() // EXISTING owned intent + fresh snapshot path
    }
    // Declared dependency: symmetric requestNewer in root-approved viewport R3.
    func requestNewer() {
        guard state.isAvailable, admitReading(readingBinding) else { return }
        viewport.requestNewer()
    }

    /// Explicit navigation, NOT preservation of the old legacy-cache anchor.
    /// Root must navigate/remount the new bounded document identified by bindingID.
    func browseSavedHistory() {
        guard !isBrowsing, state.isAvailable, retiring == nil, admitReading(readingBinding) else { return }
        if pagesInPlace {
            state.pagesInPlace = false
            return
        }
        do {
            let baseline = try captureBaseline()
            let ids = try explicitWindow(baseline.order)
            retireController()
            payloadIDs = []; payloadKey = []
            let value = makeController()
            try value.install(scope: baseline.scope, canonicalWireRows: baseline.projection.rows,
                exactSourceIDexistingMessages: baseline.projection.sourceIDs,
                metadata: baseline.projection.metadata, executable: executable,
                latestOnly: baseline.locals, latestOrder: baseline.order)
            try value.beginBrowsing(currentIDs: ids)
            navigation.enterReading()
            // False is deliberate: first canonical storage has no old-anchor
            // premise. Its first subsequent owned intent promotes browsing:true.
            activate(presentation: value.batch.token.presentation, browsing: false)
            refresh(value, bindingID: value.batch.token.presentation)
            state.preservesFoldedRuns = true
            if ids.isEmpty { value.older(); refresh(value) } // this explicit Browse admits one source page
        } catch { refuse("Saved history could not be opened in a bounded window.") }
    }

    private struct Baseline {
        let scope: HistoryPageStore.Scope
        let projection: ChatHistoryReplayCohort.Projection
        let locals: [HistoryReadingWindow.Entry]
        let order: [UUID]
    }
    private enum Invalid: Error { case source, identities, legacyWindow, budget, payload }

    private func captureBaseline() throws -> Baseline {
        guard let scope = freshScope(requireExecutable: true), let chat, let projection = chat.savedHistory,
              let locals = chat.savedHistoryLocalMessages() else { throw Invalid.source }
        let values = projection.messages + locals
        guard values.count <= 500, Set(values.map(\.id)).count == values.count else { throw Invalid.identities }
        parentPayloads = Dictionary(uniqueKeysWithValues: values.map { ($0.id, $0) })
        protectedHeldIDs = Set(chat.heldSends.map(\.id))
        // Canonical source order, then proven current-generation local order.
        // An interleaved/unknown painted legacy layout conservatively fails the
        // automatic contiguous-window check; explicit navigation may use this run.
        return Baseline(scope: scope, projection: projection,
            locals: locals.map { .init(id: $0.id, cost: ChatHistoryReadingCost.cost($0)) },
            order: values.map(\.id))
    }
    private func explicitWindow(_ order: [UUID]) throws -> [UUID] {
        if order.isEmpty { return [] }
        let messages = try order.map { id -> CommandemChat.ChatMessage in
            guard let message = parentPayloads[id] else { throw Invalid.payload }
            return message
        }
        let entries = SavedHistoryReadingUnits.entries(messages)
        guard let range = SavedHistoryReadingUnits.window(entries, newest: false) else { throw Invalid.budget }
        return Array(order[range])
    }
    private func isExactWindow(_ ids: [UUID], in order: [UUID]) -> Bool {
        guard !ids.isEmpty, let first = ids.first, let low = order.firstIndex(of: first),
              ids.count <= HistoryReadingWindow.maximumPaintedSourceRows, low + ids.count <= order.count,
              Array(order[low..<(low + ids.count)]) == ids else { return false }
        let messages = ids.compactMap { parentPayloads[$0] }
        return messages.count == ids.count && SavedHistoryReadingUnits.bounded(SavedHistoryReadingUnits.entries(messages))
    }

    private func freshScope(requireExecutable: Bool = false) -> HistoryPageStore.Scope? {
        guard let scope, unavailableScope != scope,
              let chat, let owner = currentOwner(), owner.chat === chat,
              owner.project == presentedProject, owner.executable == executable,
              owner.commandemIdentity == scope.commandemIdentity,
              owner.presentationGeneration == scope.presentationGeneration,
              chat.historyCommandemPath == executable,
              chat.savedHistoryScope(presentationGeneration: owner.presentationGeneration,
                                     commandemIdentity: owner.commandemIdentity) == scope else { return nil }
        guard !requireExecutable || validateExecutable() else { return nil }
        return scope
    }
    private var readingBinding: ReadingBinding? {
        guard let scope, let presentation = state.bindingID else { return nil }
        return ReadingBinding(scope: scope, presentation: presentation)
    }

    // Reading actions validate before native currentToken can silently refuse.
    // This is semantic admission only; body/currentToken remain memory-only.
    private func admitReading(_ expected: ReadingBinding?) -> Bool {
        guard let expected, readingBinding == expected else { return false }
        guard unavailableScope != expected.scope else { return false }
        guard freshScope() != nil else { latchUnavailable(expected, failure: .source); return false }
        guard validateExecutable() else { latchUnavailable(expected, failure: .executable); return false }
        return true
    }

    private func latchUnavailable(_ expected: ReadingBinding, failure: BindingFailure) {
        guard readingBinding == expected, unavailableScope != expected.scope else { return }
        let preserved = state
        if preserved.hasPagedWindow { viewport.blockUnavailableReadingReplacement() }
        unavailableScope = expected.scope; unavailableReason = failure.message
        retireController() // existing sole Task hold; no child-closure claim
        viewport.deactivate()
        if preserved.hasPagedWindow { navigation.enterReading() } // retain follow veto
        var next = preserved
        next.isAvailable = false; next.canRetryOlder = false; next.failure = failure.message
        state = next // exact prior payload/publication/mode remain installed
    }

    private func bindingLostDuringConfigure(chat: CommandemChat, project: String, failure: BindingFailure) {
        if self.chat === chat, presentedProject == project, let binding = readingBinding {
            latchUnavailable(binding, failure: failure)
        } else { clearLatestBinding() }
    }

    private func publishUnavailableLatest() {
        let reason = unavailableReason ?? BindingFailure.source.message
        guard state.isAvailable || state.canRetryOlder || state.failure != reason else { return }
        var next = state
        next.isAvailable = false; next.canRetryOlder = false; next.failure = reason
        state = next
    }

    private func activate(presentation: UUID, browsing: Bool) {
        viewport.activate(presentation: presentation, browsing: browsing,
            isPresented: { [weak self] in self?.freshScope() != nil },
            protectedIDsNow: { [weak self] in
                guard let self, let ids = self.lastSnapshot?.evidence.currentIDs else { return [] }
                return self.protectedHeldIDs.intersection(Set(ids))
            }, callbacks: callbacks(presentation: presentation))
    }
    private func callbacks(presentation: UUID) -> ChatHistoryViewport.Callbacks {
        let expected = scope.map { ReadingBinding(scope: $0, presentation: presentation) }
        var result = ChatHistoryViewport.Callbacks()
        result.reserveIntent = { [weak self] direction in
            guard let self, self.retiring == nil, self.admitReading(expected) else { return false }
            if let value = self.controller {
                return self.hasPagedWindow && !value.batch.loading && !value.batch.restorePending && !value.batch.restoreFailed
            }
            switch direction { case .older: return self.isAvailable; case .newer: return false }
        }
        result.reachedReadingBottom = { [weak self] in
            guard let self, self.hasPagedWindow, self.readingReserve != nil,
                  self.freshScope() != nil else { return }
            if self.canAdvanceInline {
                self.requestNewer()
            } else {
                self.jumpLatest()
            }
        }
        result.hasNewerInlinePage = { [weak self] in self?.canAdvanceInline == true }
        result.admitted = { [weak self] direction, snapshot in self?.admitted(direction, snapshot, fromScroll: false) }
        result.scrollAdmitted = { [weak self] direction, snapshot in self?.admitted(direction, snapshot, fromScroll: true) }
        result.unavailable = { [weak self] _ in self?.refuse("This view cannot preserve a saved-history reading position. Browse saved history explicitly.") }
        result.restored = { [weak self] token, preserves in
            guard let self, let value = self.controller else { return }
            // Style success with no transaction is a zero-write path,
            // including adapter state. Transaction success still refreshes.
            let expectedTransaction = value.batch.restorePending
            value.nativeLayoutRestored(token: token, preserves: preserves)
            if expectedTransaction || !preserves { self.refresh(value) }
        }
        result.interrupted = { [weak self] token in
            guard let self, let value = self.controller else { return }
            value.interrupted(token: token); self.refresh(value)
        }
        result.publicationRefused = { [weak self] target, installed, _ in
            guard let self, let value = self.controller else { return }
            value.nativePublicationRefused(expected: target, installed: installed); self.refresh(value)
        }
        return result
    }
    private func admitted(_ direction: HistoryReadingWindow.Direction, _ snapshot: ChatHistoryViewport.Snapshot,
                          fromScroll: Bool) {
        guard freshScope() != nil else { viewport.finishIntent(); return }
        lastSnapshot = snapshot
        #if DEBUG
        var admissionPhase = "entry"
        #endif
        do {
            let value: ChatHistoryPaging
            if let existing = controller {
                value = existing
                if state.readingReserve == nil { state.readingReserve = try viewport.readingReserve(for: snapshot) }
                activate(presentation: existing.batch.token.presentation, browsing: true)
            } else {
                #if DEBUG
                admissionPhase = "installedDocumentBinding"
                #endif
                guard let installed = installedDocument,
                      installed.token.presentation == snapshot.evidence.token.presentation,
                      installed.token.publication == snapshot.evidence.token.publication,
                      installed.token.interaction <= snapshot.evidence.token.interaction,
                      installed.document.messages.map(\.id) == snapshot.evidence.currentIDs else { throw Invalid.legacyWindow }
                let document = installed.document
                #if DEBUG
                admissionPhase = "foldedDocumentPolicy"
                #endif
                let boundary = ChatTranscriptView.firstNewBoundary(document.messages, marker: document.newMarker) ?? -1
                let preservesFoldedRuns = document.foldSteps && snapshot.sourceProjection != nil
                guard !document.foldSteps || preservesFoldedRuns
                    || TranscriptDoc.toolRunHeads(document.messages, boundary: boundary).isEmpty else {
                    throw Invalid.legacyWindow // no renderer-issued proof for the folded legacy layout
                }
                #if DEBUG
                admissionPhase = "captureBaseline"
                #endif
                let baseline = try captureBaseline()
                #if DEBUG
                admissionPhase = "payloadCurrent"
                #endif
                guard document.messages.allSatisfy({ parentPayloads[$0.id] == $0 }),
                      snapshot.evidence.token.publication == 0,
                      isExactWindow(snapshot.evidence.currentIDs, in: baseline.order) else { throw Invalid.legacyWindow }
                #if DEBUG
                admissionPhase = "installController"
                #endif
                value = makeController()
                try value.install(scope: baseline.scope, canonicalWireRows: baseline.projection.rows,
                    exactSourceIDexistingMessages: baseline.projection.sourceIDs,
                    metadata: baseline.projection.metadata, executable: executable,
                    latestOnly: baseline.locals, latestOrder: baseline.order,
                    initialNativeToken: snapshot.evidence.token)
                handoffSnapshot = snapshot
                navigation.enterReading()
                // Set the effective renderer policy before browsing publishes.
                // The exact projection permits retaining folds across handoff.
                state.readingReserve = try viewport.readingReserve(for: snapshot)
                state.preservesFoldedRuns = true
                activate(presentation: snapshot.evidence.token.presentation, browsing: true)
                #if DEBUG
                admissionPhase = "beginBrowsing"
                #endif
                try value.beginBrowsing(currentIDs: snapshot.evidence.currentIDs)
                state.pagesInPlace = fromScroll
                handoffSnapshot = nil
            }
            switch direction {
            case .older:
                if retryOlderIntent { value.retryOlder() }
                else { value.older(allowsWindowStep: !state.pagesInPlace) }
            case .newer: value.newer(fetchEvicted: state.pagesInPlace)
            }
            refresh(value)
        } catch {
            #if DEBUG
            print("HISTORY_PRESENTATION_ADMISSION_REFUSED phase=\(admissionPhase) reason=\(String(describing: error))")
            #endif
            handoffSnapshot = nil
            if !hasPagedWindow {
                state.pagesInPlace = false
                state.readingReserve = nil
                state.preservesFoldedRuns = false
                retireController(); navigation.latest()
                if let bindingID { activate(presentation: bindingID, browsing: false) }
            }
            refuse("The current transcript cannot be mapped to saved source rows. Browse saved history explicitly.")
        }
    }

    private func makeController() -> ChatHistoryPaging {
        let id = UUID(); controllerID = id
        let value = ChatHistoryPaging(
            currentScope: { [weak self] in self?.controllerID == id ? self?.freshScope(requireExecutable: true) : nil },
            currentViewport: { [weak self] in self?.nativeViewport(for: id) },
            currentViewportToken: { [weak self] in self?.controllerID == id ? self?.viewport.currentToken : nil },
            rowCost: { row in (try? ChatHistoryRows.message(row)).map(ChatHistoryReadingCost.cost) ?? Int.max },
            preparePublication: { [weak self] view, ids, serial in
                guard let self, self.controllerID == id, let snapshot = self.lastSnapshot,
                      snapshot.evidence.token == view.window.token,
                      snapshot.evidence.currentIDs == view.window.currentIDs,
                      snapshot.evidence.anchorID == view.window.anchorID else { return false }
                do { try self.viewport.preparePublication(snapshot, nextIDs: ids, nextPublication: serial); return true }
                catch {
                    // Name the native refusal (it used to vanish into `false`).
                    ChatHistoryPaging.noteStatus("prepareRefused=\(error)")
                    return false
                }
            }, finishIntent: { [weak self] in if self?.controllerID == id { self?.viewport.finishIntent() } },
            invalidateNavigation: { [weak self] in if self?.controllerID == id { self?.viewport.invalidateNavigation() } })
        controller = value
        observe(value, id: id)
        return value
    }
    private func nativeViewport(for id: UUID) -> ChatHistoryPaging.Viewport? {
        guard controllerID == id, freshScope() != nil else {
            #if DEBUG
            nativeViewportQualificationForTesting = "phase=controllerOrScopeMissing controllerEqual=\(controllerID == id) "
                + viewport.passiveNativeBoundaryForTesting()
            #endif
            return nil
        }
        do {
            let snapshot: ChatHistoryViewport.Snapshot
            if let initial = handoffSnapshot {
                guard initial.evidence.token == viewport.currentToken else {
                    #if DEBUG
                    nativeViewportQualificationForTesting = "phase=staleHandoff " + viewport.passiveNativeBoundaryForTesting()
                    #endif
                    return nil
                }
                snapshot = initial
                #if DEBUG
                nativeViewportQualificationForTesting = "phase=acceptedHandoff " + viewport.passiveNativeBoundaryForTesting()
                #endif
            } else {
                snapshot = try viewport.snapshotForAdoption()
                #if DEBUG
                nativeViewportQualificationForTesting = "phase=acceptedSnapshot " + viewport.passiveNativeBoundaryForTesting()
                #endif
            }
            lastSnapshot = snapshot
            return .init(window: snapshot.evidence,
                cacheProvenBelowViewport: snapshot.evidence.provenBelowViewport,
                placement: currentOwner()?.placement ?? .unqualified)
        } catch {
            #if DEBUG
            let category: String
            if let failure = error as? ChatHistoryViewport.Failure {
                category = "viewport." + String(describing: failure) // finite enum without associated values
            } else if let failure = error as? TranscriptReaderOracle.Invalid {
                category = "oracle." + String(describing: failure) // finite enum without associated values
            } else { category = "unexpectedError" }
            nativeViewportQualificationForTesting = "phase=snapshotThrown failure=\(category) "
                + viewport.passiveNativeBoundaryForTesting()
            #endif
            return nil
        }
    }
    private func observe(_ value: ChatHistoryPaging, id: UUID) {
        withObservationTracking { _ = value.batch } onChange: { [weak self, weak value] in
            Task { @MainActor [weak self, weak value] in
                guard let self, let value, self.controllerID == id, self.controller === value else { return }
                self.refresh(value); self.observe(value, id: id)
            }
        }
    }
    private func refresh(_ value: ChatHistoryPaging, bindingID: UUID? = nil) {
        guard controller === value, let binding = readingBinding else { return }
        guard admitReading(binding) else { return }
        let next = value.batch
        guard next.scope == binding.scope else {
            latchUnavailable(binding, failure: .source)
            return
        }
        var published = state
        if let bindingID { published.bindingID = bindingID }
        if state.hasPagedWindow, state.batch?.windowIDs.isEmpty == true,
           !next.windowIDs.isEmpty, state.bindingID != next.token.presentation {
            // First real rows replace an EMPTY explicit reading document. A
            // fresh identity remounts initial native storage; no old anchor or
            // successful preservation receipt is fabricated.
            published.bindingID = next.token.presentation
            published.readingReserve = nil
            activate(presentation: next.token.presentation, browsing: false)
        }
        if state.hasPagedWindow, state.bindingID != next.token.presentation,
           let receipt = value.explicitWindowStep,
           receipt.scope == binding.scope, receipt.fromPublished == state.batch?.token,
           receipt.toPublished == next.token, next.anchorID == nil, !next.restorePending {
            // Intentional navigation: replace the bounded document without
            // fabricating a successful restoration of the prior viewport.
            published.bindingID = next.token.presentation
            published.readingReserve = nil
            activate(presentation: next.token.presentation, browsing: false)
        }
        published.batch = next
        // Semantic MainActor refresh only: no View getter polls owner/stat.
        published.canRetryOlder = value.canRetryOlder
        guard next.browsing else { state = published; return }
        let key = next.paintedRows.map { "\($0.id):\($0.source.sourceID):\($0.source.revision)" }
        do {
            if payloadIDs != next.windowIDs || payloadKey != key {
                var payloads = parentPayloads
                // Only the controller's immutable PAINTED revisions authorize
                // display. Never inspect cachedRows to update a painted row.
                for row in next.paintedRows {
                    let wire = try JSONDecoder().decode(HistoryPageWire.Row.self, from: row.source.payload)
                    guard wire.sourceID == row.source.sourceID, wire.recordRevision == row.source.revision,
                          (wire.messageBodyTruncated ?? false) == row.source.bodyTruncated else { throw Invalid.payload }
                    payloads[row.id] = try ChatHistoryRows.message(wire, preserving: row.id)
                }
                let messages = try next.windowIDs.map { id -> CommandemChat.ChatMessage in
                    guard let message = payloads[id] else { throw Invalid.payload }; return message
                }
                published.displayedMessages = messages
                payloadIDs = next.windowIDs; payloadKey = key
            }
            published.publication = next.token.publication
            published.hasPagedWindow = true; published.failure = nil
            state = published // payload + token + mode/status publish atomically
        } catch {
            // No invalid payload reaches native storage. Preserve the prior
            // published document; route through the existing pre-swap refusal.
            viewport.rejectPublication(.unavailable, publication: next.token.publication)
            published.failure = "Saved history payload could not be displayed. Jump to latest."
            state = published // prior document/publication remain together
        }
    }
    private func retireController() {
        guard let old = controller else { return }
        let waiting = old.batch.loading
        old.retire()
        controller = nil; controllerID = nil
        lastSnapshot = nil; handoffSnapshot = nil
        if waiting {
            // One retired Task hold; another install is refused until it returns.
            // Joining this Task is NOT a claim that a quarantined child is closed.
            retiring = old
            Task { @MainActor [weak self, old] in
                await old.waitForPendingRead()
                if self?.retiring === old { self?.retiring = nil }
            }
        }
    }
    private func refuse(_ message: String) { viewport.finishIntent(); state.failure = message }
    private func clearLatestBinding() {
        retireController(); viewport.deactivate(); navigation.activateLatest(); clearValues()
    }
    private func clearValues() {
        chat = nil; presentedProject = ""; scope = nil; executable = ""
        state = State()
        parentPayloads = [:]; protectedHeldIDs = []; payloadKey = []; payloadIDs = []
        lastSnapshot = nil; handoffSnapshot = nil; installedDocument = nil
    }
}
