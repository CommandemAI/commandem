import Foundation

// Manifest-name resolution, matching the Go core's registry.ManifestName /
// LegacyManifestName / ManifestPath. The project manifest is `commandem.toml`
// (canonical) with `polaris.toml` kept as a read/edit fallback for projects
// committed before the rename. Detection + edit paths must use these helpers,
// never a hardcoded name, so a project on EITHER name is recognized.

let commandemManifestName = "commandem.toml"
let commandemLegacyManifestName = "polaris.toml"

/// True when `dir` has a manifest under either the canonical or legacy name.
func commandemManifestExists(inDir dir: String) -> Bool {
    if dir.isEmpty { return false }
    for name in [commandemManifestName, commandemLegacyManifestName] {
        if FileManager.default.fileExists(atPath: "\(dir)/\(name)") { return true }
    }
    return false
}

/// The manifest path to read/edit: the existing file (canonical preferred, then
/// legacy), or the canonical `commandem.toml` when neither exists (what a new
/// scaffold writes). Mirrors Go's registry.ManifestPath.
func commandemManifestPath(inDir dir: String) -> String {
    for name in [commandemManifestName, commandemLegacyManifestName] {
        let p = "\(dir)/\(name)"
        if FileManager.default.fileExists(atPath: p) { return p }
    }
    return "\(dir)/\(commandemManifestName)"
}
