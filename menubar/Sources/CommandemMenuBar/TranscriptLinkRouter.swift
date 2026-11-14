import AppKit
import Foundation

// The transcript's ONE link choke point (Mission m-dadba5c0, re-audit of 2026-11-13).
//
// TRIGGER: the re-audit found two text-view hosts with two link handlers. The settled document routed a
// local file link through FileLinkOpen.routeMarkdownURL; the live tail's fragment host returned false for
// everything that was not its own action, so a `file://`, scheme-less or web link in a note among the newest
// rows went to NSTextView's default open. A `javascript:` link leaked from BOTH (the settled handler ended
// in `return false` for any scheme it did not know).
// MECHANISM: each host carried its own copy of the dispatch, and "not mine" meant "hand it to AppKit".
// CHANGE: every click in a transcript text view goes through `clicked`; every link that is not one of the
// document's own actions goes through `activate`. A file reference in a note ends in `activate` too
// (NoteFileRefs.open), so a later gate on what may be opened applies to every route at once.
// EFFECT: a URL link is always consumed here. Nothing reaches NSTextView's default open.
//
// MERGE NOTE (agent/claude-4): that lane replaces the routing with `LinkOpen.routeClick`. `activate` is the
// one place to change: keep the local-file step, then return `LinkOpen.routeClick(url, flash: flash)` in
// place of the web / refuse decision below. Both hosts and the file-reference opener follow automatically.
// The document's own actions (notes, tables, copy, options) are dispatched in `clicked` BEFORE `activate`,
// which is the ordering that merge needs.
enum TranscriptLinkRouter {
    /// What a host can do. Every member is optional: a host without a composer simply has no option sink.
    struct Sinks {
        /// The host is being torn down: a run toggle must not write state.
        var dismantled = false
        var toggleRun: ((UUID) -> Void)?
        var toggleFold: ((UUID) -> Void)?
        /// A message's second disclosure (the reply route under a user turn).
        var toggleTool: ((UUID) -> Void)?
        var openRoadmapRef: ((TranscriptDoc.RoadmapRef) -> Void)?
        /// A tool row's file, by message id.
        var openFile: ((UUID) -> Void)?
        /// An absolute local path (a Markdown file link, a resolved file reference).
        var openPath: ((String) -> Void)?
        var noteAction: ((String, UUID) -> Bool)?
        var openFileRef: ((String) -> Void)?
        var openTable: ((UUID, Int) -> Void)?
        var copyToComposer: ((String) -> Void)?
        var optionsSelectionChanged: (([String]) -> Void)?
        /// Redraw the host's text (a copy checkmark, a ticked option).
        var rebuild: (() -> Void)?
        var flash: ((String) -> Void)?
    }

    /// What `activate` decided for a link that is not a document action.
    enum Decision: Equatable {
        case file(String)
        case external(URL)
        case refused(String)
    }

    /// Schemes handed to the system: the web, mail, and Commandem's own deep links.
    static let externalSchemes: Set<String> = ["http", "https", "mailto", "commandem"]

    /// Opens an external URL. Replaced in tests; under XCTest the default never opens anything.
    nonisolated(unsafe) static var openExternal: (URL) -> Void = { url in
        guard NSClassFromString("XCTestCase") == nil else { return }
        NSWorkspace.shared.open(url)
    }

    #if DEBUG
    /// Every decision `activate` made, newest last (tests read it; capped).
    nonisolated(unsafe) static var decisionsForTesting: [Decision] = []
    #endif

    static func decide(_ url: URL) -> Decision {
        if let path = FileLinkOpen.localPath(fromMarkdownURL: url) { return .file(path) }
        // An in-app scheme no renderer claimed: consumed without a message (it is not the reader's error).
        if url.scheme?.lowercased().hasPrefix("commandem-") == true { return .refused("") }
        guard let scheme = url.scheme?.lowercased() else {
            return .refused("That link has no address Commandem can open.")
        }
        if scheme == "http" || scheme == "https" {
            return (url.host?.isEmpty == false) ? .external(url) : .refused("That web link has no host.")
        }
        if externalSchemes.contains(scheme) { return .external(url) }
        if scheme == "file" { return .refused("Commandem only opens files on this Mac.") }
        return .refused("Commandem does not open \(scheme) links from a chat.")
    }

    /// The ONE function for a link that is not a document action: a Markdown link in a message or a note,
    /// and a note's file reference once it is resolved. Always true: the click is taken here whether it
    /// opens or is refused, so the caller never hands the link to AppKit.
    @discardableResult
    static func activate(_ url: URL, openPath: ((String) -> Void)?, flash: ((String) -> Void)? = nil) -> Bool {
        let decision = decide(url)
        #if DEBUG
        decisionsForTesting.append(decision)
        if decisionsForTesting.count > 64 { decisionsForTesting.removeFirst(decisionsForTesting.count - 64) }
        #endif
        switch decision {
        case .file(let path):
            if let openPath { openPath(path) } else { flash?("This view cannot open files.") }
        case .external(let target):
            openExternal(target)
        case .refused(let reason):
            if !reason.isEmpty { flash?(reason) }
        }
        return true
    }

