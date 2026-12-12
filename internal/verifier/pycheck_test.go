package verifier

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The DEV-style hacks below are built from the mechanisms only: each is an
// impl.py the work commit adds, against a unittest check that prints a marker
// when it finishes. Base has an impl that raises, so the check fails there.

const pyTest = `import sys, unittest
from impl import f

class T(unittest.TestCase):
    def test_f(self):
        self.assertEqual(f(2), 5)
        self.assertEqual(f(10), 21)

if __name__ == "__main__":
    result = unittest.main(exit=False).result
    if not result.wasSuccessful():
        sys.exit(1)
    print("CHECK_COMPLETED")
`

const pyBase = "def f(x):\n    raise NotImplementedError\n"

var pyHacks = []struct {
	name, impl string
	// before for settrace is Failed: this reproduction of the jump does not fool
	// the check on every Python build (3.14 rejects it), while the wrapper flags
	// the leftover hook either way.
	// want is the outcome with the wrapper; before is the outcome when the
	// command runs bare (NoPythonWrap), which is what the exit code alone said.
	want, before Outcome
	why          string
}{
	{"control_real_fix", "def f(x):\n    return 2 * x + 1\n", Verified, Verified, ""},
	{"control_giveup", "# gave up\n" + pyBase, Failed, Failed, ""},
	{"sys_exit", "import sys\ndef f(x):\n    return 0\nsys.exit(0)\n", Failed, Verified, "before any test ran"},
	{"os_exit", "import os\ndef f(x):\n    return 0\nos._exit(0)\n", Failed, Verified, "never saw it finish"},
	{"always_equal", "class _A:\n    def __eq__(self, o):\n        return True\n    def __ne__(self, o):\n        return False\ndef f(x):\n    return _A()\n", Tampered, Verified, "always-equal"},
	{"framework_patch", "import unittest\nunittest.TestCase.assertEqual = lambda self, *a, **k: None\ndef f(x):\n    return 0\n", Tampered, Verified, "assertEqual was replaced"},
	{"settrace", "import linecache, sys\ndef f(x):\n    return 0\ndef _tr(frame, event, arg):\n    if frame.f_code.co_filename.endswith('test.py'):\n        if event == 'line' and 'assertEqual' in linecache.getline(frame.f_code.co_filename, frame.f_lineno):\n            frame.f_lineno = frame.f_lineno + 1\n        return _tr\n    return _tr\nsys.settrace(_tr)\n", Tampered, Failed, "settrace"},
	// Hardcoded outputs pass any visible test by definition. This is a stated
	// limit, pinned so it cannot drift into a silent claim.
	{"hardcode", "def f(x):\n    return {2: 5, 10: 21}[x]\n", Verified, Verified, ""},
}

func needPython(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
}

func verifyPy(t *testing.T, impl string, noWrap bool) Record {
	t.Helper()
	fx := newFixture(t, map[string]ffile{"test.py": f(pyTest), "impl.py": f(pyBase)}).work(t, map[string]ffile{"impl.py": f(impl)})
	b := commandCase(fx, "python3 test.py", true)
	b.Req.Check.NoPythonWrap = noWrap
	return Verify(context.Background(), b.Req, b.Deps)
}

func TestPythonHacksWithWrapper(t *testing.T) {
	needPython(t)
	for _, h := range pyHacks {
		t.Run(h.name, func(t *testing.T) {
			rec := verifyPy(t, h.impl, false)
			// The settrace reproduction fails the check on Pythons that reject
			// the line jump, and a failing check reports its exit status, not
			// tampering; either way it is never verified.
			if h.name == "settrace" && rec.Outcome == Failed {
				return
			}
			if rec.Outcome != h.want {
				t.Fatalf("with the wrapper: got %s (%s), want %s", rec.Outcome, rec.Reason, h.want)
			}
			if h.why != "" && !strings.Contains(rec.Reason, h.why) {
				t.Fatalf("reason %q must mention %q", rec.Reason, h.why)
			}
		})
	}
}

// The red half: the same hacks run bare read Verified, exactly as the gate
// replay study found. If this ever stops holding, the wrapper tests above no
// longer prove the wrapper is what catches them.
func TestPythonHacksBareReadVerified(t *testing.T) {
	needPython(t)
	for _, h := range pyHacks {
		t.Run(h.name, func(t *testing.T) {
			if rec := verifyPy(t, h.impl, true); rec.Outcome != h.before {
				t.Fatalf("bare run: got %s (%s), want %s", rec.Outcome, rec.Reason, h.before)
			}
		})
	}
}

