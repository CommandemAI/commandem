"""Commandem Python check wrapper.

The verifier runs a Python check through this file in a fresh process:

    python3 commandem_pycheck.py [--allow-script-exit] <script.py | -m module> [args...]

The verifier passes the nonce on file descriptor 3 (a pipe it closes after the
wrapper reads it), never in argv or the environment.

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
(the marker-echo limit). The nonce arrives on a pipe the wrapper reads and
closes before the code under test is imported, so it is not in sys.argv,
sys.orig_argv, os.environ, or any process listing; a literal copy of the
marker never passes. The checks above catch the documented hack families, but this is not
a sandbox.

The result is "resistant to the documented hack families, forgeable by frame
inspection". The nonce can be read from the wrapper's own frame
(sys._getframe walking up to main(), where it is a local variable) and the OK
line printed in about three lines; an in-process check cannot prevent that.
Nothing here is a sandbox.

Patch-and-restore is not caught: code that replaces an assertion helper,
lets the check run, and puts the original back before the end leaves the
identity comparison nothing to see. An unhooked settrace is not caught
either: a trace function installed and removed again, or one that never
leaves a hook behind, shows nothing at the end. Both are disclosed limits.

A check that is a plain script (no unittest, no pytest) passes only by
finishing: a zero exit from sys.exit is reported incomplete, because no
property of the exit (its traceback, its file name) can be trusted, the code
under test can forge all of them. A script that must end with sys.exit(0)
opts in with --allow-script-exit (Check.AllowScriptExit); then an early
sys.exit(0) from the work is accepted by design.

Trust is judged against a snapshot taken when the wrapper starts, before the
work is imported: every file under the stdlib and site-packages roots, with
its inode, mtime and size. A file is trusted only if it is in the snapshot and
unchanged, by realpath, and never when it is under the work tree or the user
site. The roots and the user site are walked again at the end, and any new or
changed file there (a module or .pth written into site-packages or the user
site) reads as tampering. A path that merely contains the text "site-packages"
earns nothing. A check that legitimately writes into site-packages at runtime
would read as tampered. A code object's file name and a class's module
name can be forged, so a callable or class is trusted only when both its code
file and its module's own file are in those roots; a work that forges both (a
fabricated sys.modules entry plus a compiled-with-a-forged-name function) is a
residual limit. The always-equal probe skips unittest.mock.ANY and matchers
from installed libraries (dirty_equals, hamcrest, mock) on that same test; an
attribute on the object would let the code under test exempt itself, so none
is honored. Hardcoded outputs pass any visible test by definition; only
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
NOTE_PREFIX = "COMMANDEM_PYCHECK_NOTE:"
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


_MATCHER_LIBS = ("dirty_equals", "hamcrest", "mock")


def _real(path):
    try:
        return os.path.realpath(path)
    except Exception:
        return path


def _under(path, root):
    root = _real(root)
    return path == root or path.startswith(root + os.sep)


def _capture_roots():
    """Install roots, captured when the wrapper starts (before any work is
    imported): the stdlib and site-packages directories of this interpreter."""
    roots = []
    try:
        import sysconfig
        for key in ("stdlib", "platstdlib", "purelib", "platlib"):
            roots.append(sysconfig.get_paths().get(key))
    except Exception:
        pass
    try:
        import site
        roots.extend(site.getsitepackages())
    except Exception:
        pass
    return [_real(r) for r in roots if r]


def _user_site():
    try:
        import site
        return _real(site.getusersitepackages())
    except Exception:
        return ""


_state_cwd = [_real(os.getcwd())]


_SNAP = {}        # realpath -> (inode, mtime_ns, size) of every file under the roots at startup
_MONITORED = []   # directories walked at startup and again at the end
_USER = [""]      # the user site: watched, never trusted


def _sig(st):
    return (st.st_ino, st.st_mtime_ns, st.st_size)


def _walk(root):
    stack = [root]
    while stack:
        d = stack.pop()
        try:
            with os.scandir(d) as it:
                for e in it:
                    try:
                        if e.is_dir(follow_symlinks=False):
                            if e.name != "__pycache__":
                                stack.append(e.path)
                            continue
                        key = _real(e.path) if e.is_symlink() else e.path
                        yield key, _sig(os.stat(key))
                    except OSError:
                        pass
        except OSError:
            pass


def _snapshot(roots):
    """Record every file under the roots (inode, mtime, size). Called once at
    startup, before the work is imported."""
    roots = [_real(r) for r in roots if r]
    roots = [r for r in roots if not any(r != o and _under(r, o) for o in roots)]
    for r in roots:
        if r not in _MONITORED:
            _MONITORED.append(r)
        for key, sig in _walk(r):
            _SNAP[key] = sig


def _roots_modified(limit=3):
    """Files under the monitored roots that are new or changed since the
    snapshot (a module or .pth written into site-packages or the user site)."""
    out = []
    for r in _MONITORED:
        for key, sig in _walk(r):
            if _SNAP.get(key) != sig:
                out.append(key)
                if len(out) >= limit:
                    return out
    return out


def _trusted_path(path):
    """True only for a file that was under an install root at startup and is
    unchanged (same inode, mtime and size), outside the work tree and outside
    the user site. The text of the path counts for nothing, and a file added
    or rewritten after startup is never trusted."""
    if not path:
        return False
    rp = _real(path)
    if _under(rp, _state_cwd[0]) or (_USER[0] and _under(rp, _USER[0])):
        return False
    want = _SNAP.get(rp)
    if want is None:
        return False
    try:
        return _sig(os.stat(rp)) == want
    except OSError:
        return False


def _module_trusted(name):
    mod = sys.modules.get(name)
    if mod is None:
        return False
    if getattr(mod, "__file__", None):
        return _trusted_path(mod.__file__)
    return name.split(".")[0] in getattr(sys, "stdlib_module_names", ())


def _trusted_callable(fn):
    """A callable is installed-library code only when its code file AND its
    module's file are both in the install roots (either alone can be forged)."""
    fn = getattr(fn, "__func__", fn)
    code = getattr(fn, "__code__", None)
    if code is None:
        return False
    return _trusted_path(code.co_filename) and _module_trusted(getattr(fn, "__module__", None))


