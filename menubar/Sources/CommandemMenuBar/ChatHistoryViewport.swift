import AppKit

// EXTERNAL SOURCE DRAFT ONLY. No compilation, native run, or UI acceptance.
// This reference handle owns native scroll/anchor state, never SwiftUI pixels.
@MainActor
final class ChatHistoryViewport {
    typealias Token = HistoryReadingWindow.Token
    typealias Direction = HistoryReadingWindow.Direction

    enum Failure: Error, Equatable {
        case unavailable, geometry, incompleteCoverage, unknownProtectedID
        case staleSnapshot, invalidPublication, unpreparedPublication, anchorChanged
        case anchorNotPreserved
    }

    #if DEBUG
    // HISTORY_CHRONOLOGY_DEBUG_ONLY
    enum ChronologyDisconnectCallsite: String, Equatable {
        case coordinatorReassignment = "coordinator_reassignment"
        case representableDismantle = "representable_dismantle"
    }
    enum ChronologyConnectOrigin: String, Equatable {
        case nativeMount = "native_mount"
        case representableUpdate = "representable_update"
    }
    enum ChronologyWriteSiteView: String, Equatable {
        case same = "SAME", differentLive = "DIFFERENT_LIVE", none = "NONE"
    }
    enum ChronologyEvent: Equatable {
        case disconnectCallsite(reason: ChronologyDisconnectCallsite, callerDismantled: Bool)
        case connectCallsite(origin: ChronologyConnectOrigin, callerDismantled: Bool,
                             writeSiteView: ChronologyWriteSiteView)
        case activatePresentationReset(trustedBefore: Bool, trustedAfter: Bool)
        case activateCompleted(trusted: Bool)
        case connectReplacementReset(trustedBefore: Bool, trustedAfter: Bool)
        case connectNewOwner
        case connectCompleted(trusted: Bool)
        case disconnectForeignIgnored(trusted: Bool)
        case disconnectOwnedReset(trustedBefore: Bool, trustedAfter: Bool)
        case willReplaceEntered(trusted: Bool)
        case willReplaceBlocked
        case willReplaceNoTokenReadingRefused
        case willReplaceLegacyNil
        case willReplaceInvalidPublication
        case willReplaceReadingUntrusted
        case willReplaceMutationPrepared(trusted: Bool)
        case didReplaceNil(trusted: Bool)
        case didReplacePresentationMismatch(trusted: Bool)
        case didReplaceApplied(trustedBefore: Bool, trustedAfter: Bool, admitted: Bool)
        case transcriptEqualKeyReturn(trusted: Bool, callerDismantled: Bool,
                                      writeSiteView: ChronologyWriteSiteView)
    }
    // Test-owned append only; nil in ordinary DEBUG execution. No global logger.
    var chronologyForTesting: ((ChronologyEvent) -> Void)? = nil

    // Retained across Latest/deactivate on this object: a reset must not erase
    // the earlier writer sequence being diagnosed. Overflow is INVALID.
    private(set) var publicationLineageForTesting: [String] = []
    private(set) var publicationLineageOverflowForTesting = false
    private var recordedInvalidPublicationForTesting = false
    private func recordPublicationLineageForTesting(_ record: String) {
        guard publicationLineageForTesting.count < 24 else {
            publicationLineageOverflowForTesting = true
            return
        }
        publicationLineageForTesting.append("n=\(publicationLineageForTesting.count + 1) " + record)
    }

    func recordDisconnectCallsiteForTesting(_ reason: ChronologyDisconnectCallsite,
                                            callerDismantled: Bool) {
        chronologyForTesting?(.disconnectCallsite(reason: reason, callerDismantled: callerDismantled))
    }
    func recordConnectCallsiteForTesting(_ origin: ChronologyConnectOrigin,
                                         callerDismantled: Bool, writeSiteView: ChronologyWriteSiteView) {
        chronologyForTesting?(.connectCallsite(origin: origin, callerDismantled: callerDismantled,
                                              writeSiteView: writeSiteView))
    }
    func recordTranscriptEqualKeyReturnForTesting(callerDismantled: Bool,
                                                 writeSiteView: ChronologyWriteSiteView) {
        chronologyForTesting?(.transcriptEqualKeyReturn(trusted: frameTrusted,
            callerDismantled: callerDismantled, writeSiteView: writeSiteView))
    }
    #endif

    #if DEBUG
    /// Passive scalar boundary only: no currentToken/isPresented/freshScope,
    /// rows, TextKit layout, matches/readoption or Observable publication.
    func passiveNativeBoundaryForTesting() -> String {
        func number(_ value: CGFloat?) -> String {
            guard let value, value.isFinite else { return "nil" }
            return String(format: "%.6g", Double(value))
        }
        let view = textView, scroll = scrollView, document = scroll?.documentView
        let source = sourceProjectionNow?(), owner = source?.owner
        let converted = view.flatMap { view in document.map { view.convert(view.bounds, to: $0) } }
        let body = owner?.historyBodyHeightForTesting
        let allocated = owner?.historyAllocatedReserveHeightForTesting
        let allocatedHeightEqual = body.flatMap { body in allocated.map {
            Double(view?.bounds.height ?? -.infinity) == body + $0
        } }
        return [
            "pub=\(publication)", "interaction=\(interaction)", "trusted=\(frameTrusted)",
            "browsing=\(browsing)", "pending=\(pending != nil)", "restore=\(activeRestore != nil)",
            "reserved=\(reservedIntent)", "restoring=\(restoring)",
            "ownedScroll=\(view?.enclosingScrollView === scroll && scroll != nil)",
            "delegateEqual=\(view?.delegate === owner && owner != nil)",
            "sourceViewEqual=\(source?.view === view && view != nil)",
            "sourceStorageEqual=\(source?.storage === view?.textStorage && source != nil)",
            "sourcePub=\(source?.publication.description ?? "nil")",
            "sourceCount=\(source?.projection.allSourceIDs.count ?? -1)",
            "sourceReserveEqual=\(source?.readingReserve === readingReserve && readingReserve != nil)",
            "ranges=\(owner?.ranges.count ?? -1)",
            "clipY=\(number(scroll?.contentView.bounds.minY))", "clipH=\(number(scroll?.contentView.bounds.height))",
            "clipW=\(number(scroll?.contentView.bounds.width))", "docH=\(number(document?.bounds.height))",
            "textH=\(number(view?.bounds.height))", "textW=\(number(view?.bounds.width))",
            "nativeY=\(number(converted?.minY))", "nativeH=\(number(converted?.height))",
            "bodyH=\(body?.description ?? "nil")", "reserveH=\(allocated?.description ?? "nil")",
            "allocatedHeightEqual=\(allocatedHeightEqual.map { $0.description } ?? "notAttempted")",
            "installPhase=\((owner ?? (view?.delegate as? TranscriptDocView.Coordinator))?.sourceProjectionInstallationPhaseForTesting ?? "nil")",
            "lastMatchPhase=\(owner?.sourceProjectionMatchPhaseForTesting ?? "nil")"
        ].joined(separator: " ")
    }
    #endif

    // Issued only after an admitted actual native install. Neither a render
    // key nor a retained view can create this proof. Native identities stay weak.
    @MainActor final class NativeInstallation {
        fileprivate weak var viewport: ChatHistoryViewport?
        fileprivate weak var owner: TranscriptDocView.Coordinator?
        fileprivate weak var view: NSTextView?
        fileprivate weak var storage: NSTextStorage?
        fileprivate let epoch: UUID
        fileprivate let presentation: UUID
        fileprivate let publication: UInt64
        fileprivate let inputs: TranscriptDoc.HistoryRenderInputs
        fileprivate let ids: [UUID]
        fileprivate let ranges: [UUID: NSRange]
        fileprivate let key: Int
        fileprivate let body: NSAttributedString
        fileprivate let sourceInstallation: TranscriptDocView.SourceProjectionInstallation
        fileprivate init(viewport: ChatHistoryViewport, owner: TranscriptDocView.Coordinator,
                         view: NSTextView, storage: NSTextStorage, epoch: UUID,
                         presentation: UUID, publication: UInt64,
                         inputs: TranscriptDoc.HistoryRenderInputs, ids: [UUID],
                         ranges: [UUID: NSRange], key: Int, body: NSAttributedString,
                         sourceInstallation: TranscriptDocView.SourceProjectionInstallation) {
            self.viewport = viewport; self.owner = owner; self.view = view; self.storage = storage
            self.epoch = epoch; self.presentation = presentation; self.publication = publication
            self.inputs = inputs; self.ids = ids; self.ranges = ranges; self.key = key; self.body = body
            self.sourceInstallation = sourceInstallation
        }
    }

