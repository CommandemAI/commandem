// swift-tools-version: 5.9
import PackageDescription

// Repository-owned compatibility manifest for upstream CodeEditSourceEditor
// 0.15.2 (revision 424453d2232c9912933a3b5a1f3d3df669404ed0).
//
// The source is upstream's with three documented deviations (see
// README.commandem.md): the language type comes from ../../LanguageSupport
// (CommandemLanguages) instead of an unlicensed package, an unused icon import
// is removed, and SwiftLint is omitted because linting a third-party
// dependency is not part of building Commandem.
let package = Package(
    name: "CodeEditSourceEditor",
    platforms: [.macOS(.v13)],
    products: [
        .library(name: "CodeEditSourceEditor", targets: ["CodeEditSourceEditor"])
    ],
    dependencies: [
        .package(path: "../CodeEditTextView"),
        .package(path: "../../LanguageSupport"),
        .package(
            url: "https://github.com/ChimeHQ/TextFormation",
            exact: "0.9.0"
        )
    ],
    targets: [
        .target(
            name: "CodeEditSourceEditor",
            dependencies: [
                "CodeEditTextView",
                .product(name: "CommandemLanguages", package: "LanguageSupport"),
                "TextFormation"
            ]
        )
    ]
)