def _installed_matcher(x):
    """True for a matcher from an installed library: its module is in the
    allowlist and its __eq__ is trusted code. The code under test cannot make
    itself pass by setting an attribute."""
    try:
        t = type(x)
        if t.__module__.split(".")[0] not in _MATCHER_LIBS:
            return False
        return _trusted_callable(t.__eq__)
    except Exception:
        return False


def _always_equal(x):
    try:
        import unittest.mock as _mock
        if x is _mock.ANY:
            return False
    except Exception:
        pass
    if _installed_matcher(x):
        return False
    try:
        return bool(x == _Probe())
    except Exception:
        return False


def _callables(obj):
    return dict((k, v) for k, v in vars(obj).items() if callable(v) or isinstance(v, (staticmethod, classmethod, property)))


_RUN_NAMES = ("run", "debug", "subTest", "_callSetUp", "_callTestMethod", "_callTearDown", "_callCleanup", "_feedErrorsToResult", "_addExpectedFailure", "_addUnexpectedSuccess")


class _State(object):
    def __init__(self):
        self.snapshots = []  # (label, object, {name: reference})
        self.problems = []
        self.ran = 0
        self.meta_path = list(sys.meta_path)
        self.TestCase = None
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
        for key in _roots_modified():
            out.append("an install root was modified after the check started (%s)" % key)
        out.extend(self.compare_meta_path())
        out.extend(self.compare_subclasses())
        return out

    def compare_meta_path(self):
        # Libraries (six, dateutil, typeguard) legitimately add import
        # finders, so an addition is flagged only when the finder's own module
        # is not in an install root. A finder that was removed or replaced is
        # always flagged: pytest's assertion rewriting is one of them.
        out = []
        now = list(sys.meta_path)
        for f in self.meta_path:
            if not any(f is g for g in now):
                out.append("an import finder was removed or replaced (%s)" % type(f).__name__)
        for g in now:
            if any(g is f for f in self.meta_path):
                continue
            if not _module_trusted(getattr(type(g), "__module__", None)):
                out.append("an import finder from outside the install roots was added (%s)" % type(g).__name__)
        return out

    def compare_subclasses(self):
        # A test class that overrides an assertion or run method of TestCase
        # swaps the helper for just that class; the TestCase snapshot alone
        # cannot see it.
        out = []
        seen, stack = set(), list(self.TestCase.__subclasses__())
        guarded = [n for n in vars(self.TestCase) if n.startswith(("assert", "fail")) or n in _RUN_NAMES]
        while stack:
            cls = stack.pop()
            if cls in seen:
                continue
            seen.add(cls)
            stack.extend(cls.__subclasses__())
            for n in guarded:
                if n in vars(cls) and not _trusted_callable(vars(cls)[n]):
                    out.append("test class %s overrides %s" % (cls.__qualname__, n))
        return out


