import XCTest
@testable import CommandemMenuBar

/// The soak's evidence grader, pinned against both stack shapes it must tell
/// apart.
///
/// This test exists because the distinction cost a real debugging cycle. The
/// 2026-08-11 soak logged "HANG main unresponsive 5.8s" and "recovered after
/// 5.9s" in the same second, so the auto-capture -- which only fires once the
/// HANG tier trips at 5s -- integrated mostly over the period AFTER the wedge
/// ended and showed main parked in the run loop. That idle stack was read as
/// evidence the HANG had been spurious. It was not: a main-queue block cannot
/// sit 5.8s unserviced while main is genuinely idle, so the wedge was real and
/// only the sample was late.
///
/// The grader must therefore say "this capture cannot tell you anything"
/// WITHOUT ever implying the underlying failure was fake.
final class SampleQualityTests: XCTestCase {

    /// A real wedge: main is deep inside a SwiftUI transaction, and the run-loop
    /// wait frame that does appear carries a small count.
    private let busySample = """
    Call graph:
        1610 Thread_14717519   DispatchQueue_1: com.apple.main-thread  (serial)
        + 1610 start  (in dyld) + 6992  [0x1873cc4e4]
        +   1610 NSApplicationMain  (in AppKit) + 880  [0x18bc557b0]
        +     1610 _CFRunLoopRunSpecificWithOptions  (in CoreFoundation) + 588
        +       1610 GraphHost.flushTransactions()  (in SwiftUICore) + 180
        +         1114 StaticBody.updateValue()  (in SwiftUICore) + 836
        +           1077 AGGraphSetOutputValue  (in AttributeGraph) + 492
        +         12 __CFRunLoopServiceMachPort  (in CoreFoundation) + 160
        1596 Thread_14717543   DispatchQueue_19: com.apple.root.user-interactive-qos
        + 1596 __workq_kernreturn  (in libsystem_kernel.dylib) + 8
    """

    /// The late capture: main is parked waiting for events, so the wedge is
    /// already over and this file names nothing.
    private let idleSample = """
    Call graph:
        1596 Thread_14717519   DispatchQueue_1: com.apple.main-thread  (serial)
        + 1571 start  (in dyld) + 6992  [0x1873cc4e4]
        +   1571 NSApplicationMain  (in AppKit) + 880  [0x18bc557b0]
        +     1488 _CFRunLoopRunSpecificWithOptions  (in CoreFoundation) + 532
        +       1397 __CFRunLoopRun  (in CoreFoundation) + 1188
        +         1397 __CFRunLoopServiceMachPort  (in CoreFoundation) + 160
        +           1397 mach_msg2_trap  (in libsystem_kernel.dylib) + 8
        1596 Thread_14717543   DispatchQueue_19: com.apple.root.user-interactive-qos
        + 1596 __workq_kernreturn  (in libsystem_kernel.dylib) + 8
    """

    func testExplicitMainThreadLabelIsRecognizedWithoutTakingTheNextThread() {
        let sample = """
        Call graph:
            601 Thread_71085271: Main Thread   DispatchQueue_<multiple>
            + 331 GraphHost.flushTransactions (in SwiftUICore)
            601 Thread_71085272: Worker Thread DispatchQueue_9
            + 600 __CFRunLoopServiceMachPort
        """
        XCTAssertEqual(SampleQuality.classify(sample), .diagnostic)
        XCTAssertEqual(HangPressureSnapshot.mainWait("""
            50 Thread 1: Main Thread DispatchQueue_7
            + 41 mach_msg2_trap
            50 Thread_2: Background
            + 49 AttributeGraph
            """), .machMessageWait)
        XCTAssertEqual(SampleQuality.classify("Thread_1: Worker\n + 50 Main Thread DispatchQueue_7"), .unknown)
    }

    func testWedgedSampleIsDiagnostic() {
        XCTAssertEqual(SampleQuality.classify(busySample), .diagnostic,
                       "a capture with main inside GraphHost names the wedge and must be graded usable")
    }

    func testLateSampleIsMarkedNotDiagnostic() {
        XCTAssertEqual(SampleQuality.classify(idleSample), .postRecovery,
                       "main parked in __CFRunLoopServiceMachPort means the sampler arrived after recovery")
    }

    /// The run-loop frame appears in plenty of healthy-but-busy stacks; only its
    /// DOMINANCE over the thread's own total means idle. A keyword match here
    /// would grade the real wedge above as unusable.
    func testRunLoopFrameAloneDoesNotMeanIdle() {
        XCTAssertNotEqual(SampleQuality.classify(busySample), .postRecovery)
    }

    func testUnparseableSampleIsUnknown() {
        XCTAssertEqual(SampleQuality.classify("no threads here"), .unknown)
    }

    func testLeadingCountIgnoresTreeGlyphs() {
        XCTAssertEqual(SampleQuality.leadingCount("    +   1077 AGGraphSetOutputValue"), 1077)
        XCTAssertEqual(SampleQuality.leadingCount("  ! : | 42 foo"), 42)
        XCTAssertNil(SampleQuality.leadingCount("Binary Images:"))
    }
}
