import Foundation

/// The relauncher a freeze-recovery restart hands off to.
///
/// 2026-11-25: the old helper was `sh -c "sleep 1; open <bundle>"`. A starved
/// process took 8.3 s to die, so `open` ran while the old pid was alive;
/// LaunchServices treated it as "bring the running instance forward", refused,
/// and nothing started for 3.7 hours. This helper waits for the parent pid to
/// exit (bounded), opens the bundle, verifies a NEW instance appeared (bounded),
/// retries once with `open -n`, and writes a receipt so a failed relaunch
/// explains itself. The bundle path and every other value are argv elements,
/// never script text, so a path with shell metacharacters cannot execute.
enum RecoveryRelaunch {
    static var receiptURL: URL { ThemeStore.supportDir.appendingPathComponent("relaunch_receipt.json") }

    /// Seconds to wait for the parent to exit before killing it, and for a new
    /// instance to show up after each `open`.
    static let defaultParentWait = 60
    static let defaultVerifyWait = 10

    /// POSIX sh. Arguments: bundle parent receipt opener probe maxParentWait verifyWait.
    /// `probe` (optional) is run as `probe <bundle>` and prints candidate pids;
    /// empty means `pgrep -f <bundle>/Contents/MacOS/`.
    static let script = #"""
    bundle=$1; parent=$2; receipt=$3; opener=$4; probe=$5; maxwait=$6; verify=$7
    trap '' HUP
    started=$(date +%s)
    i=0; limit=$((maxwait * 5))
    while kill -0 "$parent" 2>/dev/null && [ "$i" -lt "$limit" ]; do sleep 0.2; i=$((i + 1)); done
    exhausted=false; killed=false
    if kill -0 "$parent" 2>/dev/null; then
      exhausted=true; kill -9 "$parent" 2>/dev/null; killed=true; sleep 1
    fi
    gone=$(date +%s)
    find_new() {
      { if [ -n "$probe" ]; then "$probe" "$bundle"; else pgrep -f "$bundle/Contents/MacOS/"; fi; } 2>/dev/null \
        | grep -v "^${parent}\$" | head -1
    }
    wait_new() {
      j=0; vl=$((verify * 5)); newpid=""
      while [ "$j" -lt "$vl" ]; do
        newpid=$(find_new)
        [ -n "$newpid" ] && return 0
        sleep 0.2; j=$((j + 1))
      done
      return 1
    }
    "$opener" "$bundle" >/dev/null 2>&1; s1=$?
    attempts=1; s2=-1
    if ! wait_new; then
      "$opener" -n "$bundle" >/dev/null 2>&1; s2=$?
      attempts=2
      wait_new
    fi
    ok=false; [ -n "$newpid" ] && ok=true
    tmp="$receipt.tmp.$$"
    printf '{"started_unix":%s,"parent_gone_unix":%s,"parent_wait_exhausted":%s,"parent_killed":%s,"attempts":%s,"open_status":%s,"retry_open_status":%s,"new_pid":"%s","ok":%s,"finished_unix":%s}\n' \
      "$started" "$gone" "$exhausted" "$killed" "$attempts" "$s1" "$s2" "$newpid" "$ok" "$(date +%s)" > "$tmp" \
      && mv "$tmp" "$receipt"
    """#

    static func arguments(bundle: String, parentPid: Int32, receipt: URL,
                          opener: String = "/usr/bin/open", probe: String = "",
                          maxParentWait: Int = defaultParentWait,
                          verifyWait: Int = defaultVerifyWait) -> [String] {
        ["-c", script, "sh", bundle, String(parentPid), receipt.path, opener, probe,
         String(maxParentWait), String(verifyWait)]
    }

    /// Spawns the helper detached from the caller's lifetime and returns a short
    /// description for the log. The caller exits right after.
    static func launch(bundle: String, parentPid: Int32, receipt: URL) -> String {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sh")
        p.arguments = arguments(bundle: bundle, parentPid: parentPid, receipt: receipt)
        p.standardInput = FileHandle.nullDevice
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        do { try p.run(); return "pid=\(p.processIdentifier)" } catch { return "spawn-failed(\(error.localizedDescription))" }
    }

    /// One log line from a receipt file's JSON, nil when absent or unreadable.
    static func summary(of data: Data) -> String? {
        guard let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return nil }
        return object.keys.sorted().map { "\($0)=\(object[$0] ?? "")" }.joined(separator: " ")
    }

    /// Reads the previous relaunch's receipt once and removes it.
    static func consumeReceipt(at url: URL = receiptURL) -> String? {
        guard let data = try? Data(contentsOf: url) else { return nil }
        try? FileManager.default.removeItem(at: url)
        return summary(of: data)
    }
}
