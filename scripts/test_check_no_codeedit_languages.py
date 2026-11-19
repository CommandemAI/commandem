#!/usr/bin/env python3
"""Fixture tests: the licence guard must be able to fail, and to pass."""
import os
import subprocess
import sys
import tempfile
import unittest

GUARD = os.path.join(os.path.dirname(os.path.abspath(__file__)), "check_no_codeedit_languages.py")


def run(*args):
    return subprocess.run([sys.executable, "-I", GUARD, *args], capture_output=True, text=True)


def write(path, data=b""):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as fh:
        fh.write(data)


class SourceGuard(unittest.TestCase):
    def test_clean_tree_passes_and_each_token_fails(self):
        with tempfile.TemporaryDirectory() as root:
            write(os.path.join(root, "menubar", "Package.swift"), b"// clean\n")
            write(os.path.join(root, "menubar", "Sources", "A.swift"), b"import SwiftUI\n")
            self.assertEqual(run("source", root).returncode, 0)
            for token in ("CodeEditLanguages", "CodeEditSymbols"):
                with self.subTest(token=token):
                    write(os.path.join(root, "menubar", "vendor", "X", "Y.swift"), f"import {token}\n".encode())
                    self.assertEqual(run("source", root).returncode, 1)
                    os.remove(os.path.join(root, "menubar", "vendor", "X", "Y.swift"))
            write(os.path.join(root, "menubar", "Package.resolved"), b'{"identity": "codeeditlanguages", "location": "https://github.com/CodeEditApp/CodeEditLanguages.git"}')
            self.assertEqual(run("source", root).returncode, 1)

    def test_empty_leftover_directory_is_ignored_but_one_with_files_fails(self):
        with tempfile.TemporaryDirectory() as root:
            write(os.path.join(root, "menubar", "Package.swift"), b"// clean\n")
            stub = os.path.join(root, "menubar", "vendor", "CodeEditSymbols")
            os.makedirs(os.path.join(stub, ".swiftpm"))
            self.assertEqual(run("source", root).returncode, 0)
            write(os.path.join(stub, "Package.swift"), b"// x\n")
            self.assertEqual(run("source", root).returncode, 1)


class AppGuard(unittest.TestCase):
    def test_bundle_name_and_binary_string_fail(self):
        with tempfile.TemporaryDirectory() as tmp:
            app = os.path.join(tmp, "T.app")
            write(os.path.join(app, "Contents", "MacOS", "T"), b"\xcf\xfa\xed\xfe plain binary")
            self.assertEqual(run("app", app).returncode, 0)
            write(os.path.join(app, "Contents", "Resources", "CodeEditLanguages_CodeEditLanguages.bundle", "x"))
            self.assertEqual(run("app", app).returncode, 1)
            os.system(f"rm -rf '{app}/Contents/Resources'")
            self.assertEqual(run("app", app).returncode, 0)
            write(os.path.join(app, "Contents", "MacOS", "T"), b"\xcf\xfa" + b"z" * 5000000 + b"CodeLanguages_Container")
            self.assertEqual(run("app", app).returncode, 1)


if __name__ == "__main__":
    unittest.main()
