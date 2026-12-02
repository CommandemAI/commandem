"""Exercise the pipeline with owned fixtures and no real slots or pushes."""
import fcntl
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


HOOKS = Path(__file__).resolve().parent / "git-hooks"
ZERO = "0" * 40


class WaveOneTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.env = {
            "PATH": f"{self.bin}:{Path(sys.executable).parent}:/usr/bin:/bin",
            "HOME": str(self.root),
            "TMPDIR": str(self.root),
            "COMMANDEM_HOME": str(self.root / "support"),
            "COMMANDEM_TESTED_TREE_TOOLCHAIN": "fixture",
            "FIXTURE": str(self.root),
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_AUTHOR_NAME": "Fixture",
            "GIT_AUTHOR_EMAIL": "fixture@users.noreply.github.com",
            "GIT_COMMITTER_NAME": "Fixture",
            "GIT_COMMITTER_EMAIL": "fixture@users.noreply.github.com",
        }
        # A direct hook probe has a shell parent, never a Git push owner.
        self.executable("ps", 'printf "bash\n"')
        self.git("init", "-q")
        self.git("commit", "-qm", "chore: fixture", "--allow-empty")

    def run_cmd(self, *args, input_text=None, check=True):
        result = subprocess.run(args, cwd=self.repo, env=self.env, input=input_text,
                                capture_output=True, text=True, timeout=15)
        if check:
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        return result

    def git(self, *args):
        return self.run_cmd("git", *args).stdout.strip()

    def executable(self, name, body):
        target = self.bin / name
        target.write_text("#!/bin/bash\nset -eu\n" + body)
        target.chmod(0o700)

    def fake_slot(self):
        self.executable("commandem", """
if [ "${2:-}" = --help ]; then exit 0; fi
[ "$1" = slot ] && [ "$2" = run ]
printf '%s\\t%s\\n' "$COMMANDEM_HOME" "$*" >> "$FIXTURE/slots"
while [ "$1" != -- ]; do shift; done
shift
exec "$@"
""")

    def test_cli_contract_uses_fast_slot(self):
        self.fake_slot()
        self.executable("go", """
if [ "$1" = env ]; then printf '%s\\n' "$FIXTURE/$2"; exit 0; fi
printf '%s\\n' "$*" >> "$FIXTURE/cli-go"
""")
        self.run_cmd("bash", str(HOOKS / "cli-surface-guard.sh"), "docs/verb-index.md")
        slots = (self.root / "slots").read_text().splitlines()
        self.assertEqual(len(slots), 2)
        self.assertTrue(all("--priority fast" in row for row in slots), slots)
        self.assertIn("TestGoldenOutputs", (self.root / "cli-go").read_text())

    def test_split_logs_receipts_timings_and_append_only_failures(self):
        self.fake_slot()
        (self.root / "mixed_test.go").write_text("func TestTerminalFixture() {}\n")
        self.executable("go", """
case "$1" in
env) printf '%s\\n' "$FIXTURE/$2";;
list)
    if [ "$2" = -m ]; then echo fixture; exit; fi
    printf 'fixture/internal/%s\\t%s\\n' terminals "$FIXTURE" shellinteg "$FIXTURE"
    printf 'fixture/test/e2e\\t%s\\tmixed_test.go\\n' "$FIXTURE";;
test)
    [ "$HOME" != "$FIXTURE" ]
    printf '%s\\n' "$*" >> "$FIXTURE/go-calls"
    case " $* " in
    *" -skip "*)
        echo '{"Action":"fail","Package":"fixture/test/e2e","Test":"TestFixture/sub","Elapsed":0.01}'
        echo '{"Action":"fail","Package":"fixture/test/e2e","Elapsed":0.25}'
        exit 7;;
    *" -run "*) echo '{"Action":"pass","Package":"fixture/test/e2e","Elapsed":0.12}';;
    *)
        echo '{"Action":"output","Package":"fixture/internal/terminals","Output":"ok  \\tfixture/internal/terminals\\t(cached)\\n"}'
        echo '{"Action":"pass","Package":"fixture/internal/terminals","Elapsed":0}';;
    esac;;
esac
""")
        entry = str(HOOKS / "go-test-capped.sh")
        for _ in range(2):
            result = self.run_cmd("bash", entry, "--serial-split", check=False)
            self.assertEqual(result.returncode, 7, result.stderr)
        slots = (self.root / "slots").read_text().splitlines()
        steps = ["parallel", "serial-packages", "serial-tests"]
        self.assertEqual([row.split(" --label ")[1].split()[0] for row in slots],
                         [f"go-test-capped:{name}" for name in steps] * 2)
        self.assertTrue(all(row.startswith(self.env["COMMANDEM_HOME"] + "\t") for row in slots))
        self.assertEqual(len((self.root / "go-calls").read_text().splitlines()), 6)
        self.assertIn("ok  \tfixture/internal/terminals\t(cached)", result.stdout)
        rows = [json.loads(line) for line in
                (self.repo / ".git/commandem-hook/go-test-timing.jsonl").read_text().splitlines()]
        self.assertEqual([(r["step"], r["exit_code"]) for r in rows if r["kind"] == "step"],
                         list(zip(steps, [7, 0, 0])) * 2)
        self.assertTrue(all(row["seconds"] >= 0 for row in rows if row["kind"] == "step"))
        self.assertIn(("parallel", "fixture/test/e2e", 0.25, "fail"),
                      [(r["step"], r["package"], r["seconds"], r["action"])
                       for r in rows if r["kind"] == "package"])
        self.assertEqual([r["seconds"] for r in rows if r.get("cached")], [None, None])
        failures = [json.loads(line) for line in
                    (self.repo / ".git/commandem-hook/go-test-failures.jsonl").read_text().splitlines()]
        self.assertEqual([(r["package"], r["test"]) for r in failures],
                         [("fixture/test/e2e", "TestFixture/sub")] * 2)

    def test_json_out_keeps_events_without_changing_the_gate(self):
        self.fake_slot()
        self.executable("go", """
case "$1" in
env) printf '%s\\n' "$FIXTURE/$2";;
list)
    if [ "$2" = -m ]; then echo fixture; exit; fi
    printf 'fixture/internal/%s\\t%s\\n' terminals "$FIXTURE" shellinteg "$FIXTURE"
    printf 'fixture/cmd/commandem\\t%s\\n' "$FIXTURE";;
test)
    printf '%s\\n' "$*" >> "$FIXTURE/go-calls"
    echo '{"Action":"pass","Package":"fixture/cmd/commandem","Test":"TestFixture","Elapsed":1.5}'
    echo '{"Action":"pass","Package":"fixture/cmd/commandem","Elapsed":2}';;
esac
""")
        entry = str(HOOKS / "go-test-capped.sh")
        plain = self.run_cmd("bash", entry, "--serial-split")
        calls = (self.root / "go-calls").read_text()
        (self.root / "go-calls").unlink()
        out = self.root / "events.jsonl"
        self.assertFalse(out.exists())
        self.env["COMMANDEM_GO_TEST_JSON_OUT"] = str(out)
        timed = self.run_cmd("bash", entry, "--serial-split")
        self.assertEqual((self.root / "go-calls").read_text(), calls)
        self.assertEqual(timed.stdout, plain.stdout)
        events = [json.loads(line) for line in out.read_text().splitlines()]
        tests = [e for e in events if e.get("Test") == "TestFixture"]
        self.assertEqual(len(tests), 2, "one per step, each with elapsed")
        self.assertTrue(all(e["Elapsed"] == 1.5 for e in tests))

    def configure_push(self):
        helper = self.repo / "scripts/git-hooks/tested-tree.sh"
        helper.parent.mkdir(parents=True)
        helper.write_bytes((HOOKS / helper.name).read_bytes())
        (self.repo / ".pre-commit-config.yaml").write_text("go-test-all pre-push\n")
        (self.repo / "tracked").write_text("first\n")
        self.git("add", ".")
        self.git("commit", "-qm", "chore: hook config")
        self.executable("pre-commit", """
[ ! -e stale ] && [ ! -e ignored ]
printf '%s\\t%s\\t%s\\n' "$PWD" "${SKIP:-}" "$(git rev-parse HEAD^{tree})" >> "$FIXTURE/exports"
printf 'ignored\\n' >> .git/info/exclude
touch ignored
if [ -f "$FIXTURE/fail" ]; then touch stale; exit 1; fi
""")

    def probe(self, sha, check=True):
        return self.run_cmd("bash", str(HOOKS / "pre-push"), "fixture", "fixture",
                            input_text=f"refs/heads/source {sha} refs/heads/dest {ZERO}\n",
                            check=check)

    def test_export_reuses_private_path_and_discards_stale_files(self):
        self.configure_push()
        first = self.git("rev-parse", "HEAD")
        (self.root / "fail").touch()
        self.assertEqual(self.probe(first, check=False).returncode, 1)
        (self.root / "fail").unlink()
        export = Path((self.root / "exports").read_text().split("\t", 1)[0])
        export.mkdir()  # Leftover directory from a killed writer.
        (export / "stale").touch()
        (self.repo / "tracked").unlink()
        self.git("add", "-u")
        self.git("commit", "-qm", "chore: remove tracked file")
        result = self.probe(self.git("rev-parse", "HEAD"))
        rows = [line.split("\t") for line in (self.root / "exports").read_text().splitlines()]
        self.assertEqual(len(rows), 2, result.stdout + result.stderr)
        self.assertEqual(rows[0][0], rows[1][0])
        path = Path(rows[0][0])
        self.assertEqual(path.parent.stat().st_mode & 0o777, 0o700)
        self.assertFalse(path.exists())

    def test_export_lock_is_held_during_the_stage_and_released_after(self):
        self.configure_push()
        lock = self.repo / ".git/commandem-hook/commandem-prepush.export/lock"
        self.env["EXPORT_LOCK"] = str(lock)
        self.executable("pre-commit", """
python3 - <<'CHECK'
import fcntl, os
with open(os.environ["EXPORT_LOCK"]) as lock:
    try:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        pass
    else:
        raise SystemExit("a second writer could acquire the export lock")
CHECK
""")
        self.probe(self.git("rev-parse", "HEAD"))
        with lock.open() as stream:
            fcntl.flock(stream, fcntl.LOCK_EX | fcntl.LOCK_NB)

    def test_checkout_record_refuses_a_different_tree(self):
        old_tree = self.git("rev-parse", "HEAD^{tree}")
        self.configure_push()
        result = self.run_cmd("bash", str(HOOKS / "tested-tree.sh"),
                              "record", "go", old_tree, check=False)
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertFalse((self.repo / f".git/commandem-hook/tested/go.{old_tree}").exists())

    def test_toolchain_probe_runs_in_the_pushed_tree(self):
        self.configure_push()
        self.env.pop("COMMANDEM_TESTED_TREE_TOOLCHAIN")
        self.executable("go", '[ "$1" = version ] && cat tracked')
        sha = self.git("rev-parse", "HEAD")
        tree = self.git("rev-parse", "HEAD^{tree}")
        (self.repo / "tracked").write_text("different toolchain\n")
        self.git("add", "tracked")
        self.git("commit", "-qm", "chore: change checkout toolchain")
        self.probe(sha)
        record = self.repo / f".git/commandem-hook/tested/go.{tree}"
        self.assertIn("toolchain=first\n", record.read_text())
        self.probe(sha)
        self.assertIn("\tgo-test-all\t", (self.root / "exports").read_text())

    def test_memo_and_timing_use_pushed_tree_instead_of_checkout(self):
        self.configure_push()
        sha = self.git("rev-parse", "HEAD")
        tree = self.git("rev-parse", "HEAD^{tree}")
        self.git("rm", "-q", "tracked")
        self.git("commit", "-qm", "chore: different checkout tree")
        self.probe(sha)
        self.probe(sha)
        log = self.repo / ".git/commandem-hook"
        memo = (log / "tested-tree-memo.log").read_text().splitlines()
        self.assertEqual([line.split("\t")[1:4] for line in memo],
                         [["go", tree, "miss"], ["go", tree, "hit"]])
        timings = (log / "hook-timing.log").read_text().splitlines()
        self.assertEqual([line.split("\t")[4] for line in timings], [tree, tree])
        self.assertIn("\tgo-test-all\t", (self.root / "exports").read_text())


if __name__ == "__main__":
    unittest.main()
