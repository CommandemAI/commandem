import Foundation
import Observation

// EXTERNAL AUTHORING ONLY. No Chat/App dependency, hooks, compile or execution.
// Parent supplies ONLY its eligible canonical-ready cohort and exact provenance.
@MainActor @Observable
final class ChatHistoryPaging {
    typealias Store = HistoryPageStore
    typealias Window = HistoryReadingWindow
    typealias Reader = @Sendable (HistoryPageFetch.Input) async -> HistoryPageFetch.Fetched

    struct Viewport {
        let window: Window.Evidence
        // CURRENT directly qualified geometry, commonly window.provenBelow.
        // Never synthesized from !visible. Painted rows remain protected in
        // Store.complete even when directly measured as below the viewport.
        let cacheProvenBelowViewport: Set<UUID>
        // Explicit reviewed renderer premise; coverage alone cannot certify
        // arbitrary overlay/reordered layouts. Default refuses derived proof.
        var placement: HistoryOrderedEviction.Placement = .unqualified
    }

    struct EvictionAudit {
        let token: Window.Token
        let run: UUID
        let paintedIDs: [UUID]
        let derivedIDs: Set<UUID>
        let evictedIDs: Set<UUID>
        let refusal: HistoryOrderedEviction.Rejection?
        let residentPageCount: Int
    }

    enum Invalid: Error { case scope, metadata, identities, rows, cost, window, initialHandoff }
    enum Status: Equatable {
        case unavailable, ready, loading, retired, viewportRequired, cacheLimit
        case selectorRefused(Window.Rejection), storeRejected(Store.Rejection)
        case readerFailed, cancelled, publicationRefused, restoreFailed, interrupted
        case windowStepSelectionRefused
    }

    // One observable assignment publishes cache, window, metadata and token.
    // cachedRows contains the COMPLETE browsing cache, including changed-latest
    // overlays. Data values share Store's immutable normalized payload storage.
    // Baseline canonical payloads stay parent-owned, addressed ONLY by UUID.
    struct RecoveryWindow {
        let token: Window.Token
        let ids: [UUID]
        let paintedRows: [Store.Row]
    }
    struct Batch {
        let token: Window.Token
        let scope: Store.Scope?
        let browsing: Bool
        let loading: Bool
        let windowIDs: [UUID]
        let anchorID: UUID?
        let cachedRows: [Store.Row]
        // Renderer MUST resolve browsing payloads from paintedRows, then exact
        // parent UUIDs, never dynamically from cachedRows. This pins revisions
        // when new cache rows are admitted but a native swap is refused.
        let paintedRows: [Store.Row]
        let previousWindow: RecoveryWindow?
        let restorePending: Bool
        let restoreFailed: Bool
        let retainedBytes: Int
        let hasCachedBefore: Bool
        let hasCachedAfter: Bool
        let hasUnloadedBefore: Bool
        let hasUnloadedAfter: Bool
        let bodyPreviewLimited: Bool
        let sourceLimited: Bool
        let availability: Store.Availability
        let status: Status
        let failure: String?
    }

    /// An explicit navigation receipt, never an old-anchor preservation proof.
    struct ExplicitWindowStep {
        let scope: Store.Scope
        let fromPublished: Window.Token
        let intent: Window.Token
        let toPublished: Window.Token
    }
    @ObservationIgnored private(set) var explicitWindowStep: ExplicitWindowStep?

    private(set) var batch: Batch
    @ObservationIgnored private var store = Store()
    @ObservationIgnored private var baseline: [Descriptor] = []
    @ObservationIgnored private var overlays: [String: Store.Row] = [:]
    @ObservationIgnored private var costs: [UUID: Int] = [:]
    @ObservationIgnored private var installed: UUID?
    @ObservationIgnored private var representation: String?
    @ObservationIgnored private var executable: String?
    @ObservationIgnored private var task: Task<Void, Never>?
    @ObservationIgnored private var taskID: UUID?
    @ObservationIgnored private var recovery: RecoveryWindow?
    @ObservationIgnored private var expectedRestore: Window.Token?
    @ObservationIgnored private var readAfterTrim: Window.Direction?
    @ObservationIgnored private var didFailRestore = false
    @ObservationIgnored private var publicationSequence: UInt64 = 0
    @ObservationIgnored private var runEpoch = UUID()
    @ObservationIgnored private var runContinuous = false
    @ObservationIgnored private var everInstalledOrRetired = false
    @ObservationIgnored private var initialHandoffToken: Window.Token?
    #if DEBUG
    @ObservationIgnored private(set) var responseQualificationForTesting = "notAttempted"
    #endif
    // Bounded diagnostic seam for source controls, never a product UI signal.
    @ObservationIgnored private(set) var lastEvictionForControls: EvictionAudit?
    @ObservationIgnored private let freshScope: @MainActor () -> Store.Scope?
    @ObservationIgnored private let freshViewport: @MainActor () -> Viewport?
    @ObservationIgnored private let freshViewportToken: @MainActor () -> Window.Token?
    @ObservationIgnored private let rowCost: @MainActor (HistoryPageWire.Row) -> Int
    @ObservationIgnored private let read: Reader
    @ObservationIgnored private let preparePublication: @MainActor (Viewport, [UUID], UInt64) -> Bool
    @ObservationIgnored private let finishIntent: @MainActor () -> Void
    @ObservationIgnored private let invalidateNavigation: @MainActor () -> Void

    @ObservationIgnored private var activities: [UUID: String] = [:]

    private struct Descriptor {
        let id: UUID
        let sourceID: String?
        let revision: String?
        let cost: Int
        var activity: String? = nil
    }

    init(currentScope: @escaping @MainActor () -> Store.Scope?,
         currentViewport: @escaping @MainActor () -> Viewport?,
         currentViewportToken: @escaping @MainActor () -> Window.Token?,
         rowCost: @escaping @MainActor (HistoryPageWire.Row) -> Int,
         preparePublication: @escaping @MainActor (Viewport, [UUID], UInt64) -> Bool,
         finishIntent: @escaping @MainActor () -> Void,
         invalidateNavigation: @escaping @MainActor () -> Void,
         reader: @escaping Reader = { await HistoryPageFetch.read($0) }) {
        freshScope = currentScope; freshViewport = currentViewport
        freshViewportToken = currentViewportToken
        self.rowCost = rowCost; read = reader
        self.preparePublication = preparePublication; self.finishIntent = finishIntent
        self.invalidateNavigation = invalidateNavigation
        batch = Batch(token: .init(presentation: UUID(), publication: 0, interaction: 0),
            scope: nil, browsing: false, loading: false, windowIDs: [], anchorID: nil,
            cachedRows: [], paintedRows: [], previousWindow: nil, restorePending: false, restoreFailed: false,
            retainedBytes: 0, hasCachedBefore: false, hasCachedAfter: false,
            hasUnloadedBefore: false, hasUnloadedAfter: false, bodyPreviewLimited: false,
            sourceLimited: false, availability: .unavailable, status: .unavailable, failure: nil)
    }

    deinit { task?.cancel() }

