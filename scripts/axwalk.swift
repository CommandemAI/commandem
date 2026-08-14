import AppKit
import ApplicationServices

// axwalk: a minimal ACCESSIBILITY CLIENT, used by `make soak-ax`.
//
// WHY THIS EXISTS (2026-08-14, the reproducer this campaign lacked for five
// weeks). Every fixture priced the freeze class in milliseconds while the
// owner's machine wedged for seconds on identical code. The missing variable
// was the ENVIRONMENT, not the composition: the owner runs VS Code / Claude
// Code, which hold ACCESSIBILITY connections to every app, and an attached
// assistive client makes AppKit/SwiftUI build and refresh accessibility trees
// -- walking the hierarchy and forcing layout/alignment resolution. AX
// attribute reads are serviced ON THE TARGET'S MAIN THREAD, so that traversal
// competes directly with layout.
//
// The harness had no such client, and worse, could not have had one: the
// Makefile soak runs the raw `.build/debug/CommandemMenuBar` executable, which
// the AX subsystem never registers (it exposes exactly ONE element -- the
// bare application, no children). Launching the BUNDLED app through
// LaunchServices (`open --env`) exposes the real tree (~1000 elements), which
// is what `make soak-ax` now does.
//
// This walker simulates the client: it reads the attributes a real assistive
// client pulls (role/title/value/description/help) across the hierarchy on a
// loop, which is what forces the tree to be materialized and kept fresh.
let args = CommandLine.arguments
guard args.count > 1, let pid = Int32(args[1]) else {
    FileHandle.standardError.write(Data("usage: axwalk <pid> [seconds]\n".utf8))
    exit(2)
}
let seconds = args.count > 2 ? Double(args[2]) ?? 120 : 120
// --dump: one traversal that reports the tree's SHAPE (role histogram plus a
// sample of labels per role) so a bound can be aimed at named subtrees
// instead of sprayed. Used by the aiming step; the walker's normal mode is
// the load generator for `make soak-ax`.
let dumpMode = args.contains("--dump")

// The walker needs Accessibility permission; without it every read fails and
// the arm would silently measure NOTHING (a false clean run). Refuse loudly.
if !AXIsProcessTrusted() {
    FileHandle.standardError.write(Data(
        "axwalk: AX-NOT-TRUSTED -- grant Accessibility to the terminal/runner, else the AX arm measures nothing\n".utf8))
    exit(3)
}

let app = AXUIElementCreateApplication(pid)
var visited = 0
// Role histogram: names WHICH subtree dominates the tree an assistive client
// walks, so a bound can target the actual cost instead of being sprayed.
var roleCounts: [String: Int] = [:]
var roleSamples: [String: [String]] = [:]

var lastRole: String?

func walk(_ el: AXUIElement, depth: Int) {
    if depth > 12 { return }
    visited += 1
    for attr in ["AXRole", "AXTitle", "AXValue", "AXDescription", "AXHelp"] as [CFString] {
        var v: CFTypeRef?
        AXUIElementCopyAttributeValue(el, attr, &v)
        if attr == ("AXRole" as CFString), let r = v as? String {
            roleCounts[r, default: 0] += 1
            lastRole = r
        }
        if dumpMode, attr == ("AXValue" as CFString) || attr == ("AXTitle" as CFString),
           let text = v as? String, !text.isEmpty, let r = lastRole {
            if (roleSamples[r]?.count ?? 0) < 4 {
                roleSamples[r, default: []].append(String(text.prefix(60))
                    .replacingOccurrences(of: "\n", with: " "))
            }
        }
    }
    var kids: CFTypeRef?
    if AXUIElementCopyAttributeValue(el, "AXChildren" as CFString, &kids) == .success,
       let arr = kids as? [AXUIElement] {
        for k in arr.prefix(64) { walk(k, depth: depth + 1) }
    }
}

if dumpMode {
    walk(app, depth: 0)
    print("axwalk-dump: total=\(visited)")
    for (r, c) in roleCounts.sorted(by: { $0.value > $1.value }).prefix(12) {
        let ex = (roleSamples[r] ?? []).joined(separator: " | ")
        print("axwalk-dump: \(r)=\(c)\(ex.isEmpty ? "" : "   e.g. " + ex)")
    }
    exit(0)
}

let deadline = Date().addingTimeInterval(seconds)
var passes = 0
var maxElements = 0
while Date() < deadline {
    visited = 0
    walk(app, depth: 0)
    passes += 1
    maxElements = max(maxElements, visited)
    if passes % 5 == 0 {
        print("axwalk: pass \(passes) elements=\(visited)")
        fflush(stdout)
    }
    Thread.sleep(forTimeInterval: 0.5)
}
// A one-element result means the target exposes NO tree (an unbundled or
// unregistered process) -- the arm ran but tested nothing. Say so.
let top = roleCounts.sorted { $0.value == $1.value ? $0.key < $1.key : $0.value > $1.value }
    .prefix(8).map { "\($0.key)=\($0.value)" }.joined(separator: " ")
print("axwalk: roles(last pass, cumulative) \(top)")
print("axwalk: done passes=\(passes) maxElements=\(maxElements)"
      + (maxElements <= 1 ? "  WARNING: target exposed no AX tree; this arm tested nothing" : ""))
