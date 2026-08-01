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
    // The app may not be frontmost (tray-invoked flows); without this the
    // panel can appear behind everything.
    NSApp.activate(ignoringOtherApps: true)
    let handle: (NSApplication.ModalResponse) -> Void = { resp in
        guard resp == .OK, let url = panel.url else { return }
        completion(url.path)
    }
    if let win = NSApp.keyWindow ?? NSApp.mainWindow {
        panel.beginSheetModal(for: win, completionHandler: handle)
    } else {
        panel.begin(completionHandler: handle)
    }
}