    // No provider discovery, preferences, fallback history or identity guessing.
    // Metadata is the initial replay wrapper, NEVER an endpoint page replay.
    // Source IDs and local UUIDs must be an exact bijection for this cohort.
    func install(scope: Store.Scope, canonicalWireRows: [HistoryPageWire.Row],
                 exactSourceIDexistingMessages: [String: UUID],
                 metadata: ChatHistoryPageMetadata, executable: String,
                 latestOnly: [Window.Entry] = [], latestOrder: [UUID]? = nil,
                 initialNativeToken: Window.Token? = nil) throws {
        if let token = initialNativeToken {
            // Invalid provided adoption never destroys an existing binding or
            // silently falls back to a new presentation/old captured snapshot.
            guard pristineForNativeHandoff, token.publication == 0,
                  token == freshViewportToken(), freshScope() == scope else { throw Invalid.initialHandoff }
        } else if store.scope != nil && store.scope != scope { retire() }
        guard freshScope() == scope, ["codex", "claude"].contains(scope.provider),
              !scope.commandemIdentity.isEmpty, !scope.project.isEmpty,
              !scope.account.isEmpty, !scope.session.isEmpty,
              executable.hasPrefix("/"), !executable.contains("\0"),
              ![scope.commandemIdentity, scope.project, scope.account, scope.session]
                .contains(where: { $0.contains("\0") }) else { throw Invalid.scope }
        let normalized: Store.Metadata
        do { normalized = try metadata.validated(account: scope.account, session: scope.session, provider: scope.provider) }
        catch { throw Invalid.metadata }
        guard canonicalWireRows.count <= Store.Limits().latestIdentities,
              exactSourceIDexistingMessages.count == canonicalWireRows.count,
              Set(exactSourceIDexistingMessages.values).count == canonicalWireRows.count,
              Set(canonicalWireRows.map(\.sourceID)) == Set(exactSourceIDexistingMessages.keys),
              Set(canonicalWireRows.map(\.sourceID)).count == canonicalWireRows.count else {
            throw Invalid.identities
        }
        var descriptors: [Descriptor] = []
        var identities: [Store.Row] = []
        for row in canonicalWireRows {
            guard Self.supported(row), let id = exactSourceIDexistingMessages[row.sourceID] else {
                throw Invalid.rows
            }
            let cost = rowCost(row)
            guard cost >= 0 else { throw Invalid.cost }
            descriptors.append(.init(id: id, sourceID: row.sourceID, revision: row.recordRevision, cost: cost, activity: SavedHistoryReadingUnits.activity(row)))
            // Store.bind retains ONLY identity/revision, so avoid encoding or
            // retaining another copy of the parent's up-to500 canonical bodies.
            identities.append(.init(id: id, source: .init(sourceID: row.sourceID,
                revision: row.recordRevision, payload: Data(), bodyTruncated: row.messageBodyTruncated ?? false)))
        }
        let canonicalOrder = descriptors.map(\.id)
        let allIDs = Set(canonicalOrder).union(latestOnly.map(\.id))
        let order = latestOrder ?? canonicalOrder
        guard descriptors.count + latestOnly.count <= 500,
              latestOnly.allSatisfy({ $0.cost >= 0 }),
              allIDs.count == descriptors.count + latestOnly.count,
              Set(order) == allIDs, order.count == allIDs.count,
              order.filter({ Set(canonicalOrder).contains($0) }) == canonicalOrder else { throw Invalid.identities }
        descriptors += latestOnly.map { .init(id: $0.id, sourceID: nil, revision: nil, cost: $0.cost) }
        let byID = Dictionary(uniqueKeysWithValues: descriptors.map { ($0.id, $0) })
        descriptors = order.compactMap { byID[$0] }
        guard metadata.bodyPreviewLimited || !canonicalWireRows.contains(where: { $0.messageBodyTruncated == true })
            else { throw Invalid.metadata }
        var replacement = Store()
        try replacement.bind(scope, latest: identities, metadata: normalized)
        // rowCost/parent validation callbacks cannot substitute an older token
        // after changing native interaction or current scope during validation.
        guard freshScope() == scope else { throw Invalid.scope }
        if let token = initialNativeToken {
            guard pristineForNativeHandoff, token.publication == 0,
                  token == freshViewportToken() else { throw Invalid.initialHandoff }
        }
        task?.cancel() // retain sole task slot until its completion acknowledges it
        if initialNativeToken == nil { invalidateNavigation() }
        explicitWindowStep = nil
        store = replacement; baseline = descriptors; overlays = [:]; costs = [:]; activities = [:]
        recovery = nil; expectedRestore = nil; didFailRestore = false
        publicationSequence = 0
        runEpoch = UUID(); runContinuous = true; lastEvictionForControls = nil
        everInstalledOrRetired = true; initialHandoffToken = initialNativeToken
        installed = UUID(); representation = metadata.representation; self.executable = executable
        let token = initialNativeToken ?? Window.Token(presentation: UUID(), publication: 0, interaction: 0)
        batch = makeBatch(token: token, browsing: false, ids: [], anchor: nil,
            bodyLimited: metadata.bodyPreviewLimited, sourceLimited: normalized.limitation != nil,
            painted: [], status: .ready)
    }

    // Parent explicitly supplies its actual painted canonical UUIDs; no suffix,
    // text matching, initial-cache fabrication or automatic full40 admission.
    func beginBrowsing(currentIDs: [UUID]) throws {
        guard synchronizeScope(), !batch.browsing, task == nil,
              (validInitialWindow(currentIDs) || (currentIDs.isEmpty && emptyBootstrapState)) else { throw Invalid.window }
        if let token = initialHandoffToken {
            // Root first activates SAME presentation,browsing:true, preserving
            // frameTrusted, then supplies the actual settled native IDs here.
            guard freshViewportToken() == token, let viewport = freshViewport(),
                  viewport.window.token == token, viewport.window.currentIDs == currentIDs,
                  viewport.window.coverageComplete,
                  freshViewportToken() == token else { throw Invalid.initialHandoff }
            switch Window.select(ordered: inventory(), direction: .older, evidence: viewport.window,
                currentToken: token, hasUnloadedBefore: store.nextCursor != nil, hasUnloadedAfter: false) {
            case .success, .failure(.noProgress): break
            case .failure: throw Invalid.initialHandoff
            }
            guard synchronizeScope() else { throw Invalid.scope }
        }
        initialHandoffToken = nil
        publish(browsing: true, ids: currentIDs, anchor: nil, status: .ready)
    }

    // Parent calls on scrolling/selection/find/layout interaction before taking
    // fresh geometry. Cancels the read but does not pretend its child is joined.
    func readerInteracted() {
        guard synchronizeScope(), batch.browsing else { return }
        cancelCurrentRequest()
        // Native handle is the sole interaction-epoch owner. Its fresh token
        // will invalidate the originating read token; do not invent an epoch.
        publish(status: .cancelled)
    }