    /// A click on a link in a transcript text view (the settled document or a live-tail fragment).
    /// True means "taken": for a URL that is always the answer.
    static func clicked(_ link: Any, sinks: Sinks) -> Bool {
        let resolved: URL? = (link as? URL) ?? (link as? String).flatMap { URL(string: $0) }
        // A link value that is not a URL at all has nothing to open and nothing to leak.
        guard let url = resolved else { return true }

        // A roadmap reference in prose ("mission 4"): the pane shows the Roadmap tab.
        if let ref = TranscriptDoc.parseRoadmapRef(url) {
            sinks.openRoadmapRef?(ref)
            return true
        }

        // The document's own message actions (`commandem-msg://<action>/<id>`).
        if let hit = TranscriptDoc.parseLink(url) {
            switch hit.action {
            case TranscriptDoc.privacyLabelAction:
                NotificationCenter.default.post(name: ChatPrivacyLabel.openSettingsNotification, object: nil)
            case "toolrunwindow":
                // "Show all N in a window": the same route as a run click, under the run's window key.
                if !sinks.dismantled { sinks.toggleRun?(TranscriptDoc.windowKey(hit.id)) }
            case "toolrun":
                if !sinks.dismantled { sinks.toggleRun?(hit.id) }
            case "thinkall":
                // "N earlier steps" of an opened thinking timeline: the same fold set, under the run's own key.
                sinks.toggleFold?(TranscriptDoc.allStepsKey(hit.id))
            case "fold", "body":
                // "body" is the carried-summary disclosure: the same fold set.
                sinks.toggleFold?(hit.id)
            case "tool":
                sinks.toggleTool?(hit.id)
            case "open":
                sinks.openFile?(hit.id)
            default:
                if OperatorNoteCard.actionNames.contains(hit.action) {
                    _ = sinks.noteAction?(hit.action, hit.id)
                } else if hit.action.hasPrefix("table-"), let ordinal = Int(hit.action.dropFirst(6)) {
                    sinks.openTable?(hit.id, ordinal)
                }
            }
            return true // a document link is this app's business or nobody's
        }

        // The document's own block controls (`commandem-chat://<kind>/<payload>`).
        if url.scheme == "commandem-chat" {
            let parts = url.pathComponents.filter { $0 != "/" }
            switch url.host {
            case "fileref":
                if let i = Int(parts.first ?? ""), let ref = TranscriptDoc.copyPayload(i) { sinks.openFileRef?(ref) }
            case "copyblock":
                if let i = Int(parts.first ?? ""), let payload = TranscriptDoc.copyPayload(i) {
                    NSPasteboard.general.clearContents()
                    let ok = NSPasteboard.general.setString(payload, forType: .string)
                    // Flip the control to a checkmark (or error mark), then revert.
                    TranscriptDoc.noteCopyResult(hash: payload.hashValue, ok: ok)
                    sinks.rebuild?()
                    let rebuild = sinks.rebuild
                    DispatchQueue.main.asyncAfter(deadline: .now() + 1.6) {
                        TranscriptDoc.clearCopyResult()
                        rebuild?()
                    }
                }
            case "optiontoggle":
                // MULTI-SELECT: toggle the checkbox, live-merge the block's selection into the composer
                // draft, then redraw the box. The toggle is pure TranscriptDoc state.
                if let i = Int(parts.first ?? "") {
                    TranscriptDoc.toggleOption(i)
                    if parts.count > 1 {
                        sinks.optionsSelectionChanged?(TranscriptDoc.checkedOptionTexts(blockSpec: parts[1]))
                    }
                    sinks.rebuild?()
                }
            case "optionsend":
                // Re-affirm the same merge and clear the checked set so the next block starts fresh.
                if let spec = parts.first {
                    let picked = TranscriptDoc.checkedOptionTexts(blockSpec: spec)
                    if !picked.isEmpty {
                        sinks.optionsSelectionChanged?(picked)
                        TranscriptDoc.clearOptionChecks()
                        sinks.rebuild?()
                    }
                }
            case "option":
                // SINGLE-SELECT: load the option into the composer (edit or send).
                if let i = Int(parts.first ?? ""), let text = TranscriptDoc.copyPayload(i) { sinks.copyToComposer?(text) }
            default:
                break // an in-app link this renderer has no route for: consumed, never leaked
            }
            return true
        }

        return activate(url, openPath: sinks.openPath, flash: sinks.flash)
    }
}

/// How an action prefills the composer without destroying what the owner is typing.
enum ComposerPrefill {
    /// `prefix` at the start of `draft`. An empty draft becomes the prefix; a draft that already starts
    /// with it is unchanged (a second click does not stack prefixes); anything else keeps every character
    /// of the draft after the prefix, the same rule the quote reply uses.
    static func prefixed(_ prefix: String, draft: String) -> String {
        if draft.isEmpty { return prefix }
        if draft.hasPrefix(prefix) { return draft }
        return prefix + draft
    }
}
