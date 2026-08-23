import Foundation

// Pure index math for the composer history ring (Up/Down cycling through prior
// user messages). Kept separate from the SwiftUI view so the cycling contract
// -- enter at newest, clamp at oldest, exit past newest -- is unit-testable
// without a live composer. See phase 166.
enum ComposerHistoryStep: Equatable {
    case none          // no change (empty history, or already at the oldest on Up)
    case show(Int)     // move to this index in the user-message list
    case exitRestore   // leave the ring and restore the stashed draft
}

enum ComposerHistoryRing {
    // Up: enter the ring at the most recent turn (index == nil), or step to an
    // older turn, clamping at the oldest. Empty history is a no-op.
    static func back(index: Int?, count: Int) -> ComposerHistoryStep {
        guard count > 0 else { return .none }
        guard let i = index else { return .show(count - 1) } // enter at newest
        return i > 0 ? .show(i - 1) : .none                  // older; clamp at oldest
    }

    // Down: step to a newer turn, or -- once past the newest -- exit and restore
    // the draft. A no-op when not cycling.
    static func forward(index: Int?, count: Int) -> ComposerHistoryStep {
        guard let i = index else { return .none }            // not cycling
        if count <= 0 { return .exitRestore }
        return i >= count - 1 ? .exitRestore : .show(i + 1)  // newer, or exit past newest
    }
}