    // One explicit action: first move through resident rows, otherwise start one
    // older request. An empty page, selection refusal or EOF never loops.
    func older(allowsWindowStep: Bool = true, allowsTrim: Bool = true) {
        // A call may not release an already owned read/restore reservation.
        guard task == nil, expectedRestore == nil else { return }
        guard synchronizeScope(), !didFailRestore, batch.browsing else { finishIntent(); return }
        if emptyBootstrapState {
            guard let installed, let representation, let executable, let request = store.begin() else {
                finishIntent(); publish(status: .ready); return
            }
            startRead(request, installed: installed, representation: representation,
                      executable: executable, token: batch.token, emptyBootstrap: true)
            return // one source page, never recurse through an empty reply
        }
        guard let viewport = freshViewport(), qualified(viewport) else {
            finishIntent(); publish(status: .viewportRequired)
            return
        }
        if allowsWindowStep, stepShortCompactWindowOlder(viewport) { return }
        if case .success(let selection) = selection(.older, viewport: viewport) {
            publishWindow(selection, viewport: viewport)
            if expectedRestore == nil { finishIntent() }; return
        }
        guard let installed, let representation, let executable,
              let request = store.begin() else { finishIntent(); publish(status: .ready); return }
        startRead(request, installed: installed, representation: representation,
                  executable: executable, token: viewport.window.token, allowsTrim: !allowsWindowStep && allowsTrim)
    }

    /// Two compact source parts can fill the 800-identity budget while their
    /// headers all fit in a short viewport. An earlier part cannot be inserted
    /// while claiming that every old visible alias remains painted. One actual
    /// Older intent may instead open a new bounded window. Cache, cursor and
    /// source identity remain unchanged; the next intent owns any source read.
    private func stepShortCompactWindowOlder(_ viewport: Viewport) -> Bool {
        let evidence = viewport.window
        guard task == nil, taskID == nil, recovery == nil, expectedRestore == nil,
              !didFailRestore, let scope = store.scope, freshScope() == scope,
              let projection = evidence.sourceProjection, projection.isBoundedReadingDocument,
              projection.allSourceIDs == batch.windowIDs,
              batch.windowIDs.count > Window.maximumPaintedRows,
              Set(projection.orderedPaintedRepresentativeIDs).isSubset(of: evidence.visibleIDs)
            else { return false }
        let ordered = inventory()
        guard let first = batch.windowIDs.first, let low = ordered.firstIndex(where: { $0.id == first }) else { return false }
        let target: [UUID]
        if low > 0 {
            // Already-cached earlier units can be opened without a source read.
            let earlier = Array(ordered[..<low])
            guard let range = SavedHistoryReadingUnits.window(earlier, newest: true) else { return false }
            target = earlier[range].map(\.id)
        } else {
            guard store.availability == .ready, store.nextCursor != nil else { return false }
            let current = Array(ordered.prefix(batch.windowIDs.count))
            let units = SavedHistoryReadingUnits.make(current)
            guard units.count > 1, let firstUnit = units.first,
                  firstUnit.range.count < current.count else { return false }
            target = current[firstUnit.range].map(\.id)
        }
        guard target != batch.windowIDs, !target.isEmpty else { return false }
        guard evidence.protectedIDs.isEmpty else {
            finishIntent(); publish(status: .windowStepSelectionRefused); return true
        }
        // Scope and native interaction must still be the qualified intent's.
        guard freshScope() == scope, freshViewportToken() == evidence.token else {
            finishIntent(); publish(status: .viewportRequired); return true
        }
        let before = batch.token
        let after = Window.Token(presentation: UUID(), publication: 0, interaction: 0)
        let selected = Set(target)
        let painted = cacheRows.filter { selected.contains($0.id) }
        finishIntent(); invalidateNavigation()
        installed = UUID(); runEpoch = UUID(); publicationSequence = 0
        initialHandoffToken = nil
        explicitWindowStep = .init(scope: scope, fromPublished: before, intent: evidence.token, toPublished: after)
        batch = makeBatch(token: after, browsing: true, ids: target, anchor: nil,
            bodyLimited: batch.bodyPreviewLimited, sourceLimited: batch.sourceLimited,
            painted: painted, status: .ready)
        return true
    }

    // Semantic affordance only. This may consult the full current-scope closure
    // (including executable validation); adapter publishes a pure State Bool.
    // NEVER evaluate this getter in a SwiftUI body.
    var canRetryOlder: Bool {
        guard installed != nil, batch.browsing, !didFailRestore,
              task == nil, taskID == nil, expectedRestore == nil, recovery == nil,
              let scope = store.scope, freshScope() == scope else { return false }
        return retryCandidate() != nil
    }

    // Probe a value COPY, preserving Store's private local-limit privilege.
    // An invalid-response/source/refresh limit cannot be made ready here.
    private func retryCandidate() -> Store? {
        var candidate = store
        switch store.availability {
        case .ready:
            guard store.lastFailure != nil, store.lastFailureDisposition == .retryable else { return nil }
        case .limited:
            candidate.retryAfterLocalLimit()
            guard candidate.availability == .ready else { return nil }
        case .unavailable, .end, .refreshRequired: return nil
        }
        return candidate
    }

    // Explicitly retry the failed unadopted page at its retained cursor, after
    // a NEW owned native intent/snapshot. No cached move, payload reset or loop.
    func retryOlder() {
        guard task == nil, expectedRestore == nil else { return }
        guard synchronizeScope(), !didFailRestore, batch.browsing,
              recovery == nil else { finishIntent(); return }
        guard let viewport = freshViewport(), qualified(viewport) else {
            finishIntent(); publish(status: .viewportRequired); return
        }
        guard let installed, let representation, let executable,
              var candidate = retryCandidate(), let request = candidate.begin(),
              freshScope() == request.scope, store.scope == request.scope,
              freshViewportToken() == viewport.window.token else { finishIntent(); return }
        store = candidate // transactional rearm+begin only after fresh witnesses
        startRead(request, installed: installed, representation: representation,
                  executable: executable, token: viewport.window.token)
    }

    private func startRead(_ request: Store.Request, installed: UUID, representation: String,
                           executable: String, token: Window.Token, emptyBootstrap: Bool = false,
                           allowsTrim: Bool = false) {
        let input = HistoryPageFetch.Input(executable: executable, request: request,
                                          representation: representation, limit: Window.step)
        let intentRun = runEpoch
        #if DEBUG
        responseQualificationForTesting = "started"
        #endif
        let id = UUID(); taskID = id
        let reader = read
        task = Task { [weak self] in
            let fetched = await reader(input)
            self?.finish(fetched, binding: installed, token: token, intentRun: intentRun, taskID: id,
                         emptyBootstrap: emptyBootstrap, allowsTrim: allowsTrim)
        }
        // Loading changes no painted component/identity. Preserve the evidence
        // token so geometry remains valid until interaction/layout invalidates it.
        publish(status: .loading, advancePublication: false)
    }

    func newer(fetchEvicted: Bool = true, allowsTrim: Bool = true) {
        guard task == nil, expectedRestore == nil else { return }
        guard synchronizeScope(), !didFailRestore, batch.browsing else { finishIntent(); return }
        guard let viewport = freshViewport(), qualified(viewport) else {
            finishIntent(); publish(status: .viewportRequired); return
        }
        switch selection(.newer, viewport: viewport) {
        case .success(let selection):
            publishWindow(selection, viewport: viewport)
            if expectedRestore == nil { finishIntent() }
        case .failure(.noProgress) where fetchEvicted && !batch.hasCachedAfter && batch.hasUnloadedAfter:
            guard let installed, let representation, let executable, let request = store.begin(.newer) else {
                finishIntent(); publish(status: .readerFailed); return
            }
            startRead(request, installed: installed, representation: representation,
                      executable: executable, token: viewport.window.token, allowsTrim: allowsTrim)
        case .failure(let rejection):
            Self.noteRefusal("newer window not installed", rejection)
            finishIntent(); publish(status: .selectorRefused(rejection))
        }
    }

