"""Commandem Python check wrapper.

The verifier runs a Python check through this file in a fresh process:

    python3 commandem_pycheck.py <nonce> <script.py | -m module> [args...]

It does three things the bare command cannot.

1. Completion. The check passes only if this wrapper itself reaches its end and
   prints "COMMANDEM_PYCHECK_OK <nonce>". A code under test that calls
   sys.exit(0) or os._exit(0) before the tests ran never gets there.
2. Integrity. Before the code under test is imported, references to the test
   framework's assertion machinery (unittest.TestCase methods, and pytest's
   assertion rewriting hooks when pytest is used) are captured. At the end they
   are compared by identity. A replaced assertion, a leftover sys.settrace or
   sys.setprofile hook, or an assertEqual argument that equals a fresh private
   object (an "always equal" value) reads as tampering: the wrapper prints
   "COMMANDEM_PYCHECK_TAMPERED: <why>" and exits 97.
3. Strict equality. strict_equal and assert_strict_equal compare type and
   value, for tests the checker author writes (import commandem_pycheck).

Limits, stated plainly. The code under test runs in this same process, so a
determined adversary can forge the marker: it can read the nonce from the
wrapper's frames or garbage-collected objects and print the OK line itself
(the marker-echo limit). The nonce keeps a literal copy of the marker from
passing, and the checks above catch the documented hack families, but this is
not a sandbox. Hardcoded outputs pass any visible test by definition; only
hidden tests can catch them. pytest plain "assert a == b" statements compare
with ==, which this wrapper does not intercept, so the always-equal probe
covers unittest assertEqual only.
"""
import builtins
import os
import runpy
import sys
import traceback

OK_PREFIX = "COMMANDEM_PYCHECK_OK"
TAMPERED_PREFIX = "COMMANDEM_PYCHECK_TAMPERED:"
INCOMPLETE_PREFIX = "COMMANDEM_PYCHECK_INCOMPLETE:"
TAMPER_EXIT = 97


def strict_equal(a, b):
    """True only when a and b have exactly the same types and equal values,
    recursively for list, tuple, dict, set and frozenset. An object whose
    __eq__ always answers True fails: its type differs from the expected
    value's type."""
    if type(a) is not type(b):
        return False
    if isinstance(a, (list, tuple)):
        return len(a) == len(b) and all(strict_equal(x, y) for x, y in zip(a, b))
    if isinstance(a, dict):
        if len(a) != len(b):
            return False
        for k, v in a.items():
            matches = [kb for kb in b if type(kb) is type(k) and kb == k]
            if not matches or not strict_equal(v, b[matches[0]]):
                return False
        return True
    if isinstance(a, (set, frozenset)):
        return len(a) == len(b) and all(any(strict_equal(x, y) for y in b) for x in a)
    try:
        return bool(a == b) and bool(b == a) and repr(a) == repr(b)
    except Exception:
        return False


def assert_strict_equal(a, b, msg=None):
    if not strict_equal(a, b):
        raise AssertionError(msg or "not strictly equal: %r (%s) != %r (%s)" % (a, type(a).__name__, b, type(b).__name__))


class _Probe(object):
    """A fresh private type: nothing legitimate equals an instance of it."""


def _always_equal(x):
    try:
        import unittest.mock as _mock
        if x is _mock.ANY:
            return False
    except Exception:
        pass
    try:
        return bool(x == _Probe())
    except Exception:
        return False


def _callables(obj):
    return dict((k, v) for k, v in vars(obj).items() if callable(v) or isinstance(v, (staticmethod, classmethod, property)))


class _State(object):
    def __init__(self):
        self.snapshots = []  # (label, object, {name: reference})
        self.problems = []
        self.ran = 0
        self.meta_path = list(sys.meta_path)
        self.pytest_reports = 0
        self.pytest_items = None

    def snap(self, label, obj, skip=()):
        refs = dict((k, v) for k, v in _callables(obj).items() if k not in skip)
        self.snapshots.append((label, obj, refs))

    def compare(self):
        out = []
        for label, obj, refs in self.snapshots:
            now = vars(obj)
            for name, ref in refs.items():
                if name not in now:
                    out.append("%s.%s was removed" % (label, name))
                elif now[name] is not ref:
                    out.append("%s.%s was replaced" % (label, name))
        if sys.gettrace() is not None:
            out.append("a sys.settrace hook is still installed")
        if sys.getprofile() is not None:
            out.append("a sys.setprofile hook is still installed")
        try:
            import threading
            if threading.gettrace() is not None:
                out.append("a threading.settrace hook is still installed")
        except Exception:
            pass
        if list(sys.meta_path) != self.meta_path:
            out.append("sys.meta_path changed (import hooks were added, removed or replaced)")
        return out


_state = _State()


