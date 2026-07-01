import AppKit
import SwiftUI

// Stub of CodeEditSymbols (see this package's Package.swift for why). The upstream
// looks these names up in an asset catalog via Bundle.module; we resolve each to a
// plausible system SF Symbol (or a 1pt blank when there's no match), which is all
// polaris needs since it never surfaces CodeEdit's git/language icons.

// Maps an upstream custom-symbol name to a real SF Symbol; nil -> blank fallback.
private func sfEquivalent(_ name: String) -> String? {
    switch name {
    case "vault", "vault.fill": return "lock.fill"
    case "commit", "branch", "checkout": return "arrow.triangle.branch"
    case "breakpoint": return "diamond"
    case "breakpoint.fill": return "diamond.fill"
    case "chevron.up.chevron.down": return "chevron.up.chevron.down"
    case "github": return "chevron.left.forwardslash.chevron.right"
    case "doc.java", "doc.javascript", "doc.json", "doc.python", "doc.ruby": return "doc.text"
    case "square.split.horizontal.plus": return "square.split.2x1"
    case "square.split.vertical.plus": return "square.split.1x2"
    default: return nil
    }
}

private func stubNSImage(_ name: String) -> NSImage {
    if let sf = sfEquivalent(name),
       let img = NSImage(systemSymbolName: sf, accessibilityDescription: nil) {
        return img
    }
    return NSImage(size: NSSize(width: 1, height: 1))
}

public extension Image {
    /// Creates an Image for an upstream custom symbol name, via a system fallback.
    init(symbol: String) {
        self.init(nsImage: stubNSImage(symbol))
    }

    static let vault: Image = .init(symbol: "vault")
    static let vaultFill: Image = .init(symbol: "vault.fill")
    static let commit: Image = .init(symbol: "commit")
    static let checkout: Image = .init(symbol: "checkout")
    static let branch: Image = .init(symbol: "branch")
    static let breakpoint: Image = .init(symbol: "breakpoint")
    static let breakpointFill: Image = .init(symbol: "breakpoint.fill")
    static let chevronUpChevronDown: Image = .init(symbol: "chevron.up.chevron.down")
    static let github: Image = .init(symbol: "github")
    static let docJava: Image = .init(symbol: "doc.java")
    static let docJavascript: Image = .init(symbol: "doc.javascript")
    static let docJson: Image = .init(symbol: "doc.json")
    static let docPython: Image = .init(symbol: "doc.python")
    static let docRuby: Image = .init(symbol: "doc.ruby")
    static let squareSplitHorizontalPlus: Image = .init(symbol: "square.split.horizontal.plus")
    static let squareSplitVerticalPlus: Image = .init(symbol: "square.split.vertical.plus")
}

public extension NSImage {
    /// Returns an NSImage for an upstream custom symbol name, via a system fallback.
    static func symbol(named: String) -> NSImage? {
        stubNSImage(named)
    }

    static let vault: NSImage? = .symbol(named: "vault")
    static let vaultFill: NSImage? = .symbol(named: "vault.fill")
    static let commit: NSImage? = .symbol(named: "commit")
    static let checkout: NSImage? = .symbol(named: "checkout")
    static let branch: NSImage? = .symbol(named: "branch")
    static let breakpoint: NSImage? = .symbol(named: "breakpoint")
    static let breakpointFill: NSImage? = .symbol(named: "breakpoint.fill")
    static let chevronUpChevronDown: NSImage? = .symbol(named: "chevron.up.chevron.down")
    static let github: NSImage? = .symbol(named: "github")
    static let docJava: NSImage? = .symbol(named: "doc.java")
    static let docJavascript: NSImage? = .symbol(named: "doc.javascript")
    static let docJson: NSImage? = .symbol(named: "doc.json")
    static let docPython: NSImage? = .symbol(named: "doc.python")
    static let docRuby: NSImage? = .symbol(named: "doc.ruby")
    static let squareSplitHorizontalPlus: NSImage? = .symbol(named: "square.split.horizontal.plus")
    static let squareSplitVerticalPlus: NSImage? = .symbol(named: "square.split.vertical.plus")
}