    /// The last selector refusal, as one line (the rejection and HistoryReadingWindow's numbers).
    nonisolated(unsafe) static var lastRefusalForDiagnostics = ""
    /// The statuses published lately, newest last: status names and response phases only, never content.
    /// A page that is fetched and not installed leaves its reason here (a selector refusal is one of
    /// several ways out of `finish`; the others publish a status and nothing else).
    nonisolated(unsafe) static var statusTrailForDiagnostics: [String] = []

    static func noteStatus(_ entry: String) {
        statusTrailForDiagnostics.append(entry)
        if statusTrailForDiagnostics.count > 32 { statusTrailForDiagnostics.removeFirst(16) }
    }

    static func noteRefusal(_ what: String, _ rejection: Window.Rejection) {
        let line = "\(what): selector refused \(rejection) (\(Window.lastDiagnostics.summary))"
        lastRefusalForDiagnostics = line
        NSLog("commandem-history: %@", line)
    }

    // Exact native completion receipt. A failed Oracle criterion is a failure,
    // NOT permission to perform an unqualified reverse swap. Keep prior payload
    // versions available for reviewed recovery and disable further paging.
    func restored(token: Window.Token, preserves: Bool) {
        guard synchronizeScope(), expectedRestore == token else { return }
        let qualified = preserves && freshViewportToken() == token
        expectedRestore = nil
        let continuation = readAfterTrim
        readAfterTrim = nil
        if qualified { recovery = nil } else { didFailRestore = true }
        if qualified, let continuation {
            switch continuation {
            case .older: older(allowsWindowStep: false, allowsTrim: false)
            case .newer: newer(allowsTrim: false)
            }
            return
        }
        finishIntent()
        publish(status: qualified ? .ready : .restoreFailed)
    }

    // Native also owns style/layout rebuilds with no controller transaction.
    // Keep the existing exact expectedRestore branch untouched. A successful
    // no-transaction receipt is deliberately a zero-write path.
    func nativeLayoutRestored(token: Window.Token, preserves: Bool) {
        if expectedRestore != nil { restored(token: token, preserves: preserves); return }
        guard !preserves, !didFailRestore, installed != nil, batch.browsing,
              synchronizeScope(), token == freshViewportToken(),
              token.presentation == batch.token.presentation,
              token.publication == batch.token.publication else { return }
        didFailRestore = true
        cancelCurrentRequest() // owned Task slot remains held through real return
        publish(status: .restoreFailed)
        // No reverse swap, publication advance, or unrelated intent completion.
    }

    // Intentional user interruption AFTER native target storage was installed.
    // No preservation verdict and no reverse swap; native owns interaction.
    func interrupted(token: Window.Token) {
        guard synchronizeScope(), expectedRestore == token,
              let current = freshViewportToken(), current.presentation == token.presentation,
              current.publication == token.publication, current.interaction >= token.interaction else { return }
        expectedRestore = nil; recovery = nil; readAfterTrim = nil
        finishIntent(); publish(status: .interrupted)
    }

    // Native remeasured OLD storage and refused BEFORE mutating it, despite an
    // earlier prepare acceptance. Reconcile Batch with the still-installed old
    // storage; this is not a post-swap geometry rollback. Unknown installed token
    // is a failure requiring explicit Latest rather than a guessed publication.
    func nativePublicationRefused(expected: Window.Token, installed: Window.Token?) {
        guard synchronizeScope(), expectedRestore == expected, let previous = recovery else { return }
        readAfterTrim = nil
        guard let installed,
              installed.presentation == previous.token.presentation,
              installed.publication == previous.token.publication,
              installed == freshViewportToken() else {
            expectedRestore = nil; didFailRestore = true
            finishIntent(); publish(status: .restoreFailed); return
        }
        expectedRestore = nil; recovery = nil; finishIntent()
        batch = makeBatch(token: installed, browsing: true, ids: previous.ids,
            anchor: nil, bodyLimited: batch.bodyPreviewLimited, sourceLimited: batch.sourceLimited,
            painted: previous.paintedRows, status: .publicationRefused)
    }

    // Jump Latest retires browsing and cancels ownership. Parent displays its
    // latest/live model; fresh canonical ready must reinstall pagination metadata.
    func jumpLatest() { retire() }

    // Parent must call on scope/presentation lifecycle changes. Every public
    // action and result independently checks the fresh closure as well.
    @discardableResult func synchronizeScope() -> Bool {
        guard let scope = store.scope, installed != nil, freshScope() == scope else {
            if installed != nil { retire() }
            return false
        }
        return true
    }

    func retire() {
        explicitWindowStep = nil
        task?.cancel() // actual Capture cleanup remains qualified F1's job
        invalidateNavigation()
        _ = store.jumpLatest(); store = Store()
        baseline = []; overlays = [:]; costs = [:]; activities = [:]
        recovery = nil; expectedRestore = nil; readAfterTrim = nil; didFailRestore = false
        publicationSequence = 0
        runEpoch = UUID(); runContinuous = false; lastEvictionForControls = nil
        everInstalledOrRetired = true; initialHandoffToken = nil
        installed = nil; representation = nil; executable = nil
        let token = Window.Token(presentation: UUID(), publication: 0, interaction: 0)
        batch = makeBatch(token: token, browsing: false, ids: [], anchor: nil,
                          bodyLimited: false, sourceLimited: false, painted: [], status: .retired)
    }

    // Deterministic source-control join seam; joins only this controller Task,
    // never claims quarantined Process/descriptor cleanup from awaiting a Task.
    func waitForPendingRead() async { let pending = task; await pending?.value }

    // MARK: Reading memo (keep the reader's place across a tab switch)
    //
    // Trigger: owner, "why can i still not scroll up in codex chats", and the
    // pager restarting when the tab changes. The window itself is tied to a
    // native document that no longer exists after a switch, so only the PLACE is
    // remembered: how many older pages were read and the anchor row's source id.
    // Returning re-reads that many pages (bounded) and the position is
    // approximate, never the exact offset.

    /// The source identity only: generations and the chat object change on a
    /// restart, the session does not.
    struct ReadingSource: Equatable {
        let commandemIdentity: String
        let project: String
        let workbench: Bool
        let provider: String
        let account: String
        let session: String
        init(_ scope: Store.Scope) {
            commandemIdentity = scope.commandemIdentity; project = scope.project; workbench = scope.workbench
            provider = scope.provider; account = scope.account; session = scope.session
        }
    }
    struct ReadingMemo: Equatable {
        let source: ReadingSource
        let reads: Int
        let anchorSourceID: String?
    }
    @ObservationIgnored private(set) var adoptedReads = 0

    func readingMemo() -> ReadingMemo? {
        guard batch.browsing, adoptedReads > 0, let scope = batch.scope else { return nil }
        var anchor: String?
        if let id = batch.anchorID {
            anchor = (batch.paintedRows + batch.cachedRows).first { $0.id == id }?.source.sourceID
        }
        return ReadingMemo(source: ReadingSource(scope), reads: adoptedReads, anchorSourceID: anchor)
    }

