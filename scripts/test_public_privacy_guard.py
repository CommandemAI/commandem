"""Tests for git-hooks/public-privacy-guard.py with throwaway git repos."""
import importlib.util, json, os, subprocess, tempfile, unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
GUARD = HERE / "git-hooks" / "public-privacy-guard.py"
ENV = {"GIT_AUTHOR_NAME": "x", "GIT_AUTHOR_EMAIL": "x@example.com", "GIT_COMMITTER_NAME": "x",
       "GIT_COMMITTER_EMAIL": "x@example.com", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null"}

def g(repo, *a, inp=None):
    return subprocess.run(["git", "-C", str(repo), *a], check=True, capture_output=True, text=True,
                          env={**os.environ, **ENV}, input=inp).stdout.strip()

class GuardTests(unittest.TestCase):
    def setUp(self):
        t = tempfile.TemporaryDirectory(); self.addCleanup(t.cleanup)
        self.root = Path(t.name)
        self.repo = self.root / "repo"
        subprocess.run(["git", "init", "-q", "-b", "main", str(self.repo)], check=True, env={**os.environ, **ENV})
        nohooks = self.root / "nohooks"; nohooks.mkdir()
        g(self.repo, "config", "core.hooksPath", str(nohooks))
        (self.repo / "README.md").write_text("hi\n"); g(self.repo, "add", "-A"); g(self.repo, "commit", "-qm", "init")
        self.cfg = self.root / "patterns.json"
        self.cfg.write_text(json.dumps({
            "patterns": {"planted token": "forbidden-token-[0-9]+", "planted name": "bareword"},
            "allow": {"public site form": r"bareword\.example", "byline": r"(?<=<p>)First bareword(?= and )"}}))

    def run_guard(self, *args, cwd=None, cfg="default", inp=None):
        env = {**os.environ, **ENV}
        env.pop("COMMANDEM_PRIVACY_PATTERNS", None)
        env["COMMANDEM_SUPPORT_DIR"] = str(self.root / "support")
        env["COMMANDEM_VAULT"] = str(self.root / "novault")
        if cfg == "default":
            env["COMMANDEM_PRIVACY_PATTERNS"] = str(self.cfg)
        elif cfg:
            env["COMMANDEM_PRIVACY_PATTERNS"] = cfg
        return subprocess.run(["python3", "-I", str(GUARD), *args], cwd=str(cwd or self.repo), capture_output=True,
                              text=True, env=env, input=inp)

    def stage(self, rel, text):
        p = self.repo / rel; p.parent.mkdir(parents=True, exist_ok=True); p.write_text(text); g(self.repo, "add", rel)

    def public(self):
        g(self.repo, "config", "commandem.public-guard", "true")

    def test_inactive_repo_passes_even_with_private_path_and_pattern(self):
        self.stage("orchestration/a.md", "forbidden-token-1\n")
        r = self.run_guard("--staged")
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_staged_private_rule_path_is_rejected(self):
        self.public(); self.stage("orchestration/a.md", "fine\n")
        r = self.run_guard("--staged")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("orchestration/a.md", r.stderr)

    def test_staged_pattern_hit_is_rejected_and_clean_passes(self):
        self.public(); self.stage("docs/x.md", "ok\n")
        self.assertEqual(self.run_guard("--staged").returncode, 0)
        self.stage("docs/y.md", "see forbidden-token-42 here\n")
        r = self.run_guard("--staged")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("planted token", r.stderr)
        self.assertNotIn("forbidden-token-42", r.stderr)  # never echoes the matched value

    def test_missing_config_fails_closed_in_primary(self):
        self.public(); self.stage("docs/x.md", "ok\n")
        r = self.run_guard("--staged", cfg=str(self.root / "absent.json"))
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("patterns", r.stderr)

    def test_missing_config_is_disclosed_and_skipped_in_a_workbench(self):
        self.public()
        wb = self.root / "wb"; g(self.repo, "worktree", "add", "-q", "-b", "wb", str(wb))
        (wb / "docs").mkdir(); (wb / "docs/x.md").write_text("ok\n"); g(wb, "add", "docs/x.md")
        r = self.run_guard("--staged", cwd=wb, cfg=str(self.root / "absent.json"))
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn("skipped", r.stderr)

    def test_push_range_checks_commits(self):
        self.public()
        base = g(self.repo, "rev-parse", "HEAD")
        self.stage("docs/y.md", "forbidden-token-7\n"); g(self.repo, "commit", "-qm", "bad")
        head = g(self.repo, "rev-parse", "HEAD")
        line = "refs/heads/main %s refs/heads/main %s\n" % (head, base)
        r = self.run_guard("--push", "origin", "https://example.com/x.git", inp=line)
        self.assertNotEqual(r.returncode, 0)
        self.stage("orchestration/z.md", "fine\n"); g(self.repo, "rm", "-q", "--cached", "docs/y.md")
        r2 = self.run_guard("--push", "origin", "https://example.com/x.git", inp="refs/heads/main %s refs/heads/main %s\n" % (base, base))
        self.assertEqual(r2.returncode, 0, r2.stderr)

    def test_push_to_public_url_activates_without_flag(self):
        base = g(self.repo, "rev-parse", "HEAD")
        self.stage("orchestration/z.md", "fine\n"); g(self.repo, "commit", "-qm", "private path")
        head = g(self.repo, "rev-parse", "HEAD")
        line = "refs/heads/main %s refs/heads/main %s\n" % (head, base)
        self.assertEqual(self.run_guard("--push", "origin", "https://example.com/other.git", inp=line).returncode, 0)
        r = self.run_guard("--push", "origin", "git@github.com:CommandemAI/commandem.git", inp=line)
        self.assertNotEqual(r.returncode, 0)

    def test_allow_rule_passes_the_public_form_only(self):
        self.public()
        self.stage("docs/a.md", "visit bareword.example today\n")
        self.assertEqual(self.run_guard("--staged").returncode, 0)
        self.stage("docs/b.md", "<p>First bareword and a tester</p>\n")
        self.assertEqual(self.run_guard("--staged").returncode, 0)

    def test_bare_name_still_fails_alone_and_beside_an_allowed_form(self):
        self.public()
        self.stage("docs/c.md", "the bareword said hi\n")
        r = self.run_guard("--staged")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("planted name", r.stderr)
        g(self.repo, "reset", "-q"); 
        self.stage("docs/d.md", "bareword.example and bareword together\n")
        self.assertNotEqual(self.run_guard("--staged").returncode, 0)
        g(self.repo, "reset", "-q")
        self.stage("docs/e.md", "First bareword said hi\n")  # byline form needs the <p> and 'and' context
        self.assertNotEqual(self.run_guard("--staged").returncode, 0)

    def test_no_personal_values_are_hardcoded(self):
        src = GUARD.read_text()
        for needle in ("@gmail", "/Users/"):
            self.assertNotIn(needle, src)

if __name__ == "__main__":
    unittest.main()
