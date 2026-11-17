import importlib.util
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock
import subprocess
import stat


def module(name):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(name + ".py"))
    value = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(value)
    return value


cli = module("demo_workspace_cli")
launcher = module("demo_workspace_launch")


class DemoWorkspaceLaunchTests(unittest.TestCase):
    def test_private_candidate_app_keeps_resources_and_sparkle_framework(self):
        with tempfile.TemporaryDirectory() as raw:
            root = Path(raw) / "fixture"
            (root / "home").mkdir(parents=True)
            contents = Path(raw) / "Candidate.app/Contents"
            (contents / "MacOS").mkdir(parents=True)
            (contents / "Resources/Owned.bundle").mkdir(parents=True)
            (contents / "Resources/Owned.bundle/sentinel").write_bytes(b"owned resource")
            framework = contents / "Frameworks/Sparkle.framework/Versions/B"
            framework.mkdir(parents=True)
            (framework / "Sparkle").write_bytes(b"owned framework")
            (framework.parent / "Current").symlink_to("B")
            executable, cli = contents / "MacOS/Commandem", Path(raw) / "candidate-cli"
            for artifact in (executable, cli):
                artifact.write_bytes(b"owned executable")
                artifact.chmod(0o700)
            with mock.patch.object(launcher.subprocess, "run", return_value=subprocess.CompletedProcess([], 0)):
                binding = launcher.prepare(root, executable, cli)
            copied = root / "application/Commandem Demo.app/Contents"
            self.assertTrue((copied / "Resources/Owned.bundle/sentinel").is_file(), "Private app lost its candidate resource bundle")
            self.assertTrue((copied / "Frameworks/Sparkle.framework/Versions/B/Sparkle").is_file(), "Private app lost its candidate Sparkle dependency")
            self.assertEqual((copied / "Resources/Owned.bundle/sentinel").read_bytes(), b"owned resource")
            self.assertEqual((copied / "Frameworks/Sparkle.framework/Versions/B/Sparkle").read_bytes(), b"owned framework")
            current = copied / "Frameworks/Sparkle.framework/Versions/Current"
            self.assertFalse(current.is_symlink(), "private tree admits no symlinks")
            self.assertEqual((current / "Sparkle").read_bytes(), b"owned framework")
            self.assertEqual(os.readlink(framework.parent / "Current"), "B", "source alias must stay untouched")
            for entry in root.rglob("*"):
                info = entry.lstat()
                self.assertFalse(stat.S_ISLNK(info.st_mode), entry)
                self.assertEqual(info.st_uid, os.getuid())
                if entry.is_dir(): self.assertEqual(stat.S_IMODE(info.st_mode), 0o700, entry)
                else:
                    self.assertEqual(info.st_nlink, 1, entry)
                    self.assertIn(stat.S_IMODE(info.st_mode), (0o600, 0o700), entry)
            self.assertEqual((contents / "Resources/Owned.bundle/sentinel").read_bytes(), b"owned resource")
            self.assertEqual(binding["source_app_executable_sha256"], launcher.digest(executable))

    def test_documented_codeedit_selfalias_has_exactly_one_physical_duplicate(self):
        with tempfile.TemporaryDirectory() as raw:
            base = Path(raw)
            source = base / "Contents"
            resource = source / "Resources"
            language = resource / "CodeEditLanguages_CodeEditLanguages.bundle/Resources"
            queries = language / "tree-sitter-fixture"
            queries.mkdir(parents=True)
            query = queries / "highlights.scm"
            query.write_bytes(b"owned query bytes\n")
            query.chmod(0o644)
            alias = language / "Resources"
            alias.symlink_to(".")
            source_stat = query.stat()
            copied = base / "copied"
            launcher._copy_private_bundle_directory(resource, copied, source)
            private_language = copied / "CodeEditLanguages_CodeEditLanguages.bundle/Resources"
            plain = private_language / "tree-sitter-fixture/highlights.scm"
            doubled = private_language / "Resources/tree-sitter-fixture/highlights.scm"
            self.assertEqual(plain.read_bytes(), b"owned query bytes\n")
            self.assertEqual(doubled.read_bytes(), plain.read_bytes())
            self.assertNotEqual(plain.stat().st_ino, doubled.stat().st_ino)
            self.assertFalse((private_language / "Resources/Resources").exists(), "Only one extra Resources component is supported")
            for entry in [copied, *copied.rglob("*")]:
                info = entry.lstat()
                self.assertFalse(stat.S_ISLNK(info.st_mode), entry)
                self.assertEqual(info.st_uid, os.getuid())
                if stat.S_ISDIR(info.st_mode): self.assertEqual(stat.S_IMODE(info.st_mode), 0o700, entry)
                else:
                    self.assertTrue(stat.S_ISREG(info.st_mode), entry)
                    self.assertEqual(info.st_nlink, 1, entry)
                    self.assertEqual(stat.S_IMODE(info.st_mode), 0o600, entry)
            self.assertTrue(alias.is_symlink())
            self.assertEqual(os.readlink(alias), ".")
            after = query.stat()
            self.assertEqual((after.st_ino, after.st_size, after.st_mode, after.st_mtime_ns, after.st_ctime_ns),
                             (source_stat.st_ino, source_stat.st_size, source_stat.st_mode, source_stat.st_mtime_ns, source_stat.st_ctime_ns))
            self.assertEqual(query.read_bytes(), b"owned query bytes\n")

    def test_resource_selfalias_exception_refuses_other_bundle_names_and_targets(self):
        for bundle, target in (("Other.bundle", "."), ("CodeEditLanguages_CodeEditLanguages.bundle", "./")):
            with self.subTest(bundle=bundle, target=target), tempfile.TemporaryDirectory() as raw:
                base = Path(raw)
                source = base / "Contents"
                resource = source / "Resources"
                language = resource / bundle / "Resources"
                language.mkdir(parents=True)
                (language / "sentinel").write_bytes(b"owned bytes")
                alias = language / "Resources"
                alias.symlink_to(target)
                with self.assertRaisesRegex(ValueError, "directory alias cycle"):
                    launcher._copy_private_bundle_directory(resource, base / "copied", source)
                self.assertEqual(os.readlink(alias), target)
                self.assertEqual((language / "sentinel").read_bytes(), b"owned bytes")

    def test_finite_resource_duplicate_still_counts_against_entry_budget(self):
        with tempfile.TemporaryDirectory() as raw:
            base = Path(raw)
            source = base / "Contents"
            resource = source / "Resources"
            language = resource / "CodeEditLanguages_CodeEditLanguages.bundle/Resources"
            language.mkdir(parents=True)
            for index in range(2500): (language / ("query-%04d" % index)).write_bytes(b"q")
            alias = language / "Resources"
            alias.symlink_to(".")
            with self.assertRaisesRegex(ValueError, "private bundle entry bound exceeded"):
                launcher._copy_private_bundle_directory(resource, base / "copied", source)
            self.assertEqual(os.readlink(alias), ".")
            self.assertEqual(len(list(language.glob("query-*"))), 2500)
            self.assertLessEqual(len(list((base / "copied").rglob("*"))), 4999)

    def test_bundle_alias_escape_and_cycles_refuse_without_changing_source(self):
        for variant in ("escape", "link-cycle", "directory-cycle"):
            with self.subTest(variant=variant), tempfile.TemporaryDirectory() as raw:
                base = Path(raw)
                source = base / "Contents"
                resource = source / "Resources"
                resource.mkdir(parents=True)
                sentinel = base / "outside"
                sentinel.write_bytes(b"owned outside sentinel")
                if variant == "escape": (resource / "alias").symlink_to(sentinel)
                elif variant == "link-cycle":
                    (resource / "alias").symlink_to("other")
                    (resource / "other").symlink_to("alias")
                else: (resource / "alias").symlink_to(".")
                alias = os.readlink(resource / "alias")
                with self.assertRaises(ValueError):
                    launcher._copy_private_bundle_directory(resource, base / "copied", source)
                self.assertEqual(os.readlink(resource / "alias"), alias)
                self.assertEqual(sentinel.read_bytes(), b"owned outside sentinel")

    def test_bundle_copy_materializes_internal_file_aliases_with_private_independent_bytes(self):
        with tempfile.TemporaryDirectory() as raw:
            base = Path(raw)
            source = base / "Contents"
            resource = source / "Resources"
            resource.mkdir(parents=True, mode=0o755)
            original = resource / "data"
            original.write_bytes(b"owned data")
            original.chmod(0o644)
            executable = resource / "tool"
            executable.write_bytes(b"owned executable")
            executable.chmod(0o755)
            (resource / "alias").symlink_to("data")
            copied = base / "copied"
            launcher._copy_private_bundle_directory(resource, copied, source)
            self.assertEqual(stat.S_IMODE(copied.stat().st_mode), 0o700)
            for name, mode in (("data", 0o600), ("alias", 0o600), ("tool", 0o700)):
                info = (copied / name).lstat()
                self.assertTrue(stat.S_ISREG(info.st_mode))
                self.assertEqual(stat.S_IMODE(info.st_mode), mode)
                self.assertEqual(info.st_nlink, 1)
            self.assertNotEqual((copied / "data").stat().st_ino, (copied / "alias").stat().st_ino)
            self.assertEqual((copied / "alias").read_bytes(), original.read_bytes())
            self.assertEqual(original.stat().st_mode & 0o777, 0o644)
            self.assertTrue((resource / "alias").is_symlink())

    def _assert_candidate_inside_seed_refuses(self, inside):
        with tempfile.TemporaryDirectory() as raw:
            base = Path(raw)
            root = base / "fixture"
            (root / "home").mkdir(parents=True)
            root.chmod(0o700)
            root = root.resolve(strict=True)  # Same canonical input as admitted_root.
            app = (root if inside == "app" else base) / "Candidate.app"
            contents = app / "Contents"
            (contents / "MacOS").mkdir(parents=True)
            (contents / "Resources").mkdir()
            executable = contents / "MacOS/Commandem"
            cli = (root if inside == "cli" else base) / "candidate-cli"
            resource = contents / "Resources/sentinel"
            for artifact in (executable, cli):
                artifact.write_bytes(b"owned executable")
                artifact.chmod(0o755)
            resource.write_bytes(b"owned resource")
            resource.chmod(0o644)
            sources = [app, contents, contents / "MacOS", contents / "Resources", executable, cli, resource]
            def unchanged_stamp(path):
                info = path.stat()
                return (info.st_ino, info.st_mode, info.st_size, info.st_mtime_ns,
                        info.st_ctime_ns, path.read_bytes() if path.is_file() else None)
            before = {path: unchanged_stamp(path) for path in sources}
            with mock.patch.object(launcher.subprocess, "run") as command:
                with self.assertRaisesRegex(ValueError, "candidate artifacts must be outside the seeded root"):
                    launcher.prepare(root, executable, cli)
                command.assert_not_called()
            self.assertEqual({path: unchanged_stamp(path) for path in sources}, before,
                             "Refusal must preserve candidate bytes, modes and identities")
            self.assertFalse((root / "application").exists())
            self.assertFalse((root / "bin").exists())
            self.assertFalse((root / "home/go").exists())

    def test_app_candidate_inside_seed_refuses_before_creation_without_source_changes(self):
        self._assert_candidate_inside_seed_refuses("app")

    def test_cli_candidate_inside_seed_refuses_before_creation_without_source_changes(self):
        self._assert_candidate_inside_seed_refuses("cli")

    def test_simulation_chat_is_exact_without_expanding_offline_demo(self):
        for provider in ("claude", "codex", "gemini"):
            args = ["chat", "--agent", provider, "--mode", "default", "Harbor Desk"]
            self.assertFalse(cli.permitted(args))
            self.assertTrue(cli.permitted(args, simulation=True))
            for changed in [args + ["--workbench"], args[:-1] + ["Harbor Ops"],
                            args[:4] + ["bypassPermissions", "Harbor Desk"],
                            args[:-1] + ["--resume", "owner-session", "Harbor Desk"]]:
                self.assertFalse(cli.permitted(changed, simulation=True), changed)
        self.assertFalse(cli.permitted(["chat", "--agent", "grok", "--mode", "default", "Harbor Desk"], simulation=True))
        self.assertFalse(cli.permitted(["model", "--sign-in"], simulation=True))
        self.assertFalse(cli.permitted(["open", "--terminal", "Harbor Desk"], simulation=True))

    def test_simulation_names_are_confined_to_the_actual_harbor_tab_namespace(self):
        for provider in ("claude", "codex", "gemini"):
            args = ["announce", "name", "ensure", "Harbor Desk", provider, "Harbor Desk\x01" + provider, "--json"]
            self.assertTrue(cli.permitted(args, simulation=True))
            self.assertFalse(cli.permitted(args))
            for changed in [args[:3] + ["Owner Project"] + args[4:],
                            args[:5] + ["Owner Project\x01" + provider, "--json"], args + ["--from", "claude"]]:
                self.assertFalse(cli.permitted(changed, simulation=True))
        self.assertTrue(cli.permitted(["announce", "name", "ls", "--json"], simulation=True))
        self.assertFalse(cli.permitted(["announce", "--to", "@owner", "--yes", "Harbor Desk", "hello"], simulation=True))

    def test_real_local_reads_and_scoped_edits_are_admitted(self):
        for args in [["stream", "--interval", "3s"], ["projects", "dashboard", "Harbor Desk", "--json"],
                     ["roadmap", "--board", "--json"], ["week", "--json"],
                     ["roadmap", "Harbor API", "--set", "2", "--status", "done"],
                     ["week", "--commit", "Harbor API@m-12345678"]]:
            with self.subTest(args=args):
                self.assertTrue(cli.permitted(args))

    def test_capture_readers_remain_read_only_and_scoped(self):
        self.assertTrue(cli.permitted(["plan", "--json"]))
        self.assertTrue(cli.permitted(["setup", "agents", "--json"]))
        for args in [["plan", "--execute"], ["setup", "agents", "--install", "codex"],
                     ["setup", "agents", "--smoke", "codex"], ["setup", "agents", "--sign-in", "claude"],
                     ["setup", "--json"], ["setup", "agents", "--json", "Owner Project"]]:
            with self.subTest(args=args):
                self.assertFalse(cli.permitted(args))

    def test_capture_history_reader_is_exact_and_has_no_provider_authority(self):
        args = ["sessions", "--view", "--page", "--json", "--agent", "codex",
                "--account", "default", "--session", "harbor-capture-history", "--limit", "40", "--", "Harbor Desk"]
        self.assertTrue(cli.permitted(args))
        for index, replacement in [(5, "claude"), (7, "work"), (9, "owner-session"),
                                   (11, "5000"), (13, "Owner Project")]:
            changed = list(args); changed[index] = replacement
            with self.subTest(index=index):
                self.assertFalse(cli.permitted(changed))
        self.assertFalse(cli.permitted(args + ["--execute"]))

    def test_overview_receipts_read_is_exact_and_cannot_dispatch(self):
        args = ["queue", "--receipts", "--json", "--period", "30d", "--all-workspaces"]
        self.assertTrue(cli.permitted(args))
        for changed in [args + ["--execute"], args + ["Owner Project"],
                        ["queue", "--receipts", "--json", "--period", "all", "--all-workspaces"],
                        ["queue", "--json", "--period", "30d", "--all-workspaces"]]:
            with self.subTest(args=changed):
                self.assertFalse(cli.permitted(changed))

    def test_native_overview_and_news_use_the_actual_read_routes(self):
        self.assertTrue(cli.permitted(["projects", "dashboard", "Harbor Desk", "--json"]))
        self.assertTrue(cli.permitted(["activity", "Harbor Desk", "--news-json", "--limit", "20"]))

    def test_provider_service_and_unscoped_writes_refuse(self):
        for args in [[], ["chat", "Harbor Desk"], ["next", "Harbor Desk"],
                     ["ask", "Harbor Desk", "--execute"], ["op", "start", "demo"],
                     ["op", "plan"], ["model", "--sign-in"], ["account", "ls"],
                     ["plugins", "hook", "bind"], ["roadmap", "Harbor Desk", "--sync"],
                     ["roadmap", "--set", "2", "--status", "done"],
                     ["roadmap", "Owner Project", "--set", "2", "--status", "done"],
                     ["status", "--json=true"], ["stream", "--monitor"],
                     ["week", "--commit", "Owner Project@m-12345678"]]:
            with self.subTest(args=args):
                self.assertFalse(cli.permitted(args))

    def test_environment_does_not_inherit_credentials_or_harness_modes(self):
        root = Path("/owned-demo")
        binding = {"cli_sha256": "a" * 64, "backend_sha256": "b" * 64}
        env = launcher.environment(root, binding)
        self.assertEqual(env["HOME"], "/owned-demo/home")
        self.assertEqual(env["CFFIXED_USER_HOME"], env["HOME"])
        self.assertEqual(env["COMMANDEM_HOME"], "/owned-demo/state")
        self.assertEqual(env["COMMANDEM_SUPPORT_DIR"], env["COMMANDEM_HOME"])
        self.assertEqual(env["COMMANDEM_NO_WEEK_BG"], "1")
        for forbidden in ["ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GH_TOKEN", "POLARIS_HOME",
                          "COMMANDEM_SNAPSHOT", "COMMANDEM_SOAK", "COMMANDEM_PRIVATE_DEMO"]:
            self.assertNotIn(forbidden, env)

    def test_existing_write_and_foreign_root_refuse(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "sentinel"
            launcher.write_new(path, b"unchanged")
            with self.assertRaises(FileExistsError):
                launcher.write_new(path, b"replaced")
            self.assertEqual(path.read_bytes(), b"unchanged")
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            with self.assertRaises((ValueError, OSError)):
                launcher.admitted_root(directory)

    def test_digest_has_explicit_distinct_app_and_cli_bounds(self):
        self.assertGreater(launcher.APP_MAX_BYTES, 278750704)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "bounded-bytes"
            path.write_bytes(b"four")
            with self.assertRaises(ValueError):
                launcher.digest(path, maximum=3)
            self.assertEqual(len(launcher.digest(path, maximum=4)), 64)


if __name__ == "__main__":
    unittest.main()
