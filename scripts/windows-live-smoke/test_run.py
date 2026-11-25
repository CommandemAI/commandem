from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from run import fixture, verify_network


class IsolationTest(unittest.TestCase):
    def test_child_uses_only_fixture_roots_and_teardown_preserves_other_paths(self):
        keys = ("HOME", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "TMPDIR")
        with tempfile.TemporaryDirectory() as parent:
            outside = Path(parent) / "owner-canary"
            outside.mkdir()
            (outside / "witness").write_text("unchanged")
            inherited = dict.fromkeys(keys, str(outside))
            inherited["ANTHROPIC_API_KEY"] = "synthetic-canary"
            with patch.dict("os.environ", inherited), fixture("/fixture/fakeclaude", parent) as (root, env):
                child = """
from pathlib import Path
import os
import sys
assert 'ANTHROPIC_API_KEY' not in os.environ
for key in sys.argv[1:]:
    Path(os.environ[key], 'witness').write_text(key)
"""
                subprocess.run([sys.executable, "-I", "-c", child, *keys], cwd=root, env=env, check=True)
                for key in keys:
                    path = Path(env[key]).resolve()
                    self.assertTrue(path.is_relative_to(root))
                    self.assertTrue((path / "witness").is_file())
            self.assertFalse(root.exists())
            self.assertEqual(sorted(outside.iterdir()), [outside / "witness"])
            self.assertEqual((outside / "witness").read_text(), "unchanged")

    def test_public_interface_is_refused_before_start(self):
        from ipaddress import IPv4Address
        with patch("run.output") as output, self.assertRaisesRegex(ValueError, "dedicated VM bridge"):
            verify_network("en0", IPv4Address("192.168.1.1"), IPv4Address("192.168.1.2"))
        output.assert_not_called()


if __name__ == "__main__":
    unittest.main()