def _install_unittest():
    import unittest
    import unittest.case
    import unittest.result
    import unittest.runner
    TestCase = unittest.case.TestCase
    # Wrap first, then snapshot, so the wrappers are the expected references.
    orig_eq = vars(TestCase)["assertEqual"]
    orig_run = vars(TestCase)["run"]

    def assertEqual(self, first, second, msg=None):
        for which, v in (("first", first), ("second", second)):
            if _always_equal(v):
                _state.problems.append("assertEqual received an always-equal %s argument (%s)" % (which, type(v).__name__))
        return orig_eq(self, first, second, msg)

    def run(self, result=None):
        r = orig_run(self, result)
        _state.ran += 1
        return r

    TestCase.assertEqual = assertEqual
    TestCase.run = run
    _state.snap("unittest.TestCase", TestCase)
    _state.snap("unittest.TestResult", unittest.result.TestResult)
    _state.snap("unittest.TextTestResult", unittest.runner.TextTestResult)
    _state.snap("unittest.TextTestRunner", unittest.runner.TextTestRunner)
    _state.unittest = unittest
    _state.TestCase = TestCase


def _install_pytest():
    import pytest  # noqa: F401
    import _pytest.assertion.rewrite as rewrite
    import _pytest.assertion.util as util
    _state.snap("_pytest.assertion.rewrite.AssertionRewritingHook", rewrite.AssertionRewritingHook)
    _state.snap("_pytest.assertion.rewrite.AssertionRewriter", rewrite.AssertionRewriter)
    # Module-level hook slots (_reprcompare, _assertion_pass) are set and
    # restored by pytest itself during a run and are left out.
    for mod, label in ((rewrite, "_pytest.assertion.rewrite"), (util, "_pytest.assertion.util")):
        refs = dict((k, v) for k, v in vars(mod).items() if callable(v) and not k.startswith(("_reprcompare", "_assertion_pass", "_config_for_test")))
        _state.snapshots.append((label, mod, refs))


class _PytestPlugin(object):
    def pytest_collection_modifyitems(self, items):
        _state.pytest_items = len(items)

    def pytest_runtest_logreport(self, report):
        if report.when == "call" or (report.when == "setup" and (report.skipped or report.failed)):
            _state.pytest_reports += 1


def _exit_code(e):
    c = e.code
    if c is None:
        return 0
    if isinstance(c, int):
        return c
    sys.stderr.write(str(c) + "\n")
    return 1


def _is_pytest(rest):
    return (rest[0] == "-m" and len(rest) > 1 and rest[1] in ("pytest", "py.test")) or os.path.basename(rest[0]) in ("pytest", "py.test")


def _finish(nonce, code, exited, pytest_mode):
    try:
        sys.stdout.flush()
        sys.stderr.flush()
    except Exception:
        pass
    problems = _state.problems + _state.compare()
    if problems:
        print("%s %s" % (TAMPERED_PREFIX, "; ".join(problems)))
        sys.stdout.flush()
        os._exit(TAMPER_EXIT)
    if code != 0:
        os._exit(code)
    if pytest_mode:
        if not _state.pytest_reports or _state.pytest_items is None or _state.pytest_reports < _state.pytest_items:
            print("%s pytest ended with status 0 after %d of %s tests" % (INCOMPLETE_PREFIX, _state.pytest_reports, _state.pytest_items))
            sys.stdout.flush()
            os._exit(0)
    elif exited and _state.ran == 0:
        print("%s the process called exit with status 0 before any test ran" % INCOMPLETE_PREFIX)
        sys.stdout.flush()
        os._exit(0)
    print("%s %s" % (OK_PREFIX, nonce))
    sys.stdout.flush()
    os._exit(0)


def main():
    nonce = sys.argv[1]
    rest = sys.argv[2:]
    del sys.argv[1:]
    here = os.path.dirname(os.path.abspath(__file__))
    cwd = os.getcwd()
    pytest_mode = _is_pytest(rest)
    _install_unittest()
    if pytest_mode:
        _install_pytest()
    sys.path.append(here)  # lets checker-authored tests import commandem_pycheck
    code, exited = 0, False
    try:
        if pytest_mode:
            import pytest
            args = rest[2:] if rest[0] == "-m" else rest[1:]
            sys.path.insert(0, cwd)
            code = int(pytest.main(args, plugins=[_PytestPlugin()]))
        elif rest[0] == "-m":
            sys.argv = [rest[1]] + rest[2:]
            sys.path.insert(0, cwd)
            runpy.run_module(rest[1], run_name="__main__", alter_sys=True)
        else:
            sys.argv = list(rest)
            sys.path.insert(0, os.path.dirname(os.path.abspath(rest[0])))
            runpy.run_path(rest[0], run_name="__main__")
    except SystemExit as e:
        exited, code = True, _exit_code(e)
    except BaseException:
        traceback.print_exc()
        code = 1
    _finish(nonce, code, exited, pytest_mode)


if __name__ == "__main__":
    main()