    // Whole-body seal, not an attribute whitelist: any unsupported payload
    // refuses the entire proof. Never fixes, edits or normalizes actual storage.
    // Paragraph containers need a detached immutable value, not a shallow copy
    // of the attributed-string container. Mutable nested text blocks/lists and
    // tab options are deliberately unsupported by this bootstrap-only path.
    //
    // NSParagraphStyle.isEqual is not a usable value-equality check for a
    // customized (non-default) style: measured 2026-10-28 -- comparing a
    // detached copy against the original NSMutableParagraphStyle TranscriptDoc
    // attaches (same for comparing two independently-built instances with
    // identical properties and no cast at all) returns false in BOTH
    // directions despite every public property, tabStops, and hash matching.
    // That broke this function two ways: the old per-attribute guard here
    // refused every ordinary TranscriptDoc paragraph style outright, and even
    // after removing that guard, the function's own final whole-string
    // `sealed.isEqual(to: actual)` check hit the identical comparison (proven
    // by walking both strings' effective attribute ranges: every mismatch was
    // exactly the .paragraphStyle key, same ranges, NSMutableParagraphStyle vs
    // NSParagraphStyle). Either way, didReplaceNative's seal step never
    // succeeded for any real document (ChatHistoryNativeReadoptionTests, all
    // 5 methods, root cause). The fix: detachment only needs the COPY to
    // succeed -- NSMutableParagraphStyle.copy() producing a genuinely separate,
    // immutable NSParagraphStyle is a documented Foundation guarantee, not
    // something that needs isEqual to confirm -- so paragraphStylesMatch below
    // never calls NSParagraphStyle.isEqual; it compares the scalar properties
    // this bootstrap path actually supports (the earlier guard already
    // excludes textBlocks/textLists/non-empty tab options).
    static func sealNativeBody(_ actual: NSAttributedString) -> NSAttributedString? {
        sealNativeBodyReporting(actual).sealed
    }

    /// Same seal, but a refusal NAMES itself: the attribute key and value type
    /// that was not supported (this is how a new decoration class added by a
    /// look silently broke saved-history paging; see the chat-look regression).
    static func sealNativeBodyReporting(_ actual: NSAttributedString) -> (sealed: NSAttributedString?, rejection: String?) {
        guard actual.length > 0 else { return (nil, "empty-body") }
        guard actual.length <= HistoryReadingWindow.maximumPaintedCost else { return (nil, "over-painted-cost") }
        var rejection: String?
        let sealed = NSMutableAttributedString(string: actual.string)
        var supported = true
        actual.enumerateAttributes(in: NSRange(location: 0, length: actual.length)) { attrs, range, stop in
            var detached: [NSAttributedString.Key: Any] = [:]
            for (key, value) in attrs {
                let copy: Any
                if let paragraph = value as? NSParagraphStyle {
                    // Text blocks are admitted for chat tables (NSTextTable cells, layout-time column widths);
                    // the block objects are never mutated after the build.
                    guard paragraph.textLists.isEmpty,
                          paragraph.tabStops.allSatisfy({ $0.options.isEmpty }) else {
                        rejection = "unsupported-paragraph-style key=\(key.rawValue)"
                        supported = false; stop.pointee = true; return
                    }
                    let mutable = NSMutableParagraphStyle()
                    mutable.setParagraphStyle(paragraph)
                    guard let immutable = mutable.copy() as? NSParagraphStyle else {
                        rejection = "paragraph-style-copy key=\(key.rawValue)"
                        supported = false; stop.pointee = true; return
                    }
                    copy = immutable
                } else if let string = value as? NSString {
                    copy = NSString(string: string as String)
                } else if let number = value as? NSNumber {
                    copy = number.copy()
                } else if let url = value as? NSURL {
                    copy = url.copy()
                } else if let font = value as? NSFont {
                    copy = font.copy()
                } else if let color = value as? NSColor {
                    copy = color.copy()
                } else if value is BubbleDecoration || value is BlockDecoration || value is BandDecoration
                            || value is NoteAvatarAttachment
                            || value is TranscriptImage.Attachment
                            || value is TranscriptMedia.PendingAttachment {
                    // These final types (BandDecoration joined with the chat look) have immutable fields and intentionally
                    // use identity to distinguish adjacent decoration runs. NoteAvatarAttachment (a note sender's
                    // avatar) is set once at creation and kept by identity too; a transcript image attachment is admitted too (file and bounds fixed at build; a late picture draws inside them); any OTHER attachment (a pasted file) still refuses the whole body.
                    copy = value
                } else {
                    rejection = "unsupported-attribute key=\(key.rawValue) type=\(String(describing: type(of: value)))"
                    supported = false; stop.pointee = true; return
                }
                detached[key] = copy
            }
            sealed.setAttributes(detached, range: range)
        }
        guard supported else { return (nil, rejection ?? "unsupported") }
        guard nativeBodyMatches(sealed, actual) else { return (nil, "sealed-copy-differs") }
        return (NSAttributedString(attributedString: sealed), nil)
    }

    // Whole-body fidelity check used in place of NSAttributedString.isEqual
    // (see sealNativeBody's doc comment: that delegates to NSParagraphStyle.
    // isEqual per attribute run, which is unreliable for a customized style).
    // Every key besides .paragraphStyle still goes through ordinary isEqual --
    // this function narrows the known-broken comparator, it does not widen
    // what the seal trusts. Not private: the test target (@testable import)
    // verifies seal fidelity through this same comparator rather than the
    // generic NSAttributedString.isEqual its own measurements disproved.
    static func nativeBodyMatches(_ sealed: NSAttributedString, _ actual: NSAttributedString) -> Bool {
        guard sealed.length == actual.length, sealed.string == actual.string else { return false }
        var offset = 0
        while offset < actual.length {
            var ar = NSRange(), br = NSRange()
            let a = actual.attributes(at: offset, effectiveRange: &ar)
            let b = sealed.attributes(at: offset, effectiveRange: &br)
            let end = min(NSMaxRange(ar), NSMaxRange(br))
            guard end > offset else { return false }
            for keyedKey in Set(a.keys).union(b.keys) {
                if keyedKey == .paragraphStyle {
                    guard let ap = a[keyedKey] as? NSParagraphStyle,
                          let bp = b[keyedKey] as? NSParagraphStyle,
                          paragraphStylesMatch(ap, bp) else { return false }
                    continue
                }
                let av = a[keyedKey] as? NSObject, bv = b[keyedKey] as? NSObject
                if av == nil, bv == nil { continue }
                guard let av, let bv, av.isEqual(bv) else { return false }
            }
            offset = end
        }
        return true
    }

    #if DEBUG
    /// Only structural facts from the exact failed semantic comparator. Never
    /// retain text, attribute values, source IDs, URLs or character excerpts.
    struct NativeBodyComparisonForTesting: Encodable {
        struct AttributeMismatch: Encodable {
            let key: String
            let sealedType: String
            let actualType: String
            let reason: String
        }
        let sealedLength: Int
        let actualLength: Int
        let stringsEqual: Bool
        let sealedAttributeRunCount: Int
        let actualAttributeRunCount: Int
        let comparedSegments: Int
        let mismatchCount: Int
        let mismatches: [AttributeMismatch]
        let sealMatchesBuiltText: Bool
        let builtTextMatchesStorage: Bool
    }

    static func nativeBodyComparisonForTesting(_ sealed: NSAttributedString, _ actual: NSAttributedString,
                                               builtText: NSAttributedString) -> NativeBodyComparisonForTesting {
        func runCount(_ body: NSAttributedString) -> Int {
            var count = 0
            body.enumerateAttributes(in: NSRange(location: 0, length: body.length)) { _, _, _ in count += 1 }
            return count
        }
        func typeName(_ value: Any?) -> String {
            value.map { String(reflecting: type(of: $0)) } ?? "absent"
        }
        var offset = 0, segments = 0, mismatchCount = 0
        var mismatches: [NativeBodyComparisonForTesting.AttributeMismatch] = []
        while offset < min(sealed.length, actual.length) {
            var ar = NSRange(), br = NSRange()
            let a = actual.attributes(at: offset, effectiveRange: &ar)
            let b = sealed.attributes(at: offset, effectiveRange: &br)
            let end = min(NSMaxRange(ar), NSMaxRange(br))
            guard end > offset else { break }
            segments += 1
            for key in Set(a.keys).union(b.keys).sorted(by: { $0.rawValue < $1.rawValue }) {
                let reason: String?
                if key == .paragraphStyle {
                    if let ap = a[key] as? NSParagraphStyle, let bp = b[key] as? NSParagraphStyle {
                        reason = paragraphStylesMatch(ap, bp) ? nil : "paragraphSemanticMismatch"
                    } else { reason = "paragraphTypeOrPresenceMismatch" }
                } else {
                    let av = a[key] as? NSObject, bv = b[key] as? NSObject
                    if av == nil, bv == nil { reason = nil }
                    else if let av, let bv { reason = av.isEqual(bv) ? nil : "objectSemanticMismatch" }
                    else { reason = "objectTypeOrPresenceMismatch" }
                }
                if let reason {
                    mismatchCount += 1
                    if mismatches.count < 16 {
                        mismatches.append(.init(key: key.rawValue, sealedType: typeName(b[key]),
                            actualType: typeName(a[key]), reason: reason))
                    }
                }
            }
            offset = end
        }
        return .init(sealedLength: sealed.length, actualLength: actual.length,
            stringsEqual: sealed.string == actual.string,
            sealedAttributeRunCount: runCount(sealed), actualAttributeRunCount: runCount(actual),
            comparedSegments: segments, mismatchCount: mismatchCount, mismatches: mismatches,
            sealMatchesBuiltText: nativeBodyMatches(sealed, builtText),
            builtTextMatchesStorage: nativeBodyMatches(builtText, actual))
    }
    #endif