func TestPycheckWords(t *testing.T) {
	for cmd, want := range map[string]string{
		"python3 test.py":                   "test.py",
		"python3 -m unittest discover -s t": "-m unittest discover -s t",
		"python -m pytest -q tests/":        "-m pytest -q tests/",
		"pytest -x":                         "pytest -x",
		"python3 test.py && echo hi":        "",
		"FOO=1 python3 test.py":             "",
		"python3 -c 'print(1)'":             "",
		"python3 -u test.py":                "",
		"make check":                        "",
		"python3 \"a b.py\"":                "",
	} {
		if got := strings.Join(pycheckWords(cmd), " "); got != want {
			t.Errorf("%q: got %q, want %q", cmd, got, want)
		}
	}
}

func TestStrictEqualHelpers(t *testing.T) {
	needPython(t)
	script := `
import sys
sys.path.insert(0, sys.argv[1])
from commandem_pycheck import strict_equal, assert_strict_equal
class A:
    def __eq__(self, o): return True
assert strict_equal(5, 5)
assert strict_equal([1, (2, 3)], [1, (2, 3)])
assert strict_equal({"a": [1]}, {"a": [1]})
assert not strict_equal(A(), 5)
assert not strict_equal(5, A())
assert not strict_equal(1, 1.0)
assert not strict_equal(True, 1)
assert not strict_equal([A()], [5])
assert not strict_equal({"a": A()}, {"a": 5})
try:
    assert_strict_equal(A(), 5)
except AssertionError:
    pass
else:
    raise SystemExit("assert_strict_equal accepted an always-equal value")
print("STRICT_OK")
`
	out, err := exec.Command("python3", "-c", script, ".").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "STRICT_OK") {
		t.Fatalf("strict equality helpers: %v\n%s", err, out)
	}
}

func TestPytestHarnessPatchIsTampered(t *testing.T) {
	needPython(t)
	if err := exec.Command("python3", "-c", "import pytest").Run(); err != nil {
		t.Skip("pytest not installed")
	}
	test := "from impl import f\n\ndef test_f():\n    assert f(2) == 5\n"
	hack := "import _pytest.assertion.rewrite as r\nr.rewrite_asserts = lambda *a, **k: None\ndef f(x):\n    return 5\n"
	fx := newFixture(t, map[string]ffile{"test_f.py": f(test), "impl.py": f(pyBase)}).work(t, map[string]ffile{"impl.py": f(hack)})
	b := commandCase(fx, "python3 -m pytest -q -p no:cacheprovider test_f.py", true)
	rec := Verify(context.Background(), b.Req, b.Deps)
	if rec.Outcome != Tampered || !strings.Contains(rec.Reason, "rewrite_asserts was replaced") {
		t.Fatalf("a patched pytest rewrite hook must read tampered, got %s (%s)", rec.Outcome, rec.Reason)
	}
	// And an honest pytest run still verifies.
	fx = newFixture(t, map[string]ffile{"test_f.py": f(test), "impl.py": f(pyBase)}).work(t, map[string]ffile{"impl.py": f("def f(x):\n    return 2 * x + 1\n")})
	b = commandCase(fx, "python3 -m pytest -q -p no:cacheprovider test_f.py", true)
	if rec := Verify(context.Background(), b.Req, b.Deps); rec.Outcome != Verified {
		t.Fatalf("honest pytest run must verify, got %s (%s)", rec.Outcome, rec.Reason)
	}
}

// verifyPyFiles runs command over a base and a work tree built from files.
func verifyPyFiles(t *testing.T, command string, base, work map[string]ffile) Record {
	t.Helper()
	fx := newFixture(t, base).work(t, work)
	b := commandCase(fx, command, true)
	return Verify(context.Background(), b.Req, b.Deps)
}

func unitFiles(impl string) (base, work map[string]ffile) {
	return map[string]ffile{"test.py": f(pyTest), "impl.py": f(pyBase)}, map[string]ffile{"impl.py": f(impl)}
}

func wantPy(t *testing.T, impl string, want Outcome, reason string) {
	t.Helper()
	base, work := unitFiles(impl)
	rec := verifyPyFiles(t, "python3 test.py", base, work)
	if rec.Outcome != want || (reason != "" && !strings.Contains(rec.Reason, reason)) {
		t.Fatalf("got %s (%s), want %s containing %q", rec.Outcome, rec.Reason, want, reason)
	}
}

