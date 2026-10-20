// swift-tools-version: 5.9
import PackageDescription

// Generated wire types only. Generation remains an explicit Go/Make action;
// importing this product neither regenerates files nor invokes Commandem.
let package = Package(
    name: "ProjectNewsContract",
    platforms: [.macOS(.v14), .iOS(.v17)],
    products: [.library(name: "ProjectNewsContract", targets: ["ProjectNewsContract"])],
    targets: [
        .target(name: "ProjectNewsContract", path: "gen/swift",
                sources: ["ProjectNews.g.swift", "ProjectNewsUnavailable.g.swift"]),
    ]
)
