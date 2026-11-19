#!/usr/bin/env python3
"""Fail if the tree-sitter scanner probe files, or the swiftpm.sh cd that makes them work, go missing.
See menubar/LanguageSupport/README.md. Usage: check_grammar_probe_files.py [ROOT]"""
import os
import sys

root = os.path.abspath(sys.argv[1]) if len(sys.argv) > 1 else os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
problems = []
for rel in ("menubar/src/scanner.c", "menubar/LanguageSupport/src/scanner.c"):
    path = os.path.join(root, rel)
    if not os.path.isfile(path):
        problems.append(f"{rel}: missing (grammar scanners would silently drop out; see menubar/LanguageSupport/README.md)")
    elif "commandem_grammar_scanner_probe" not in open(path).read():
        problems.append(f"{rel}: not the probe file")
sw = os.path.join(root, "menubar/swiftpm.sh")
if not os.path.isfile(sw) or 'cd "${PACKAGE_DIR}"' not in open(sw).read():
    problems.append('menubar/swiftpm.sh: must run SwiftPM from its package directory (cd "${PACKAGE_DIR}")')
for p in problems:
    print(p)
if problems:
    sys.exit(1)
print("ok: grammar scanner probe files present")
