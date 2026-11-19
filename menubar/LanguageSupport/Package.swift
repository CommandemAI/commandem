// swift-tools-version: 5.9
import PackageDescription

// Commandem's editor language layer: the small type surface the vendored
// source editor needs (CodeLanguage, TreeSitterLanguage, TreeSitterModel),
// backed by SwiftTreeSitter and licensed grammar packages. Every dependency is
// pinned to an exact release; licences are recorded in THIRD_PARTY_LICENSES.md.
//
//   SwiftTreeSitter 0.25.0   BSD-3-Clause   (tree-sitter runtime 0.25.10, MIT)
//   tree-sitter-json 0.24.8  MIT
//   tree-sitter-toml 0.7.0   MIT
//   tree-sitter-markdown 0.5.4  MIT
//   tree-sitter-go 0.25.0, tree-sitter-python 0.25.0  MIT
//   tree-sitter-swift 0.7.4-with-generated-files  MIT
let package = Package(
    name: "LanguageSupport",
    platforms: [.macOS(.v13)],
    products: [
        .library(name: "CommandemLanguages", targets: ["CommandemLanguages"])
    ],
    dependencies: [
        .package(url: "https://github.com/ChimeHQ/SwiftTreeSitter.git", exact: "0.25.0"),
        .package(url: "https://github.com/tree-sitter/tree-sitter-json", exact: "0.24.8"),
        .package(url: "https://github.com/tree-sitter-grammars/tree-sitter-toml", exact: "0.7.0"),
        .package(url: "https://github.com/tree-sitter-grammars/tree-sitter-markdown", exact: "0.5.4"),
        .package(url: "https://github.com/tree-sitter/tree-sitter-go", exact: "0.25.0"),
        .package(url: "https://github.com/alex-pinkus/tree-sitter-swift", exact: "0.7.4-with-generated-files"),
        .package(url: "https://github.com/tree-sitter/tree-sitter-python", exact: "0.25.0"),
        .package(url: "https://github.com/tree-sitter/tree-sitter-javascript", exact: "0.25.0"),
        .package(url: "https://github.com/tree-sitter/tree-sitter-typescript", exact: "0.23.2"),
        .package(url: "https://github.com/tree-sitter-grammars/tree-sitter-yaml", exact: "0.7.2"),
        .package(url: "https://github.com/tree-sitter/tree-sitter-html", exact: "0.23.2"),
        .package(url: "https://github.com/tree-sitter/tree-sitter-rust", exact: "0.24.2"),
        .package(url: "https://github.com/tree-sitter/tree-sitter-bash", exact: "0.25.1"),
        .package(url: "https://github.com/tree-sitter/tree-sitter-css", exact: "0.25.0")
    ],
    targets: [
        .target(
            name: "CommandemLanguages",
            dependencies: [
                .product(name: "SwiftTreeSitter", package: "SwiftTreeSitter"),
                .product(name: "TreeSitterJSON", package: "tree-sitter-json"),
                .product(name: "TreeSitterTOML", package: "tree-sitter-toml"),
                .product(name: "TreeSitterMarkdown", package: "tree-sitter-markdown"),
                .product(name: "TreeSitterGo", package: "tree-sitter-go"),
                .product(name: "TreeSitterSwift", package: "tree-sitter-swift"),
                .product(name: "TreeSitterPython", package: "tree-sitter-python"),
                .product(name: "TreeSitterJavaScript", package: "tree-sitter-javascript"),
                .product(name: "TreeSitterTypeScript", package: "tree-sitter-typescript"),
                .product(name: "TreeSitterYAML", package: "tree-sitter-yaml"),
                .product(name: "TreeSitterHTML", package: "tree-sitter-html"),
                .product(name: "TreeSitterRust", package: "tree-sitter-rust"),
                .product(name: "TreeSitterBash", package: "tree-sitter-bash"),
                .product(name: "TreeSitterCSS", package: "tree-sitter-css")
            ]
        ),
        // Release-mode timing tool: `swift run -c release --package-path
        // LanguageSupport commandem-languages-bench`. Not a product; the app
        // never builds it.
        .executableTarget(
            name: "CommandemLanguagesBench",
            dependencies: ["CommandemLanguages"]
        )
    ]
)