    // Scalar-property comparison covering exactly what this bootstrap path
    // supports (textBlocks/textLists/non-empty tab options are already
    // refused before a style reaches here, so they are not compared).
    private static func paragraphStylesMatch(_ a: NSParagraphStyle, _ b: NSParagraphStyle) -> Bool {
        a.alignment == b.alignment && a.lineSpacing == b.lineSpacing &&
        a.paragraphSpacing == b.paragraphSpacing && a.headIndent == b.headIndent &&
        a.tailIndent == b.tailIndent && a.firstLineHeadIndent == b.firstLineHeadIndent &&
        a.minimumLineHeight == b.minimumLineHeight && a.maximumLineHeight == b.maximumLineHeight &&
        a.lineBreakMode == b.lineBreakMode && a.baseWritingDirection == b.baseWritingDirection &&
        a.lineHeightMultiple == b.lineHeightMultiple && a.paragraphSpacingBefore == b.paragraphSpacingBefore &&
        a.hyphenationFactor == b.hyphenationFactor && a.usesDefaultHyphenation == b.usesDefaultHyphenation &&
        a.tighteningFactorForTruncation == b.tighteningFactorForTruncation && a.headerLevel == b.headerLevel &&
        a.allowsDefaultTighteningForTruncation == b.allowsDefaultTighteningForTruncation &&
        a.lineBreakStrategy == b.lineBreakStrategy && a.defaultTabInterval == b.defaultTabInterval &&
        a.tabStops == b.tabStops && a.textBlocks.count == b.textBlocks.count
    }

    struct Snapshot {
        let evidence: HistoryReadingWindow.Evidence
        var sourceProjection: TranscriptDoc.SourceProjection? { evidence.sourceProjection }
        let admittedViewportHeight: Double
        // Opaque to controller/model code: offset remains native state.
        fileprivate let anchor: TranscriptReaderOracle.Anchor
    }

    struct Callbacks {
        // Reservation only. Do not launch a child or publish a window here.
        var reserveIntent: (Direction) -> Bool = { _ in false }
        var admitted: (Direction, Snapshot) -> Void = { _, _ in }
        var scrollAdmitted: ((Direction, Snapshot) -> Void)?
        var unavailable: (Failure) -> Void = { _ in }
        // Only an already installed restore interrupted by a new USER scroll.
        var interrupted: (Token) -> Void = { _ in }
        // Native storage still names installed; the target was never painted.
        var publicationRefused: (Token, Token?, Failure) -> Void = { _, _, _ in }
        // Final bounded pass only. false is a failed native criterion;
        // it is never acceptance merely because ReadingAnchor.restore returned.
        var restored: (Token, Bool) -> Void = { _, _ in }
        var reachedReadingBottom: () -> Void = {}
        var hasNewerInlinePage: () -> Bool = { false }
    }

    /// One native-admitted viewport of scroll room, never a source row or a
    /// caller-provided height. Reused within this reading lifetime only.
    @MainActor final class ReadingReserve {
        let height: Double
        fileprivate weak var viewport: ChatHistoryViewport?
        fileprivate weak var owner: TranscriptDocView.Coordinator?
        fileprivate weak var view: NSTextView?
        fileprivate let presentation: UUID
        fileprivate let admittedPublication: UInt64
        fileprivate init(height: Double, viewport: ChatHistoryViewport,
                         owner: TranscriptDocView.Coordinator, view: NSTextView,
                         presentation: UUID, admittedPublication: UInt64) {
            self.height = height; self.viewport = viewport; self.owner = owner
            self.view = view; self.presentation = presentation
            self.admittedPublication = admittedPublication
        }

        // Admission must not change the still-painted document while its page
        // read is pending. Bind space only to a later native publication.
        func permitsAllocation(at publication: UInt64) -> Bool {
            publication > admittedPublication
        }
    }

    struct Mutation {
        fileprivate let before: Token
        fileprivate let after: Token
        fileprivate let serial: UInt64
        fileprivate let anchor: TranscriptReaderOracle.Anchor?
        fileprivate let nativeInstallationEpoch: UUID
    }

    struct LegacyDeliveryLease {
        fileprivate let token: Token
        fileprivate let serial: UInt64
    }

    private struct Pending {
        let snapshot: Snapshot
        let nextIDs: [UUID]
        let nextPublication: UInt64
    }

    private weak var textView: NSTextView?
    private weak var scrollView: NSScrollView?
    private var rowsNow: (() -> [TranscriptReaderOracle.Row])?
    private var idsNow: (() -> [UUID])?
    private var selectionIDsNow: (() -> Set<UUID>)?
    private var sourceProjectionNow: (() -> TranscriptDocView.SourceProjectionInstallation?)?
    private var protectedIDsNow: () -> Set<UUID> = { [] }
    private var observers: [NSObjectProtocol] = []
    private var presentation: UUID?
    private var publication: UInt64 = 0
    private var interaction: UInt64 = 0
    private var restoreSerial: UInt64 = 0
    private var frameTrusted = false
    // Independent of interaction/restore serial: native-only disconnects still
    // invalidate those legacy deliveries, but must not erase identical installed
    // body provenance. Semantic changes revoke even if disconnect clears pending.
    private var nativeInstallationEpoch = UUID()
    private var latestNativeInputs: TranscriptDoc.HistoryRenderInputs?
    private var readingReserve: ReadingReserve?
    private var bottomArmed = false
    private var lastObservedOrigin: CGFloat?
    private var bottomDeliveryPending = false
    private var bottomGeometry: (document: ObjectIdentifier, width: CGFloat, height: CGFloat, documentHeight: CGFloat)?

    func readingReserve(for snapshot: Snapshot) throws -> ReadingReserve {
        guard snapshot.evidence.token == currentToken,
              snapshot.sourceProjection != nil, snapshot.sourceProjection === currentSourceProjection(),
              let view = textView, let owner = sourceProjectionNow?()?.owner,
              let scroll = scrollView, view.enclosingScrollView === scroll,
              snapshot.admittedViewportHeight.isFinite, snapshot.admittedViewportHeight > 0,
              snapshot.admittedViewportHeight == scroll.contentView.bounds.height,
              let window = view.window, let content = window.contentView,
              snapshot.admittedViewportHeight <= content.bounds.height else { throw Failure.staleSnapshot }
        if let readingReserve { return readingReserve }
        let reserve = ReadingReserve(height: snapshot.admittedViewportHeight, viewport: self,
            owner: owner, view: view, presentation: snapshot.evidence.token.presentation,
            admittedPublication: snapshot.evidence.token.publication)
        readingReserve = reserve
        return reserve
    }

    func authorizes(_ reserve: ReadingReserve, view: NSTextView,
                    owner: TranscriptDocView.Coordinator, publication target: UInt64) -> Bool {
        guard readingReserve === reserve, reserve.viewport === self,
              reserve.permitsAllocation(at: target),
              reserve.owner === owner, reserve.view === view, textView === view,
              owner.historyViewport === self, !owner.dismantled, browsing,
              let token = currentToken, token.presentation == reserve.presentation else { return false }
        return target == token.publication || pending?.nextPublication == target
    }

    private func revokeNativeInstallations() {
        nativeInstallationEpoch = UUID()
        latestNativeInputs = nil
    }

    private var bootstrapNativeInstallationIdle: Bool {
        enabled && currentToken != nil && publication == 0 && !browsing
            && pending == nil && !reservedIntent && !restoring && activeRestore == nil
            && !unavailableReadingReplacementBlocked && scrollIntent.pendingEnd == nil
            && scheduledEndID == nil
    }

    var needsNativeReadoption: Bool { !frameTrusted && bootstrapNativeInstallationIdle }
    private var enabled = false
    private var browsing = false
    // A revoked reading owner must not turn a pending storage swap into
    // the ordinary nil-seam fallback. Only a different presentation resets it.
    private var unavailableReadingReplacementBlocked = false
    private var isPresented: () -> Bool = { false }
    private var callbacks = Callbacks()
    private var pending: Pending?
    private var reservedIntent = false
    private var scrollIntent = HistoryScrollIntentGate()
    private var scrollOwner = UUID()
    private var scheduledEndID: UUID?
    private var olderArmed = true
    private var newerArmed = true
    private var restoring = false
    private var activeRestore: Token?
    private let threshold: CGFloat = 400

    deinit {
        for observer in observers { NotificationCenter.default.removeObserver(observer) }
    }

    var currentToken: Token? {
        guard enabled, isPresented(), let presentation else { return nil }
        return Token(presentation: presentation, publication: publication, interaction: interaction)
    }

    var ownsHistoryAnchor: Bool { (browsing || pending != nil) && currentToken != nil }

    // A renderer carries its presentation from the published view props. A
    // retired renderer must not borrow this reusable handle's newer binding.
    func renderPresentationMatches(_ expected: UUID?) -> Bool {
        guard let expected else { return false }
        return enabled && presentation == expected
    }