    /// Re-read older pages until the remembered depth, at most `pageCap`
    /// reads, off the main thread (each read is the existing async source
    /// page) and never past a refusal. Returns how many pages are loaded.
    @discardableResult
    func resume(_ memo: ReadingMemo, pageCap: Int = 8, afterEachRead: @MainActor () -> Void = {}) async -> Int {
        guard let scope = freshScope(), ReadingSource(scope) == memo.source, batch.browsing else { return adoptedReads }
        let target = min(memo.reads, pageCap)
        var intents = 0
        while adoptedReads < target, intents < pageCap * 3 {
            intents += 1
            older()
            await waitForPendingRead()
            afterEachRead()
            switch batch.status {
            case .viewportRequired, .readerFailed, .publicationRefused, .cancelled, .restoreFailed, .retired, .unavailable:
                return adoptedReads
            default: break
            }
            if batch.availability == .end { break }
        }
        return adoptedReads
    }

    /// Same painted content: presentation and publication match. The
    /// interaction epoch advances on every scroll event and is not content.
    static func sameContent(_ lhs: Window.Token, _ rhs: Window.Token) -> Bool {
        lhs.presentation == rhs.presentation && lhs.publication == rhs.publication
    }

    private func finish(_ fetched: HistoryPageFetch.Fetched, binding: UUID,
                        token: Window.Token, intentRun: UUID, taskID id: UUID,
                        emptyBootstrap: Bool, allowsTrim: Bool) {
        guard taskID == id else { return }
        task = nil; taskID = nil
        defer { if expectedRestore == nil { finishIntent() } }
        guard synchronizeScope() else {
            if batch.loading { publish(status: batch.status) }; return
        }
        guard installed == binding else { publish(status: batch.status); return }
        let request = fetched.input.request
        guard let currentScope = freshScope(), currentScope == store.scope else { retire(); return }
        // A real native style Oracle failure can occur while this read is
        // blocked. Its late success/cancellation cannot adopt or clear failure.
        guard !didFailRestore else { publish(status: .restoreFailed); return }
        if emptyBootstrap {
            finishEmptyBootstrap(fetched, binding: binding, token: token, intentRun: intentRun, currentScope: currentScope)
            return
        }
        #if DEBUG
        // Pass through each original predicate at its original short-circuit
        // position. No repeated scope/native measurement or extra layout.
        func recordResponse(_ phase: String, viewport: Viewport? = nil) {
            Self.noteStatus("response=" + phase)
            responseQualificationForTesting = [
                "phase=\(phase)", "batchPub=\(batch.token.publication)",
                "requestPub=\(token.publication)", "batchInteraction=\(batch.token.interaction)",
                "requestInteraction=\(token.interaction)", "browsing=\(batch.browsing)",
                "batchCount=\(batch.windowIDs.count)",
                "viewportCount=\(viewport?.window.currentIDs.count ?? -1)",
                "viewportIDsEqual=\(viewport.map { ($0.window.currentIDs == batch.windowIDs).description } ?? "notAttempted")"
            ].joined(separator: " ")
        }
        func responseAllows(_ condition: Bool, _ phase: String, viewport: Viewport? = nil) -> Bool {
            if !condition { recordResponse(phase, viewport: viewport) }
            return condition
        }
        func responseViewport() -> Viewport? {
            let value = freshViewport() // exactly the original single invocation
            if value == nil { recordResponse("freshViewportMissing") }
            return value
        }
        guard responseAllows(!Task.isCancelled, "taskCancelled"),
              responseAllows(!fetched.originCancelled, "fetchedOriginCancelled"),
              responseAllows(batch.token.presentation == token.presentation, "batchPresentationChanged"),
              responseAllows(batch.token.publication == token.publication, "batchPublicationChanged"),
              responseAllows(batch.browsing, "browsingEnded"),
              responseAllows(fetched.input.executable == executable, "executableChanged"),
              responseAllows(fetched.input.representation == representation, "representationChanged"),
              responseAllows(store.inFlight == request, "inFlightChanged"),
              responseAllows(currentScope == request.scope, "requestScopeChanged"),
              let viewport = responseViewport(),
              responseAllows(Self.sameContent(viewport.window.token, token), "viewportTokenChanged", viewport: viewport),
              responseAllows(qualified(viewport), "viewportQualificationRejected", viewport: viewport) else {
            _ = store.fail(request, currentScope: currentScope,
                           reason: "The reading position changed; request older history again.")
            publish(status: .viewportRequired); return
        }
        recordResponse("accepted", viewport: viewport)
        #else
        guard !Task.isCancelled, !fetched.originCancelled,
              batch.token.presentation == token.presentation,
              batch.token.publication == token.publication, batch.browsing,
              fetched.input.executable == executable,
              fetched.input.representation == representation,
              store.inFlight == request,
              currentScope == request.scope,
              let viewport = freshViewport(), Self.sameContent(viewport.window.token, token), qualified(viewport) else {
            _ = store.fail(request, currentScope: currentScope,
                           reason: "The reading position changed; request older history again.")
            publish(status: .viewportRequired); return
        }
        #endif
        // The read completed against a window that is still the same content.
        // Scrolling since the read began only advanced the interaction epoch;
        // anchor on the fresh viewport instead of discarding the page.
        let token = viewport.window.token
        let oldRun = orderedRun()
        let newer = request.direction == .newer
        var derived = Set<UUID>()
        var proofRefusal: HistoryOrderedEviction.Rejection?
        if case .page(let page)? = fetched.decoded {
            guard newer || HistoryOrderedEviction.olderExtension(page.storePage.rows, in: oldRun) else {
                _ = store.fail(request, currentScope: currentScope,
                    reason: "History source order was inconsistent.", disposition: .invalidResponse)
                lastEvictionForControls = EvictionAudit(token: token, run: oldRun.id,
                    paintedIDs: batch.windowIDs, derivedIDs: [], evictedIDs: [], refusal: .order,
                    residentPageCount: store.residentPageCount)
                publish(status: .readerFailed); return
            }
            guard let first = evictionSnapshot(fetched, binding: binding, intentRun: intentRun,
                                               token: token, viewport: viewport) else { retire(); return }
            switch HistoryOrderedEviction.make(first, incoming: page.storePage.rows) {
            case .failure(let reason):
                proofRefusal = reason
                // These two premises only disable UNMOUNTED eviction. Direct
                // measured evidence and normal bounded cache admission remain.
                guard reason == .placement || reason == .paintedRevision else {
                    _ = store.fail(request, currentScope: currentScope,
                        reason: "History reading evidence changed; request again.")
                    publish(status: .viewportRequired); return
                }
            case .success(let proof):
                guard let fresh = evictionSnapshot(fetched, binding: binding, intentRun: intentRun,
                                                   token: token, viewport: viewport),
                      case .success(let permitted) = HistoryOrderedEviction.revalidate(proof,
                          current: fresh, incoming: page.storePage.rows) else {
                    if freshScope() != currentScope { retire() }
                    else {
                        _ = store.fail(request, currentScope: currentScope,
                            reason: "History reading evidence changed; request again.")
                        publish(status: .viewportRequired)
                    }
                    return
                }
                derived = permitted
            }
        }
        guard freshScope() == currentScope, freshViewportToken() == token else { retire(); return }
        lastEvictionForControls = EvictionAudit(token: token, run: oldRun.id,
            paintedIDs: batch.windowIDs, derivedIDs: derived, evictedIDs: [], refusal: proofRefusal,
            residentPageCount: store.residentPageCount)
        // Candidate transaction: Store.complete first, selector second. Retain
        // every painted UUID through Store eviction so selector refusal can
        // safely keep the EXACT old painted window, including its row payloads.
        var candidate = store
        var adopted: Store.Adoption?
        let result = HistoryPageFetch.adopt(fetched, store: &candidate,
            currentScope: currentScope, currentRepresentation: representation!,
            anchorID: viewport.window.anchorID,
            protectedIDs: Set(batch.windowIDs).union(viewport.window.protectedIDs),
            provenBelowViewport: newer ? [] : viewport.cacheProvenBelowViewport.union(derived),
            provenAboveViewport: newer ? derived : [],
            publish: { adopted = $0 })
        switch result {
        case .stale:
            _ = store.fail(request, currentScope: currentScope, reason: "The history request was cancelled.")
            publish(status: .cancelled)
        case .failed:
            store = candidate; publish(status: .readerFailed)
        case .completed(.stale):
            publish(status: .cancelled)
        case .completed(.rejected(let rejection)):
            store = candidate
            let direction: Window.Direction = newer ? .newer : .older
            if allowsTrim, rejection == .retentionLimit,
               case .success(let selected) = selection(direction, viewport: viewport, trimming: true) {
                if !newer { store.retryAfterLocalLimit() }
                publishWindow(selected, viewport: viewport)
                if expectedRestore != nil { readAfterTrim = direction }
            } else {
                publish(status: .storeRejected(rejection))
            }
        case .completed(.adopted):
            guard let adopted, case .page(let page)? = fetched.decoded else {
                _ = store.fail(request, currentScope: currentScope, reason: "The history result was inconsistent.",
                               disposition: .invalidResponse)
                publish(status: .readerFailed); return
            }
            guard HistoryOrderedEviction.transition(old: store.rows, new: candidate.rows,
                incoming: page.storePage.rows, adoption: adopted, painted: Set(batch.windowIDs),
                direction: request.direction) else {
                _ = store.fail(request, currentScope: currentScope,
                    reason: "History source order changed during adoption.", disposition: .invalidResponse)
                publish(status: .readerFailed); return
            }
            var nextOverlays = overlays
            for row in adopted.latestReplacements { nextOverlays[row.source.sourceID] = row }
            let retained = candidate.rows + Array(nextOverlays.values)
            // Store's800/4MiB bound ALSO includes changed-latest overlays here.
            // Refuse transactionally rather than leaking a second payload cache.
            guard fits(retained + batch.paintedRows + (recovery?.paintedRows ?? [])) else {
                _ = store.fail(request, currentScope: currentScope,
                    reason: "The browsing history cache is full. Jump to latest to clear it.")
                publish(status: .cacheLimit); return
            }
            let pageCosts = Dictionary(uniqueKeysWithValues: page.typedRows.map { ($0.sourceID, rowCost($0)) })
            let pageActivities = Dictionary(uniqueKeysWithValues: page.typedRows.compactMap { row in
                SavedHistoryReadingUnits.activity(row).map { (row.sourceID, $0) }
            })
            guard pageCosts.values.allSatisfy({ $0 >= 0 }) else {
                _ = store.fail(request, currentScope: currentScope,
                    reason: "History display cost was invalid.", disposition: .invalidResponse)
                publish(status: .readerFailed); return
            }
            guard freshScope() == currentScope, installed == binding,
                  freshViewportToken() == token, runEpoch == intentRun,
                  store.inFlight == request else {
                if freshScope() != currentScope { retire() }
                else {
                    _ = store.fail(request, currentScope: currentScope,
                        reason: "History reading evidence changed during display preparation.")
                    publish(status: .viewportRequired)
                }
                return
            }
            var nextCosts = costs
            var nextActivities = activities
            for row in adopted.inserted + adopted.replaced + adopted.latestReplacements {
                nextCosts[row.id] = pageCosts[row.source.sourceID]
                nextActivities[row.id] = pageActivities[row.source.sourceID]
            }
            let retainedIDs = Set(retained.map(\.id))
            nextCosts = nextCosts.filter { retainedIDs.contains($0.key) }
            nextActivities = nextActivities.filter { retainedIDs.contains($0.key) }
            store = candidate; overlays = nextOverlays; costs = nextCosts; activities = nextActivities
            if !newer { adoptedReads += 1 }
            runEpoch = UUID() // cursor/order/segment proof cannot be reused
            runContinuous = true
            lastEvictionForControls = EvictionAudit(token: token, run: oldRun.id,
                paintedIDs: batch.windowIDs, derivedIDs: derived,
                evictedIDs: Set(adopted.evicted.map(\.id)), refusal: proofRefusal,
                residentPageCount: store.residentPageCount)
            // No await between full fresh binding checks, cache commit, window
            // selection and this ONE observable batch publication.
            let bodyLimited = batch.bodyPreviewLimited || page.bodyPreviewLimited
            let sourceLimited = batch.sourceLimited || page.storePage.metadata.limitation != nil
            switch selection(newer ? .newer : .older, viewport: viewport) {
            case .success(let selected):
                publishWindow(selected, viewport: viewport, bodyLimited: bodyLimited,
                              sourceLimited: sourceLimited)
            case .failure(let rejection):
                // The page was fetched and cached, and the reader did not move. Say so, with the numbers
                // that decided it (never content): this path used to be silent.
                Self.noteRefusal("history page fetched but not installed", rejection)
                publish(bodyLimited: bodyLimited, sourceLimited: sourceLimited,
                        status: .selectorRefused(rejection))
            }
        }
    }

