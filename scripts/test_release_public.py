#!/usr/bin/env python3
"""Real local export/staging controls. Fictional data; no model or network."""
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent.parent
MARKER = "FICTIONAL_IDENTITY_BLOCK_MARKER"


def tracked_paths():
    tracked = subprocess.run(["git", "-C", str(ROOT), "ls-files", "-z"],
                             capture_output=True, check=True).stdout
    return {os.fsdecode(raw) for raw in tracked.split(b"\0") if raw}


def export_membership(tracked):
    # The curated checkout withholds the private allow list. In that checkout
    # the Git index is the actual export, including any unexpected file.
    allow_path = "release/public-tree.allow"
    if allow_path not in tracked:
        return tracked.__contains__
    sys.path.append(str(ROOT / "scripts"))
    import release_public
    rules = release_public.load_allow(ROOT / allow_path)[0]
    return lambda name: release_public.allowed(name, rules)


class ReleaseFixture(unittest.TestCase):
    def setUp(self):
        self.folder = tempfile.TemporaryDirectory(prefix="release-export-test-")
        self.addCleanup(self.folder.cleanup)
        self.base = Path(self.folder.name)
        self.repo = self.base / "source"
        (self.repo / "scripts").mkdir(parents=True)
        for name in ("release-public.sh", "release_public.py"):
            shutil.copyfile(ROOT / "scripts" / name, self.repo / "scripts" / name)
        self.rules = self.base / "rules.txt"
        self.rules.write_text(MARKER + "==>example\n")
        self.rules.chmod(0o600)
        (self.repo / "README.md").write_text("Fictional export fixture.\n")
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "Fixture")
        self.git("config", "user.email", "fixture@users.noreply.github.com")
        self.commit()

    def git(self, *args, input=None):
        env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        env.update({"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.devnull})
        return subprocess.run(["git", "-c", "core.hooksPath=" + os.devnull,
                               "-C", str(self.repo), *args], env=env, input=input,
                              check=True, capture_output=True, timeout=20).stdout

    def commit(self, message="fixture"):
        self.git("add", "-f", "-A")
        self.git("commit", "-q", "-m", message)

    def run_gate(self, *args, env=None):
        # The real entry point runs against a new fixture repo, never the
        # owner's checkout, identity rules, installed binaries or accounts.
        result = subprocess.run(["sh", str(self.repo / "scripts/release-public.sh"),
                                 "--identity-rules", str(self.rules), *map(str, args)],
                                env=env, capture_output=True, text=True, timeout=30)
        self.assertEqual(result.stderr, "")
        self.assertNotIn(MARKER, result.stdout)
        return result.returncode, json.loads(result.stdout)


class ReleaseExportTests(ReleaseFixture):
    def test_known_good_and_private_byte_exact_fresh_stage(self):
        (self.repo / ".gitignore").write_text("retained.bin\n")
        (self.repo / ".gitattributes").write_text("*.txt text eol=lf\n")
        (self.repo / "retained.bin").write_bytes(b"\x00retained\xff")
        (self.repo / "raw.txt").write_bytes(b"two\r\nlines\r\n")
        self.commit()
        # Store a deliberately raw tracked CRLF blob even though attrs would
        # normalize git add; the source export must stay exactly that blob.
        blob = self.git("hash-object", "-w", "--stdin", input=b"two\r\nlines\r\n").strip()
        self.git("update-index", "--cacheinfo", "100644," + blob.decode() + ",raw.txt")
        self.git("commit", "-q", "-m", "raw fixture")
        # Keep the source clean under its local info attributes, while the
        # exported .gitattributes would normalize a fresh git-add workflow.
        (self.repo / ".git/info/attributes").write_text("raw.txt -text\n")
        (self.repo / "untracked.txt").write_text("must not ship")
        code, report = self.run_gate()
        self.assertEqual(code, 0, report)
        self.assertEqual(report["source"], self.git("rev-parse", "HEAD").decode().strip())
        self.assertEqual(report["archive_sha256"], hashlib.sha256(self.git("archive", "HEAD")).hexdigest())
        dest = self.base / "stage"
        code, report = self.run_gate("--stage", dest)
        self.assertEqual(code, 0, report)
        self.assertTrue(report["staged"])
        self.assertFalse(report["publication_performed"])
        self.assertEqual(dest.stat().st_mode & 0o777, 0o700)
        for path in ("retained.bin", "raw.txt", "README.md"):
            self.assertEqual((dest / path).read_bytes(), self.git("show", "HEAD:" + path))
            staged = subprocess.check_output(["git", "-C", str(dest), "show", "HEAD:" + path])
            self.assertEqual(staged, (dest / path).read_bytes())
        self.assertFalse((dest / "untracked.txt").exists())
        self.assertEqual(subprocess.check_output(["git", "-C", str(dest), "rev-list", "--count", "HEAD"]).strip(), b"1")
        self.assertEqual(subprocess.check_output(["git", "-C", str(dest), "remote"]).strip(), b"")
        self.assertEqual(subprocess.check_output(["git", "-C", str(dest), "tag"]).strip(), b"")

    def test_identity_control_red_without_content_leak(self):
        (self.repo / "README.md").write_text(MARKER.lower())
        self.commit()
        code, report = self.run_gate("--stage", self.base / "stage")
        self.assertEqual(code, 1)
        self.assertEqual(report["finding_counts"], {"identity": 1})
        self.assertFalse((self.base / "stage").exists())

    def test_secret_and_environment_controls_red(self):
        secret = "ghp_" + "z" * 36
        (self.repo / "config.txt").write_text(secret)
        (self.repo / ".env.production").write_text("fictional setting")
        self.commit()
        code, report = self.run_gate()
        self.assertEqual(code, 1)
        self.assertEqual(report["finding_counts"], {"credential_file": 1, "secret_pattern": 1})
        self.assertNotIn(secret, json.dumps(report))

    def test_dirty_source_cannot_scan_clean_worktree_and_export_bad_head(self):
        (self.repo / "README.md").write_text(MARKER)
        self.commit()
        (self.repo / "README.md").write_text("apparently safe replacement")
        code, report = self.run_gate("--stage", self.base / "stage")
        self.assertEqual((code, report["reason"]), (1, "tracked_source_dirty"))
        self.assertFalse((self.base / "stage").exists())

    def test_export_substitution_is_scanned(self):
        (self.repo / ".gitattributes").write_text("expanded.txt export-subst\n")
        (self.repo / "expanded.txt").write_text("$Format:%B$")
        self.commit(MARKER)
        code, report = self.run_gate()
        self.assertEqual(code, 1)
        self.assertEqual(report["finding_counts"], {"identity": 1})

    def test_missing_empty_and_malformed_rules_fail_closed(self):
        for value, reason in (("", "identity_rules_empty"), ("# comment\n", "identity_rules_empty"),
                              ("malformed", "identity_rules_malformed"), ("==>example", "identity_rules_malformed")):
            self.rules.write_text(value)
            code, report = self.run_gate()
            self.assertEqual((code, report["reason"]), (1, reason))
        self.rules.unlink()
        code, report = self.run_gate()
        self.assertEqual((code, report["reason"]), (1, "identity_rules_unreadable"))

    def test_git_failure_and_archival_tag_fail_closed(self):
        self.git("tag", "pre-public-rewrite")
        code, report = self.run_gate()
        self.assertEqual((code, report["reason"]), (1, "archival_tag_present"))
        self.git("tag", "-d", "pre-public-rewrite")
        env = dict(os.environ, GIT_EXEC_PATH="/nonexistent/fixture-git-core")
        # Empty PATH still supplies Python through an absolute local shim;
        # Git is genuinely missing, not a mocked successful empty scan.
        shim = self.base / "bin"
        shim.mkdir()
        (shim / "python3").symlink_to(shutil.which("python3"))
        (shim / "dirname").symlink_to(shutil.which("dirname"))
        env["PATH"] = str(shim)
        result = subprocess.run(["/bin/sh", str(self.repo / "scripts/release-public.sh"),
                                 "--identity-rules", str(self.rules)], env=env,
                                capture_output=True, text=True, timeout=20)
        self.assertEqual(result.returncode, 1)
        self.assertEqual(json.loads(result.stdout)["reason"], "git_operation_failed")

    def test_symlink_and_submodule_exports_refused(self):
        (self.repo / "link").symlink_to("README.md")
        self.commit()
        code, report = self.run_gate()
        self.assertEqual((code, report["reason"]), (1, "unsupported_archive_entry"))
        (self.repo / "link").unlink()
        self.commit()
        head = self.git("rev-parse", "HEAD").decode().strip()
        self.git("update-index", "--add", "--cacheinfo", "160000," + head + ",submodule")
        self.git("commit", "-q", "-m", "submodule fixture")
        code, report = self.run_gate()
        self.assertEqual((code, report["reason"]), (1, "unsupported_submodule_export"))

    def test_existing_and_dangling_link_destination_preserved(self):
        dest = self.base / "stage"
        dest.mkdir()
        (dest / "preserve.txt").write_text("existing owner data")
        code, report = self.run_gate("--stage", dest)
        self.assertEqual((code, report["reason"]), (1, "destination_exists"))
        self.assertEqual((dest / "preserve.txt").read_text(), "existing owner data")
        link = self.base / "dangling"
        link.symlink_to(self.base / "missing")
        code, report = self.run_gate("--stage", link)
        self.assertEqual((code, report["reason"]), (1, "destination_exists"))
        self.assertTrue(link.is_symlink())

    def test_publish_tripwire_refuses_before_touching_repo_or_staging(self):
        # The tripwire must fire before any git/identity-rules work and must
        # never create a stage destination, no matter what else is passed
        # alongside it (including a would-be valid --stage target and even
        # when identity rules are missing entirely).
        self.rules.unlink()
        dest = self.base / "stage"
        result = subprocess.run(
            ["sh", str(self.repo / "scripts/release-public.sh"),
             "--identity-rules", str(self.rules),
             "--stage", str(dest),
             "--i-know-this-publishes-full-history"],
            capture_output=True, text=True, timeout=20)
        self.assertEqual(result.returncode, 1)
        report = json.loads(result.stdout)
        self.assertEqual(report["reason"], "direct_publish_refused")
        self.assertFalse(report["publication_performed"])
        self.assertFalse(report["staged"])
        self.assertFalse(dest.exists())
        self.assertNotEqual(result.stderr, "")
        self.assertIn("--stage", result.stderr)
        self.assertIn("gh repo", result.stderr)
        self.assertNotIn(MARKER, result.stdout)
        self.assertNotIn(MARKER, result.stderr)

    def test_wrapper_fails_when_a_piped_command_fails(self):
        # The wrapper's own option preamble (everything before the first cd or
        # exec) must make a failing command inside a pipeline fail the shell.
        lines = (ROOT / "scripts/release-public.sh").read_text().splitlines()
        preamble = []
        for line in lines:
            if line.startswith(("cd ", "exec ")):
                break
            preamble.append(line)
        result = subprocess.run(
            ["sh", "-c", "\n".join(preamble) + "\nfalse | cat\nexit 0"],
            capture_output=True, text=True, timeout=10)
        self.assertNotEqual(result.returncode, 0)

    def test_concurrent_invocations_and_unknown_arguments(self):
        with ThreadPoolExecutor(max_workers=2) as pool:
            results = list(pool.map(lambda _: self.run_gate(), range(2)))
        self.assertTrue(all(code == 0 for code, _ in results))
        self.assertEqual(results[0][1]["archive_sha256"], results[1][1]["archive_sha256"])
        code, report = self.run_gate("--unrecognized", MARKER)
        self.assertEqual((code, report["reason"]), (2, "invalid_arguments"))


ALLOW = """deny src/private/**
allow README.md
allow src/**
placeholder example
"""


class CuratedTreeTests(ReleaseFixture):
    """--allow: curated export. Each red control is paired with a green one."""

    def setUp(self):
        super().setUp()
        self.allow = self.base / "public-tree.allow"
        self.allow.write_text(ALLOW)
        (self.repo / "src").mkdir()
        (self.repo / "src/app.txt").write_text("public\nsee /Users/example/Code/x\n")
        (self.repo / "NOTES-private.md").write_text("orchestration notes\n")
        self.commit()

    def test_real_tree_exports_only_allowed_paths_green(self):
        dest = self.base / "stage"
        code, report = self.run_gate("--allow", self.allow, "--stage", dest)
        self.assertEqual(code, 0, report)
        shipped = set(subprocess.run(["git", "-C", str(dest), "ls-files"],
                                     capture_output=True, text=True).stdout.split())
        self.assertEqual(shipped, {"README.md", "src/app.txt", "release/public-export.marker"})
        self.assertEqual(report["allow_list_withheld_files"], 1 + 1 + 1)  # notes, scripts x2

    def test_planted_private_file_is_withheld_and_closure_check_fails_if_present(self):
        (self.repo / "src/private").mkdir()
        (self.repo / "src/private/data.jsonl").write_text("private research\n")
        self.commit()
        dest = self.base / "stage"
        code, report = self.run_gate("--allow", self.allow, "--stage", dest)
        self.assertEqual(code, 0, report)
        self.assertFalse((dest / "src/private/data.jsonl").exists())
        # The closure check itself must be able to fail: a private file that
        # reached a staged tree is reported by the same function verify uses.
        import sys
        sys.path.insert(0, str(ROOT / "scripts"))
        import release_public
        rules, _, _ = release_public.load_allow(self.allow)
        self.assertEqual(release_public.outside_allow(["README.md", "src/app.txt"], rules), [])
        self.assertEqual(release_public.outside_allow(["README.md", "src/private/data.jsonl",
                                                       "NOTES-private.md"], rules),
                         ["src/private/data.jsonl", "NOTES-private.md"])

    def test_planted_absolute_path_is_red(self):
        (self.repo / "src/leak.txt").write_text("cd /Us" "ers/someone-real/Code/secret\n")
        self.commit()
        code, report = self.run_gate("--allow", self.allow, "--stage", self.base / "stage")
        self.assertEqual((code, report["reason"]), (1, "export_findings"))
        self.assertEqual(report["finding_counts"], {"absolute_path": 1})
        self.assertFalse((self.base / "stage").exists())

    def test_dead_local_link_is_red(self):
        (self.repo / "README.md").write_text("[gone](docs/private.md)\n")
        self.commit()
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual(report["finding_counts"], {"dead_local_link": 1})
        self.assertEqual(code, 1)

    def test_entry_doc_citing_unshipped_doc_is_red_until_reworded(self):
        # CLAUDE.md is an entry doc: a pointer at a doc the allow-list denies
        # (here src/ is shipped but docs/architecture/ is not) must fail.
        (self.repo / "CLAUDE.md").write_text("Decisions: `docs/architecture/DECISIONS.md`\n")
        (self.repo / "NOTES.md").write_text("see STALE.md\n")
        self.commit()
        allow = self.base / "entry.allow"
        allow.write_text(ALLOW + "allow CLAUDE.md\nallow NOTES.md\n")
        code, report = self.run_gate("--allow", allow)
        self.assertEqual((code, report["reason"]), (1, "export_findings"))
        self.assertEqual(report["finding_counts"], {"unshipped_doc_ref": 1 + 1})
        (self.repo / "CLAUDE.md").write_text("Decisions are kept privately.\n")
        (self.repo / "NOTES.md").write_text("no pointers\n")
        self.commit()
        code, report = self.run_gate("--allow", allow)
        self.assertEqual(code, 0, report)
        self.assertEqual(report["unshipped_doc_refs_total"], 0)

    def test_public_gate_flags_a_name_on_a_withheld_gallery_page(self):
        synthetic_name = "Fixture Researchperson"
        self.rules.write_text(synthetic_name + "==>Example Research Team\n")
        gallery = self.repo / "gallery"
        gallery.mkdir()
        # Both pages use an identity held only in the private fixture rules.
        # The paper has consent. The withheld draft is still website source.
        (gallery / "research.html").write_text("<p>By " + synthetic_name + "</p>")
        draft = gallery / "research-draft.html"
        draft.write_text("<p>By " + synthetic_name + "</p>")
        self.allow.write_text(
            ALLOW + "allow gallery/research.html\n"
            "identity-ok gallery/research.html\n"
            "deny gallery/research*\nallow gallery/**\n"
        )
        self.commit()
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual((code, report["finding_counts"]), (1, {"identity": 1}))

        draft.write_text("<p>By Example Research Team</p>")
        self.commit()
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual((code, report["finding_counts"]), (0, {}))

    def test_identity_match_is_red_unless_exact_path_is_listed(self):
        # The owner authorized a named byline on specific published files
        # (2026-11-18). Only an exact-path `identity-ok` line exempts a file;
        # the same name anywhere else is still a finding, and globs are refused.
        (self.repo / "src/paper.txt").write_text("by " + MARKER + "\n")
        (self.repo / "src/notes.txt").write_text("also " + MARKER + "\n")
        self.commit()
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual((code, report["finding_counts"]), (1, {"identity": 2}))
        self.allow.write_text(ALLOW + "identity-ok src/paper.txt  # authorized byline\n")
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual((code, report["finding_counts"]), (1, {"identity": 1}))
        self.allow.write_text(ALLOW + "identity-ok src/paper.txt\nidentity-ok src/notes.txt\n")
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual(code, 0, report)
        self.allow.write_text(ALLOW + "identity-ok src/*.txt\n")
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual((code, report.get("reason")), (1, "allow_list_malformed"))

    def test_gitleaks_ok_needs_exact_path_and_a_reason(self):
        # A gitleaks exemption names one file and says why; globs and bare
        # lines are refused so the triage stays reviewable.
        for line in ("gitleaks-ok src/*.txt  # why\n", "gitleaks-ok src/a.txt\n"):
            self.allow.write_text(ALLOW + line)
            code, report = self.run_gate("--allow", self.allow)
            self.assertEqual((code, report.get("reason")), (1, "allow_list_malformed"))
        self.allow.write_text(ALLOW + "gitleaks-ok src/a.txt  # synthetic fixture\n")
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual(code, 0, report)

    def test_secret_in_test_file_is_red_unless_fingerprint_listed(self):
        import sys
        sys.path.insert(0, str(ROOT / "scripts"))
        import release_public
        secret = ("ghp_" + "q" * 36).encode()
        (self.repo / "src/leak_test.go").write_bytes(b"package x\nconst k = \"" + secret + b"\"\n")
        self.commit()
        # Red: a _test.go file is no longer exempt in curated mode.
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual((code, report["finding_counts"]), (1, {"secret_pattern": 1}))
        self.assertNotIn(secret.decode(), json.dumps(report))
        # Green: the same string listed by path and fingerprint passes.
        fp = release_public.secret_fingerprint(secret)
        self.allow.write_text(ALLOW + f"secret-fp src/leak_test.go:{fp}\n")
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual((code, report["secret_fixture_exclusions"]), (0, 1))
        # A second, unlisted secret in the same file is red again.
        (self.repo / "src/leak_test.go").write_bytes(
            b"package x\nconst k = \"" + secret + b"\"\nconst j = \"ghp_" + b"r" * 36 + b"\"\n")
        self.commit()
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual((code, report["finding_counts"]), (1, {"secret_pattern": 1}))
        # The same listing under another path does not travel.
        self.allow.write_text(ALLOW + f"secret-fp src/other_test.go:{fp}\n")
        self.assertEqual(self.run_gate("--allow", self.allow)[0], 1)

    def test_malformed_and_verify_without_stage_fail_closed(self):
        bad = self.base / "bad.allow"
        bad.write_text("permit everything\n")
        self.assertEqual(self.run_gate("--allow", bad)[1]["reason"], "allow_list_malformed")
        self.assertEqual(self.run_gate("--allow", self.allow, "--verify")[1]["reason"],
                         "verify_needs_stage_and_allow")

    def test_managed_directive_block_is_stripped_from_staged_guides(self):
        # The owner's private fleet policy (the generated block) never ships;
        # the product's own rules above it do. The private literal lives only
        # inside the block, so it is red unless the strip works.
        guide = ("# Guide\n\nProduct rule one.\n\n<!-- commandem:managed:start -->\n"
                 "private policy " + MARKER + "\n<!-- commandem:managed:end -->\n")
        self.allow.write_text(ALLOW + "allow CLAUDE.md\nallow AGENTS.md\n")
        for name in ("CLAUDE.md", "AGENTS.md"):
            (self.repo / name).write_text(guide)
        self.commit()
        dest = self.base / "stage"
        code, report = self.run_gate("--allow", self.allow, "--stage", dest)
        self.assertEqual(code, 0, report)
        for name in ("CLAUDE.md", "AGENTS.md"):
            text = (dest / name).read_text()
            self.assertIn("Product rule one.", text)
            self.assertNotIn("commandem:managed", text)
            self.assertNotIn(MARKER, text)
        # Unbalanced markers fail closed rather than shipping half a block.
        (self.repo / "CLAUDE.md").write_text("x\n<!-- commandem:managed:start -->\n" + MARKER + "\n")
        self.commit()
        code, report = self.run_gate("--allow", self.allow)
        self.assertEqual((code, report["reason"]), (1, "managed_block_unbalanced"))

    def test_identifier_patterns_are_red_and_placeholders_green(self):
        # Apple Team IDs and AWS account IDs are matched by shape, not by a list.
        planted = {
            "apple_team_id": "DEVELOPMENT_" "TEAM = QWERTY1234;\n",
            "aws_account_id": "role: arn:aws:iam::" + "210987654321" + ":role/x\n",
        }
        for label, text in planted.items():
            (self.repo / "src/id.txt").write_text(text)
            self.commit()
            code, report = self.run_gate("--allow", self.allow)
            self.assertEqual((code, report["finding_counts"]), (1, {label: 1}), label)
        (self.repo / "src/id.txt").write_text(
            "DEVELOPMENT_" "TEAM = A1B2C3D4E5;\nDEVELOPMENT_" "TEAM = \"\";\n"
            "arn:aws:iam::123456789012:role/x\n")
        self.commit()
        self.assertEqual(self.run_gate("--allow", self.allow)[0], 0)

    def test_image_and_pdf_metadata_author_is_red(self):
        import sys
        sys.path.insert(0, str(ROOT / "scripts"))
        import release_public
        if shutil.which("exiftool") is None:
            self.skipTest("exiftool not installed")
        import struct
        import zlib

        def chunk(kind, data):
            return (struct.pack(">I", len(data)) + kind + data +
                    struct.pack(">I", zlib.crc32(kind + data)))
        png = (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 1, 1, 8, 0, 0, 0, 0)) +
               chunk(b"IDAT", zlib.compress(b"\x00\x00")) + chunk(b"IEND", b""))
        stage = self.base / "meta"
        stage.mkdir()
        for name in ("clean.png", "authored.png", "exempt.png"):
            (stage / name).write_bytes(png)
        for name in ("authored.png", "exempt.png"):
            subprocess.run(["exiftool", "-q", "-overwrite_original", "-XMP-dc:Creator=" + MARKER,
                            str(stage / name)], check=True)
        names = ["clean.png", "authored.png", "exempt.png"]
        self.assertEqual(release_public.metadata_findings(stage, names[:1], [MARKER]), 0)
        self.assertEqual(release_public.metadata_findings(stage, names, [MARKER]), 2)
        self.assertEqual(release_public.metadata_findings(stage, names, [MARKER], {"exempt.png"}), 1)
        # No exiftool on PATH: the check fails closed instead of passing.
        old = os.environ["PATH"]
        os.environ["PATH"] = "/nonexistent"
        try:
            self.assertIsNone(release_public.metadata_findings(stage, names, [MARKER]))
        finally:
            os.environ["PATH"] = old


