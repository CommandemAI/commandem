import Combine
import SwiftUI

/// Preview redraws are deliberately not stored in UserDefaults. Hosts add this
/// revision to their existing durable generation at identity/signature seams.
final class ThemePreviewRevision: ObservableObject {
    static let shared = ThemePreviewRevision()
    @Published private(set) var value = 0
    func advance() { value &+= 1 }
}

/// Reads the existing persistent reload counter plus an ephemeral preview
/// counter. Existing AppKit boundary signatures can continue consuming an Int.
@propertyWrapper
struct ThemeGeneration: DynamicProperty {
    @AppStorage(ThemeStore.generationKey) private var persisted = 0
    @ObservedObject private var preview = ThemePreviewRevision.shared
    var wrappedValue: Int { persisted &+ preview.value }
    init() {}
}
