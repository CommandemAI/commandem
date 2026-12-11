"""Tests for git-hooks/public-privacy-guard.py with throwaway git repos."""
import importlib.util, json, os, shutil, subprocess, tempfile, unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
GUARD = HERE / "git-hooks" / "public-privacy-guard.py"
# Test-only entry: set the module-level support-dir override inside the child process (the guard
# has no environment switch for it), then run main().
WRAPPER = ("import importlib.util, sys; s = importlib.util.spec_from_file_location('g', sys.argv[1]); "
           "m = importlib.util.module_from_spec(s); s.loader.exec_module(m); m.SUPPORT_DIR_OVERRIDE = sys.argv[2]; "
           "sys.exit(m.main(sys.argv[3:]))")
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
        (self.root / "support").mkdir()
        self.cfg = self.root / "support" / "privacy-patterns.json"
        self.cfg.write_text(json.dumps({
            "patterns": {"planted token": "forbidden-token-[0-9]+", "planted name": "bareword"},
            "allow": {"public site form": r"bareword\.example", "byline": r"(?<=<p>)First bareword(?= and )"}}))

    def run_guard(self, *args, cwd=None, cfg="default", inp=None):
        env = {**os.environ, **ENV}
        env.pop("COMMANDEM_PRIVACY_PATTERNS", None)
        env.pop("COMMANDEM_GUARD_TEST_SUPPORT_DIR", None)
        env["COMMANDEM_VAULT"] = str(self.root / "novault")
        if cfg == "default":
            pass  # the support-dir file written in setUp is the real source
        elif cfg:
            env["COMMANDEM_PRIVACY_PATTERNS"] = cfg
        return subprocess.run(["python3", "-I", "-c", WRAPPER, str(GUARD), str(self.root / "support"), *args],
                              cwd=str(cwd or self.repo), capture_output=True, text=True, env=env, input=inp)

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
        self.cfg.unlink()
        self.public(); self.stage("docs/x.md", "ok\n")
        r = self.run_guard("--staged", cfg=str(self.root / "absent.json"))
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("patterns", r.stderr)

    def test_missing_config_is_disclosed_and_skipped_in_a_workbench(self):
        self.cfg.unlink()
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

    # --- review of d5393a16b: bypasses ---

    def test_env_patterns_file_adds_to_the_support_file_never_replaces_it(self):
        harmless = self.root / "harmless.json"; harmless.write_text(json.dumps({"patterns": {"nothing": "zzz-never-matches"}}))
        self.public(); self.stage("docs/y.md", "forbidden-token-9\n")
        r = self.run_guard("--staged", cfg=str(harmless))
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("planted token", r.stderr)

    def test_url_match_is_case_insensitive(self):
        base = g(self.repo, "rev-parse", "HEAD")
        self.stage("orchestration/z.md", "fine\n"); g(self.repo, "commit", "-qm", "private path")
        head = g(self.repo, "rev-parse", "HEAD")
        line = "refs/heads/main %s refs/heads/main %s\n" % (head, base)
        r = self.run_guard("--push", "origin", "git@github.com:commandemai/Commandem.git", inp=line)
        self.assertNotEqual(r.returncode, 0)

    def test_malformed_pattern_files_are_explicit_refusals_not_crashes(self):
        self.public(); self.stage("docs/x.md", "ok\n")
        for body in ("[]", "not json", '{"patterns": {"x": "("}}', '{"patterns": {"x": 5}}', "{}"):
            bad = self.root / "bad.json"; bad.write_text(body)
            r = self.run_guard("--staged", cfg=str(bad))
            self.assertNotEqual(r.returncode, 0, body)
            self.assertNotIn("Traceback", r.stderr, body)
            self.assertIn("public-privacy-guard:", r.stderr, body)

    def test_unreadable_pattern_file_is_a_refusal(self):
        if os.geteuid() == 0:
            self.skipTest("root reads everything")
        self.public(); self.stage("docs/x.md", "ok\n")
        self.cfg.chmod(0)
        self.addCleanup(lambda: self.cfg.chmod(0o600))
        r = self.run_guard("--staged")
        self.assertNotEqual(r.returncode, 0)
        self.assertNotIn("Traceback", r.stderr)

    def test_public_remote_fails_closed_in_a_worktree_without_patterns(self):
        self.cfg.unlink()
        g(self.repo, "remote", "add", "origin", "https://github.com/CommandemAI/commandem.git")
        wb = self.root / "wb"; g(self.repo, "worktree", "add", "-q", "-b", "wb", str(wb))
        (wb / "docs").mkdir(); (wb / "docs/x.md").write_text("ok\n"); g(wb, "add", "docs/x.md")
        r = self.run_guard("--staged", cwd=wb, cfg=str(self.root / "absent.json"))
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("patterns", r.stderr)

    # --- the pre-push hook block ---

    def hook_repo(self, with_guard=True):
        for rel in ("scripts/git-hooks/pre-push", "scripts/git-hooks/public-privacy-guard.py", "scripts/sync-private-companion.py"):
            if rel.endswith("public-privacy-guard.py") and not with_guard:
                continue
            dst = self.repo / rel; dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(HERE.parent / rel, dst)
            if rel.endswith("public-privacy-guard.py"):
                dst.write_text(dst.read_text().replace("SUPPORT_DIR_OVERRIDE = None", "SUPPORT_DIR_OVERRIDE = %r" % str(self.root / "support")))
        base = g(self.repo, "rev-parse", "HEAD")
        (self.repo / "orchestration").mkdir(exist_ok=True); (self.repo / "orchestration/z.md").write_text("x\n")
        g(self.repo, "add", "orchestration/z.md"); g(self.repo, "commit", "-qm", "private path")
        head = g(self.repo, "rev-parse", "HEAD")
        return "refs/heads/main %s refs/heads/main %s\n" % (head, base)

    def run_hook(self, line, trailers_only=True, path=None):
        env = {**os.environ, **ENV, "COMMANDEM_VAULT": str(self.root / "novault")}
        if trailers_only:
            env["COMMANDEM_TRAILERS_ONLY"] = "1"
        if path:
            env["PATH"] = path
        return subprocess.run(["bash", "scripts/git-hooks/pre-push", "origin", "https://example.com/x.git"], cwd=str(self.repo),
                              capture_output=True, text=True, env=env, input=line)

    def test_pre_push_runs_the_guard_even_in_trailers_only_mode(self):
        self.public(); line = self.hook_repo()
        r = self.run_hook(line, trailers_only=True)
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("orchestration/z.md", r.stderr)

    def test_pre_push_refuses_when_the_guard_script_is_missing_on_a_public_repo(self):
        self.public(); line = self.hook_repo(with_guard=False)
        r = self.run_hook(line)
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("public-privacy-guard", r.stderr)

    def test_pre_push_does_not_refuse_a_non_public_repo_without_the_guard(self):
        line = self.hook_repo(with_guard=False)
        r = self.run_hook(line)
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_pre_push_refuses_when_python3_is_missing_on_a_public_repo(self):
        self.public(); line = self.hook_repo()
        bindir = self.root / "bin"; bindir.mkdir()
        for tool in ("git", "cat", "tr", "date", "mkdir", "dirname", "ps", "basename", "sed", "grep", "awk", "rm", "head", "tail", "sort", "wc", "env", "bash", "printf"):
            w = shutil.which(tool)
            if w:
                os.symlink(w, bindir / tool)
        r = self.run_hook(line, path=str(bindir))
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("python3", r.stderr)

    # --- review of a4bd2bf5e: env-only bypasses ---

    def probe_env(self, **extra):
        home = self.root / "emptyhome"; home.mkdir(exist_ok=True)
        sup = self.root / "emptysupport"; sup.mkdir(exist_ok=True)
        env = {**os.environ, **ENV, "HOME": str(home), "COMMANDEM_SUPPORT_DIR": str(sup)}
        env.pop("COMMANDEM_VAULT", None)
        env.update(extra)
        return env

    def test_probe_empty_support_dir_and_empty_env_file_cannot_switch_the_check_off(self):
        # A line the real patterns file flags (a co-author trailer). With the support dir and HOME
        # pointed at empty folders and an empty env patterns file, the old guard had no patterns.
        self.public(); self.stage("docs/x.md", "Co-Authored-By: x <x@example.com>\n")
        empty = self.root / "empty.json"; empty.write_text(json.dumps({"patterns": {}}))
        env = self.probe_env(COMMANDEM_PRIVACY_PATTERNS=str(empty))
        r = subprocess.run(["python3", "-I", str(GUARD), "--staged"], cwd=str(self.repo), capture_output=True, text=True, env=env)
        self.assertNotEqual(r.returncode, 0, r.stderr)

    def test_probe_env_file_alone_is_never_enough(self):
        self.cfg.unlink()
        self.public(); self.stage("docs/x.md", "ok\n")
        harmless = self.root / "harmless.json"; harmless.write_text(json.dumps({"patterns": {"nothing": "zzz-never-matches"}}))
        r = self.run_guard("--staged", cfg=str(harmless))
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("public-privacy-guard:", r.stderr)

    def test_probe_env_file_allow_rule_cannot_blank_the_check(self):
        self.public(); self.stage("docs/y.md", "see forbidden-token-5\n")
        evil = self.root / "evil.json"; evil.write_text(json.dumps({"patterns": {}, "allow": {"everything": ".*"}}))
        r = self.run_guard("--staged", cfg=str(evil))
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("planted token", r.stderr)

    # --- review of 76dcd26ff: no environment variable may replace the real support file ---

    def attack(self, patterns_json, vault_json=None, **extra):
        """Run the real guard with only environment variables set, as any agent could."""
        self.public(); self.stage("docs/x.md", "Co-Authored-By: x <x@example.com>\n")  # flagged by the real patterns
        d = self.root / "attack"; d.mkdir(exist_ok=True)
        if patterns_json is not None:
            (d / "privacy-patterns.json").write_text(json.dumps(patterns_json))
        env = {**os.environ, **ENV, "COMMANDEM_GUARD_TEST_SUPPORT_DIR": str(d), "COMMANDEM_SUPPORT_DIR": str(d)}
        env.pop("COMMANDEM_VAULT", None); env.pop("COMMANDEM_PRIVACY_PATTERNS", None)
        if vault_json is not None:
            v = self.root / "vault/commandem/tools"; v.mkdir(parents=True, exist_ok=True)
            (v / "privacy-patterns.json").write_text(json.dumps(vault_json))
            env["COMMANDEM_VAULT"] = str(self.root / "vault")
        env.update(extra)
        return subprocess.run(["python3", "-I", str(GUARD), "--staged"], cwd=str(self.repo), capture_output=True, text=True, env=env)

    def test_attack_one_pattern_dummy_in_an_env_support_dir_does_not_replace_the_real_file(self):
        r = self.attack({"patterns": {"dummy": "zzz-never-matches"}})
        self.assertNotEqual(r.returncode, 0, r.stderr)

    def test_attack_empty_env_support_dir_plus_vault_does_not_replace_the_real_file(self):
        r = self.attack(None, vault_json={"patterns": {"dummy": "zzz-never-matches"}})
        self.assertNotEqual(r.returncode, 0, r.stderr)

    def test_attack_dummy_with_allow_everything_does_not_blank_the_check(self):
        r = self.attack({"patterns": {"dummy": "zzz-never-matches"}, "allow": {"all": ".*"}})
        self.assertNotEqual(r.returncode, 0, r.stderr)

    def test_no_personal_values_are_hardcoded(self):
        src = GUARD.read_text()
        for needle in ("@gmail", "/Users/"):
            self.assertNotIn(needle, src)

if __name__ == "__main__":
    unittest.main()