    // There is no old viewport/anchor when the entire source/local reading
    // inventory is empty. Only explicit navigation can use this path, and it
    // ends permanently when the first real rows are published.
    private var emptyBootstrapState: Bool {
        baseline.isEmpty && store.rows.isEmpty && overlays.isEmpty
            && batch.windowIDs.isEmpty && batch.paintedRows.isEmpty
            && recovery == nil && expectedRestore == nil && initialHandoffToken == nil
    }

    private func finishEmptyBootstrap(_ fetched: HistoryPageFetch.Fetched, binding: UUID,
                                      token: Window.Token, intentRun: UUID, currentScope: Store.Scope) {
        let request = fetched.input.request
        let nativeToken = freshViewportToken()
        guard emptyBootstrapState, !Task.isCancelled, !fetched.originCancelled,
              installed == binding, runEpoch == intentRun, batch.browsing,
              batch.token == token, store.inFlight == request,
              currentScope == request.scope, fetched.input.executable == executable,
              fetched.input.representation == representation,
              nativeToken == nil || nativeToken == token else {
            _ = store.fail(request, currentScope: currentScope, reason: "The empty history binding changed. Request older history again.")
            publish(status: .viewportRequired); return
        }
        var candidate = store
        let result = HistoryPageFetch.adopt(fetched, store: &candidate, currentScope: currentScope,
            currentRepresentation: representation!, anchorID: nil, publish: { _ in })
        switch result {
        case .stale, .completed(.stale): publish(status: .cancelled)
        case .failed: store = candidate; publish(status: .readerFailed)
        case .completed(.rejected(let reason)):
            store = candidate; publish(status: .storeRejected(reason))
        case .completed(.adopted):
            guard case .page(let page)? = fetched.decoded, fits(candidate.rows) else {
                _ = store.fail(request, currentScope: currentScope, reason: "The source page exceeded the bounded reading cache.")
                publish(status: .cacheLimit); return
            }
            let pageCosts = Dictionary(uniqueKeysWithValues: page.typedRows.map { ($0.sourceID, rowCost($0)) })
            let pageActivities = Dictionary(uniqueKeysWithValues: page.typedRows.compactMap { row in
                SavedHistoryReadingUnits.activity(row).map { (row.sourceID, $0) }
            })
            guard pageCosts.values.allSatisfy({ $0 >= 0 }) else {
                _ = store.fail(request, currentScope: currentScope, reason: "History display cost was invalid.", disposition: .invalidResponse)
                publish(status: .readerFailed); return
            }
            var ids: [UUID] = [], nextCosts: [UUID: Int] = [:]
            var nextActivities: [UUID: String] = [:]
            for row in candidate.rows {
                guard let cost = pageCosts[row.source.sourceID] else {
                    _ = store.fail(request, currentScope: currentScope, reason: "History display identity was invalid.", disposition: .invalidResponse)
                    publish(status: .readerFailed); return
                }
                nextCosts[row.id] = cost
                nextActivities[row.id] = pageActivities[row.source.sourceID]
            }
            let readingEntries = candidate.rows.map { Window.Entry(id: $0.id, cost: nextCosts[$0.id]!, activity: nextActivities[$0.id]) }
            if let range = SavedHistoryReadingUnits.window(readingEntries, newest: false) {
                ids = Array(readingEntries[range].map(\.id))
            }
            if !candidate.rows.isEmpty && ids.isEmpty {
                _ = store.fail(request, currentScope: currentScope, reason: "The source row exceeded the bounded display budget.")
                publish(status: .cacheLimit); return
            }
            // No rowCost callback can swap the source/native binding and still
            // commit the captured reply. No viewport/restore evidence is made up.
            guard freshScope() == currentScope, installed == binding, runEpoch == intentRun,
                  store.inFlight == request, batch.token == token, freshViewportToken() == nativeToken else {
                if freshScope() != currentScope { retire() }
                else {
                    _ = store.fail(request, currentScope: currentScope, reason: "The empty history binding changed during display preparation.")
                    publish(status: .viewportRequired)
                }
                return
            }
            store = candidate; costs = nextCosts; activities = nextActivities; runEpoch = UUID()
            let nextToken = ids.isEmpty ? token : Window.Token(presentation: UUID(), publication: 0, interaction: 0)
            publicationSequence = 0
            let paintedIDs = Set(ids)
            batch = makeBatch(token: nextToken, browsing: true, ids: ids, anchor: nil,
                bodyLimited: batch.bodyPreviewLimited || page.bodyPreviewLimited,
                sourceLimited: batch.sourceLimited || page.storePage.metadata.limitation != nil,
                painted: candidate.rows.filter { paintedIDs.contains($0.id) }, status: .ready)
            // Deliberately no follow-up read. Another empty reply needs another
            // explicit Older action; nonempty replies need real native admission.
        }
    }