class RetiredRealDataShotsTests(unittest.TestCase):
    """The real allow file must withhold every retired real-data capture."""

    def test_retired_captures_are_not_exported(self):
        exports = export_membership(tracked_paths())
        for stem in ("20261105-usage", "20261105-launch-card", "20261105-debrief",
                     "20261105-project-overview", "32-feed", "44-experiments-current"):
            for suffix in (".png", ".webp"):
                name = "gallery/shots/" + stem + suffix
                self.assertFalse(exports(name), name + " must not be exported")
        self.assertTrue(exports("gallery/shots/44-replay-current.png"))


class ModulePathTests(unittest.TestCase):
    """The Go module moved to CommandemAI (Mission m-6346af26). The old private
    path must not appear in anything the public export would ship."""

    OLD = b"Scarcrux/commandem"
    # Deliberately kept: data about the old repository, not the module path.
    EXEMPT = {
        "internal/ghurl/ghurl_test.go": "parser fixtures: URL shapes of any GitHub remote",
        "cmd/commandem/webhook_test.go": "parser fixtures: URL shapes of any GitHub remote",
        "contract/fixtures/inbox/oversized_string.json": "frozen contract fixture URL",
        "contract/fixtures/inbox/zero_time.json": "frozen contract fixture URL",
        "menubar/Sources/CommandemMenuBar/Snapshot.swift": "snapshot sample commit URL",
        "scripts/test_site_content.py": "asserts the old path is absent from site HTML",
        "scripts/test_release_public.py": "this guard names the old path",
        ".commandem/gates/fixtures/t1-spelling-base.tar": "hash-pinned binary gate fixture",
        ".commandem/gates/fixtures/t1-spelling-fixed.tar": "hash-pinned binary gate fixture",
    }

    def test_old_module_path_absent_from_exported_files(self):
        tracked = tracked_paths()
        exports = export_membership(tracked)
        hits = []
        for name in sorted(tracked):
            if name in self.EXEMPT or not exports(name):
                continue
            path = ROOT / name
            if path.is_file() and not path.is_symlink() and self.OLD in path.read_bytes():
                hits.append(name)
        self.assertFalse(hits, "old module path in %d exported files, first: %s" % (len(hits), hits[:5]))


class HookFlagTests(unittest.TestCase):
    """The agent hook guard refuses any git call carrying core.hooksPath, so the
    read-only source calls must not pass it; only the stage commit may."""

    def test_only_commit_disables_hooks(self):
        sys.path.insert(0, str(ROOT / "scripts"))
        import release_public
        seen = []
        real = release_public.subprocess.run
        release_public.subprocess.run = lambda cmd, **kw: (seen.append(cmd), subprocess.CompletedProcess(cmd, 0, b"", b""))[1]
        try:
            release_public.git(ROOT, "rev-parse", "HEAD")
            release_public.git(ROOT, "commit", "-q", "-m", "x")
        finally:
            release_public.subprocess.run = real
        self.assertNotIn("core.hooksPath=" + os.devnull, seen[0])
        self.assertIn("core.hooksPath=" + os.devnull, seen[1])


if __name__ == "__main__":
    unittest.main()