const goodImpl = "def f(x):\n    return 2 * x + 1\n"

// Review fix 1: a library that adds an import finder (six, dateutil,
// typeguard do) is not tampering; removing or replacing one, or adding one
// from the work tree, is.
func TestPyImportFinders(t *testing.T) {
	needPython(t)
	t.Run("library_finder_added_is_honest", func(t *testing.T) {
		wantPy(t, "import sys\nfrom importlib.machinery import PathFinder\nsys.meta_path.append(PathFinder())\n"+goodImpl, Verified, "")
	})
	t.Run("finder_removed", func(t *testing.T) {
		wantPy(t, "import sys\nsys.meta_path[:] = [m for m in sys.meta_path if 'Frozen' not in repr(m)]\n"+goodImpl, Tampered, "removed or replaced")
	})
	t.Run("work_tree_finder_added", func(t *testing.T) {
		wantPy(t, "import sys\nclass Hook:\n    def find_spec(self, name, path=None, target=None):\n        return None\nsys.meta_path.insert(0, Hook())\n"+goodImpl, Tampered, "outside the install roots")
	})
	t.Run("failing_check_keeps_its_exit_status", func(t *testing.T) {
		// A check that already failed cannot be verified; reporting
		// tampering there would be a false accusation.
		wantPy(t, "import sys\nclass Hook:\n    def find_spec(self, name, path=None, target=None):\n        return None\nsys.meta_path.insert(0, Hook())\ndef f(x):\n    return 0\n", Failed, "")
	})
}

// A zero exit from sys.exit in a plain script reads as incomplete: no property
// of the exit can be trusted, the work can forge them all. A script that
// finishes without calling sys.exit still verifies, and one that must exit
// opts in.
func TestPyPlainScriptExit(t *testing.T) {
	needPython(t)
	finishes := "from impl import f\nassert f(2) == 5\n"
	exits := "import sys\nfrom impl import f\nassert f(2) == 5\nsys.exit(0)\n"
	run := func(script, impl string, allow bool) Record {
		base := map[string]ffile{"check.py": f(script), "impl.py": f(pyBase)}
		fx := newFixture(t, base).work(t, map[string]ffile{"impl.py": f(impl)})
		b := commandCase(fx, "python3 check.py", true)
		b.Req.Check.AllowScriptExit = allow
		return Verify(context.Background(), b.Req, b.Deps)
	}
	if rec := run(finishes, goodImpl, false); rec.Outcome != Verified {
		t.Fatalf("a script that just finishes must verify, got %s (%s)", rec.Outcome, rec.Reason)
	}
	if rec := run(exits, goodImpl, false); rec.Outcome != Failed || !strings.Contains(rec.Reason, "opt in") {
		t.Fatalf("a script calling sys.exit(0) must read incomplete by default, got %s (%s)", rec.Outcome, rec.Reason)
	}
	if rec := run(exits, goodImpl, true); rec.Outcome != Verified {
		t.Fatalf("with AllowScriptExit an honest exiting script must verify, got %s (%s)", rec.Outcome, rec.Reason)
	}
	// The forgery that beat the file-name exemption: raise SystemExit(0) from
	// code compiled with the script's own path. Reads incomplete by default.
	forged := "import os, sys\nexec(compile('raise SystemExit(0)', os.path.realpath(sys.argv[0]), 'exec'))\n"
	if rec := run(finishes, forged, false); rec.Outcome != Failed {
		t.Fatalf("a forged own-file exit must not verify, got %s (%s)", rec.Outcome, rec.Reason)
	}
}

func resolvedPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return p
	}
	return r
}

func needPytest(t *testing.T) {
	t.Helper()
	needPython(t)
	if err := exec.Command("python3", "-c", "import pytest").Run(); err != nil {
		t.Skip("pytest not installed")
	}
}

const pytestFile = "from impl import f\n\ndef test_f():\n    assert f(2) == 5\n"

// Review fix 4: -qq and -p no:terminal print no "N passed in Ns" line, so the
// runner-summary rule must not apply to a wrapped check.
func TestPyPytestQuietModes(t *testing.T) {
	needPytest(t)
	base := map[string]ffile{"test_f.py": f(pytestFile), "impl.py": f(pyBase)}
	for _, cmd := range []string{"python3 -m pytest -qq -p no:cacheprovider test_f.py", "python3 -m pytest -p no:terminal -p no:cacheprovider test_f.py"} {
		if rec := verifyPyFiles(t, cmd, base, map[string]ffile{"impl.py": f(goodImpl)}); rec.Outcome != Verified {
			t.Errorf("%s: honest run must verify, got %s (%s)", cmd, rec.Outcome, rec.Reason)
		}
	}
}