    private func cancelCurrentRequest() {
        task?.cancel()
        if let request = store.inFlight, let scope = freshScope(), scope == request.scope {
            _ = store.fail(request, currentScope: scope, reason: "The reading position changed.")
        }
    }

    private var pristineForNativeHandoff: Bool {
        !everInstalledOrRetired && installed == nil && store.scope == nil
            && representation == nil && executable == nil && task == nil && taskID == nil
            && !batch.browsing && !batch.loading && batch.status == .unavailable
            && expectedRestore == nil && recovery == nil && !didFailRestore
            && batch.previousWindow == nil && !batch.restorePending && !batch.restoreFailed
            && baseline.isEmpty && overlays.isEmpty && costs.isEmpty && store.rows.isEmpty
            && store.inFlight == nil && store.nextCursor == nil && store.storeGeneration == 0
            && batch.cachedRows.isEmpty && batch.paintedRows.isEmpty && batch.windowIDs.isEmpty
            && !runContinuous && initialHandoffToken == nil
    }

    private func inventory() -> [Window.Entry] {
        let historical = store.rows.map { Window.Entry(id: $0.id, cost: costs[$0.id] ?? Int.max, activity: activities[$0.id]) }
        // An unloaded newer gap is NOT a continuous run into the baseline tail.
        if store.hasUnloadedNewerGap { return historical }
        return historical + baseline.map { .init(id: $0.id, cost: costs[$0.id] ?? $0.cost, activity: activities[$0.id] ?? $0.activity) }
    }

    private func orderedRun() -> HistoryOrderedEviction.Run {
        let resident = store.rows.map { HistoryOrderedEviction.Entry(id: $0.id,
            sourceID: $0.source.sourceID, revision: $0.source.revision, resident: true) }
        let tail = baseline.map { descriptor in
            HistoryOrderedEviction.Entry(id: descriptor.id, sourceID: descriptor.sourceID,
                revision: descriptor.sourceID.flatMap { overlays[$0]?.source.revision } ?? descriptor.revision,
                resident: false)
        }
        return .init(id: runEpoch, entries: resident + (store.hasUnloadedNewerGap ? [] : tail),
            continuous: runContinuous, hasNewerGap: store.hasUnloadedNewerGap,
            baselineIDs: Set(baseline.map(\.id)), baselineSources: Set(baseline.compactMap(\.sourceID)))
    }

    private func evictionSnapshot(_ fetched: HistoryPageFetch.Fetched, binding: UUID, intentRun: UUID,
                                  token: Window.Token, viewport: Viewport) -> HistoryOrderedEviction.Snapshot? {
        guard let installed, let scope = store.scope, let current = freshScope(),
              let representation, let executable else { return nil }
        var displayed = Dictionary(uniqueKeysWithValues: baseline.compactMap { descriptor -> (String, String)? in
            guard batch.windowIDs.contains(descriptor.id), let source = descriptor.sourceID,
                  let revision = descriptor.revision else { return nil }
            return (source, revision)
        })
        for row in batch.paintedRows { displayed[row.source.sourceID] = row.source.revision }
        return .init(binding: .init(installed: installed, intentBinding: binding,
            currentScope: current, installedScope: scope, request: fetched.input.request,
            inFlight: store.inFlight, storeGeneration: store.storeGeneration, cursor: store.cursor(for: fetched.input.request.direction),
            representation: representation, inputRepresentation: fetched.input.representation,
            executable: executable, inputExecutable: fetched.input.executable,
            intentRun: intentRun, intentToken: token, cancelled: Task.isCancelled || fetched.originCancelled),
            run: orderedRun(), frame: .init(viewport.window, placement: viewport.placement),
            nativeToken: freshViewportToken(), paintedIDs: batch.windowIDs, paintedRevisions: displayed)
    }