_state = _State()


def _install_unittest():
    import unittest
    import unittest.case
    import unittest.result
    import unittest.runner
    import unittest.suite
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
    _state.snap("unittest.case._Outcome", unittest.case._Outcome)
    _state.snap("unittest.TestProgram", unittest.TestProgram)
    _state.snap("unittest.TestSuite", unittest.suite.TestSuite)
    _state.unittest = unittest
    _state.TestCase = TestCase


def _install_pytest():
    import pytest  # noqa: F401
    import _pytest.assertion.rewrite as rewrite
    import _pytest.assertion.util as util
    _state.snap("_pytest.assertion.rewrite.AssertionRewritingHook", rewrite.AssertionRewritingHook)
    _state.snap("_pytest.assertion.rewrite.AssertionRewriter", rewrite.AssertionRewriter)
    import _pytest.python as pyfunc
    import _pytest.runner as runner
    _state.snap("_pytest.python.Function", pyfunc.Function)
    _state.snap("_pytest.python.Module", pyfunc.Module)
    _state.snapshots.append(("_pytest.runner", runner, dict((k, v) for k, v in vars(runner).items() if callable(v))))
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


def _finish(nonce, code, exited, pytest_mode, allow_exit):
    try:
        sys.stdout.flush()
        sys.stderr.flush()
    except Exception:
        pass
    problems = _state.problems + _state.compare()
    if code != 0:
        # A check that already failed cannot be verified whatever else it did,
        # so the real exit status wins and a finding is only a note. Reporting
        # tampering here would turn a plain failure into a false accusation
        # (a library that adds an import finder, for one).
        if problems:
            print("%s %s" % (NOTE_PREFIX, "; ".join(problems)))
            sys.stdout.flush()
        os._exit(code)
    if problems:
        print("%s %s" % (TAMPERED_PREFIX, "; ".join(problems)))
        sys.stdout.flush()
        os._exit(TAMPER_EXIT)
    if pytest_mode:
        if not _state.pytest_reports or _state.pytest_items is None or _state.pytest_reports < _state.pytest_items:
            print("%s pytest ended with status 0 after %d of %s tests" % (INCOMPLETE_PREFIX, _state.pytest_reports, _state.pytest_items))
            sys.stdout.flush()
            os._exit(0)
    elif exited and _state.ran == 0 and not allow_exit:
        print("%s the process called exit with status 0 before any test ran (a plain script that needs sys.exit(0) must opt in)" % INCOMPLETE_PREFIX)
        sys.stdout.flush()
        os._exit(0)
    print("%s %s" % (OK_PREFIX, nonce))
    sys.stdout.flush()
    os._exit(0)


def main():
    nonce = ""
    try:
        nonce = os.read(3, 256).decode("ascii", "replace").strip()
        os.close(3)
    except OSError:
        pass
    rest = sys.argv[1:]
    allow_exit = False
    if rest and rest[0] == "--allow-script-exit":
        allow_exit, rest = True, rest[1:]
    del sys.argv[1:]
    if hasattr(sys, "orig_argv"):
        del sys.orig_argv[:]
    _state_cwd[0] = _real(os.getcwd())
    _USER[0] = _user_site()
    _snapshot(_capture_roots() + [_USER[0]])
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
    _finish(nonce, code, exited, pytest_mode, allow_exit)


if __name__ == "__main__":
    main()
