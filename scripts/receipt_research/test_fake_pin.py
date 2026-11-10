#!/usr/bin/env python3
"""Unpaid self-check: the pinned fake claude gate refuses a real/missing one."""
import os, sys, tempfile, unittest
from pathlib import Path
sys.path.insert(0, str(Path(__file__).resolve().parent))
import fake_pin


class FakePinTests(unittest.TestCase):
    def setUp(self):
        self.d = Path(tempfile.mkdtemp())
        self.fake = self.d / 'claude'
        self.src = '#!/usr/bin/env python3\nprint("fake")\n'
        self.fake.write_text(self.src)
        self.fake.chmod(0o700)
        self.env = {'COMMANDEM_CLAUDE_BIN': str(self.fake), 'PATH': '/usr/bin:/bin'}

    def test_accepts_the_fake(self):
        fake_pin.assert_pinned_fake(self.env, self.src)

    def test_refuses_missing_pin(self):
        with self.assertRaises(RuntimeError):
            fake_pin.assert_pinned_fake({'PATH': '/usr/bin'}, self.src)

    def test_refuses_missing_file(self):
        self.fake.unlink()
        with self.assertRaises(RuntimeError):
            fake_pin.assert_pinned_fake(self.env, self.src)

    def test_refuses_replaced_binary(self):
        self.fake.write_text('#!/bin/sh\nexec /opt/homebrew/bin/claude "$@"\n')
        with self.assertRaises(RuntimeError):
            fake_pin.assert_pinned_fake(self.env, self.src)

    def test_refuses_non_executable_and_symlink(self):
        self.fake.chmod(0o600)
        with self.assertRaises(RuntimeError):
            fake_pin.assert_pinned_fake(self.env, self.src)
        self.fake.chmod(0o700)
        link = self.d / 'link'
        link.symlink_to(self.fake)
        with self.assertRaises(RuntimeError):
            fake_pin.assert_pinned_fake(dict(self.env, COMMANDEM_CLAUDE_BIN=str(link)), self.src)

    def test_refuses_path_with_homebrew(self):
        with self.assertRaises(RuntimeError):
            fake_pin.assert_pinned_fake(dict(self.env, PATH='/opt/homebrew/bin:/usr/bin'), self.src)


if __name__ == '__main__':
    unittest.main()