    func legacyDeliveryLease() -> LegacyDeliveryLease? {
        guard let token = currentToken, !ownsHistoryAnchor else { return nil }
        return LegacyDeliveryLease(token: token, serial: restoreSerial)
    }

    // Called by EVERY legacy ReadingAnchor.schedule pass against the CURRENT
    // coordinator handle. A captured nil can never bypass a later takeover.
    static func legacyDeliveryAllowed(captured: ChatHistoryViewport?, current: ChatHistoryViewport?,
                                      lease: LegacyDeliveryLease?) -> Bool {
        guard captured === current else { return false }
        guard let captured else { return true } // exact absent-seam behavior
        guard let lease, !captured.ownsHistoryAnchor else { return false }
        return captured.currentToken == lease.token && captured.restoreSerial == lease.serial
    }

    // Root calls on semantic binding/mode changes, outside SwiftUI body.
    // isPresented resolves CURRENT chat/scope/visibility, not a captured bool
    // and not the controller's desired publication (which may be pending).
    func activate(presentation newPresentation: UUID, browsing: Bool,
                  isPresented: @escaping () -> Bool,
                  protectedIDsNow: @escaping () -> Set<UUID> = { [] },
                  callbacks: Callbacks) {
        #if DEBUG
        recordPublicationLineageForTesting("phase=activateEntry pub=\(publication) incomingEqual=\(presentation == newPresentation)"
            + " requestedBrowsing=\(browsing) storedBrowsing=\(self.browsing) enabled=\(enabled)")
        #endif
        revokeNativeInstallations() // an activation can replace owner/mode callbacks
        if presentation != newPresentation {
            readingReserve = nil; bottomArmed = false; bottomDeliveryPending = false
            lastObservedOrigin = nil
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            let chronologyTrustedBefore = frameTrusted
            let lineagePublicationBeforeReset = publication
            #endif
            unavailableReadingReplacementBlocked = false
            invalidateNavigation()
            publication = 0
            frameTrusted = false
            presentation = newPresentation
            olderArmed = true
            newerArmed = true
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            recordPublicationLineageForTesting("phase=activateReset from=\(lineagePublicationBeforeReset) to=\(publication)"
                + " incomingEqual=\(presentation == newPresentation) requestedBrowsing=\(browsing)")
            chronologyForTesting?(.activatePresentationReset(trustedBefore: chronologyTrustedBefore, trustedAfter: frameTrusted))
            #endif
        }
        self.browsing = browsing
        if !browsing { readingReserve = nil; bottomArmed = false; bottomDeliveryPending = false }
        self.isPresented = isPresented
        self.protectedIDsNow = protectedIDsNow
        self.callbacks = callbacks
        enabled = true
        bindOwnedScroll()
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        recordPublicationLineageForTesting("phase=activateCompleted pub=\(publication) browsing=\(self.browsing) enabled=\(enabled)")
        chronologyForTesting?(.activateCompleted(trusted: frameTrusted))
        #endif
    }

    func blockUnavailableReadingReplacement() {
        revokeNativeInstallations()
        unavailableReadingReplacementBlocked = true
    }

    func deactivate() {
        #if DEBUG
        recordPublicationLineageForTesting("phase=deactivate pub=\(publication) browsing=\(browsing) enabled=\(enabled)")
        #endif
        readingReserve = nil; bottomArmed = false; bottomDeliveryPending = false; lastObservedOrigin = nil
        enabled = false
        browsing = false
        invalidateNavigation()
        removeObservers()
    }

    func invalidateNavigation() {
        revokeNativeInstallations()
        invalidateNativeNavigation()
    }

    private func invalidateNativeNavigation() {
        // A lifecycle reset may clear transaction fields. Revoke BEFORE that
        // clear whenever the previous state was not an idle bootstrap install.
        if !bootstrapNativeInstallationIdle { revokeNativeInstallations() }
        interaction &+= 1
        restoreSerial &+= 1
        pending = nil
        activeRestore = nil
        reservedIntent = false
        scrollIntent.invalidate()
        scheduledEndID = nil
        olderArmed = false
        newerArmed = false
    }

    // Completion cannot invent/rearm an intent. It may deliver ONE actual
    // previously observed end, asynchronously and only under its exact token.
    func finishIntent() {
        reservedIntent = false
        scheduleEndedIntentIfIdle()
    }

    func connect(_ tv: NSTextView,
                 rowsNow: @escaping () -> [TranscriptReaderOracle.Row],
                 idsNow: @escaping () -> [UUID],
                 selectionIDsNow: @escaping () -> Set<UUID>,
                 sourceProjectionNow: (() -> TranscriptDocView.SourceProjectionInstallation?)? = nil) {
        if let old = textView, old !== tv {
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            let chronologyTrustedBefore = frameTrusted
            #endif
            invalidateNativeNavigation()
            frameTrusted = false
            removeObservers()
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            chronologyForTesting?(.connectReplacementReset(trustedBefore: chronologyTrustedBefore, trustedAfter: frameTrusted))
            #endif
        }
        if textView !== tv {
            scrollOwner = UUID()
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            chronologyForTesting?(.connectNewOwner)
            #endif
        }
        textView = tv
        self.rowsNow = rowsNow
        self.idsNow = idsNow
        self.selectionIDsNow = selectionIDsNow
        self.sourceProjectionNow = sourceProjectionNow
        bindOwnedScroll()
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        chronologyForTesting?(.connectCompleted(trusted: frameTrusted))
        #endif
    }

    func disconnect(_ tv: NSTextView) {
        guard textView === tv else {
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            chronologyForTesting?(.disconnectForeignIgnored(trusted: frameTrusted))
            #endif
            return
        } // another mounted owner is untouched
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        let chronologyTrustedBefore = frameTrusted
        #endif
        invalidateNativeNavigation()
        removeObservers()
        textView = nil
        rowsNow = nil
        idsNow = nil
        selectionIDsNow = nil
        sourceProjectionNow = nil
        bottomArmed = false; bottomDeliveryPending = false; lastObservedOrigin = nil
        frameTrusted = false
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        chronologyForTesting?(.disconnectOwnedReset(trustedBefore: chronologyTrustedBefore, trustedAfter: frameTrusted))
        #endif
    }

    private func removeObservers() {
        for observer in observers { NotificationCenter.default.removeObserver(observer) }
        observers.removeAll()
        scrollView = nil
    }

