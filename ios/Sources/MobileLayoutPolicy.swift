import Foundation

enum MobileNavigationMode: Equatable {
    case tabs
    case sidebar
}

// Keep the layout decision independent of device names and orientations.
// Foldable poses, iPad split view, and future display sizes all reach the
// appropriate shell through their current horizontal size class.
enum MobileLayoutPolicy {
    static func navigationMode(hasRegularHorizontalSizeClass: Bool) -> MobileNavigationMode {
        hasRegularHorizontalSizeClass ? .sidebar : .tabs
    }
}
