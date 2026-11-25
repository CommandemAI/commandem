import Darwin
import Foundation

/// macOS sample has used both a dispatch queue label and an explicit main
/// thread label. Match either only on a real call-graph thread header.
enum SampleThreadHeader {
    private static let prefix = #"^[ \t]*(?:[0-9]+[ \t]+)?Thread[_ ][0-9]+(?=[: \t]|$)"#

    static func label(in line: String) -> String? {
        guard line.contains("Thread_") || line.contains("Thread "),
              let start = line.range(of: prefix, options: .regularExpression) else { return nil }
        return line[start.upperBound...].trimmingCharacters(in: CharacterSet(charactersIn: ": \t"))
    }

    static func isMain(_ line: String) -> Bool {
        guard let label = label(in: line) else { return false }
        return label.contains("com.apple.main-thread")
            || label == "Main Thread" || label.hasPrefix("Main Thread ")
    }
}

/// Bounded PID/executable-name/CPU pressure metadata. Raw top output is never persisted.
enum HangPressureSnapshot {
    struct Row: Equatable { let pid: Int32; let executable: String; let cpu: Double }
    enum Outcome: Equatable {
        case disabled, unavailable, launchFailed, failed(Int32), timedOut, unrecognized
        case rows([Row])
        var note: String {
            switch self {
            case .disabled: return "top=disabled"
            case .unavailable: return "top=unavailable"
            case .launchFailed: return "top=launch-failed"
            case .failed(let status): return "top=failed exit=\(status)"
            case .timedOut: return "top=timed-out"
            case .unrecognized: return "top=unrecognized"
            case .rows(let rows):
                return "top=observed " + rows.map { "pid=\($0.pid) exe=\($0.executable) cpu=\($0.cpu)" }.joined(separator: "; ")
            }
        }
    }
    static let arguments = ["-l", "2", "-s", "1", "-n", "12", "-F", "-R", "-o", "cpu", "-stats", "pid,command,cpu"]
    static let byteLimit = 65_536

    static func parse(_ data: Data) -> Outcome {
        guard data.count < byteLimit, let text = String(data: data, encoding: .utf8) else { return .unrecognized }
        var samples = 0, rows: [Row] = []
        let allowed = Set("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._+-")
        for line in text.split(separator: "\n") {
            let fields = line.split(whereSeparator: \.isWhitespace)
            if fields == ["PID", "COMMAND", "%CPU"] { samples += 1; rows = []; continue }
            // top(1) documents the first CPU sample as invalid. Retain only
            // character-filtered executable-name rows from the last, subsequent observation.
            guard samples >= 2, fields.count == 3, let pid = Int32(fields[0]), pid > 0,
                  let cpu = Double(fields[2]), cpu.isFinite, cpu >= 0, cpu <= 100_000,
                  !fields[1].isEmpty, fields[1].count <= 64,
                  fields[1].allSatisfy({ allowed.contains($0) }) else { continue }
            if rows.count < 12 { rows.append(.init(pid: pid, executable: String(fields[1]), cpu: cpu)) }
        }
        return samples >= 2 && !rows.isEmpty ? .rows(rows) : .unrecognized
    }

    static func request(disabled: Bool, executable: URL = URL(fileURLWithPath: "/usr/bin/top"),
                        isExecutable: (URL) -> Bool = { FileManager.default.isExecutableFile(atPath: $0.path) },
                        deadlineObserved: @escaping (HangDiagnosticProcess.DeadlineEvent) -> Void = { _ in },
                        report: @escaping (Outcome) -> Void) {
        guard !disabled else { report(.disabled); return }
        guard isExecutable(executable) else { report(.unavailable); return }
        do {
            try HangDiagnosticProcess.launch(executable: executable, arguments: arguments,
                timeout: 3, outputLimit: byteLimit, deadlineObserved: deadlineObserved) { exit, data in
                    if exit.timedOut { report(.timedOut) }
                    else if exit.wasSignaled || exit.status != 0 { report(.failed(exit.status)) }
                    else { report(parse(data)) }
                }
        } catch { report(.launchFailed) }
    }

    enum MainWait: String { case icuWait = "icu-wait", machMessageWait = "mach-message-wait", renderGraph = "render-graph", mixed, unknown }
    static func mainWait(_ text: String, truncated: Bool = false) -> MainWait {
        let lines = text.components(separatedBy: "\n")
        guard let start = lines.firstIndex(where: { SampleThreadHeader.isMain($0) }) else { return .unknown }
        var main: [String] = [], ended = false
        for line in lines.dropFirst(start + 1) {
            if line.trimmingCharacters(in: .whitespaces).hasPrefix("Binary Images:")
                || SampleThreadHeader.label(in: line) != nil { ended = true; break }
            main.append(line)
        }
        if truncated && !ended { return .unknown }
        let stack = main.joined(separator: "\n")
        let waiting = ["__ulock_wait", "__psynch_mutexwait", "pthread_mutex"].contains { stack.contains($0) }
        let icu = waiting && ["icu_", "ICU", "DateFormatter", "CFDateFormatter"].contains { stack.contains($0) }
        let mach = stack.contains("mach_msg")
        let render = ["AG::Graph", "AttributeGraph", "StackLayout"].contains { stack.contains($0) }
        if [icu, mach, render].filter({ $0 }).count > 1 { return .mixed }
        if icu { return .icuWait }; if mach { return .machMessageWait }; if render { return .renderGraph }
        return .unknown
    }

    static func mainVerdict(in artifact: HangSampleCapture.Artifact) -> MainThreadVerdict {
        guard let text = readArtifactText(artifact) else { return .unknown }
        return MainThreadVerdict.fromSample(text.text)
    }

    static func mainWait(in artifact: HangSampleCapture.Artifact) -> MainWait {
        guard let read = readArtifactText(artifact) else { return .unknown }
        return mainWait(read.text, truncated: read.truncated)
    }

    private static func readArtifactText(_ artifact: HangSampleCapture.Artifact) -> (text: String, truncated: Bool)? {
        let fd = Darwin.open(artifact.url.path, O_RDONLY | O_NOFOLLOW | O_CLOEXEC | O_NONBLOCK)
        guard fd >= 0 else { return nil }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        defer { try? handle.close() }
        var info = stat()
        guard artifact.bytes > 0, fstat(fd, &info) == 0, info.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG),
              info.st_uid == geteuid(), info.st_nlink == 1, info.st_size >= artifact.bytes,
              artifact.device == UInt64(info.st_dev), artifact.inode == UInt64(info.st_ino) else { return nil }
        let cap = 262_144
        guard let data = try? handle.read(upToCount: min(cap, Int(clamping: artifact.bytes))),
              let text = String(data: data, encoding: .utf8) else { return nil }
        return (text, artifact.bytes > cap)
    }

    /// Share one active diagnostic slot across stack and pressure outcomes.
    final class Completion: @unchecked Sendable {
        private let lock = NSLock()
        private var seen: Set<String> = []
        private var completed = false
        private let done: () -> Void
        init(done: @escaping () -> Void) { self.done = done }
        func finish(_ component: String) {
            guard component == "sample" || component == "top" else { return }
            lock.lock()
            let first = seen.insert(component).inserted
            let complete = !completed && first && seen.contains("sample") && seen.contains("top")
            if complete { completed = true }
            lock.unlock()
            if complete { done() }
        }
    }
}
