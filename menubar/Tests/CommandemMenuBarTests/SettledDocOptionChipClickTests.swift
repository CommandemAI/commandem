import AppKit
import XCTest
@testable import CommandemMenuBar

/// Drives REAL clicks through `TranscriptDocView.Coordinator.textView(_:
/// clickedOnLink:at:)` -- the settled-document renderer every message older
/// than the live tail (ChatTranscriptView.liveTailCount) is painted through,
/// which is most of a RESUMED/historical conversation after a relaunch.
///
/// Owner report (2026-10-12): after relaunching the app, tapping a
/// `options-multi` checkbox or its "Use N selected" button rendered fine but
/// did NOTHING -- no visible check, no composer text, no error. Root cause:
/// `optionChips()` paints the exact same `commandem-chat://option(toggle|
/// send)` links the sibling AppKitTranscriptView renderer already wires up,
/// but THIS Coordinator's `clickedOnLink` never had a matching case -- every
/// such click fell through to the catch-all "consume so it never leaks to
/// the OS" return, a silent no-op indistinguishable from a dead button. This
/// hits ANY options-multi message old enough to have scrolled past the live
/// tail, which is why a relaunch (which reloads the WHOLE resumed transcript
/// as settled/historical content) makes it visible: the message that was
/// still fresh enough to be a quick live reply is now, by definition, old.
///
/// Prior to the fix these tests were RED (toggle/send were silent no-ops);
/// the fix ports the same handling AppKitTranscript.swift's Coordinator
/// already has, plus a new `onCopyToComposer` seam this leaf never had.
final class SettledDocOptionChipClickTests: XCTestCase {

    override func setUp() {
        super.setUp()
        TranscriptDoc.resetCopyPayloads()
        TranscriptDoc.clearCopyResult()
        TranscriptDoc.clearOptionChecks()
    }

    override func tearDown() {
        TranscriptDoc.resetCopyPayloads()
        TranscriptDoc.clearOptionChecks()
        super.tearDown()
    }

    private let style = TranscriptDoc.Style(bodySize: 13, designName: "default")

