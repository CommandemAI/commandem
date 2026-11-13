"""Discriminating native display readings through the production guard policy."""
import ctypes
import importlib.util
from pathlib import Path
import sys
import unittest


SPEC = importlib.util.spec_from_file_location("native_awake_guard", Path(__file__).with_name("with-awake-display.py"))
GUARD = importlib.util.module_from_spec(SPEC)
sys.modules[SPEC.name] = GUARD
SPEC.loader.exec_module(GUARD)


class NativeDisplayGuardControls(unittest.TestCase):
    def testPersistentAsleepAndUnknownRefuseBeforeAnyNativeCommand(self):
        for state in ["asleep", "unknown"]:
            with self.subTest(state=state):
                received = []
                clock = [0.0]
                status = GUARD.run(["synthetic-native"], held=True,
                    read_display=lambda: GUARD.DisplayState(state, "injected native reading"),
                    execute=lambda *args: received.append(args), now=lambda: clock[0],
                    sleep=lambda seconds: clock.__setitem__(0, clock[0] + seconds), awake_seconds=0.2)
                self.assertEqual(status, 78)
                self.assertEqual(received, [], "persistent invalid display must not execute any native command")
                self.assertGreaterEqual(clock[0], 0.2)

    def testPreAsleepThenActualAwakeAfterAssertionsIsAHealthyOpposite(self):
        received = []
        asleep = lambda: GUARD.DisplayState("asleep", "injected pre-state", 1, 1)
        self.assertEqual(GUARD.run(["synthetic-native"], read_display=asleep,
                                 execute=lambda *args: received.append(args)), 0)
        self.assertEqual(received[0][0], "/usr/bin/caffeinate")
        self.assertEqual(received[0][1][1], "-dimsu")
        observed = iter(["asleep", "awake"])
        clock = [0.0]
        received.clear()
        self.assertEqual(GUARD.run(["synthetic-native"], held=True,
            read_display=lambda: GUARD.DisplayState(next(observed), "actual injected post-assertion reading", 1, 1),
            execute=lambda *args: received.append(args), now=lambda: clock[0],
            sleep=lambda seconds: clock.__setitem__(0, clock[0] + seconds)), 0)
        self.assertEqual(received, [("synthetic-native", ["synthetic-native"], True)])
        self.assertGreater(clock[0], 0)

    def testHealthyAwakeControlReceivesExactAssertionsThenNativeOpposite(self):
        received = []
        awake = lambda: GUARD.DisplayState("awake", "injected native reading", 1, 1)
        self.assertEqual(GUARD.run(["synthetic-native", "argument"], read_display=awake,
                                 execute=lambda *args: received.append(args)), 0)
        self.assertEqual(received[0][0], "/usr/bin/caffeinate")
        self.assertEqual(received[0][1][1], "-dimsu")
        self.assertEqual(received[0][1][-2:], ["synthetic-native", "argument"])
        received.clear()
        self.assertEqual(GUARD.run(["synthetic-native", "argument"], held=True, read_display=awake,
                                 execute=lambda *args: received.append(args)), 0)
        self.assertEqual(received, [("synthetic-native", ["synthetic-native", "argument"], True)])

    def testNativeZeroDisplayAndFailedQueryAreUnknownNotFabricatedAwake(self):
        class Framework:
            error = 0
            count = 1
            asleep = 0
            def CGGetActiveDisplayList(self, maximum, displays, count):
                ctypes.cast(count, ctypes.POINTER(ctypes.c_uint32))[0] = self.count
                return self.error
            def CGMainDisplayID(self): return 42
            def CGDisplayIsOnline(self, display): return 1
            def CGDisplayIsActive(self, display): return 1
            def CGDisplayIsAsleep(self, display): return self.asleep
        framework = Framework()
        self.assertEqual(GUARD.inspect_display(framework).state, "awake")
        framework.asleep = 1
        self.assertEqual(GUARD.inspect_display(framework).state, "asleep")
        framework.asleep = 0; framework.count = 0
        self.assertEqual(GUARD.inspect_display(framework).state, "unknown")
        framework.count = 1; framework.error = 1000
        self.assertEqual(GUARD.inspect_display(framework).state, "unknown")


if __name__ == "__main__":
    unittest.main()
