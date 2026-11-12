import importlib.util
import os
from pathlib import Path
import tempfile
import unittest


def module(name):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(name + ".py"))
    value = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(value)
    return value


cli = module("demo_workspace_cli")
launcher = module("demo_workspace_launch")


class DemoWorkspaceLaunchTests(unittest.TestCase):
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
