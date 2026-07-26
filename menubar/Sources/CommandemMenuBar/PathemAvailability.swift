import AppKit

// PathemAvailability reports whether the Pathem file manager is installed, so
// the row context menu can offer "Open with Pathem" only when it's present
// (unlike Terminal/VS Code, which are near-universal and fail with a message).
// Detection is by bundle id via LaunchServices, so it finds Pathem wherever it
// lives (/Applications, ~/Applications, a dev build) - not a hardcoded path.
enum PathemAvailability {
    static let bundleID = "com.scarcrux.pathem"

    // Recomputed on each menu build (SwiftUI rebuilds the menu when it opens),
    // so installing Pathem while Commandem runs surfaces the item without a
    // relaunch. The LaunchServices lookup is cached by the OS and cheap.
    static var isInstalled: Bool {
        NSWorkspace.shared.urlForApplication(withBundleIdentifier: bundleID) != nil
    }
}
