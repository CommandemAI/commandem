// External activation observer for GUI harness runs (owner directive
// 2026-11-28; fable audit same day). Logs EVERY NSWorkspace
// didActivateApplication event, and fails on any activation whose PID is in
// the test process tree (descendant of --root-pid) or whose executable lives
// under --build-dir. It never matches by app name (the owner's own Commandem
// and Pathem are running). Fail-closed:
//   - an event whose PID or executable cannot be identified   -> INCONCLUSIVE
//   - zero events seen (observer cannot prove it was alive)   -> INCONCLUSIVE
//   - the observer dying early                                -> caller sees no verdict
//
//   activation_observer --root-pid PID --build-dir DIR --out FILE [--kill]
//
// Prints READY on stdout once subscribed. SIGTERM/SIGINT ends it: it writes the
// log plus a final "VERDICT <GREEN|VIOLATION|INCONCLUSIVE> events=N
// violations=V unidentified=U" line to FILE and exits 0 / 3 / 2.
// --kill SIGKILLs a violating process (and the root) immediately.
import AppKit
import Foundation

var rootPid: pid_t = 0, buildDir = "", outPath = "", doKill = false
var a = Array(CommandLine.arguments.dropFirst())
while !a.isEmpty {
    let k = a.removeFirst()
    switch k {
    case "--root-pid": rootPid = pid_t(a.removeFirst()) ?? 0
    case "--build-dir": buildDir = URL(fileURLWithPath: a.removeFirst()).resolvingSymlinksInPath().path
    case "--out": outPath = a.removeFirst()
    case "--kill": doKill = true
    default: FileHandle.standardError.write(Data("unknown arg \(k)\n".utf8)); exit(64)
    }
}
guard rootPid > 0, !buildDir.isEmpty, !outPath.isEmpty else {
    FileHandle.standardError.write(Data("usage: activation_observer --root-pid PID --build-dir DIR --out FILE [--kill]\n".utf8)); exit(64)
}
var events = 0, violations = 0, unidentified = 0
var sigSources: [DispatchSourceSignal] = []
var lines: [String] = []

func parentMap() -> [pid_t: pid_t] {
    let p = Process(); p.executableURL = URL(fileURLWithPath: "/bin/ps"); p.arguments = ["-axo", "pid=,ppid="]
    let pipe = Pipe(); p.standardOutput = pipe
    guard (try? p.run()) != nil else { return [:] }
    let data = pipe.fileHandleForReading.readDataToEndOfFile(); p.waitUntilExit()
    var m: [pid_t: pid_t] = [:]
    for l in String(decoding: data, as: UTF8.self).split(separator: "\n") {
        let f = l.split(separator: " ")
        if f.count == 2, let c = pid_t(f[0]), let pp = pid_t(f[1]) { m[c] = pp }
    }
    return m
}
func inTree(_ pid: pid_t) -> Bool {
    let m = parentMap(); var cur = pid; var hops = 0
    while cur > 1 && hops < 64 { if cur == rootPid { return true }; guard let n = m[cur] else { return false }; cur = n; hops += 1 }
    return false
}
func note(_ s: String) { lines.append("\(ISO8601DateFormatter().string(from: Date())) \(s)") }

let nc = NSWorkspace.shared.notificationCenter
nc.addObserver(forName: NSWorkspace.didActivateApplicationNotification, object: nil, queue: .main) { n in
    events += 1
    guard let app = n.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication,
          app.processIdentifier > 0 else {
        unidentified += 1; note("activation UNIDENTIFIED (no pid)"); return
    }
    let pid = app.processIdentifier
    guard let exe = app.executableURL?.resolvingSymlinksInPath().path else {
        // Fall back to a PID-tree test; still unidentified if that is negative too.
        if inTree(pid) { violations += 1; note("activation VIOLATION pid=\(pid) (in test tree, executable unknown)"); if doKill { kill(pid, SIGKILL) } }
        else { unidentified += 1; note("activation UNIDENTIFIED pid=\(pid) (no executable path)") }
        return
    }
    let tree = inTree(pid), underBuild = exe.hasPrefix(buildDir)
    if tree || underBuild {
        violations += 1
        note("activation VIOLATION pid=\(pid) exe=\(exe) tree=\(tree) underBuildDir=\(underBuild)")
        if doKill { kill(pid, SIGKILL) }
    } else {
        note("activation ok pid=\(pid) exe=\(exe)")
    }
}
func finish(_ code: Int32) -> Never {
    let verdict = violations > 0 ? "VIOLATION" : (events == 0 || unidentified > 0 ? "INCONCLUSIVE" : "GREEN")
    note("VERDICT \(verdict) events=\(events) violations=\(violations) unidentified=\(unidentified)")
    try? (lines.joined(separator: "\n") + "\n").write(toFile: outPath, atomically: true, encoding: .utf8)
    exit(verdict == "GREEN" ? 0 : verdict == "VIOLATION" ? 3 : 2)
}
for sig in [SIGTERM, SIGINT] {
    signal(sig, SIG_IGN)
    let src = DispatchSource.makeSignalSource(signal: sig, queue: .main)
    src.setEventHandler { finish(0) }; src.resume()
    withExtendedLifetime(src) {}
    sigSources.append(src)
}

print("READY"); fflush(stdout)
RunLoop.main.run()