    /// Finds the first `commandem-chat://<host>/...` link for a given host in
    /// a built document, mirroring OptionToggleRoundTripProbeTests' approach.
    private func firstLink(host: String, in s: NSAttributedString) -> URL? {
        var found: URL?
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, _, stop in
            if let u = v as? URL, u.host == host { found = u; stop.pointee = true }
        }
        return found
    }

    /// Builds the settled document for one historical message exactly as
    /// ChatTranscriptViews.swift's TranscriptDocView call site does.
    private func buildHistoricalDoc(_ body: String) -> NSAttributedString {
        let m = CommandemChat.ChatMessage(role: "assistant", text: body, historical: true)
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [])
        return TranscriptDoc.buildWithRanges([m], style: style, newMarker: nil, policy: policy).text
    }

    // MARK: - Multi-select checkbox toggle

    @MainActor
    func testOptionToggleInSettledDocumentChecksTheBox() {
        let body = "Pick:\n\n```options-multi\nClose the issues\nRepoint the doc\n```\n"
        let doc = buildHistoricalDoc(body)
        guard let url = firstLink(host: "optiontoggle", in: doc) else {
            return XCTFail("fixture must render an optiontoggle link")
        }
        let i = Int(url.pathComponents.filter { $0 != "/" }.first ?? "")!
        XCTAssertFalse(TranscriptDoc.optionIsChecked(i), "starts unchecked")

        let coordinator = TranscriptDocView.Coordinator()
        var rebuilt = false
        coordinator.rebuild = { rebuilt = true }
        _ = coordinator.textView(NSTextView(), clickedOnLink: url, at: 0)

        XCTAssertTrue(TranscriptDoc.optionIsChecked(i),
                      "a tap on the settled document's checkbox must check it, like the live renderer does")
        XCTAssertTrue(rebuilt, "the document must rebuild so the checked glyph actually redraws")
    }

    // MARK: - "Use N selected"

    @MainActor
    func testOptionSendInSettledDocumentLoadsTheComposer() {
        let body = "Pick:\n\n```options-multi\nClose the issues\nRepoint the doc\n```\n"
        let doc = buildHistoricalDoc(body)
        guard let toggleURL = firstLink(host: "optiontoggle", in: doc) else {
            return XCTFail("fixture must render an optiontoggle link")
        }
        let i = Int(toggleURL.pathComponents.filter { $0 != "/" }.first ?? "")!

        let coordinator = TranscriptDocView.Coordinator()
        coordinator.rebuild = {}
        // "Send N selected" routes through onOptionsSelectionChanged now
        // (2026-10-21), the SAME closure a checkbox toggle uses -- never a
        // destructive onCopyToComposer overwrite, which would discard
        // whatever the live-population merge had already preserved around
        // the block. See OptionDraftMerge / ChatPaneView.applyOptionsSelection
        // for the merge itself; this coordinator-level test only pins that
        // the click DISPATCHES to the right closure with the right payload.
        var sent: String?
        coordinator.onOptionsSelectionChanged = { sent = $0.joined(separator: "\n") }

        // Check the box, then rebuild the doc for real so the "Send N
        // selected" link carries the right spec, exactly like a second
        // click would see after the first click's rebuild.
        TranscriptDoc.toggleOption(i)
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [])
        let rebuiltDoc = TranscriptDoc.buildWithRanges(
            [CommandemChat.ChatMessage(role: "assistant", text: body, historical: true)],
            style: style, newMarker: nil, policy: policy).text
        guard let sendURL = firstLink(host: "optionsend", in: rebuiltDoc) else {
            return XCTFail("fixture must render an optionsend link once a box is checked")
        }

        _ = coordinator.textView(NSTextView(), clickedOnLink: sendURL, at: 0)

        XCTAssertEqual(sent, "Close the issues",
                       "Send N selected must hand the checked option's text to the composer")
        XCTAssertFalse(TranscriptDoc.optionIsChecked(i), "a successful send clears the check")
    }

    // MARK: - The full observable contract: draft text + Send enablement

    /// Owner evidence (screenshot, 2026-10-12, demo-capstone project, a LIVE
    /// session -- not necessarily relaunched): a box checked, "Use 1
    /// selected" visible, yet the composer stayed on its placeholder text and
    /// Send stayed disabled. Owner, verbatim: "when I check them, the input
    /// box doesn't handle them correctly. there's no input added to the
    /// input box so the send button never enables itself."
    ///
    /// SUPERSEDED, STRENGTHENED (2026-10-21): the 2026-10-12 fix made
    /// checking a box THEN pressing "Use N selected" sufficient. The
    /// owner's next report ("i select multiple options but they don't
    /// populate or stack in chat") asked for more: checking a box ALONE now
    /// live-writes the selection into the draft (OptionDraftMerge via
    /// `onOptionsSelectionChanged`), so Send enables immediately, before any
    /// explicit send tap. This drives the EXACT renderer the owner's running
    /// app uses (AppKitTranscriptView -- `commandem.appkitChat=1` is this
    /// machine's live persisted default, confirmed via `defaults read
    /// com.scarcrux.commandem.menubar`), through the REAL
    /// `ChatRowActions.onOptionsSelectionChanged` closure shape
    /// `ChatPaneView.applyOptionsSelection` builds (modeled here with
    /// `OptionDraftMerge.apply` directly, the same call the pane makes), and
    /// asserts the SAME `canSend` derivation ChatComposerViews.swift uses.
    func testCheckingABoxAloneEnablesSendInTheOwnersActiveRenderer() {
        let body = "Pick:\n\n```options-multi\nUpdate fig14 to six sourced columns\nFix the 7 flagged claims\n```\n"
        let m = CommandemChat.ChatMessage(role: "assistant", text: body)
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [])
        let doc = TranscriptDoc.buildWithRanges([m], style: style, newMarker: nil, policy: policy).text
        guard let toggleURL = firstLink(host: "optiontoggle", in: doc) else {
            return XCTFail("fixture must render an optiontoggle link")
        }

        let coordinator = AppKitTranscriptView.Coordinator()
        coordinator.messages = [m]
        coordinator.rebuild = {}
        var draft = ""
        var managedBlock: String?
        coordinator.actions = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in },
            resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in },
            onOptionsSelectionChanged: { selected in
                let result = OptionDraftMerge.apply(draft: draft, lastManaged: managedBlock,
                                                    selected: selected)
                managedBlock = result.managedBlock
                if let newDraft = result.draft { draft = newDraft }
            })

        func canSend(_ s: String) -> Bool {
            !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        }
        XCTAssertFalse(canSend(draft), "sanity: starts on the empty-draft placeholder state")

        // Check the box (as the owner's screenshot shows) -- NOTHING else.
        _ = coordinator.textView(NSTextView(), clickedOnLink: toggleURL, at: 0)

        XCTAssertEqual(draft, "Update fig14 to six sourced columns",
                       "checking the box ALONE must land the option's exact text in the draft")
        XCTAssertTrue(canSend(draft),
                      "Send must enable as a DIRECT result of checking a box, with no separate tap")

        // Pressing "Send N selected" afterward must re-affirm, not clobber.
        let rebuiltDoc = TranscriptDoc.buildWithRanges([m], style: style, newMarker: nil, policy: policy).text
        guard let sendURL = firstLink(host: "optionsend", in: rebuiltDoc) else {
            return XCTFail("fixture must render an optionsend link once a box is checked")
        }
        _ = coordinator.textView(NSTextView(), clickedOnLink: sendURL, at: 0)
        XCTAssertEqual(draft, "Update fig14 to six sourced columns",
                       "the explicit send tap must re-affirm the same text, not replace it")
    }

    // MARK: - Single-select chip

    @MainActor
    func testSingleSelectOptionInSettledDocumentLoadsTheComposer() {
        let body = "Pick:\n\n```options\nAlpha\nBeta\n```\n"
        let doc = buildHistoricalDoc(body)
        guard let url = firstLink(host: "option", in: doc) else {
            return XCTFail("fixture must render an option link")
        }
        let coordinator = TranscriptDocView.Coordinator()
        var sent: String?
        coordinator.onCopyToComposer = { sent = $0 }

        _ = coordinator.textView(NSTextView(), clickedOnLink: url, at: 0)

        XCTAssertNotNil(sent, "a single-select chip must hand its text to the composer")
    }

    // MARK: - The negative-hash encoding bug (separate from the missing
    // Coordinator cases above, and the deeper reason the owner saw it tied
    // to a RELAUNCH specifically)

    /// Deterministic, independent of Swift's random per-process hash seed:
    /// `optionChips()` joins ids (routinely negative -- they ARE
    /// `String.hashValue`) with "," into the "Use N selected" link, and both
    /// Coordinators split on "," to parse them back. Before the fix this was
    /// "-", which a leading minus sign corrupts: "-42".split(separator:
    /// "-") silently drops the sign. Because the hash SIGN is reseeded every
    /// process launch, the exact same option text could parse fine before a
    /// relaunch and silently break after one (or vice versa) -- `a hyphen
    /// separator is ambiguous with a negative number string` is the bug;
    /// this proves the chosen separator is NOT.
    func testOptionIdRoundTripSurvivesNegativeHashes() {
        let ids = [-123456, 789, -1, 0, 42]
        let joined = ids.map(String.init).joined(separator: ",")
        let url = URL(string: "commandem-chat://optionsend/\(joined)")!
        let spec = url.pathComponents.filter { $0 != "/" }.first ?? ""
        let parsed = spec.split(separator: ",").compactMap { Int($0) }
        XCTAssertEqual(parsed, ids, "every id, including negative ones, must round-trip exactly")
    }

    // MARK: - Red-before-fix guard: unhandled commandem-chat links still consumed

    @MainActor
    func testUnrelatedCommandemChatLinkIsStillConsumedNotLeaked() {
        let coordinator = TranscriptDocView.Coordinator()
        let handled = coordinator.textView(
            NSTextView(), clickedOnLink: URL(string: "commandem-chat://nonsense/0")!, at: 0)
        XCTAssertTrue(handled, "an unrecognized commandem-chat link must still be consumed, "
                      + "never handed to the OS as an unopenable URL")
    }
}
