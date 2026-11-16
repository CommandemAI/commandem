#!/usr/bin/env python3
"""Pure controls for cap resolution; no Go tool or owner state is reached."""

import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from go_package_jobs import resolve_package_jobs


class PackageJobsTests(unittest.TestCase):
    def test_default_and_explicit_cap(self):
        for env, want in (({}, 4), ({"COMMANDEM_GO_JOBS": ""}, 4),
                          ({"COMMANDEM_GO_JOBS": "8"}, 8)):
            with self.subTest(env=env):
                self.assertEqual(resolve_package_jobs(env), want)
        with patch.dict(os.environ, {"COMMANDEM_GO_JOBS": "8", "GOFLAGS": ""}, clear=True):
            self.assertEqual(resolve_package_jobs(), 8)

    def test_lower_goflags_caps_and_repeated_minimum(self):
        for flags in ("-p=1", "-p 1", "-p=8 -p 1 -p=3", "-p='1'"):
            with self.subTest(flags=flags):
                self.assertEqual(resolve_package_jobs({"COMMANDEM_GO_JOBS": "8", "GOFLAGS": flags}), 1)
        self.assertEqual(resolve_package_jobs({"GOFLAGS": "-p=8"}), 4)

    def test_invalid_requested_caps_name_setting(self):
        for value in ("0", "-1", "+1", "1.0", "1_0", " 4", "4 ", "１２", "١", "$(touch ignored)"):
            with self.subTest(value=value):
                with self.assertRaisesRegex(ValueError, "COMMANDEM_GO_JOBS"):
                    resolve_package_jobs({"COMMANDEM_GO_JOBS": value})

    def test_invalid_goflags_fail_closed(self):
        for flags in ("-p", "-p=", "-p 0", "-p=-1", "-p=foo", "-p=１", "-p8",
                      "--p=1", "--p 1", "-p=1=2", "-p -tags=owned", "-tags='unterminated",
                      "-p='$(touch ignored)'", "-p=1;touch ignored"):
            with self.subTest(flags=flags):
                with self.assertRaisesRegex(ValueError, "GOFLAGS"):
                    resolve_package_jobs({"GOFLAGS": flags})

    def test_legitimate_other_flags_and_environment_stay_unchanged(self):
        env = {"COMMANDEM_GO_JOBS": "8",
               "GOFLAGS": "-pgo=auto -pkgdir='/owned build/cache' -parallel=7 -tags=owned -p=2",
               "UNRELATED": "owned"}
        before = dict(env)
        self.assertEqual(resolve_package_jobs(env), 2)
        self.assertEqual(env, before)
        invalid = {"COMMANDEM_GO_JOBS": "0", "GOFLAGS": "-p=2"}
        before = dict(invalid)
        with self.assertRaises(ValueError):
            resolve_package_jobs(invalid)
        self.assertEqual(invalid, before)

    def test_quoted_shell_text_is_never_evaluated(self):
        with tempfile.TemporaryDirectory() as directory:
            marker = Path(directory) / "owned-marker"
            payload = "$(touch {})".format(marker)
            env = {"GOFLAGS": "-tags='{}' -p=1".format(payload)}
            self.assertEqual(resolve_package_jobs(env), 1)
            with self.assertRaisesRegex(ValueError, "GOFLAGS"):
                resolve_package_jobs({"GOFLAGS": "-p='{}'".format(payload)})
            self.assertFalse(marker.exists())


if __name__ == "__main__":
    unittest.main()
