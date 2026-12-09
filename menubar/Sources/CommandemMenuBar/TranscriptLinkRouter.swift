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
// Open With integration: document actions remain owned here, local files retain the pane's
// FileLinkOpen policy, and all other targets use LinkOpen's one click/menu decision.
@MainActor
enum TranscriptLinkRouter {
    #if DEBUG
    /// Content-free click witness; owned-action tests assert that activation is not reached.
    static var activationCountForTesting = 0
    #endif
    /// What a host can do. Every member is optional: a host without a composer simply has no option sink.
    struct Sinks {
        /// The host is being torn down: a run toggle must not write state.
        var dismantled = false
        var toggleRun: ((UUID) -> Void)?
        var toggleFold: ((UUID) -> Void)?
        /// A message's second disclosure (the reply route under a user turn).
        var toggleTool: ((UUID) -> Void)?
        var openRoadmapRef: ((TranscriptDoc.RoadmapRef) -> Void)?
        var openSquadron: ((String) -> Bool)?
        /// A tool row's file, by message id.
        var openFile: ((UUID) -> Void)?
        /// An absolute local path (a Markdown file link, a resolved file reference).
        var openPath: ((String) -> Void)?
        var noteAction: ((String, UUID) -> Bool)?
        var openFileRef: ((String) -> Void)?
        var openTable: ((UUID, Int) -> Void)?
        /// An `owner-run` block's Run in Terminal: prefill (never run) the command at a terminal prompt.
        var runInTerminal: ((String) -> Void)?
        var copyToComposer: ((String) -> Void)?
        var optionsSelectionChanged: (([String]) -> Void)?
        /// Redraw the host's text (a copy checkmark, a ticked option).
        var rebuild: (() -> Void)?
        var flash: ((String) -> Void)?
        /// The chat's project roots, clicked project first; read only on a click (relative links).
        var projectRoots: (() -> [String])?
    }

    /// A relative file link ("deliverables/A.pdf") resolves against the chat's project roots, on click only,
    /// then takes the same route as an absolute file link. nil = not a relative file link.
    static func relativeLink(_ url: URL, openPath: ((String) -> Void)?, flash: ((String) -> Void)?,
                             projectRoots: (() -> [String])?) -> Bool? {
        switch LinkOpen.resolveRelative(url, roots: projectRoots?() ?? []) {
        case .file(let path):
            if let openPath { openPath(path) }
            else { (flash ?? LinkOpen.system.notice)("This view cannot open files.") }
            return true
        case .refused(let reason):
            (flash ?? LinkOpen.system.notice)(reason)
            return true
        case .notRelative:
            return nil
        }
    }

    /// The ONE function for a link that is not a document action. A confined note file reference
    /// enters here only AFTER NoteFileRefs.open resolves its fresh in-project target. Ordinary message
    /// file links retain the pane's file-opening policy; Open With chooses an application after that
    /// policy, never replaces the note's confinement check. Every outcome consumes the click.
    @discardableResult
    static func activate(_ url: URL, openPath: ((String) -> Void)?, flash: ((String) -> Void)? = nil) -> Bool {
        #if DEBUG
        activationCountForTesting += 1
        #endif
        if let path = FileLinkOpen.localPath(fromMarkdownURL: url) {
            if let openPath { openPath(path) }
            else { (flash ?? LinkOpen.system.notice)("This view cannot open files.") }
            return true
        }
        if LinkOpen.routeClick(url, flash: flash) { return true }
        // The remaining block-control namespace is internal even when its payload has gone stale.
        if url.scheme?.lowercased() == "commandem-chat" { return true }
        // A relative reference or unclaimed internal action must never fall through to AppKit.
        (flash ?? LinkOpen.system.notice)(LinkOpen.discardReason(url))
        return true
    }

    static func routeSquadron(_ url: URL, open: ((String) -> Bool)?, flash: ((String) -> Void)?) -> Bool {
        guard let id = BridgeDoc.squadronToggle(from: url) else { return false }
        if open?(id) != true { (flash ?? LinkOpen.system.notice)("No open squadron with that id") }
        return true
    }

    /// A click on a link in a transcript text view (the settled document or a live-tail fragment).
    /// True means "taken": for a URL that is always the answer.
    static func clicked(_ link: Any, sinks: Sinks) -> Bool {
        // Normalize the two AppKit link representations once; invalid values are consumed.
        guard let url = LinkOpen.clickedURL(link) else { return true }
        if let taken = relativeLink(url, openPath: sinks.openPath, flash: sinks.flash,
                                    projectRoots: sinks.projectRoots) { return taken }

        if routeSquadron(url, open: sinks.openSquadron, flash: sinks.flash) { return true }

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
                    guard sinks.noteAction?(hit.action, hit.id) == true else {
                        return activate(url, openPath: sinks.openPath, flash: sinks.flash)
                    }
                } else if hit.action.hasPrefix("table-"), let ordinal = Int(hit.action.dropFirst(6)),
                          let openTable = sinks.openTable {
                    openTable(hit.id, ordinal)
                } else {
                    return activate(url, openPath: sinks.openPath, flash: sinks.flash)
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
            case "runterminal":
                // Run in Terminal on an owner-run card. The pane sanitizes again at the pty boundary.
                // Only a token minted for the card's own chip resolves; anything else is refused.
                if let token = parts.first, let payload = TranscriptDoc.runPayload(token: token) {
                    if let run = sinks.runInTerminal { run(payload) }
                    else { (sinks.flash ?? LinkOpen.system.notice)("This view cannot open a terminal.") }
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
