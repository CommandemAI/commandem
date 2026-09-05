// swift-tools-version: 5.9
import PackageDescription

// Local no-op stub of lukepistrol/SwiftLintPlugin (pulled transitively by the
// CodeEdit editor deps, which lint THEIR OWN sources with it -- pure noise for
// this repo). Under Swift 6.3's SwiftPM a prebuild command runs with an EMPTY
// environment, and the prebuilt swiftlint binary's SourceKitten cannot locate
// sourcekitdInProc without one -- so every cold build died in a dependency's
// lint pass ("Loading sourcekitdInProc.framework ... failed", 2026-09-05).
// Same override mechanism as vendor/CodeEditSymbols: identical package
// identity ("swiftlintplugin"), so the .package(path:) in the menubar
// manifest wins over the URL dep. If upstream SwiftPM restores a plugin
// environment (or the plugin moves to a postbuild), delete this vendor dir
// and the override.
let package = Package(
    name: "SwiftLintPlugin",
    products: [
        .plugin(name: "SwiftLint", targets: ["SwiftLint"]),
        .plugin(name: "SwiftLintFix", targets: ["SwiftLintFix"]),
    ],
    targets: [
        .plugin(name: "SwiftLint", capability: .buildTool()),
        .plugin(name: "SwiftLintFix",
                capability: .command(intent: .sourceCodeFormatting(),
                                     permissions: [])),
    ]
)
