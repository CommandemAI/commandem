#!/usr/bin/env python3
import os, subprocess, sys, tempfile, unittest
G = os.path.join(os.path.dirname(os.path.abspath(__file__)), "check_grammar_probe_files.py")
def run(root): return subprocess.run([sys.executable, G, root], capture_output=True, text=True)
def mk(root, probes=True, cd=True):
    for rel in ("menubar/src/scanner.c", "menubar/LanguageSupport/src/scanner.c"):
        if probes:
            os.makedirs(os.path.dirname(os.path.join(root, rel)), exist_ok=True)
            open(os.path.join(root, rel), "w").write("typedef int commandem_grammar_scanner_probe;\n")
    os.makedirs(os.path.join(root, "menubar"), exist_ok=True)
    open(os.path.join(root, "menubar/swiftpm.sh"), "w").write('PACKAGE_DIR=x\n' + ('cd "${PACKAGE_DIR}"\n' if cd else ''))
class Guard(unittest.TestCase):
    def test_passes_when_present_and_fails_when_any_piece_goes_missing(self):
        with tempfile.TemporaryDirectory() as t:
            mk(t); self.assertEqual(run(t).returncode, 0)
        with tempfile.TemporaryDirectory() as t:
            mk(t, probes=False); self.assertEqual(run(t).returncode, 1)
        with tempfile.TemporaryDirectory() as t:
            mk(t); os.remove(os.path.join(t, "menubar/LanguageSupport/src/scanner.c")); self.assertEqual(run(t).returncode, 1)
        with tempfile.TemporaryDirectory() as t:
            mk(t, cd=False); self.assertEqual(run(t).returncode, 1)
    def test_the_real_tree_passes(self):
        self.assertEqual(run(os.path.join(os.path.dirname(G), "..")).returncode, 0)
if __name__ == "__main__": unittest.main()
