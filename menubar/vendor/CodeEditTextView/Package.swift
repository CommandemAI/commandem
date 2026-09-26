// swift-tools-version: 5.9
import PackageDescription

// Repository-owned compatibility manifest for upstream CodeEditTextView
// 0.12.1 (revision d7ac3f11f22ec2e820187acce8f3a3fb7aa8ddec).
// The runtime source is unmodified; only its dependency-only SwiftLint plugin
// is omitted so building Commandem never executes a transitive linter.
let package = Package(
    name: "CodeEditTextView",
    platforms: [.macOS(.v13)],
    products: [
        .library(name: "CodeEditTextView", targets: ["CodeEditTextView"])
    ],
    dependencies: [
        .package(
            url: "https://github.com/ChimeHQ/TextStory",
            exact: "0.9.2"
        ),
        .package(
            url: "https://github.com/apple/swift-collections.git",
            exact: "1.6.0"
        )
    ],
    targets: [
        .target(
            name: "CodeEditTextView",
            dependencies: [
                "TextStory",
                .product(name: "Collections", package: "swift-collections"),
                "CodeEditTextViewObjC"
            ]
        ),
        .target(
            name: "CodeEditTextViewObjC",
            publicHeadersPath: "include"
        )
    ]
)
