// swift-tools-version: 5.9
import PackageDescription

// Local stub of CodeEditApp/CodeEditSymbols. The upstream package ships custom
// SF Symbols in an asset catalog whose IMPLICIT resource handling does not
// generate `Bundle.module` under Swift 6.3's SwiftPM, so it fails to compile
// (`type 'Bundle' has no member 'module'`). CodeEditSourceEditor depends on it
// only for cosmetic git/language ICONS, which polaris does not use. This stub
// provides the same public API (Image(symbol:) + the NSImage/Image statics) with
// system-symbol fallbacks, and is selected over the broken upstream via a
// `.package(path:)` override in the menubar manifest (same package identity
// "codeeditsymbols" -> the local path wins). No asset catalog, no Bundle.module.
let package = Package(
    name: "CodeEditSymbols",
    platforms: [.macOS(.v12)],
    products: [
        .library(name: "CodeEditSymbols", targets: ["CodeEditSymbols"])
    ],
    targets: [
        .target(name: "CodeEditSymbols")
    ]
)