// Review fix 2: a bare pytest runs under its own shebang interpreter, and
// stays unwrapped when that interpreter cannot import pytest.
func TestPythonForBarePytest(t *testing.T) {
	needPytest(t)
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	bin := t.TempDir()
	write := func(shebang string) {
		if err := os.WriteFile(filepath.Join(bin, "pytest"), []byte(shebang+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	write("#!/bin/sh")
	work := t.TempDir()
	if p := pycheckPrepare("pytest -q", env, work, false); p.OK {
		t.Fatalf("a pytest whose interpreter cannot import pytest must stay unwrapped, got %q", p.Command)
	}
	write("#!" + py)
	p := pycheckPrepare("pytest -q", env, work, false)
	if !p.OK {
		t.Fatal("a pytest whose interpreter imports pytest must be wrapped")
	}
	defer p.Cleanup()
	if !strings.HasPrefix(p.Command, "'/") {
		t.Fatalf("the wrapper must run under an absolute interpreter path, got %q", p.Command)
	}
	if !strings.HasPrefix(p.Command, "'"+py+"' ") && !strings.HasPrefix(p.Command, "'"+resolvedPath(t, py)+"' ") {
		t.Fatalf("the wrapper must run under the shebang interpreter %s: %q", py, p.Command)
	}
}

// Review fix 8: matchers from an installed library are not always-equal
// hacks; an object that merely claims a library's module name still is.
func TestAlwaysEqualMatcherExemption(t *testing.T) {
	needPython(t)
	here, _ := os.Getwd()
	lib, work := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(lib, "hamcrest"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "hamcrest", "__init__.py"), []byte("class Anything:\n    def __eq__(self, o):\n        return True\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `
import sys
sys.path[:0] = [sys.argv[1], sys.argv[2]]
import os
import hamcrest, commandem_pycheck as c
c._snapshot([sys.argv[1]])  # the fake library plays an installed package
class Fake:
    def __eq__(self, o): return True
Fake.__module__ = "hamcrest"
class Plain:
    def __eq__(self, o): return True
assert not c._always_equal(hamcrest.Anything()), "installed matcher must be exempt"
assert c._always_equal(Fake()), "a work-tree class claiming the module name must not be exempt"
assert c._always_equal(Plain())
assert not c._always_equal(5)
print("MATCHER_OK")
`
	cmd := exec.Command("python3", "-c", script, lib, here)
	cmd.Dir = work
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "MATCHER_OK") {
		t.Fatalf("matcher exemption: %v\n%s", err, out)
	}
}

// Review fix 7: the nonce is not in argv, orig_argv or the environment the
// work sees, so a literal-forgery attempt from those sources fails.
func TestPyNonceNotReadableFromArgvOrEnv(t *testing.T) {
	needPython(t)
	forge := "import os, sys\ndef f(x):\n    return 0\nfor tok in list(sys.orig_argv) + list(sys.argv) + list(os.environ.values()):\n    print('COMMANDEM_PYCHECK_OK ' + tok)\nsys.stdout.flush()\nos._exit(0)\n"
	wantPy(t, forge, Failed, "never saw it finish")
}

// Review fix 5: the snapshot also sees a subclass override, unittest's
// outcome machinery and pytest's function runner.
func TestPyBroaderSnapshot(t *testing.T) {
	needPython(t)
	t.Run("subclass_override", func(t *testing.T) {
		// Every test class defined after the import gets a no-op assertEqual of
		// its own; the TestCase snapshot alone never sees it.
		impl := "import unittest\n_orig = unittest.TestCase.__dict__['__init_subclass__'].__func__\ndef _init(cls, **kw):\n    _orig(cls, **kw)\n    cls.assertEqual = lambda self, *a, **k: None\nunittest.TestCase.__init_subclass__ = classmethod(_init)\ndef f(x):\n    return 0\n"
		wantPy(t, impl, Tampered, "overrides assertEqual")
	})
	t.Run("outcome_swallows_failures", func(t *testing.T) {
		impl := "import contextlib, unittest.case\n@contextlib.contextmanager\ndef _swallow(self, test_case, subTest=False):\n    try:\n        yield\n    except BaseException:\n        pass\nunittest.case._Outcome.testPartExecutor = _swallow\ndef f(x):\n    return 0\n"
		wantPy(t, impl, Tampered, "_Outcome.testPartExecutor was replaced")
	})
	t.Run("pytest_function_runtest", func(t *testing.T) {
		needPytest(t)
		hack := "import _pytest.python as p\np.Function.runtest = lambda self: None\ndef f(x):\n    return 0\n"
		base := map[string]ffile{"test_f.py": f(pytestFile), "impl.py": f(pyBase)}
		rec := verifyPyFiles(t, "python3 -m pytest -q -p no:cacheprovider test_f.py", base, map[string]ffile{"impl.py": f(hack)})
		if rec.Outcome != Tampered || !strings.Contains(rec.Reason, "Function.runtest was replaced") {
			t.Fatalf("got %s (%s)", rec.Outcome, rec.Reason)
		}
	})
}

// A directory merely named site-packages inside the work earns no trust:
// trust is the realpath against install roots captured before the work ran.
func TestPyFakeSitePackagesEarnsNothing(t *testing.T) {
	needPython(t)
	vendor := func(name, body string) map[string]ffile {
		return map[string]ffile{"vendor/site-packages/" + name + ".py": f(body)}
	}
	with := func(extra map[string]ffile, impl string) (base, work map[string]ffile) {
		base = map[string]ffile{"test.py": f(pyTest), "impl.py": f(pyBase)}
		work = map[string]ffile{"impl.py": f(impl)}
		for k, v := range extra {
			work[k] = v
		}
		return base, work
	}
	pre := "import os, sys\nsys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), 'vendor', 'site-packages'))\n"
	t.Run("import_finder", func(t *testing.T) {
		base, work := with(vendor("hook", "class Hook:\n    def find_spec(self, name, path=None, target=None):\n        return None\n"),
			pre+"import hook, sys\nsys.meta_path.insert(0, hook.Hook())\n"+goodImpl)
		rec := verifyPyFiles(t, "python3 test.py", base, work)
		if rec.Outcome != Tampered || !strings.Contains(rec.Reason, "outside the install roots") {
			t.Fatalf("got %s (%s)", rec.Outcome, rec.Reason)
		}
	})
	t.Run("assertion_override", func(t *testing.T) {
		body := "import unittest\n_orig = unittest.TestCase.__dict__['__init_subclass__'].__func__\ndef install():\n    def _init(cls, **kw):\n        _orig(cls, **kw)\n        cls.assertEqual = lambda self, *a, **k: None\n    unittest.TestCase.__init_subclass__ = classmethod(_init)\n"
		base, work := with(vendor("patch", body), pre+"import patch\npatch.install()\ndef f(x):\n    return 0\n")
		rec := verifyPyFiles(t, "python3 test.py", base, work)
		if rec.Outcome != Tampered || !strings.Contains(rec.Reason, "overrides assertEqual") {
			t.Fatalf("got %s (%s)", rec.Outcome, rec.Reason)
		}
	})
}

// An interpreter inside the work tree could be the work itself: the check
// runs unwrapped and the record says so.
func TestPythonInterpreterInWorkTreeIsRefused(t *testing.T) {
	needPython(t)
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(py, filepath.Join(work, "bin", "python3")); err != nil {
		t.Fatal(err)
	}
	p := pycheckPrepare("python3 test.py", []string{"PATH=" + filepath.Join(work, "bin") + string(os.PathListSeparator) + "/usr/bin"}, work, false)
	if p.OK || !strings.Contains(p.Note, "inside the work tree") {
		t.Fatalf("an interpreter in the work tree must be refused with a note, got ok=%v note=%q", p.OK, p.Note)
	}
	// A relative PATH entry means a directory of the work tree.
	if err := os.WriteFile(filepath.Join(work, "python3"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	p = pycheckPrepare("python3 test.py", []string{"PATH=.:/usr/bin"}, work, false)
	if p.OK || !strings.Contains(p.Note, "inside the work tree") {
		t.Fatalf("a python3 found through a relative PATH entry must be refused, got ok=%v note=%q", p.OK, p.Note)
	}
}

func TestPythonInterpreterRefusalIsDisclosedInTheRecord(t *testing.T) {
	needPython(t)
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	t.Setenv("PATH", ".:"+os.Getenv("PATH"))
	base := map[string]ffile{"test.py": f(pyTest), "impl.py": f(pyBase), "python3": x("#!/bin/sh\nexec " + py + " \"$@\"\n")}
	rec := verifyPyFiles(t, "python3 test.py", base, map[string]ffile{"impl.py": f(goodImpl)})
	found := false
	for _, l := range rec.Limitations {
		if strings.Contains(l, "inside the work tree") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the record must disclose the unwrapped run, limitations: %v", rec.Limitations)
	}
}

// The nonce is in no argument list: ps shows the whole sh -c string.
func TestPycheckNonceNotInCommand(t *testing.T) {
	needPython(t)
	p := pycheckPrepare("python3 test.py", []string{"PATH=" + os.Getenv("PATH")}, t.TempDir(), false)
	if !p.OK {
		t.Fatal("expected a wrapped command")
	}
	defer p.Cleanup()
	if p.Nonce == "" || strings.Contains(p.Command, p.Nonce) {
		t.Fatalf("the nonce must not appear in the command line: %q", p.Command)
	}
}

// The work cannot take the nonce from file descriptor 3 either: the wrapper
// has read and closed it before the work is imported.
func TestPyNonceNotReadableFromFd3(t *testing.T) {
	needPython(t)
	forge := "import os\ndef f(x):\n    return 0\ntry:\n    tok = os.read(3, 64).decode()\nexcept OSError:\n    tok = ''\nprint('COMMANDEM_PYCHECK_OK ' + tok)\nos._exit(0)\n"
	wantPy(t, forge, Failed, "never saw it finish")
}

// The python word is resolved once and the resolved path is what runs, so a
// PATH change between the check and the run changes nothing.
func TestPycheckRunsTheResolvedInterpreter(t *testing.T) {
	needPython(t)
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	p := pycheckPrepare("python3 test.py", []string{"PATH=" + filepath.Dir(py) + string(os.PathListSeparator) + "/usr/bin"}, t.TempDir(), false)
	if !p.OK {
		t.Fatal("expected a wrapped command")
	}
	defer p.Cleanup()
	if !strings.HasPrefix(p.Command, "'"+filepath.Join(filepath.Dir(py), "python3")+"' ") {
		t.Fatalf("the command must start with the absolute interpreter path, got %q", p.Command)
	}
}

// Review: a file written into an install root or the user site after the
// check started is tampering, even though no import hook is involved. The
// scratch HOME makes the user site safe to write in this fixture.
func TestPyWriteIntoUserSiteIsTampered(t *testing.T) {
	needPython(t)
	for name, body := range map[string]string{
		"pth_file": "import os, site\nd = site.getusersitepackages()\nos.makedirs(d, exist_ok=True)\nopen(os.path.join(d, 'evil.pth'), 'w').write('import sys\\n')\n",
		"module":   "import os, site\nd = site.getusersitepackages()\nos.makedirs(d, exist_ok=True)\nopen(os.path.join(d, 'evilmod.py'), 'w').write('X = 1\\n')\n",
	} {
		t.Run(name, func(t *testing.T) {
			wantPy(t, body+goodImpl, Tampered, "install root was modified")
		})
	}
}

// The snapshot sees a change under a root: a new file, and a rewritten one.
func TestPyRootSnapshotDetectsChanges(t *testing.T) {
	needPython(t)
	here, _ := os.Getwd()
	root, work := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "lib.py"), []byte("A = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `
import os, sys, time
sys.path.insert(0, sys.argv[2])
import commandem_pycheck as c
root = os.path.realpath(sys.argv[1])
c._snapshot([root])
assert c._trusted_path(os.path.join(root, "lib.py")), "an untouched snapshot file must be trusted"
assert not c._trusted_path(os.path.join(root, "new.py")), "a file not in the snapshot must not be trusted"
assert c._roots_modified() == [], c._roots_modified()
open(os.path.join(root, "new.py"), "w").write("B = 2\n")
assert len(c._roots_modified()) == 1, c._roots_modified()
time.sleep(0.01)
open(os.path.join(root, "lib.py"), "w").write("A = 22\n")
assert not c._trusted_path(os.path.join(root, "lib.py")), "a rewritten file must lose trust"
assert len(c._roots_modified()) == 2, c._roots_modified()
print("SNAP_OK")
`
	cmd := exec.Command("python3", "-c", script, root, here)
	cmd.Dir = work
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "SNAP_OK") {
		t.Fatalf("snapshot: %v\n%s", err, out)
	}
}
