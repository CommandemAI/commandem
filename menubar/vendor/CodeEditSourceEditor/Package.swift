// swift-tools-version: 5.9
import PackageDescription

// Repository-owned compatibility manifest for upstream CodeEditSourceEditor
// 0.15.2 (revision 424453d2232c9912933a3b5a1f3d3df669404ed0).
//
// The source is unmodified. Only dependency plumbing differs: the symbols
// product is the adjacent resource-free compatibility package, and SwiftLint
// is omitted because linting a third-party dependency is not part of building
// Commandem. Expressing those choices here gives SwiftPM one source per package
// identity instead of relying on ambiguous root-package overrides.
let package = Package(
    name: "CodeEditSourceEditor",
    platforms: [.macOS(.v13)],
    products: [
        .library(name: "CodeEditSourceEditor", targets: ["CodeEditSourceEditor"])
    ],
    dependencies: [
        .package(path: "../CodeEditTextView"),
        .package(
            url: "https://github.com/CodeEditApp/CodeEditLanguages.git",
            exact: "0.1.20"
        ),
        .package(path: "../CodeEditSymbols"),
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
                "CodeEditLanguages",
                "TextFormation",
                "CodeEditSymbols"
            ]
        )
    ]
)
