import Foundation
import XCTest

// XCTest instantiates the test bundle's NSPrincipalClass before running tests.
@objc(CommandemXCTestHangWatchdog)
final class XCTestHangWatchdog: NSObject, XCTestObservation {
    private let condition = NSCondition()
    private let directory: URL?
    private let threshold: TimeInterval
    private var activeName: String?
    private var activeReport: URL?
    private var activeStarted: DispatchTime?
    private var deadline: Date?

    override init() {
        let environment = ProcessInfo.processInfo.environment
        directory = environment["COMMANDEM_XCTEST_WATCHDOG_DIR"].map {
            URL(fileURLWithPath: $0, isDirectory: true)
        }
        let override = environment["COMMANDEM_XCTEST_WATCHDOG_SECONDS"].flatMap(Double.init)
        threshold = override.flatMap { $0.isFinite && $0 > 0 && $0 < Double(Int.max) / 1e9 ? $0 : nil } ?? 300
        super.init()
        guard directory != nil, environment["COMMANDEM_XCTEST_WATCHDOG_DISABLE"] != "1" else { return }
        XCTestObservationCenter.shared.addTestObserver(self)
        // The ordinary-cohort hang parks the main thread in XCTWaiter after
        // the GCD worker pool is exhausted, so a DispatchSource timer never
        // runs and the test stays unnamed. This wait is a pthread.
        Thread.detachNewThread { self.watch() }
    }

    func testCaseWillStart(_ testCase: XCTestCase) {
        guard let directory else { return }
        let started = DispatchTime.now()
        let name = testCase.name
        // Written before the test body. A cohort kill can read it while the
        // test is still inside XCTWaiter, without waiting out the threshold
        // and without depending on XCTest flushing "started." to a pipe.
        try? "\(name)\n".write(to: directory.appendingPathComponent("current.txt"),
                                atomically: true, encoding: .utf8)
        condition.lock()
        activeName = name
        activeStarted = started
        activeReport = directory.appendingPathComponent("hang-\(getpid())-\(started.uptimeNanoseconds).log")
        deadline = Date().addingTimeInterval(threshold)
        condition.signal()
        condition.unlock()
    }

    func testCaseDidFinish(_ testCase: XCTestCase) {
        if let directory {
            try? FileManager.default.removeItem(at: directory.appendingPathComponent("current.txt"))
        }
        condition.lock()
        activeName = nil
        activeStarted = nil
        activeReport = nil
        deadline = nil
        condition.signal()
        condition.unlock()
    }

    private func watch() {
        condition.lock()
        while true {
            guard let name = activeName, let deadline else {
                condition.wait()
                continue
            }
            if condition.wait(until: deadline) { continue }
            guard activeName == name, let started = activeStarted, let report = activeReport else { continue }
            condition.unlock()
            Self.capture(name: name, started: started, report: report)
            condition.lock()
            if activeName == name {
                activeName = nil
                self.deadline = nil
            }
        }
    }

    private static func capture(name: String, started: DispatchTime, report: URL) {
        let elapsed = Double(DispatchTime.now().uptimeNanoseconds - started.uptimeNanoseconds) / 1e9
        let header = "XCTest watchdog: \(name) exceeded its threshold after \(String(format: "%.3f", elapsed)) s\n"
        // Record the test immediately, even if the OS denies stack sampling.
        emit(header, to: report)
        let sample = report.appendingPathExtension("sample")
        defer { try? FileManager.default.removeItem(at: sample) }

        // Sampling from a separate process works while the main thread is
        // blocked in XCTWaiter. Dispatching a backtrace to main would also wait.
        let sampler = Process()
        sampler.executableURL = URL(fileURLWithPath: "/usr/bin/sample")
        sampler.arguments = [String(getpid()), "1", "10", "-file", sample.path]
        sampler.standardOutput = FileHandle.nullDevice
        do {
            try sampler.run()
            sampler.waitUntilExit()
            guard sampler.terminationStatus == 0 else {
                emit("Main-thread stack unavailable (sample exit \(sampler.terminationStatus)).\n",
                     to: report, prefix: header)
                return
            }

            let lines = try String(contentsOf: sample, encoding: .utf8).components(separatedBy: "\n")
            guard let main = lines.firstIndex(where: { $0.contains(": com.apple.main-thread") }) else {
                emit("Main-thread stack unavailable (sample did not identify the main thread).\n",
                     to: report, prefix: header)
                return
            }
            let frames = lines.dropFirst(main + 1).prefix {
                !$0.isEmpty && !$0.contains("Thread_") && !$0.contains("DispatchQueue_")
            }
            let stack = [lines[main]] + Array(frames)
            let body = "Main-thread stack (sample):\n" + stack.joined(separator: "\n") + "\n"
            emit(body, to: report, prefix: header)
        } catch {
            emit("Main-thread stack unavailable (\(error.localizedDescription)).\n", to: report, prefix: header)
        }
    }

    private static func emit(_ message: String, to report: URL, prefix: String = "") {
        do {
            try (prefix + message).write(to: report, atomically: true, encoding: .utf8)
        } catch {
            FileHandle.standardError.write(Data("XCTest watchdog could not write \(report.path): \(error)\n".utf8))
        }
        FileHandle.standardError.write(Data("\(message)XCTest watchdog report: \(report.path)\n".utf8))
    }
}
