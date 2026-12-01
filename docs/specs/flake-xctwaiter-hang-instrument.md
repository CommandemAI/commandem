# Spec: name the test when the Swift cohort hangs (Mission 67 task 36)
Slot: codex-7. Branch: agent/codex-xctwaiter-hang-name. Files: Swift test support only (menubar/Tests shared helpers, menubar test scripts). No product views.
Trigger: the ordinary Swift cohort hung once in XCTWaiter with no test named. Instrument, do not guess a fix.
Do: a per-test watchdog (test observer) that, when one test exceeds a threshold (default 300 s, env override), writes the test name, elapsed time and main-thread stack to a file under the private support dir and prints it. Control: a planted test that sleeps past a tiny threshold must produce the record (red without the observer). Heavy Swift runs: one filtered run via slot run, COMMANDEM_SWIFT_JOBS=4. No app activation.
