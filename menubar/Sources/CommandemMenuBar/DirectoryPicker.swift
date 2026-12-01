import AppKit

// chooseDirectory: the sheet-safe folder picker.
//
// Every call site used NSOpenPanel().runModal() directly, which is fine
// from a plain window but UNRELIABLE from inside a SwiftUI .sheet (Add
// project, Guided new): a nested modal run loop over an existing sheet
// either refuses to present or orders the panel BEHIND it, so the button
// reads as dead ("nothing happens when I press choose a directory",
// 2026-08-01). Presenting it AS A SHEET on the key window is the
// supported path; the modeless begin() is the fallback when there is no
// window to attach to (menubar-only state).
@MainActor
func chooseDirectory(message: String, prompt: String = "Choose",
                     completion: @escaping (String) -> Void) {
    let panel = NSOpenPanel()
    panel.canChooseDirectories = true
    panel.canChooseFiles = false
    panel.allowsMultipleSelection = false
    panel.prompt = prompt
    panel.message = message
    let handle: (NSApplication.ModalResponse) -> Void = { resp in
        guard resp == .OK, let url = panel.url else { return }
        completion(url.path)
    }
    // PRESENT FIRST, ACTIVATE AFTER.
    //
    // `NSApp.activate(ignoringOtherApps:)` ran BEFORE presenting, and it is a
    // synchronous round-trip to the window server -- deprecated since macOS
    // 14 precisely because it blocks and can be denied. On 2026-08-21 the
    // owner reported Add Project "hanging when I click Choose but not
    // freezing", and the watchdog logged two 5.5s hangs that RECOVERED, with
    // every SwiftUI graph stale for hours and ourTotal=0ms -- main blocked,
    // not laying out, while two openAndSavePanelService XPC processes were
    // alive. Presenting is what starts that service; activating first just
    // adds a second blocking hop in front of it.
    //
    // Ordering it after presentation keeps the reason the call was here (a
    // tray-invoked flow can leave us not frontmost, and the panel would open
    // behind everything) while taking it off the path to first paint.
    if let win = NSApp.keyWindow ?? NSApp.mainWindow {
        panel.beginSheetModal(for: win, completionHandler: handle)
    } else {
        panel.begin(completionHandler: handle)
    }
    NSApp.requestActivation(because: "show-directory-picker")
}
