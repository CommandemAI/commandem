"""Tests for sync-private-companion.py with temp public and companion roots."""
import contextlib, hashlib, importlib.util, io, json, os, tempfile, unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("spc", HERE / "sync-private-companion.py")
spc = importlib.util.module_from_spec(spec); spec.loader.exec_module(spc)

def tree(root):
    out = {}
    for d, _, fs in os.walk(root):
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

    def test_rules_cover_every_export_exclusion_and_are_reversible(self):
        spec2 = importlib.util.spec_from_file_location("ep", HERE / "export-public.py")
        ep = importlib.util.module_from_spec(spec2); spec2.loader.exec_module(ep)
        pubs = [p for p, _ in spc.RULES]
        for ex in ep.EXCLUDE_PREFIXES:
            if ex in spc.DROPPED:
                continue
            self.assertIn(ex, pubs, "export exclusion %s has no companion rule" % ex)
        for p, c in spc.RULES:
            self.assertEqual(spc.to_public(spc.to_companion(p + "x")), p + "x")
        self.assertIsNone(spc.to_companion("docs/guide.md"))
        self.assertIsNone(spc.to_public("docs/guide.md"))

if __name__ == "__main__":
    unittest.main()
