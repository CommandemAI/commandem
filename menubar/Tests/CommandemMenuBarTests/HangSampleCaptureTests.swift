import Foundation
import Darwin
import XCTest
@testable import CommandemMenuBar

/// Drive the production capture lifecycle through an injected launcher and
/// real private files. Default-runner controls launch only their private
/// executable fixture; no control runs /usr/bin/sample or a provider.
final class HangSampleCaptureTests: XCTestCase {
    private let fileManager = FileManager.default

    private func directory() throws -> URL {
        let url = fileManager.temporaryDirectory
            .appendingPathComponent("hang-capture-control-\(UUID().uuidString)", isDirectory: true)
        try fileManager.createDirectory(at: url, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        return url
    }

    private final class Invocation {
        enum LaunchError: Error { case fixtureFailure }
        var commands: [HangSampleCapture.Command] = []
        var completions: [(HangSampleCapture.Exit) -> Void] = []
        var outcomes: [HangSampleCapture.Outcome] = []
        var launchAttempts = 0
        var pruneCalls = 0
        var trailerCalls = 0
        let trailer = "\n--- fixture symbolication trailer ---\n"

        func request(in directory: URL, context: String = "stall-chat",
                     disabled: Bool = false, executable: Bool = true,
                     launchThrows: Bool = false,
                     now: Date = Date(timeIntervalSince1970: 1000),
                     requestID: UUID = UUID()) {
            HangSampleCapture.request(
                context: context, targetPID: 4242, outputDirectory: directory,
                disabled: disabled,
                executableURL: directory.appendingPathComponent("uncreated-fixture-sample"),
                now: now, requestID: requestID, isExecutable: { _ in executable },
                launch: { command, completion in
                    self.launchAttempts += 1
                    if launchThrows { throw LaunchError.fixtureFailure }
                    self.commands.append(command)
                    self.completions.append(completion)
                },
                prune: { self.pruneCalls += 1 },
                trailer: { self.trailerCalls += 1; return self.trailer },
                report: { self.outcomes.append($0) })
        }

        func finish(_ exit: HangSampleCapture.Exit,
                    file: StaticString = #filePath, line: UInt = #line) throws {
            let completion = try XCTUnwrap(completions.first, file: file, line: line)
            completions.removeFirst()
            completion(exit)
        }
    }

    private func assertNoSuccessClaim(_ outcomes: [HangSampleCapture.Outcome],
                                       file: StaticString = #filePath, line: UInt = #line) {
        for outcome in outcomes {
            XCTAssertFalse(outcome.logLine.hasPrefix("hang sample output verified:"), file: file, line: line)
            XCTAssertFalse(outcome.logLine.hasPrefix("captured freeze stack"), file: file, line: line)
        }
    }

    func testDisabledRequestNeitherPreparesOutputNorLaunches() throws {
        let outputDirectory = try directory().appendingPathComponent("disabled-output")
        let invocation = Invocation()
        invocation.request(in: outputDirectory, disabled: true)
        XCTAssertEqual(invocation.outcomes, [.disabled])
        assertNoSuccessClaim(invocation.outcomes)
        XCTAssertEqual(invocation.launchAttempts, 0)
        XCTAssertEqual(invocation.pruneCalls, 0)
        XCTAssertEqual(invocation.trailerCalls, 0)
        XCTAssertFalse(fileManager.fileExists(atPath: outputDirectory.path))
    }

    func testMissingBinaryNeitherPreparesOutputNorLaunches() throws {
        let outputDirectory = try directory().appendingPathComponent("unavailable-output")
        let invocation = Invocation()
        invocation.request(in: outputDirectory, executable: false)
        XCTAssertEqual(invocation.outcomes, [.unavailable])
        assertNoSuccessClaim(invocation.outcomes)
        XCTAssertEqual(invocation.launchAttempts, 0)
        XCTAssertEqual(invocation.pruneCalls, 0)
        XCTAssertEqual(invocation.trailerCalls, 0)
        XCTAssertFalse(fileManager.fileExists(atPath: outputDirectory.path))
    }

    func testRealDirectorySetupFailureIsReportedWithoutLaunching() throws {
        let blockedDirectory = try directory().appendingPathComponent("output-is-a-file")
        let original = Data("directory collision".utf8)
        try original.write(to: blockedDirectory)
        let invocation = Invocation()
        invocation.request(in: blockedDirectory)
        guard case .setupFailed(let reason) = try XCTUnwrap(invocation.outcomes.first) else {
            return XCTFail("a real file/directory collision must report setup failure")
        }
        XCTAssertFalse(reason.isEmpty)
        assertNoSuccessClaim(invocation.outcomes)
        XCTAssertEqual(invocation.outcomes.count, 1)
        XCTAssertEqual(invocation.launchAttempts, 0)
        XCTAssertEqual(invocation.trailerCalls, 0)
        XCTAssertEqual(try Data(contentsOf: blockedDirectory), original)
    }

    func testSpawnThrowIsReportedWithoutInventingOutputOrTrailer() throws {
        let outputDirectory = try directory()
        let invocation = Invocation()
        invocation.request(in: outputDirectory, launchThrows: true)
        guard case .launchFailed(let reason) = try XCTUnwrap(invocation.outcomes.first) else {
            return XCTFail("a thrown launcher must report launch failure")
        }
        XCTAssertFalse(reason.isEmpty)
        assertNoSuccessClaim(invocation.outcomes)
        XCTAssertEqual(invocation.launchAttempts, 1)
        XCTAssertEqual(invocation.outcomes.count, 1)
        XCTAssertTrue(invocation.completions.isEmpty)
        XCTAssertEqual(invocation.trailerCalls, 0)
        XCTAssertTrue(try fileManager.contentsOfDirectory(atPath: outputDirectory.path).isEmpty)
    }

    func testNonzeroAndSignaledExitKeepPartialOutputWithoutSuccessOrTrailer() throws {
        let exits = [HangSampleCapture.Exit(status: 1, wasSignaled: false),
                     HangSampleCapture.Exit(status: 9, wasSignaled: true),
                     HangSampleCapture.Exit(status: 0, wasSignaled: true),
                     HangSampleCapture.Exit(status: 0, wasSignaled: false, timedOut: true)]
        for exit in exits {
            let invocation = Invocation()
            invocation.request(in: try directory())
            let command = try XCTUnwrap(invocation.commands.first)
            let partial = Data("incomplete stack bytes".utf8)
            try partial.write(to: command.outputURL)
            XCTAssertTrue(invocation.outcomes.isEmpty, "launching or writing alone proves no completion")
            try invocation.finish(exit)
            XCTAssertEqual(invocation.outcomes,
                           [.failedExit(exit, partialOutput:
                            .init(url: command.outputURL, bytes: Int64(partial.count)))])
            assertNoSuccessClaim(invocation.outcomes)
            XCTAssertEqual(invocation.trailerCalls, 0, "partial failure output must never gain a success trailer")
            XCTAssertEqual(try Data(contentsOf: command.outputURL), partial)
        }
    }

    func testZeroExitWithoutOutputIsFailure() throws {
        let invocation = Invocation()
        invocation.request(in: try directory())
        XCTAssertEqual(invocation.commands.count, 1)
        try invocation.finish(.init(status: 0, wasSignaled: false))
        XCTAssertEqual(invocation.outcomes, [.failedOutput(.missing)])
        assertNoSuccessClaim(invocation.outcomes)
        XCTAssertEqual(invocation.trailerCalls, 0)
    }

    func testZeroExitWithEmptyOutputCannotUseTrailerToBecomeSuccessful() throws {
        let invocation = Invocation()
        invocation.request(in: try directory())
        let output = try XCTUnwrap(invocation.commands.first).outputURL
        try Data().write(to: output)
        try invocation.finish(.init(status: 0, wasSignaled: false))
        XCTAssertEqual(invocation.outcomes, [.failedOutput(.empty)])
        assertNoSuccessClaim(invocation.outcomes)
        XCTAssertEqual(invocation.trailerCalls, 0, "the trailer cannot manufacture nonempty capture evidence")
        XCTAssertEqual(try Data(contentsOf: output), Data())
    }

    func testZeroExitWithSymlinkOutputDoesNotVerifyOrAlterItsTarget() throws {
        let outputDirectory = try directory()
        let invocation = Invocation()
        invocation.request(in: outputDirectory)
        let output = try XCTUnwrap(invocation.commands.first).outputURL
        let target = outputDirectory.appendingPathComponent("separate-artifact")
        let original = Data("not this capture's stack".utf8)
        try original.write(to: target)
        try fileManager.createSymbolicLink(at: output, withDestinationURL: target)
        try invocation.finish(.init(status: 0, wasSignaled: false))
        XCTAssertEqual(invocation.outcomes, [.failedOutput(.notRegular)])
        assertNoSuccessClaim(invocation.outcomes)
        XCTAssertEqual(invocation.trailerCalls, 0)
        XCTAssertEqual(try Data(contentsOf: target), original)
        XCTAssertEqual(try fileManager.destinationOfSymbolicLink(atPath: output.path), target.path)
    }

    func testZeroExitWithDirectoryOutputIsNotARegularArtifact() throws {
        let invocation = Invocation()
        invocation.request(in: try directory())
        let output = try XCTUnwrap(invocation.commands.first).outputURL
        try fileManager.createDirectory(at: output, withIntermediateDirectories: true)
        try invocation.finish(.init(status: 0, wasSignaled: false))
        XCTAssertEqual(invocation.outcomes, [.failedOutput(.notRegular)])
        assertNoSuccessClaim(invocation.outcomes)
        XCTAssertEqual(invocation.trailerCalls, 0)
        XCTAssertTrue(try fileManager.contentsOfDirectory(atPath: output.path).isEmpty)
    }

    func testDeniedParentTraversalReportsUnreadableInsteadOfMissingOutput() throws {
        let outputDirectory = try directory()
        let invocation = Invocation()
        invocation.request(in: outputDirectory)
        let output = try XCTUnwrap(invocation.commands.first).outputURL
        let original = Data("existing stack behind a denied parent\n".utf8)
        try original.write(to: output)
        let permissions = try XCTUnwrap(
            fileManager.attributesOfItem(atPath: outputDirectory.path)[.posixPermissions] as? NSNumber)
        // Directory cleanup was registered first. Restore precedes that
        // cleanup even if a failed assertion or skip leaves this scope early.
        addTeardownBlock {
            do {
                try FileManager.default.setAttributes([.posixPermissions: permissions],
                                                       ofItemAtPath: outputDirectory.path)
            } catch { XCTFail("could not restore the permission-control directory: \(error)") }
        }
        defer {
            do {
                try fileManager.setAttributes([.posixPermissions: permissions], ofItemAtPath: outputDirectory.path)
            } catch { XCTFail("could not restore parent traversal after the control: \(error)") }
        }
        try fileManager.setAttributes([.posixPermissions: 0o000], ofItemAtPath: outputDirectory.path)
        var deniedRead: NSError?
        do {
            _ = try fileManager.attributesOfItem(atPath: output.path)
        } catch { deniedRead = error as NSError }
        guard let error = deniedRead else {
            throw XCTSkip("Parent-traversal denial treatment unavailable: this UID/filesystem still permits the read after mode000 (for example an elevated UID).")
        }
        let errors = [error, error.userInfo[NSUnderlyingErrorKey] as? NSError].compactMap { $0 }
        let permissionDenied = errors.contains {
            ($0.domain == NSCocoaErrorDomain && $0.code == NSFileReadNoPermissionError)
                || ($0.domain == NSPOSIXErrorDomain && $0.code == Int(EACCES))
                || ($0.domain == NSPOSIXErrorDomain && $0.code == Int(EPERM))
        }
        guard permissionDenied else {
            return XCTFail("the fixture must witness a permission-denied read, not an unrelated error: \(error)")
        }

        // Deliver completion only AFTER proving the real inspection cannot
        // traverse to the file that this control already created.
        try invocation.finish(.init(status: 0, wasSignaled: false))
        XCTAssertEqual(invocation.outcomes, [.failedOutput(.unreadable)])
        assertNoSuccessClaim(invocation.outcomes)
        XCTAssertEqual(invocation.trailerCalls, 0)
        try fileManager.setAttributes([.posixPermissions: permissions], ofItemAtPath: outputDirectory.path)
        XCTAssertEqual(try Data(contentsOf: output), original)
    }

    func testProductionReadErrorClassifierKeepsContradictoryWrappersUnresolved() {
        for code in [EACCES, EPERM, EIO] {
            let underlying = NSError(domain: NSPOSIXErrorDomain, code: Int(code))
            let wrapped = NSError(domain: NSCocoaErrorDomain,
                                  code: CocoaError.Code.fileReadNoSuchFile.rawValue,
                                  userInfo: [NSUnderlyingErrorKey: underlying])
            XCTAssertEqual(HangSampleCapture.classifyOutputReadError(wrapped), .unreadable,
                           "a generic no-such wrapper cannot override a POSIX denial or I/O failure")
        }
        XCTAssertEqual(HangSampleCapture.classifyOutputReadError(
            NSError(domain: NSPOSIXErrorDomain, code: Int(ENOENT))), .missing)
        XCTAssertEqual(HangSampleCapture.classifyOutputReadError(
            NSError(domain: NSCocoaErrorDomain, code: CocoaError.Code.fileReadNoSuchFile.rawValue)), .missing)
        XCTAssertEqual(HangSampleCapture.classifyOutputReadError(
            NSError(domain: "FixtureUnknownReadError", code: 1)), .unreadable,
                       "an unknown failure cannot establish definite absence")
    }

    func testFreshRegularOutputVerifiesPreTrailerBytesAndThenAppendsTrailer() throws {
        let outputDirectory = try directory()
        let invocation = Invocation()
        invocation.request(in: outputDirectory)
        let command = try XCTUnwrap(invocation.commands.first)
        XCTAssertEqual(command.targetPID, 4242)
        XCTAssertEqual(command.arguments, ["4242", "2", "-file", command.outputURL.path])
        XCTAssertEqual(command.outputURL.deletingLastPathComponent(), outputDirectory)
        XCTAssertTrue(command.outputURL.lastPathComponent.hasPrefix("hang_"))
        XCTAssertEqual(command.outputURL.pathExtension, "txt")
        let captured = Data("fresh complete stack\n".utf8)
        try captured.write(to: command.outputURL)
        XCTAssertTrue(invocation.outcomes.isEmpty)
        XCTAssertEqual(invocation.trailerCalls, 0, "file creation is not a verified completion")

        try invocation.finish(.init(status: 0, wasSignaled: false))
        XCTAssertEqual(invocation.outcomes,
                       [.verifiedOutput(.init(url: command.outputURL, bytes: Int64(captured.count)),
                                        trailerAppended: true)])
        XCTAssertEqual(invocation.trailerCalls, 1)
        let line = try XCTUnwrap(invocation.outcomes.first).logLine
        XCTAssertTrue(line.contains(command.outputURL.lastPathComponent))
        XCTAssertTrue(line.contains("sampleBytes=\(captured.count)"))
        XCTAssertTrue(line.contains("trailer=appended"))
        XCTAssertEqual(try Data(contentsOf: command.outputURL), captured + Data(invocation.trailer.utf8))
    }

    func testExistingStaleArtifactCannotSatisfyAnotherRequest() throws {
        let outputDirectory = try directory()
        let now = Date(timeIntervalSince1970: 1000)
        let requestID = UUID()
        let staleOutput = HangSampleCapture.outputURL(context: "stall-chat", directory: outputDirectory,
                                                       now: now, requestID: requestID)
        let staleBytes = Data("previous request's stack".utf8)
        try staleBytes.write(to: staleOutput)
        let invocation = Invocation()
        invocation.request(in: outputDirectory, now: now, requestID: requestID)
        XCTAssertEqual(invocation.outcomes, [.outputAlreadyExists])
        assertNoSuccessClaim(invocation.outcomes)
        XCTAssertEqual(invocation.launchAttempts, 0)
        XCTAssertEqual(invocation.pruneCalls, 0, "a collision must not delete evidence before refusing the request")
        XCTAssertEqual(invocation.trailerCalls, 0)
        XCTAssertEqual(try Data(contentsOf: staleOutput), staleBytes)
    }

    func testPartiallyWrittenTrailerFailureDoesNotClaimConfirmedAppend() throws {
        let outputDirectory = try directory()
        let invocation = Invocation()
        let partialTrailer = Data("partial metadata".utf8)
        HangSampleCapture.request(
            context: "trailer-failure", targetPID: 4242, outputDirectory: outputDirectory,
            disabled: false,
            executableURL: outputDirectory.appendingPathComponent("uncreated-fixture-sample"),
            isExecutable: { _ in true },
            launch: { command, completion in
                invocation.commands.append(command)
                invocation.completions.append(completion)
            },
            trailer: { invocation.trailerCalls += 1; return invocation.trailer },
            appendTrailer: { url, _ in
                let handle = try FileHandle(forWritingTo: url)
                defer { try? handle.close() }
                _ = try handle.seekToEnd()
                try handle.write(contentsOf: partialTrailer)
                throw Invocation.LaunchError.fixtureFailure
            },
            report: { invocation.outcomes.append($0) })
        let output = try XCTUnwrap(invocation.commands.first).outputURL
        let sampleBytes = Data("verified original stack\n".utf8)
        try sampleBytes.write(to: output)
        try invocation.finish(.init(status: 0, wasSignaled: false))
        XCTAssertEqual(invocation.outcomes,
                       [.verifiedOutput(.init(url: output, bytes: Int64(sampleBytes.count)), trailerAppended: false)])
        XCTAssertEqual(invocation.trailerCalls, 1)
        XCTAssertEqual(try Data(contentsOf: output), sampleBytes + partialTrailer)
        let log = try XCTUnwrap(invocation.outcomes.first).logLine
        XCTAssertTrue(log.contains("sampleBytes=\(sampleBytes.count)"))
        XCTAssertTrue(log.hasSuffix("trailer=not-confirmed"),
                      "a failed append may leave bytes behind, so neither complete append nor zero append is established")
    }

    func testSameTimeAndContextUseSeparateOutputFilesAndReceipts() throws {
        let outputDirectory = try directory()
        let now = Date(timeIntervalSince1970: 1000)
        let invocation = Invocation()
        invocation.request(in: outputDirectory, now: now)
        invocation.request(in: outputDirectory, now: now)
        XCTAssertEqual(invocation.commands.count, 2)
        let first = invocation.commands[0].outputURL
        let second = invocation.commands[1].outputURL
        XCTAssertNotEqual(first, second, "second-level timestamps and context alone cannot identify a new request")
        let firstBytes = Data("first request stack".utf8)
        let secondBytes = Data("second request stack".utf8)
        try firstBytes.write(to: first)
        try secondBytes.write(to: second)
        try invocation.finish(.init(status: 0, wasSignaled: false))
        try invocation.finish(.init(status: 0, wasSignaled: false))
        XCTAssertEqual(invocation.outcomes,
                       [.verifiedOutput(.init(url: first, bytes: Int64(firstBytes.count)), trailerAppended: true),
                        .verifiedOutput(.init(url: second, bytes: Int64(secondBytes.count)), trailerAppended: true)])
        XCTAssertEqual(invocation.trailerCalls, 2)
        XCTAssertEqual(try Data(contentsOf: first), firstBytes + Data(invocation.trailer.utf8))
        XCTAssertEqual(try Data(contentsOf: second), secondBytes + Data(invocation.trailer.utf8))
    }

    // Keep only a weak Process reference. Holding the child strongly in a
    // fixture would conceal a production launcher's async lifetime bug.
    private final class DefaultRunnerReceipt {
        private let lock = NSLock()
        private weak var child: Process?
        private var childPID: Int32?
        private var reported: [HangSampleCapture.Outcome] = []
        private var trailerRequests = 0

        func started(_ process: Process) {
            lock.lock(); defer { lock.unlock() }
            child = process
            childPID = process.processIdentifier
        }

        func report(_ outcome: HangSampleCapture.Outcome) {
            lock.lock(); defer { lock.unlock() }
            reported.append(outcome)
        }

        func trailer() -> String {
            lock.lock(); defer { lock.unlock() }
            trailerRequests += 1
            return "\nfixture trailer\n"
        }

        var snapshot: (pid: Int32?, outcomes: [HangSampleCapture.Outcome], trailers: Int) {
            lock.lock(); defer { lock.unlock() }
            return (childPID, reported, trailerRequests)
        }

        func joinOwnedChild(file: StaticString = #filePath, line: UInt = #line) {
            lock.lock()
            let process = child
            let pid = childPID
            lock.unlock()
            if let process {
                if process.isRunning { process.terminate() }
                let deadline = Date().addingTimeInterval(0.5)
                while process.isRunning, Date() < deadline { Thread.sleep(forTimeInterval: 0.01) }
                if process.isRunning { kill(process.processIdentifier, SIGKILL) }
                let killDeadline = Date().addingTimeInterval(1)
                while process.isRunning, Date() < killDeadline { Thread.sleep(forTimeInterval: 0.01) }
                XCTAssertFalse(process.isRunning, "test-owned child must exit before temp cleanup", file: file, line: line)
                if !process.isRunning { process.waitUntilExit() }
            } else if let pid {
                // Foundation normally joins before releasing the Process.
                // Also cover premature release without retaining it in the
                // fixture: waitpid identifies and joins our direct child.
                var status: Int32 = 0
                var result = waitpid(pid, &status, WNOHANG)
                if result == 0 {
                    // A zero result confirms this PID is still our direct
                    // child. A launcher lifetime regression must not leave
                    // that fixture alive after its temp directory is removed.
                    _ = kill(pid, SIGKILL)
                    let deadline = Date().addingTimeInterval(1)
                    repeat {
                        result = waitpid(pid, &status, WNOHANG)
                        if result == 0 { Thread.sleep(forTimeInterval: 0.01) }
                    } while result == 0 && Date() < deadline
                }
                XCTAssertTrue(result == pid || (result == -1 && errno == ECHILD),
                              "the default runner's child must be joined", file: file, line: line)
            }
        }
    }

    func testDefaultLauncherCompletesPrivateExecutableAndVerifiesItsActualOutput() throws {
        try exerciseDefaultLauncher(exitStatus: 0)
    }

    func testDefaultLauncherNonzeroExitReportsActualPartialOutputWithoutTrailer() throws {
        try exerciseDefaultLauncher(exitStatus: 7)
    }

    private func exerciseDefaultLauncher(exitStatus: Int32,
                                         file: StaticString = #filePath, line: UInt = #line) throws {
        let outputDirectory = try directory()
        let executable = outputDirectory.appendingPathComponent("fixture-sample")
        // All commands are shell builtins: no provider, sampling process,
        // background job or descendant that could outlive this fixture.
        let script = """
        #!/bin/sh
        fixture_dir=${0%/*}
        printf '%s\\n' "$$" "$#" "$1" "$2" "$3" "$4" > "$fixture_dir/arguments"
        [ "$#" -eq 4 ] && [ "$1" = 4242 ] && [ "$2" = 2 ] && [ "$3" = -file ] || exit 64
        printf 'fixture sample bytes\\n' > "$4" || exit 65
        printf '%s\\n' '\(exitStatus)' > "$fixture_dir/terminal-intent"
        exit \(exitStatus)
        """
        try Data(script.utf8).write(to: executable)
        try fileManager.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        XCTAssertTrue(fileManager.isExecutableFile(atPath: executable.path), file: file, line: line)
        let receipt = DefaultRunnerReceipt()
        addTeardownBlock { receipt.joinOwnedChild(file: file, line: line) }
        let completed = expectation(description: "actual private executable termination")
        let now = Date(timeIntervalSince1970: 1000)
        let requestID = UUID()
        let output = HangSampleCapture.outputURL(context: "default-runner", directory: outputDirectory,
                                                  now: now, requestID: requestID)
        HangSampleCapture.request(
            context: "default-runner", targetPID: 4242, outputDirectory: outputDirectory,
            disabled: false, executableURL: executable, now: now, requestID: requestID,
            processStarted: { receipt.started($0) },
            trailer: { receipt.trailer() },
            report: { outcome in receipt.report(outcome); completed.fulfill() })
        // No injected launch closure: exercise the production default Process
        // runner, callback retention, command argv and output inspection.
        wait(for: [completed], timeout: 3)
        let observed = receipt.snapshot
        let childPID = try XCTUnwrap(observed.pid, file: file, line: line)
        let arguments = try String(contentsOf: outputDirectory.appendingPathComponent("arguments"),
                                   encoding: .utf8).split(separator: "\n").map(String.init)
        XCTAssertEqual(arguments, [String(childPID), "4", "4242", "2", "-file", output.path],
                       "the real launcher must deliver the expected argv", file: file, line: line)
        XCTAssertEqual(try String(contentsOf: outputDirectory.appendingPathComponent("terminal-intent"),
                                  encoding: .utf8), "\(exitStatus)\n", file: file, line: line)
        let sampleBytes = Data("fixture sample bytes\n".utf8)
        if exitStatus == 0 {
            XCTAssertEqual(observed.outcomes,
                           [.verifiedOutput(.init(url: output, bytes: Int64(sampleBytes.count)), trailerAppended: true)],
                           file: file, line: line)
            XCTAssertEqual(observed.trailers, 1, file: file, line: line)
            XCTAssertEqual(try Data(contentsOf: output), sampleBytes + Data("\nfixture trailer\n".utf8),
                           file: file, line: line)
            let log = try XCTUnwrap(observed.outcomes.first, file: file, line: line).logLine
            XCTAssertTrue(log.contains(output.lastPathComponent), file: file, line: line)
            XCTAssertTrue(log.contains("sampleBytes=\(sampleBytes.count)"), file: file, line: line)
            XCTAssertTrue(log.contains("trailer=appended"), file: file, line: line)
        } else {
            XCTAssertEqual(observed.outcomes,
                           [.failedExit(.init(status: exitStatus, wasSignaled: false), partialOutput:
                            .init(url: output, bytes: Int64(sampleBytes.count)))], file: file, line: line)
            XCTAssertEqual(observed.trailers, 0, file: file, line: line)
            XCTAssertEqual(try Data(contentsOf: output), sampleBytes, file: file, line: line)
            assertNoSuccessClaim(observed.outcomes, file: file, line: line)
        }
    }
}
