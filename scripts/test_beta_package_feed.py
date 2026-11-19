"""scripts/beta-package.sh: the default appcast URL is the CommandemAI Releases feed.

Runs a copy of the script in a temp tree whose package-app.sh and
verify-package.sh are stubs that print the environment. Nothing is built,
signed or published. COMMANDEM_BETA_SCRIPT points a mutation check at a
deliberately broken copy.
"""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = Path(os.environ.get("COMMANDEM_BETA_SCRIPT", ROOT / "scripts/beta-package.sh"))
DEFAULT = "https://github.com/CommandemAI/commandem/releases/latest/download/appcast.xml"


def run(env_extra=None):
    with tempfile.TemporaryDirectory(prefix="cm-beta-") as folder:
        tree = Path(folder)
        (tree / "scripts").mkdir()
        shutil.copy(SCRIPT, tree / "scripts/beta-package.sh")
        (tree / "release").mkdir()
        (tree / "release/sparkle-public-ed-key").write_text("FIXTUREKEY=\n")
        stub = '#!/bin/sh\necho "FEED=$COMMANDEM_APPCAST_URL"\n'
        for name in ("package-app.sh", "verify-package.sh"):
            (tree / "scripts" / name).write_text(stub)
            (tree / "scripts" / name).chmod(0o755)
        env = {k: v for k, v in os.environ.items() if not k.startswith("COMMANDEM_")}
        env.update(env_extra or {})
        return subprocess.run(["/bin/bash", str(tree / "scripts/beta-package.sh"), "--skip-build"],
                              capture_output=True, text=True, env=env)


class BetaPackageFeedTests(unittest.TestCase):
    def test_default_feed_is_commandemai_releases(self):
        p = run()
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("FEED=" + DEFAULT, p.stdout)
        self.assertNotIn("invalid", p.stdout)

    def test_env_override_wins(self):
        p = run({"COMMANDEM_APPCAST_URL": "https://example.test/a.xml"})
        self.assertIn("FEED=https://example.test/a.xml", p.stdout)


if __name__ == "__main__":
    unittest.main()