    private func qualified(_ viewport: Viewport) -> Bool {
        let e = viewport.window
        guard e.token.presentation == batch.token.presentation,
              e.token.publication == batch.token.publication,
              e.token == freshViewportToken(),
              e.currentIDs == batch.windowIDs else { return false }
        // Use selector's own geometry validation. noProgress/protectedBudget
        // still permit a bounded cache adoption with the painted window kept.
        switch selection(.older, viewport: viewport) {
        case .success: break
        case .failure(.noProgress), .failure(.protectedBudget): break
        case .failure: return false
        }
        let ordered = inventory()
        let positions = Dictionary(uniqueKeysWithValues: ordered.enumerated().map { ($0.element.id, $0.offset) })
        guard let lastVisible = e.visibleIDs.compactMap({ positions[$0] }).max(),
              viewport.cacheProvenBelowViewport.isSubset(of: e.provenBelowViewport),
              viewport.cacheProvenBelowViewport.allSatisfy({ (positions[$0] ?? -1) > lastVisible }) else { return false }
        return true
    }

    private func selection(_ direction: Window.Direction, viewport: Viewport, trimming: Bool = false)
        -> Result<Window.Selection, Window.Rejection> {
        Window.select(ordered: inventory(), direction: direction,
            evidence: viewport.window, currentToken: viewport.window.token,
            hasUnloadedBefore: store.nextCursor != nil || sourceUnavailableBefore,
            hasUnloadedAfter: store.hasUnloadedNewerGap, trimming: trimming)
    }

    private var sourceUnavailableBefore: Bool {
        switch store.availability {
        case .limited, .refreshRequired, .unavailable: return true
        case .ready, .end: return false
        }
    }

    private func validInitialWindow(_ ids: [UUID]) -> Bool {
        guard !ids.isEmpty, ids.count <= Window.maximumPaintedSourceRows,
              Set(ids).count == ids.count,
              let low = baseline.firstIndex(where: { $0.id == ids.first }),
              low + ids.count <= baseline.count,
              baseline[low..<(low + ids.count)].map(\.id) == ids else { return false }
        return SavedHistoryReadingUnits.bounded(baseline[low..<(low + ids.count)].map {
            .init(id: $0.id, cost: $0.cost, activity: $0.activity)
        })
    }

    private static func supported(_ row: HistoryPageWire.Row) -> Bool {
        guard row.historical, !row.sourceID.isEmpty, row.sourceID.utf8.count <= 256,
              !row.recordRevision.isEmpty, row.recordRevision.utf8.count <= 256 else { return false }
        switch row.event {
        case "message": return ["user", "assistant"].contains(row.role ?? "") && row.historyActivityKind == nil
        case "history_activity": return row.role == "assistant" && row.historyPartial == true
            && ["thinking", "tool_call", "tool_output"].contains(row.historyActivityKind ?? "")
        default: return false
        }
    }

    private func publish(selection: Window.Selection? = nil, browsing: Bool? = nil,
                         ids: [UUID]? = nil, anchor: UUID? = nil,
                         bodyLimited: Bool? = nil, sourceLimited: Bool? = nil,
                         status: Status, advancePublication: Bool = false) {
        Self.noteStatus("status=\(status)" + (selection.map { " window=\($0.ids.count) cost=\($0.cost)" } ?? ""))
        let token = Window.Token(presentation: batch.token.presentation,
            publication: batch.token.publication &+ (advancePublication ? 1 : 0),
            interaction: batch.token.interaction)
        batch = makeBatch(token: token, browsing: browsing ?? batch.browsing,
            ids: selection?.ids ?? ids ?? batch.windowIDs,
            anchor: selection?.anchorID ?? anchor ?? batch.anchorID,
            bodyLimited: bodyLimited ?? batch.bodyPreviewLimited,
            sourceLimited: sourceLimited ?? batch.sourceLimited, painted: batch.paintedRows, status: status)
    }

    private func publishWindow(_ selection: Window.Selection, viewport: Viewport,
                               bodyLimited: Bool? = nil, sourceLimited: Bool? = nil) {
        guard publicationSequence < UInt64.max else { retire(); return }
        publicationSequence += 1
        let next = publicationSequence // never reuse a refused target token
        guard preparePublication(viewport, selection.ids, next) else {
            // A selected window the native side would not take: named, with the selector's numbers.
            let line = "window selected but publication refused (\(Window.lastDiagnostics.summary))"
            Self.lastRefusalForDiagnostics = line
            NSLog("commandem-history: %@", line)
            publish(bodyLimited: bodyLimited, sourceLimited: sourceLimited, status: .publicationRefused)
            return
        }
        let token = Window.Token(presentation: batch.token.presentation, publication: next,
                                 interaction: viewport.window.token.interaction)
        recovery = RecoveryWindow(token: batch.token, ids: batch.windowIDs, paintedRows: batch.paintedRows)
        expectedRestore = token
        let ids = Set(selection.ids)
        let painted = cacheRows.filter { ids.contains($0.id) }
        batch = makeBatch(token: token, browsing: true, ids: selection.ids,
            anchor: selection.anchorID, bodyLimited: bodyLimited ?? batch.bodyPreviewLimited,
            sourceLimited: sourceLimited ?? batch.sourceLimited, painted: painted, status: .ready)
        // Native bridge calls restored after its passes. This controller then
        // finishes the intent; refused/no-swap paths finish synchronously above.
    }

    private var cacheRows: [Store.Row] {
        store.rows + overlays.values.sorted { $0.source.sourceID < $1.source.sourceID }
    }

    // Count distinct immutable payload versions, including pinned displayed
    // revisions that a refused native publication leaves outside current cache.
    private func uniqueVersions(_ rows: [Store.Row]) -> [Store.Row] {
        struct Version: Hashable { let sourceID: String; let revision: String }
        var seen = Set<Version>()
        return rows.filter { seen.insert(Version(sourceID: $0.source.sourceID, revision: $0.source.revision)).inserted }
    }
    private func fits(_ rows: [Store.Row]) -> Bool {
        let unique = uniqueVersions(rows)
        return unique.count <= 800 && unique.reduce(0, { $0 + $1.source.retainedBytes }) <= 4 * 1024 * 1024
    }

    private func makeBatch(token: Window.Token, browsing: Bool, ids: [UUID], anchor: UUID?,
                           bodyLimited: Bool, sourceLimited: Bool, painted: [Store.Row], status: Status) -> Batch {
        let ordered = inventory().map(\.id)
        let low = ids.first.flatMap { ordered.firstIndex(of: $0) }
        let high = ids.last.flatMap { ordered.firstIndex(of: $0) }
        let cached = cacheRows
        return Batch(token: token, scope: store.scope, browsing: browsing, loading: task != nil,
            windowIDs: ids, anchorID: anchor, cachedRows: cached, paintedRows: painted,
            previousWindow: recovery, restorePending: expectedRestore != nil, restoreFailed: didFailRestore,
            retainedBytes: uniqueVersions(cached + painted + (recovery?.paintedRows ?? [])).reduce(0, { $0 + $1.source.retainedBytes }),
            hasCachedBefore: low.map { $0 > 0 } ?? false,
            hasCachedAfter: high.map { $0 < ordered.count - 1 } ?? false,
            hasUnloadedBefore: store.scope != nil && (store.nextCursor != nil || sourceUnavailableBefore),
            hasUnloadedAfter: store.hasUnloadedNewerGap,
            bodyPreviewLimited: bodyLimited, sourceLimited: sourceLimited,
            availability: store.availability, status: status, failure: store.lastFailure)
    }
}