    private func bindOwnedScroll() {
        guard enabled, let scroll = textView?.enclosingScrollView else { return }
        guard scrollView !== scroll else { return }
        if scrollView != nil { invalidateNativeNavigation() }
        removeObservers()
        scrollView = scroll
        lastObservedOrigin = scroll.contentView.bounds.minY
        let center = NotificationCenter.default
        scroll.contentView.postsBoundsChangedNotifications = true
        observers.append(center.addObserver(forName: NSView.boundsDidChangeNotification,
            object: scroll.contentView, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.readingBoundsChanged() }
            })
        observers.append(center.addObserver(forName: NSScrollView.didLiveScrollNotification,
            object: scroll, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.userScrolled() }
            })
        observers.append(center.addObserver(forName: NSScrollView.didEndLiveScrollNotification,
            object: scroll, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.userEndedScroll() }
            })
    }

    // The SDK documents didLiveScroll as USER-initiated. This path does not
    // enumerate rows, force TextKit layout, publish pixels, or poll anything.
    private func userScrolled() {
        readingBoundsChanged()
        guard !bottomDeliveryPending else { return }
        guard currentToken != nil, !restoring, let near = thresholdState() else { return }
        noteUserIntent()
        guard let motionToken = currentToken else { return }
        scrollIntent.observeMotion(token: motionToken, owner: scrollOwner)
        if !near.older { olderArmed = true }
        if !near.newer { newerArmed = true }
        guard !reservedIntent else { return }
        if near.older && olderArmed && scrollIntent.claimInitial(.older) {
            olderArmed = false
            request(.older, fromScroll: true)
        } else if near.newer && newerArmed && scrollIntent.claimInitial(.newer) {
            newerArmed = false
            request(.newer, fromScroll: true)
        }
    }

    private func recordBottomGeometry() {
        guard let scroll = scrollView, let document = scroll.documentView else {
            lastObservedOrigin = nil; bottomGeometry = nil; return
        }
        let clip = scroll.contentView.bounds
        lastObservedOrigin = clip.minY
        bottomGeometry = (ObjectIdentifier(document), clip.width, clip.height, document.bounds.height)
    }

    // Bounds notifications carry actual owned displacement, without row walks.
    // Layout/resize changes establish a fresh baseline and cannot clear reading.
    private func readingBoundsChanged() {
        guard let tv = textView, let scroll = scrollView,
              tv.enclosingScrollView === scroll, let document = scroll.documentView else { return }
        let clip = scroll.contentView.bounds
        let priorOrigin = lastObservedOrigin, prior = bottomGeometry
        defer { recordBottomGeometry() }
        guard bottomArmed, !bottomDeliveryPending, frameTrusted, browsing, !restoring,
              pending == nil, activeRestore == nil, !reservedIntent,
              let token = currentToken, let reserve = readingReserve,
              let installation = sourceProjectionNow?(), let owner = installation.owner,
              installation.readingReserve === reserve,
              authorizes(reserve, view: tv, owner: owner, publication: token.publication),
              installation.readingGeometry(view: tv, document: document)?.reserveEnd != nil,
              let prior, let priorOrigin,
              prior.document == ObjectIdentifier(document), prior.width == clip.width,
              prior.height == clip.height, prior.documentHeight == document.bounds.height,
              clip.minY.isFinite, document.bounds.maxY.isFinite,
              clip.minY > priorOrigin,
              clip.maxY >= document.bounds.maxY else { return }
        bottomArmed = false; bottomDeliveryPending = true
        clearEndedIntent()
        let serial = restoreSerial
        let bounds = clip, documentBounds = document.bounds
        DispatchQueue.main.async { [weak self, weak tv, weak scroll, weak document, weak owner] in
            guard let self else { return }
            defer { self.bottomDeliveryPending = false }
            guard let tv, let scroll, let document, let owner,
                  self.currentToken == token, self.restoreSerial == serial,
                  self.browsing, self.pending == nil, self.activeRestore == nil,
                  !self.restoring, !self.reservedIntent, self.readingReserve === reserve,
                  self.textView === tv, self.scrollView === scroll,
                  tv.enclosingScrollView === scroll, scroll.documentView === document,
                  scroll.contentView.bounds == bounds, document.bounds == documentBounds,
                  self.sourceProjectionNow?() === installation,
                  let geometry = installation.readingGeometry(view: tv, document: document),
                  geometry.reserveEnd != nil,
                  self.authorizes(reserve, view: tv, owner: owner, publication: token.publication) else { return }
            if self.callbacks.hasNewerInlinePage() {
                // A scrollbar jump can land entirely in the anchor reserve.
                // Move back to the end of the actual messages before asking
                // the ordinary native anchor transaction to load more.
                let origin = max(documentBounds.minY, geometry.body.maxY - bounds.height)
                if bounds.minY > origin {
                    self.restoring = true
                    scroll.contentView.scroll(to: NSPoint(x: bounds.minX, y: origin))
                    scroll.reflectScrolledClipView(scroll.contentView)
                    self.restoring = false
                }
            }
            self.callbacks.reachedReadingBottom()
        }
    }

    private func thresholdState() -> (older: Bool, newer: Bool)? {
        guard let tv = textView, let scroll = scrollView,
              tv.enclosingScrollView === scroll, let document = scroll.documentView else { return nil }
        let clip = scroll.contentView.bounds, frame = tv.convert(tv.bounds, to: document)
        guard clip.minY.isFinite, clip.maxY.isFinite, frame.minY.isFinite, frame.maxY.isFinite else { return nil }
        let inlineReserve = callbacks.hasNewerInlinePage() ? readingReserve?.height ?? 0 : 0
        return (clip.minY - frame.minY <= threshold, frame.maxY - inlineReserve - clip.maxY <= threshold)
    }

    private func userEndedScroll() {
        guard !bottomDeliveryPending else { return }
        guard let token = currentToken, !restoring, let near = thresholdState() else { return }
        let direction: Direction? = near.older ? .older : (near.newer ? .newer : nil)
        // Consumed even while busy. Completion cannot manufacture another end.
        guard scrollIntent.observeEnd(token: token, owner: scrollOwner, direction: direction) != nil else { return }
        revokeNativeInstallations()
        scheduleEndedIntentIfIdle()
    }

    private func clearEndedIntent() {
        scrollIntent.clearQueuedEnd()
        scheduledEndID = nil
    }

    private func scheduleEndedIntentIfIdle() {
        guard !reservedIntent, scheduledEndID == nil, let value = scrollIntent.pendingEnd,
              let tv = textView, let scroll = scrollView else { return }
        scheduledEndID = value.id
        DispatchQueue.main.async { [weak self, weak tv, weak scroll] in
            guard let self, self.scheduledEndID == value.id else { return }
            self.scheduledEndID = nil
            // Consume BEFORE admission/geometry/callbacks. No refusal can retry.
            guard let receipt = self.scrollIntent.consumeEnd(id: value.id),
                  !self.reservedIntent, let tv, let scroll,
                  self.textView === tv, self.scrollView === scroll,
                  tv.enclosingScrollView === scroll, let near = self.thresholdState() else { return }
            let atThreshold: Bool
            switch receipt.direction { case .older: atThreshold = near.older; case .newer: atThreshold = near.newer }
            guard HistoryScrollIntentGate.mayDeliver(receipt, token: self.currentToken,
                owner: self.scrollOwner, nearRequestedThreshold: atThreshold) else { return }
            // Fresh snapshot through the same callback admission, no reused rows.
            self.request(receipt.direction, fromScroll: true)
        }
    }

    // Deliberate directional controls; no pixel event is fabricated.
    func requestOlder() {
        guard currentToken != nil, !reservedIntent else { return }
        noteUserIntent()
        olderArmed = false
        request(.older)
    }

    func requestNewer() {
        guard currentToken != nil, !reservedIntent else { return }
        noteUserIntent()
        newerArmed = false
        request(.newer)
    }

    private func noteUserIntent() {
        revokeNativeInstallations()
        clearEndedIntent()
        interaction &+= 1
        restoreSerial &+= 1 // invalidates EVERY already-scheduled restore pass
        if let interrupted = activeRestore {
            activeRestore = nil
            callbacks.interrupted(interrupted)
        }
        // A not-yet-installed publication is rejected at willReplace instead;
        // do not report its target as an installed/validated frame.
    }

    private func request(_ direction: Direction, fromScroll: Bool = false) {
        guard currentToken != nil, !reservedIntent else { return }
        revokeNativeInstallations()
        reservedIntent = true // guard reentrant admission callbacks too
        guard callbacks.reserveIntent(direction) else { reservedIntent = false; return }
        do {
            let snapshot = try snapshotForAdoption()
            let admit = fromScroll ? (callbacks.scrollAdmitted ?? callbacks.admitted) : callbacks.admitted
            admit(direction, snapshot)
        } catch {
            reservedIntent = false
            callbacks.unavailable(error as? Failure ?? .geometry)
        }
    }

    // Call only at an admitted request, at actual adoption, or a pre-swap
    // mutation. The continuous notification path never calls rowsNow itself.
    func snapshotForAdoption(protectedIDs: Set<UUID> = []) throws -> Snapshot {
        guard frameTrusted, let token = currentToken,
              let tv = textView, let scroll = tv.enclosingScrollView,
              scroll === scrollView, let document = scroll.documentView,
              let rowsNow, let idsNow else { throw Failure.unavailable }
        let projection = currentSourceProjection()
        // A mounted renderer must supply its own exact installation proof.
        // The nil closure is retained only for the strict legacy test seam.
        guard sourceProjectionNow == nil || projection != nil else { throw Failure.geometry }
        let clip = scroll.contentView.bounds
        let frame = tv.convert(tv.bounds, to: document)
        let measured = rowsNow(), currentIDs = idsNow()
        let sourceInstallation = sourceProjectionNow?()
        let owned = sourceInstallation?.readingGeometry(view: tv, document: document)
        guard sourceInstallation?.readingReserve == nil || owned != nil else { throw Failure.geometry }
        guard currentToken == token, textView === tv, scrollView === scroll,
              scroll.contentView.bounds == clip,
              tv.enclosingScrollView === scroll, scroll.documentView === document,
              sourceProjectionNow == nil || (currentSourceProjection() === projection
                  && sourceProjectionNow?() === sourceInstallation
                  && sourceInstallation?.readingGeometry(view: tv, document: document)?.body == owned?.body
                  && sourceInstallation?.readingGeometry(view: tv, document: document)?.reserveEnd == owned?.reserveEnd
                  && sourceInstallation?.readingGeometry(view: tv, document: document)?.leadingStart == owned?.leadingStart) else {
            throw Failure.staleSnapshot
        }
        return try Self.projectedSnapshot(rows: measured, currentIDs: currentIDs, token: token,
            origin: clip.minY, height: clip.height,
            documentMinY: Double(owned?.body.minY ?? frame.minY), documentMaxY: Double(owned?.body.maxY ?? frame.maxY),
            protectedIDs: protectedIDs.union(protectedIDsNow()).union(selectionIDsNow?() ?? []),
            sourceProjection: projection, ownedReserveEnd: owned?.reserveEnd, ownedLeadingStart: owned?.leadingStart)
    }

    private func currentSourceProjection() -> TranscriptDoc.SourceProjection? {
        guard let installation = sourceProjectionNow?(), let view = textView,
              let owner = installation.owner, owner.historyViewport === self,
              installation.matches(view: view, owner: owner),
              idsNow?() == installation.projection.allSourceIDs else { return nil }
        return installation.projection
    }

    // Pure geometry qualification is also the source-test seam. Every row
    // must be measured, source-ordered, unique and in the owned document.
    static func snapshot(rows: [TranscriptReaderOracle.Row], currentIDs: [UUID], token: Token,
                         origin: Double, height: Double, documentMinY: Double, documentMaxY: Double,
                         protectedIDs: Set<UUID>) throws -> Snapshot {
        try projectedSnapshot(rows: rows, currentIDs: currentIDs, token: token,
            origin: origin, height: height, documentMinY: documentMinY, documentMaxY: documentMaxY,
            protectedIDs: protectedIDs, sourceProjection: nil, ownedReserveEnd: nil)
    }

    private static func projectedSnapshot(rows: [TranscriptReaderOracle.Row], currentIDs: [UUID], token: Token,
                         origin: Double, height: Double, documentMinY: Double, documentMaxY: Double,
                         protectedIDs: Set<UUID>, sourceProjection: TranscriptDoc.SourceProjection?,
                         ownedReserveEnd: Double? = nil, ownedLeadingStart: Double? = nil) throws -> Snapshot {
        try TranscriptReaderOracle.validate(rows, origin: origin, height: height)
        let paintedIDs: [UUID]
        if let sourceProjection {
            guard sourceProjection.allSourceIDs == currentIDs, sourceProjection.isBoundedReadingDocument else { throw Failure.geometry }
            paintedIDs = sourceProjection.orderedPaintedRepresentativeIDs
        } else {
            paintedIDs = currentIDs
        }
        guard !currentIDs.isEmpty, currentIDs.count <= HistoryReadingWindow.maximumPaintedSourceRows,
              Set(currentIDs).count == currentIDs.count,
              !paintedIDs.isEmpty,
              Set(rows.map(\.id)) == Set(paintedIDs), rows.count == paintedIDs.count,
              documentMinY.isFinite, documentMaxY.isFinite, documentMaxY > documentMinY else {
            throw Failure.geometry
        }
        guard sourceProjection != nil || currentIDs.count <= HistoryReadingWindow.maximumPaintedRows else { throw Failure.geometry }
        let byID = Dictionary(uniqueKeysWithValues: rows.map { ($0.id, $0) })
        let ordered = paintedIDs.compactMap { byID[$0] }
        // Every painted representative still owns one distinct measured block.
        // Only renderer-issued membership can associate other source UUIDs.
        guard zip(ordered, ordered.dropFirst()).allSatisfy({ pair in
                  pair.0.maxY <= pair.1.minY
              }),
              ordered.allSatisfy({ $0.minY >= documentMinY && $0.maxY <= documentMaxY }) else {
            throw Failure.geometry
        }
        let coversViewport = documentMinY <= origin && documentMaxY >= origin + height
            && ordered.last!.maxY >= origin + height
        // A short settled transcript may be wholly visible above the SwiftUI
        // live tail. Only the exact installed renderer proof can establish that
        // every native source block was measured; it does not cover the tail.
        let completeNativeDocumentVisible = sourceProjection != nil
            && origin <= documentMinY && documentMaxY <= origin + height
        // Only an attached, exact native allocation receipt can cover the
        // blank space after the body. Legacy geometry cannot supply this end.
        let ownedTrailingSpaceCoversViewport = sourceProjection != nil
            && documentMinY <= origin && documentMaxY <= origin + height
            && ownedReserveEnd.map { $0.isFinite && $0 >= origin + height && $0 > documentMaxY } == true
        let ownedLeadingSpaceCoversViewport = sourceProjection != nil
            && ownedLeadingStart.map { $0.isFinite && $0 <= origin && origin < documentMinY
                && documentMinY - $0 == Double(Space.md) } == true
            && documentMaxY >= origin + height && ordered.last!.maxY >= origin + height
        guard coversViewport || completeNativeDocumentVisible || ownedTrailingSpaceCoversViewport
            || ownedLeadingSpaceCoversViewport else { throw Failure.incompleteCoverage }
        guard protectedIDs.isSubset(of: Set(currentIDs)) else { throw Failure.unknownProtectedID }
        let anchor = try TranscriptReaderOracle.capture(ordered, origin: origin, height: height)
        let visible = Set(ordered.filter { $0.maxY > origin && $0.minY < origin + height }.map(\.id))
        let aboveRepresentatives = Set(ordered.filter { $0.maxY <= origin }.map(\.id))
        let belowRepresentatives = Set(ordered.filter { $0.minY >= origin + height }.map(\.id))
        let above = Set(currentIDs.filter {
            aboveRepresentatives.contains(sourceProjection?.representativeID(forSource: $0) ?? $0)
        })
        let below = Set(currentIDs.filter {
            belowRepresentatives.contains(sourceProjection?.representativeID(forSource: $0) ?? $0)
        })
        var coverage = visible
        // Keep one complete row below when available, protecting the reader
        // from a projection ending exactly at the old viewport's last glyph.
        if let neighbor = ordered.first(where: { belowRepresentatives.contains($0.id) }) { coverage.insert(neighbor.id) }
        var evidence = HistoryReadingWindow.Evidence(token: token, currentIDs: currentIDs,
            anchorID: anchor.id, visibleIDs: visible, requiredCoverageIDs: coverage,
            protectedIDs: protectedIDs, provenAboveViewport: above,
            provenBelowViewport: below, coverageComplete: true)
        evidence.sourceProjection = sourceProjection
        return Snapshot(evidence: evidence, admittedViewportHeight: height, anchor: anchor)
    }

    // Root synchronously reserves this BEFORE assigning its observable Batch.
    // It retains the previous window/payload for separately qualified recovery.
    func preparePublication(_ snapshot: Snapshot, nextIDs: [UUID], nextPublication: UInt64) throws {
        revokeNativeInstallations()
        guard snapshot.evidence.token == currentToken, snapshot.evidence.currentIDs == idsNow?(),
              sourceProjectionNow == nil || (snapshot.sourceProjection != nil
                  && snapshot.sourceProjection === currentSourceProjection()),
              pending == nil else { throw Failure.staleSnapshot }
        guard nextPublication > publication, !nextIDs.isEmpty,
              nextIDs.count <= HistoryReadingWindow.maximumPaintedSourceRows,
              Set(nextIDs).count == nextIDs.count else { throw Failure.invalidPublication }
        let protected = snapshot.evidence.visibleIDs.union(snapshot.evidence.requiredCoverageIDs)
            .union(snapshot.evidence.protectedIDs)
        guard protected.isSubset(of: Set(nextIDs)), nextIDs.contains(snapshot.evidence.anchorID) else {
            throw Failure.invalidPublication
        }
        clearEndedIntent()
        pending = Pending(snapshot: snapshot, nextIDs: nextIDs, nextPublication: nextPublication)
    }

    // Called immediately BEFORE storage is overwritten, while ranges and IDs
    // still name the OLD document. A refusal leaves that native storage intact.
    func willReplace(nextIDs: [UUID], nextPublication: UInt64,
                     expectedPresentation: UUID? = nil) throws -> Mutation? {
        if let expectedPresentation {
            guard enabled, presentation == expectedPresentation else { throw Failure.staleSnapshot }
        }
        // This original query may reenter through isPresented. Keep its one
        // evaluation, then recheck the captured binding before any revocation.
        let bootstrapIdle = bootstrapNativeInstallationIdle
        if let expectedPresentation {
            guard enabled, presentation == expectedPresentation else { throw Failure.staleSnapshot }
        }
        if !bootstrapIdle || nextPublication != publication {
            revokeNativeInstallations()
        }
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        chronologyForTesting?(.willReplaceEntered(trusted: frameTrusted))
        #endif
        guard !unavailableReadingReplacementBlocked else {
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            chronologyForTesting?(.willReplaceBlocked)
            #endif
            throw Failure.unavailable
        }
        guard let before = currentToken else {
            // An explicitly bound renderer cannot borrow the absent-token
            // legacy path after its original ownership query loses scope.
            guard expectedPresentation == nil else { throw Failure.staleSnapshot }
            // Ownership can disappear before the adapter observes and latches
            // its cause. A pending/reading storage swap is never legacy work.
            guard !browsing, pending == nil else {
                #if DEBUG
                // HISTORY_CHRONOLOGY_DEBUG_ONLY
                chronologyForTesting?(.willReplaceNoTokenReadingRefused)
                #endif
                throw Failure.unavailable
            }
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            chronologyForTesting?(.willReplaceLegacyNil)
            #endif
            return nil
        }
        if let expectedPresentation {
            guard enabled, before.presentation == expectedPresentation,
                  presentation == expectedPresentation else { throw Failure.staleSnapshot }
        }
        guard nextPublication >= publication else {
            #if DEBUG
            if !recordedInvalidPublicationForTesting {
                recordedInvalidPublicationForTesting = true
                let sourceCount = (textView?.delegate as? TranscriptDocView.Coordinator)?.historyMessageIDs.count ?? -1
                recordPublicationLineageForTesting("phase=firstInvalidPublication requested=\(nextPublication) stored=\(publication)"
                    + " browsing=\(browsing) pending=\(pending != nil) enabled=\(enabled) sourceCount=\(sourceCount)")
            }
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            chronologyForTesting?(.willReplaceInvalidPublication)
            #endif
            throw Failure.invalidPublication
        }
        var anchor: TranscriptReaderOracle.Anchor?
        if browsing || pending != nil {
            guard frameTrusted else {
                #if DEBUG
                // HISTORY_CHRONOLOGY_DEBUG_ONLY
                chronologyForTesting?(.willReplaceReadingUntrusted)
                #endif
                throw Failure.unavailable
            }
            if let pending {
                guard pending.snapshot.evidence.token == before,
                      pending.nextPublication == nextPublication, pending.nextIDs == nextIDs else {
                    throw Failure.staleSnapshot
                }
            } else {
                guard nextIDs == idsNow?(), nextPublication == publication else {
                    throw Failure.unpreparedPublication
                }
            }
            let fresh = try snapshotForAdoption()
            let protected = fresh.evidence.visibleIDs.union(fresh.evidence.requiredCoverageIDs)
                .union(fresh.evidence.protectedIDs)
            guard protected.isSubset(of: Set(nextIDs)) else { throw Failure.invalidPublication }
            if let pending, pending.snapshot.evidence.anchorID != fresh.evidence.anchorID {
                throw Failure.anchorChanged
            }
            anchor = fresh.anchor
        }
        // Reading geometry queries may reenter too. The captured renderer
        // must still own this binding before a mutation/serial is issued.
        if let expectedPresentation {
            guard enabled, presentation == expectedPresentation,
                  before.presentation == expectedPresentation else { throw Failure.staleSnapshot }
        }
        restoreSerial &+= 1
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        chronologyForTesting?(.willReplaceMutationPrepared(trusted: frameTrusted))
        #endif
        return Mutation(before: before,
            after: Token(presentation: before.presentation, publication: nextPublication, interaction: before.interaction),
            serial: restoreSerial, anchor: anchor, nativeInstallationEpoch: nativeInstallationEpoch)
    }

    func didReplace(_ mutation: Mutation?, publication nextPublication: UInt64) {
        #if DEBUG
        recordPublicationLineageForTesting("phase=legacyReplaceEntry requested=\(nextPublication) stored=\(publication)"
            + " browsing=\(browsing) pending=\(pending != nil) enabled=\(enabled)")
        #endif
        // Legacy callers keep the same Void callback behavior and cannot mint
        // installation provenance for an unbound storage write.
        revokeNativeInstallations()
        _ = finishNativeReplacement(mutation, publication: nextPublication)
    }

    private func finishNativeReplacement(_ mutation: Mutation?, publication nextPublication: UInt64) -> Bool {
        guard let mutation else {
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            recordPublicationLineageForTesting("phase=finishNil requested=\(nextPublication) stored=\(publication)"
                + " browsing=\(browsing) enabled=\(enabled)")
            chronologyForTesting?(.didReplaceNil(trusted: frameTrusted))
            #endif
            return false
        }
        // Storage has ALREADY changed. An unexpected reentrant invalidation
        // here is a post-swap failure, never a "native remained old" refusal.
        guard presentation == mutation.before.presentation else {
            #if DEBUG
            // HISTORY_CHRONOLOGY_DEBUG_ONLY
            recordPublicationLineageForTesting("phase=finishPresentationRefused requested=\(nextPublication) stored=\(publication)"
                + " beforePub=\(mutation.before.publication) afterPub=\(mutation.after.publication)"
                + " beforePresentationEqual=\(presentation == mutation.before.presentation) browsing=\(browsing)")
            chronologyForTesting?(.didReplacePresentationMismatch(trusted: frameTrusted))
            #endif
            return false
        }
        scrollIntent.invalidate()
        scheduledEndID = nil
        let admitted = currentToken == mutation.before && nextPublication == mutation.after.publication
        #if DEBUG
        // Reuse the ORIGINAL admission result; do not query currentToken again.
        recordPublicationLineageForTesting("phase=finishAssign from=\(publication) to=\(nextPublication)"
            + " beforePub=\(mutation.before.publication) afterPub=\(mutation.after.publication) admitted=\(admitted)"
            + " beforePresentationEqual=\(presentation == mutation.before.presentation) afterPresentationEqual=\(presentation == mutation.after.presentation)"
            + " browsing=\(browsing) pending=\(pending != nil) enabled=\(enabled)"
            + " serial=\(restoreSerial) mutationSerial=\(mutation.serial)")
        #endif
        publication = nextPublication
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        let chronologyTrustedBefore = frameTrusted
        #endif
        frameTrusted = true
        pending = nil
        #if DEBUG
        // HISTORY_CHRONOLOGY_DEBUG_ONLY
        chronologyForTesting?(.didReplaceApplied(trustedBefore: chronologyTrustedBefore, trustedAfter: frameTrusted, admitted: admitted))
        #endif
        guard admitted else {
            // Installed storage owns a terminal receipt until deferred failure
            // delivery OR one user interruption consumes this original target.
            activeRestore = mutation.after
            deliverRestored(mutation.after, preserves: false)
            return false
        }
        guard mutation.anchor != nil else { return true }
        activeRestore = mutation.after
        for (index, delay) in FallbackScrollConverge.reassertDelays.enumerated() {
            let final = index == FallbackScrollConverge.reassertDelays.count - 1
            if delay == 0 { restorePass(mutation, final: final) }
            else {
                DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self] in
                    self?.restorePass(mutation, final: final)
                }
            }
        }
        return true
    }

    // Called at the adapter's actual write site AFTER installed ranges/IDs.
    // The completion's accepted branch is essential: frameTrusted is also set
    // by the legacy post-swap failure path and is not an installation receipt.
    func didReplaceNative(_ mutation: Mutation?, publication nextPublication: UInt64,
                          view: NSTextView, owner: TranscriptDocView.Coordinator,
                          inputs: TranscriptDoc.HistoryRenderInputs, key: Int) -> NativeInstallation? {
        #if DEBUG
        recordPublicationLineageForTesting("phase=nativeReplaceEntry requested=\(nextPublication) stored=\(publication)"
            + " browsing=\(browsing) pending=\(pending != nil) enabled=\(enabled)"
            + " ownedView=\(textView === view) ownerViewportEqual=\(owner.historyViewport === self) delegateEqual=\(view.delegate === owner)"
            + " callerDismantled=\(owner.dismantled) inputCount=\(inputs.messages.count) installedCount=\(owner.historyMessageIDs.count)"
            + " sourcePresent=\(owner.sourceProjectionInstallation != nil)")
        #endif
        func refuse(_ phase: String) -> NativeInstallation? {
            #if DEBUG
            owner.nativeInstallationPhaseForTesting = phase
            #endif
            revokeNativeInstallations()
            return nil
        }
        let admitted = finishNativeReplacement(mutation, publication: nextPublication)
        guard admitted else { return refuse("replacementNotAdmitted") }
        guard let mutation else { return refuse("missingMutation") }
        guard mutation.anchor == nil else { return refuse("bootstrapAnchorPresent") }
        guard mutation.nativeInstallationEpoch == nativeInstallationEpoch else { return refuse("epochBeforeSeal") }
        guard bootstrapNativeInstallationIdle else { return refuse("bootstrapNotIdleBeforeSeal") }
        guard let token = currentToken else { return refuse("missingTokenBeforeSeal") }
        guard mutation.before.publication == 0, mutation.after.publication == 0 else { return refuse("nonzeroPublication") }
        guard nativeDocumentMatches(view: view, owner: owner, inputs: inputs, key: key) else {
            return refuse("nativeDocumentBeforeSeal")
        }
        guard let sourceInstallation = owner.sourceProjectionInstallation else { return refuse("missingSourceInstallation") }
        guard let storage = view.textStorage else { return refuse("missingStorage") }
        guard let body = Self.sealNativeBody(storage) else { return refuse("sealInstalledBody") }
        // Attribute queries can enter native code. Recheck the accepted owner
        // and epoch after sealing, before publishing any reusable provenance.
        guard mutation.nativeInstallationEpoch == nativeInstallationEpoch,
              bootstrapNativeInstallationIdle, currentToken == token,
              nativeDocumentMatches(view: view, owner: owner, inputs: inputs, key: key),
              owner.sourceProjectionInstallation === sourceInstallation,
              view.textStorage === storage, Self.nativeBodyMatches(body, storage) else {
            return refuse("postSealRecheck")
        }
        // Same-pub installs from another native owner may carry different text
        // even when docKey collides. Never resurrect an older logical document.
        if let latestNativeInputs, latestNativeInputs != inputs { revokeNativeInstallations() }
        latestNativeInputs = inputs
        #if DEBUG
        owner.nativeInstallationPhaseForTesting = "issued"
        #endif
        return NativeInstallation(viewport: self, owner: owner, view: view, storage: storage,
            epoch: nativeInstallationEpoch, presentation: token.presentation, publication: token.publication,
            inputs: inputs, ids: owner.historyMessageIDs, ranges: owner.ranges, key: key, body: body,
            sourceInstallation: sourceInstallation)
    }

    private func nativeDocumentMatches(view: NSTextView, owner: TranscriptDocView.Coordinator,
                                       inputs: TranscriptDoc.HistoryRenderInputs, key: Int) -> Bool {
        func refuses(_ phase: String) -> Bool {
            #if DEBUG
            owner.nativeDocumentMatchPhaseForTesting = phase
            #endif
            return false
        }
        let ids = inputs.messages.map(\.id)
        guard textView === view else { return refuses("viewIdentity") }
        guard owner.historyViewport === self else { return refuses("viewportIdentity") }
        guard !owner.dismantled else { return refuses("dismantled") }
        guard view.delegate === owner else { return refuses("delegateIdentity") }
        guard let storage = view.textStorage else { return refuses("storageMissing") }
        guard inputs.fitsNativeReadingBudget else { return refuses("readingBudget") }
        guard owner.key == key else { return refuses("key") }
        guard owner.lastStyle == inputs.style else { return refuses("style") }
        guard owner.historyMessageIDs == ids else { return refuses("installedSourceIDs") }
        guard idsNow?() == ids else { return refuses("currentSourceIDs") }
        guard Set(owner.ranges.keys) == Set(ids) else { return refuses("rangeSourceIDs") }
        guard let installation = owner.sourceProjectionInstallation else { return refuses("sourceInstallationMissing") }
        guard installation.inputs == inputs else { return refuses("sourceInstallationInputs") }
        guard installation.key == key else { return refuses("sourceInstallationKey") }
        guard installation.matches(view: view, owner: owner) else { return refuses("sourceInstallationMatch") }
        guard installation.projection.allSourceIDs == ids else { return refuses("projectionSourceIDs") }
        guard installation.projection.canonicalRanges(matching: owner.ranges) != nil else {
            return refuses("canonicalRendererRanges")
        }
        guard storage.length > 0 else { return refuses("emptyStorage") }
        #if DEBUG
        owner.nativeDocumentMatchPhaseForTesting = "matched"
        #endif
        return true
    }

    // Rare untrusted bootstrap equal-key path only. Validate sealed ACTUAL
    // storage and current full desired inputs; no rebuild, scroll or trust flag
    // based merely on a key/retained view. Fresh native geometry remains required.
    func readoptNativeInstallation(_ proof: NativeInstallation?, view: NSTextView,
                                  owner: TranscriptDocView.Coordinator,
                                  inputs: TranscriptDoc.HistoryRenderInputs, key: Int) -> Bool {
        guard needsNativeReadoption, let proof, let token = currentToken,
              proof.viewport === self, proof.owner === owner, proof.view === view,
              proof.storage === view.textStorage, proof.epoch == nativeInstallationEpoch,
              proof.presentation == token.presentation, proof.publication == token.publication,
              proof.inputs == inputs, latestNativeInputs == inputs, proof.key == key,
              owner.sourceProjectionInstallation === proof.sourceInstallation,
              nativeDocumentMatches(view: view, owner: owner, inputs: inputs, key: key),
              owner.ranges == proof.ranges, owner.historyMessageIDs == proof.ids,
              let storage = view.textStorage, Self.nativeBodyMatches(proof.body, storage),
              let scroll = view.enclosingScrollView, scroll === scrollView,
              let document = scroll.documentView, let rowsNow else { return false }
        let clip = scroll.contentView.bounds, frame = view.convert(view.bounds, to: document)
        let measured = rowsNow()
        let owned = proof.sourceInstallation.readingGeometry(view: view, document: document)
        guard proof.sourceInstallation.readingReserve == nil || owned != nil else { return false }
        guard (try? Self.projectedSnapshot(rows: measured, currentIDs: proof.ids, token: token,
            origin: clip.minY, height: clip.height,
            documentMinY: Double(owned?.body.minY ?? frame.minY), documentMaxY: Double(owned?.body.maxY ?? frame.maxY),
            protectedIDs: protectedIDsNow().union(selectionIDsNow?() ?? []),
            sourceProjection: proof.sourceInstallation.projection, ownedReserveEnd: owned?.reserveEnd,
            ownedLeadingStart: owned?.leadingStart)) != nil else { return false }
        // rowsNow may enter TextKit/layout. A reentrant navigation or owner
        // change cannot turn its now-stale measurement into a trusted frame.
        guard needsNativeReadoption, currentToken == token,
              proof.epoch == nativeInstallationEpoch, latestNativeInputs == inputs,
              nativeDocumentMatches(view: view, owner: owner, inputs: inputs, key: key),
              owner.sourceProjectionInstallation === proof.sourceInstallation,
              proof.storage === view.textStorage, owner.ranges == proof.ranges,
              Self.nativeBodyMatches(proof.body, storage), view.enclosingScrollView === scroll,
              scrollView === scroll, scroll.documentView === document, scroll.contentView.bounds == clip,
              proof.sourceInstallation.readingGeometry(view: view, document: document)?.body == owned?.body,
              proof.sourceInstallation.readingGeometry(view: view, document: document)?.reserveEnd == owned?.reserveEnd,
              proof.sourceInstallation.readingGeometry(view: view, document: document)?.leadingStart == owned?.leadingStart,
              currentToken == token, proof.epoch == nativeInstallationEpoch else { return false }
        frameTrusted = true // only the complete opaque-install proof admits this frame
        return true
    }

    private func restorePass(_ mutation: Mutation, final: Bool) {
        guard Self.deliveryMatches(expected: mutation.after, current: currentToken,
            expectedSerial: mutation.serial, currentSerial: restoreSerial),
              browsing, let anchor = mutation.anchor, let tv = textView, let scroll = scrollView,
              tv.enclosingScrollView === scroll, scroll.documentView != nil,
              let rowsNow else { return }
        guard let rows = resolvedAnchorRows(anchor, rows: rowsNow()) else {
            if final { deliverRestored(mutation.after, preserves: false) }
            return
        }
        restoring = true
        ReadingAnchor.restore(anchor, rows: rows, scroll: scroll)
        restoring = false
        // Never use restore's Bool as the acceptance oracle.
        guard let measured = resolvedAnchorRows(anchor, rows: rowsNow()) else {
            if final { deliverRestored(mutation.after, preserves: false) }
            return
        }
        let clip = scroll.contentView.bounds
        let preserved = (try? TranscriptReaderOracle.preserves(anchor, rows: measured,
            origin: clip.minY, height: clip.height, tolerance: 2)) == true
        if final { deliverRestored(mutation.after, preserves: preserved) }
    }

    // Keep the captured SOURCE identity stable when a prepended page changes
    // a folded run's head. Each pass resolves through the NEW installed proof;
    // no old rectangle or equal-text inference participates in preservation.
    private func resolvedAnchorRows(_ anchor: TranscriptReaderOracle.Anchor,
                                    rows: [TranscriptReaderOracle.Row]) -> [TranscriptReaderOracle.Row]? {
        guard sourceProjectionNow != nil else { return rows }
        guard let projection = currentSourceProjection(),
              let representative = projection.representativeID(forSource: anchor.id),
              rows.contains(where: { $0.id == representative }) else { return nil }
        return rows.map { row in
            guard row.id == representative else { return row }
            return TranscriptReaderOracle.Row(id: anchor.id, minY: row.minY, maxY: row.maxY)
        }
    }

    // updateNSView can reach didReplace, even a zero-delay final pass. Never
    // publish observable parent/controller state synchronously from that call.
    private func deliverRestored(_ expected: Token, preserves: Bool) {
        let serial = restoreSerial
        DispatchQueue.main.async { [weak self] in
            guard let self, self.restoreSerial == serial, let installed = self.currentToken,
                  installed.presentation == expected.presentation,
                  installed.publication == expected.publication else { return }
            if self.activeRestore == expected { self.activeRestore = nil }
            self.callbacks.restored(expected, preserves)
            if preserves, self.currentToken == installed, self.browsing,
               self.readingReserve != nil, self.pending == nil, !self.reservedIntent {
                self.bottomArmed = true
                self.recordBottomGeometry()
            } else { self.bottomArmed = false }
        }
    }

    static func deliveryMatches(expected: Token, current: Token?, expectedSerial: UInt64,
                                currentSerial: UInt64) -> Bool {
        expected == current && expectedSerial == currentSerial
    }

    // updateNSView must not synchronously mutate an observable parent while
    // it is rendering. Deliver one scoped failure on the next main turn.
    func rejectPublication(_ failure: Failure, publication nextPublication: UInt64) {
        revokeNativeInstallations()
        let installed = currentToken
        let target = pending.map { item in
            Token(presentation: item.snapshot.evidence.token.presentation,
                  publication: item.nextPublication, interaction: item.snapshot.evidence.token.interaction)
        } ?? installed.map {
            Token(presentation: $0.presentation, publication: nextPublication, interaction: $0.interaction)
        }
        pending = nil
        restoreSerial &+= 1
        DispatchQueue.main.async { [weak self] in
            guard let self, let target, let wasInstalled = installed,
                  let nowInstalled = self.currentToken,
                  nowInstalled.presentation == wasInstalled.presentation,
                  nowInstalled.publication == wasInstalled.publication else { return }
            // User motion can advance the native interaction epoch before
            // delivery; storage still names this same installed publication.
            self.callbacks.publicationRefused(target, nowInstalled, failure)
        }
    }
}
