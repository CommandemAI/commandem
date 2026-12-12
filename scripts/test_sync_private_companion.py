"""Tests for sync-private-companion.py with temp public and companion roots."""
import contextlib, hashlib, importlib.util, io, json, os, shutil, subprocess, tempfile, unittest
from unittest import mock
from pathlib import Path

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("spc", HERE / "sync-private-companion.py")
spc = importlib.util.module_from_spec(spec); spec.loader.exec_module(spc)

def tree(root):
    out = {}
    for d, dirs, fs in os.walk(root):
        dirs[:] = [x for x in dirs if x != ".git"]
        for f in fs:
            p = Path(d) / f
            out[str(p.relative_to(root))] = (hashlib.sha256(p.read_bytes()).hexdigest() if not p.is_symlink() else "link")
    return out

class SyncTests(unittest.TestCase):
    def setUp(self):
        t = tempfile.TemporaryDirectory(); self.addCleanup(t.cleanup)
        self.root = Path(t.name)
        self.pub = self.root / "pub"; self.comp = self.root / "comp"; self.out = self.root / "outside"
        for d in (self.pub, self.comp, self.out): d.mkdir()
        self.w(self.pub, ".commandem/roadmap/missions/m-1.toml", "plan\n")
        self.w(self.pub, "orchestration/a.md", "note\n")
        self.w(self.pub, "docs/architecture/DECISIONS.md", "log\n")
        self.w(self.pub, "docs/data-vakra-1.jsonl", "{}\n")
        self.w(self.pub, "docs/guide.md", "public\n")       # not private-only
        self.w(self.pub, "main.go", "package main\n")      # not private-only
        (self.out / "secret.txt").write_text("outside secret\n")
        subprocess.run(["git", "init", "-q", str(self.pub)], check=True)

    def w(self, root, rel, text):
        p = root / rel; p.parent.mkdir(parents=True, exist_ok=True); p.write_text(text)

    def run_sp(self, *extra, direction="collect"):
        buf, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(buf), contextlib.redirect_stderr(err):
            rc = spc.main(["--public", str(self.pub), "--companion", str(self.comp), "--direction", direction, *extra])
        return rc, buf.getvalue(), err.getvalue()

    def test_dry_run_writes_nothing(self):
        before = (tree(self.pub), tree(self.comp))
        rc, out, _ = self.run_sp()
        self.assertEqual(rc, 0)
        self.assertEqual((tree(self.pub), tree(self.comp)), before)
        self.assertIn("dry run", out)
        self.assertIn(hashlib.sha256(b"plan\n").hexdigest(), out)  # manifest still printed

    def test_apply_collect_copies_only_private_only_files(self):
        rc, out, _ = self.run_sp("--apply")
        self.assertEqual(rc, 0)
        t = tree(self.comp)
        self.assertEqual(set(t), {
            "commandem/roadmap/missions/m-1.toml", "commandem/orchestration/a.md",
            "commandem/decisions/DECISIONS.md", "commandem/research-drafts/docs/data-vakra-1.jsonl"})
        self.assertNotIn("guide.md", out); self.assertNotIn("main.go", out)

    def test_round_trip_place_restores_same_relative_paths(self):
        self.run_sp("--apply")
        before = tree(self.pub)
        for rel in [".commandem/roadmap/missions/m-1.toml", "orchestration/a.md",
                    "docs/architecture/DECISIONS.md", "docs/data-vakra-1.jsonl"]:
            (self.pub / rel).unlink()
        rc, _, _ = self.run_sp("--apply", direction="place")
        self.assertEqual(rc, 0)
        self.assertEqual(tree(self.pub), before)

    def test_place_never_writes_unmapped_companion_file_into_public(self):
        self.w(self.comp, "commandem/docs/guide.md", "wrong place\n")
        self.w(self.comp, "commandem/README.md", "x\n")
        self.w(self.comp, "commandem/roadmap/missions/m-2.toml", "ok\n")
        before = tree(self.pub)
        rc, out, err = self.run_sp("--apply", direction="place")
        self.assertEqual(rc, 0)
        after = tree(self.pub)
        self.assertEqual(set(after) - set(before), {".commandem/roadmap/missions/m-2.toml"})
        self.assertEqual(after["docs/guide.md"], before["docs/guide.md"])
        self.assertIn("unmapped", out + err)

    def test_junk_files_and_cache_dirs_are_never_collected(self):
        self.w(self.pub, "orchestration/.DS_Store", "junk")
        self.w(self.pub, "orchestration/x.pyc", "junk")
        self.w(self.pub, "orchestration/__pycache__/y.cpython-314.pyc", "junk")
        self.w(self.pub, "orchestration/.pytest_cache/README.md", "junk")
        rc, out, _ = self.run_sp("--apply")
        self.assertEqual(rc, 0)
        self.assertEqual({p for p in tree(self.comp) if "orchestration" in p},
                         {"commandem/orchestration/a.md"})

    def test_symlink_source_is_refused_not_followed(self):
        os.symlink(self.out / "secret.txt", self.pub / "orchestration/leak.md")
        rc, out, err = self.run_sp("--apply")
        self.assertNotEqual(rc, 0)
        self.assertNotIn("commandem/orchestration/leak.md", tree(self.comp))
        self.assertNotIn("outside secret", "".join(p.read_text() for p in self.comp.rglob("*") if p.is_file()))

    def test_symlinked_source_dir_is_not_walked(self):
        (self.pub / "orchestration").rename(self.pub / "orch-real")
        os.symlink(self.out, self.pub / "orchestration")
        rc, _, _ = self.run_sp("--apply")
        self.assertNotIn("commandem/orchestration/secret.txt", tree(self.comp))

    def test_symlinked_destination_dir_is_refused(self):
        (self.comp / "commandem").mkdir()
        os.symlink(self.out, self.comp / "commandem/roadmap")
        rc, _, _ = self.run_sp("--apply")
        self.assertNotEqual(rc, 0)
        self.assertEqual(sorted(p.name for p in self.out.iterdir()), ["secret.txt"])

    def test_safe_join_refuses_traversal_and_absolute(self):
        for bad in ["../x", "a/../../x", "/etc/passwd", "a\0b", ""]:
            with self.assertRaises(spc.Refuse, msg=bad):
                spc.safe_join(self.pub, bad)
        self.assertEqual(spc.safe_join(self.pub, "a/b.txt"), self.pub.resolve() / "a/b.txt")

    def test_differing_destination_is_a_conflict_and_kept(self):
        self.w(self.comp, "commandem/orchestration/a.md", "different\n")
        rc, out, _ = self.run_sp("--apply")
        self.assertNotEqual(rc, 0)
        self.assertIn("conflict", out)
        self.assertEqual((self.comp / "commandem/orchestration/a.md").read_text(), "different\n")
        rc, _, _ = self.run_sp("--apply", "--overwrite")
        self.assertEqual(rc, 0)
        self.assertEqual((self.comp / "commandem/orchestration/a.md").read_text(), "note\n")

    def load_ep(self):
        spec2 = importlib.util.spec_from_file_location("ep", HERE / "export-public.py")
        ep = importlib.util.module_from_spec(spec2); spec2.loader.exec_module(ep)
        return ep

    def test_rules_are_reversible_and_unrelated_paths_unmapped(self):
        for p, c in spc.RULES:
            self.assertEqual(spc.to_public(spc.to_companion(p + "x" if p.endswith("/") else p)),
                             p + "x" if p.endswith("/") else p)
        self.assertIsNone(spc.to_companion("docs/guide.md"))
        self.assertIsNone(spc.to_public("docs/guide.md"))

    def test_parity_with_export_tool_passes_on_the_real_tool(self):
        self.assertEqual(spc.parity_gaps(self.load_ep()), [])

    def test_parity_fails_on_planted_exclusions(self):
        ep = self.load_ep()
        ep.EXCLUDE_PREFIXES = ep.EXCLUDE_PREFIXES + ["planted/"]
        self.assertTrue(any("planted/" in g for g in spc.parity_gaps(ep)))
        ep = self.load_ep(); ep.EXCLUDE_EXACT = ep.EXCLUDE_EXACT + ["planted-name"]
        self.assertTrue(any("planted-name" in g for g in spc.parity_gaps(ep)))
        ep = self.load_ep(); ep.BINARY_EXT = ep.BINARY_EXT + (".planted",)
        self.assertTrue(any(".planted" in g for g in spc.parity_gaps(ep)))

    def test_single_file_rules_match_exact_names_only(self):
        self.assertIsNone(spc.to_companion("RENAME.md.bak"))
        self.assertIsNone(spc.to_companion("docs/architecture/DECISIONS.md.old"))
        self.assertEqual(spc.to_companion("RENAME.md"), "decisions/RENAME.md")
        self.assertEqual(spc.to_companion("docs/data-vakra-x.jsonl"), "research-drafts/docs/data-vakra-x.jsonl")

    def test_place_apply_writes_exclude_entries_and_dry_run_does_not(self):
        self.run_sp("--apply")
        ex = Path(subprocess.run(["git", "-C", str(self.pub), "rev-parse", "--git-path", "info/exclude"],
                                 capture_output=True, text=True, check=True).stdout.strip())
        ex = ex if ex.is_absolute() else self.pub / ex
        before = ex.read_text() if ex.exists() else ""
        rc, out, _ = self.run_sp(direction="place")
        self.assertEqual((ex.read_text() if ex.exists() else ""), before)
        self.assertIn("exclude", out)
        rc, _, _ = self.run_sp("--apply", direction="place")
        self.assertEqual(rc, 0)
        lines = ex.read_text().splitlines()
        for p, _c in spc.RULES:
            self.assertIn(spc.exclude_line(p), lines)

    def test_place_apply_refuses_when_public_root_is_not_a_git_repo(self):
        self.run_sp("--apply")
        shutil.rmtree(self.pub / ".git")
        rc, _, err = self.run_sp("--apply", direction="place")
        self.assertNotEqual(rc, 0)
        self.assertIn("git", err)

    def test_per_file_oserror_is_counted_and_exit_nonzero(self):
        real = spc.write_atomic
        def flaky(sp, dp, *a, **k):
            if dp.name == "a.md":
                raise OSError("disk full")
            return real(sp, dp, *a, **k)
        with mock.patch.object(spc, "write_atomic", flaky):
            rc, out, _ = self.run_sp("--apply")
        self.assertNotEqual(rc, 0)
        self.assertIn("1 failed", out)
        self.assertIn("3 written", out)
        self.assertTrue((self.comp / "commandem/roadmap/missions/m-1.toml").exists())

    def test_windows_is_refused(self):
        with mock.patch.object(spc, "is_windows", lambda: True):
            rc, _, err = self.run_sp()
        self.assertEqual(rc, 2)
        self.assertIn("Windows", err)

    def test_overlap_uses_samefile_through_aliases(self):
        alias = self.root / "alias"
        os.symlink(self.pub, alias)
        buf = io.StringIO()
        with contextlib.redirect_stderr(buf), contextlib.redirect_stdout(io.StringIO()):
            rc = spc.main(["--public", str(self.pub), "--companion", str(alias / "sub")])
        self.assertEqual(rc, 2)
        (self.pub / "sub").mkdir()
        with contextlib.redirect_stderr(buf), contextlib.redirect_stdout(io.StringIO()):
            rc = spc.main(["--public", str(self.pub), "--companion", str(alias / "sub")])
        self.assertEqual(rc, 2)
        self.assertIn("overlap", buf.getvalue())

    def test_destination_swapped_for_symlink_before_replace_is_refused(self):
        real_copy = shutil.copyfileobj
        def swap(i, o, *a, **k):
            real_copy(i, o, *a, **k)
            d = self.comp / "commandem/orchestration"
            if d.exists() and not d.is_symlink():
                d.rename(self.comp / "commandem/orch-moved")
                os.symlink(self.out, d)
        with mock.patch.object(spc.shutil, "copyfileobj", swap):
            rc, out, _ = self.run_sp("--apply")
        self.assertNotEqual(rc, 0)
        self.assertEqual(sorted(p.name for p in self.out.iterdir()), ["secret.txt"])
        self.assertIn("failed", out)

if __name__ == "__main__":
    unittest.main()
