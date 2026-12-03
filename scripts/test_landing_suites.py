#!/usr/bin/env python3
"""Scratch-only fixture contract for land-small.sh and nightly-suite.sh.

Set LAND_SMALL_FIXTURE_SCRIPT to a saved copy of land-small.sh to run the
same assertions against it with today's helpers. For the behavioral red, run
LandingSuites.test_open_window_lands_exact_merge with the pre-fix script.
LANDING_FIXTURE_BASE selects entry points from a pinned Git revision.
"""
import json
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import tempfile
import time
import unittest


SOURCE = Path(__file__).resolve().parent
REAL_GO = shutil.which("go")
REAL_GIT = shutil.which("git")
BASE = os.environ.get("LANDING_FIXTURE_BASE")
LAND_SMALL_SCRIPT = os.environ.get("LAND_SMALL_FIXTURE_SCRIPT")


class LandingSuites(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.root = Path(scratch.name).resolve()
        self.repo = self.root / "repo"
        self.log = self.root / "calls"
        self.bin = self.root / "bin"
        self.scripts = self.root / "scripts"
        self.scripts.mkdir()
        for helper in ("go_package_jobs.py", "git-hooks"):
            (self.scripts / helper).symlink_to(SOURCE / helper)
        for directory in ("bin", "home", "tmp", "repo", "slots/slots"):
            (self.root / directory).mkdir(parents=True)
        # Start from a small allowlist. Git, Go, and Commandem all have
        # private state. The Git shim refuses fetches and only records pushes.
        self.env = {
            "PATH": f"{self.bin}:{os.environ.get('PATH', os.defpath)}",
            "HOME": str(self.root / "home"),
            "TMPDIR": str(self.root / "tmp"),
            "COMMANDEM_HOME": str(self.root / "support"),
            "COMMANDEM_SLOT_SUPPORT_DIR": str(self.root / "slots"),
            "COMMANDEM_NIGHTLY_LOG_DIR": str(self.root / "logs"),
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_CONFIG_GLOBAL": os.devnull,
            "GIT_AUTHOR_NAME": "Fixture",
            "GIT_AUTHOR_EMAIL": "fixture@users.noreply.github.com",
            "GIT_COMMITTER_NAME": "Fixture",
            "GIT_COMMITTER_EMAIL": "fixture@users.noreply.github.com",
            "FIXTURE_LOG": str(self.log),
            "FIXTURE_REPO": str(self.repo),
            "FIXTURE_SOURCE_ROOT": str(SOURCE.parent),
            "FIXTURE_WINDOW": str(self.root / "window"),
            "FIXTURE_PUSH": str(self.root / "push"),
            "REAL_GIT": REAL_GIT,
            "REAL_GO": REAL_GO,
            "LC_ALL": "C",
        }
        self.shim("git", """case "$1" in
    fetch) exit 99 ;;
    push)
        [ "${FIXTURE_WINDOW_OPEN:-0}" = 1 ] && [ "$PWD" = "$FIXTURE_REPO" ] &&
            [ "$#" = 3 ] && [ "$2" = origin ] || exit 99
        holder=$(cat "$FIXTURE_WINDOW" 2>/dev/null || true)
        [ "$holder" = "${COMMANDEM_SESSION_ID:-}" ] || exit 99
        printf '%s\\n' "$3" > "$FIXTURE_PUSH"
        printf '%s | push %s holder=%s\\n' "$PWD" "$3" "$holder" >> "$FIXTURE_LOG"
        exit "${FIXTURE_PUSH_EXIT:-0}" ;;
esac
exec "$REAL_GIT" "$@"
""")
        self.shim("commandem", """printf '%s | %s\\n' "$PWD" "$*" >> "$FIXTURE_LOG"
case "$1" in
    slot)
        [ "$2" = run ] && [ "$3" = --label ] && [ "$5" = -- ] || exit 97
        shift 5
        exec "$@" ;;
    window)
        [ "$3" = Commandem ] && [ "$PWD" = "$FIXTURE_REPO" ] || exit 97
        case "$2" in
            check)
                [ "$#" = 3 ] || exit 97
                if [ -e "$FIXTURE_WINDOW" ]; then
                    if [ "${FIXTURE_ADVANCE_CLOCK:-0}" = 1 ]; then
                        rm "$FIXTURE_WINDOW"
                    else
                        exit 1
                    fi
                fi
                [ "${FIXTURE_WINDOW_OPEN:-0}" = 1 ] && exit 0
                echo 'fixture write window held by another lane' >&2
                exit 1 ;;
            hold)
                [ "${FIXTURE_WINDOW_OPEN:-0}" = 1 ] && [ ! -e "$FIXTURE_WINDOW" ] &&
                    [ "$4" = --reason ] && [ -n "$5" ] && [ -n "${COMMANDEM_SESSION_ID:-}" ] || exit 97
                [ "${FIXTURE_HOLD_REFUSE:-0}" = 0 ] || exit 1
                [ "$#" = 9 ] && [ "$6" = --ttl ] && [ "$7" = 45m ] &&
                    [ "$8" = --tokenize ] && [ "$9" = --json ] || exit 97
                printf '%s\\n' "$COMMANDEM_SESSION_ID" > "$FIXTURE_WINDOW"
                printf 'holder=%s\\n' "$COMMANDEM_SESSION_ID" >> "$FIXTURE_LOG"
                if [ -n "${FIXTURE_ADVANCE_REF:-}" ]; then
                    git update-ref "$FIXTURE_ADVANCE_REF" "$FIXTURE_MAIN"
                fi
                echo '{"hold_token":"0000000000000000000000000000000000000000000000000000000000000001"}' ;;
            release)
                [ "$4" = --reason ] && [ -n "$5" ] && [ "$6" = --hold-token-stdin ] || exit 97
                IFS= read -r fixture_token
                [ "$fixture_token" = 0000000000000000000000000000000000000000000000000000000000000001 ] &&
                    [ "$(cat "$FIXTURE_WINDOW")" = "${COMMANDEM_SESSION_ID:-}" ] || exit 97
                rm "$FIXTURE_WINDOW" ;;
            *) exit 97 ;;
        esac ;;
    check)
        [ "$#" = 2 ] && [ "$2" = Commandem ] || exit 97
        echo 'fixture check ran'
        exit "${FIXTURE_CHECK_EXIT:-0}" ;;
    roadmap)
        [ "$PWD" = "$FIXTURE_REPO" ] || exit 97
        if [ "$2" = --json ]; then
            echo '{"missions":[{"id":"m-old","status":"done"},{"id":"m-now","status":"now"}]}'
        fi ;;
    *) exit 97 ;;
esac
""")
        self.shim("go", """case "$1" in
    -C) shift 2; exec "$REAL_GO" -C "$FIXTURE_SOURCE_ROOT" "$@" ;;
    env) printf '%s\\n' "$HOME/.go" ;;
    build|vet|test)
        printf '%s | go %s\\n' "$PWD" "$*" >> "$FIXTURE_LOG"
        [ "$PWD" != "$FIXTURE_REPO" ] &&
            git rev-parse --verify HEAD >/dev/null &&
            [ -f main-only ] && [ -f pkg/changed.go ] &&
            [ ! -f untracked ] && [ -z "$(git status --porcelain)" ] ;;
    *) exit 98 ;;
esac
""")
        self.git("init", "--template=", "-b", "main")
        self.git("config", "core.hooksPath", str(self.root / "no-hooks"))
        self.write(self.repo, "conflict", "base\n")
        self.commit(self.repo, "fixture base")
        self.base = self.git("rev-parse", "HEAD").strip()
        self.write(self.repo, "conflict", "main\n")
        self.write(self.repo, "main-only", "from main\n")
        self.commit(self.repo, "main advance")
        self.main = self.git("rev-parse", "HEAD").strip()

    def shim(self, name, body):
        path = self.bin / name
        path.write_text("#!/bin/bash\nset -eu\n" + body)
        path.chmod(0o700)

    def run_process(self, *args, cwd=None, check=True):
        return subprocess.run(args, cwd=cwd or self.repo, env=self.env, check=check,
                              stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)

    def git(self, *args, cwd=None):
        return self.run_process("git", *args, cwd=cwd).stdout

    def write(self, root, name, data):
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(data)

    def commit(self, cwd, subject, body=None):
        self.git("add", ".", cwd=cwd)
        args = ("-m", body) if body else ()
        self.git("commit", "-qm", subject, *args, cwd=cwd)

    def candidate(self, paths, body="Red: TestFixture failed on the original base."):
        tree = self.root / ("branch " + str(len(list(self.root.glob("branch *")))))
        branch = "candidate-" + tree.name.split()[-1]
        self.git("worktree", "add", "--no-checkout", "-b", branch, str(tree), self.base)
        self.git("reset", "--hard", self.base, cwd=tree)
        for path in paths:
            self.write(tree, path, "candidate\n")
        self.commit(tree, "candidate update", body)
        return branch, tree

    def evidence(self, tree, *runs):
        path = self.root / "slots" / "slots" / "runs.jsonl"
        with path.open("a") as stream:
            for index, (exit_code, command) in enumerate(runs):
                stream.write(json.dumps({
                    "v": 1, "cwd": str(tree), "command": command, "exit_code": exit_code,
                    "started_at": f"2099-01-01T00:{index:02d}:00Z",
                    "finished_at": f"2099-01-01T00:{index:02d}:01Z",
                }) + "\n")

    def invoke(self, name, *args):
        script = self.scripts / name
        if name == "land-small.sh" and LAND_SMALL_SCRIPT:
            shutil.copyfile(Path(LAND_SMALL_SCRIPT).expanduser().resolve(), script)
        elif BASE:
            old = self.run_process("git", "show", f"{BASE}:scripts/{name}",
                                   cwd=SOURCE, check=False)
            if old.returncode == 0:
                script.write_text(old.stdout)
        else:
            shutil.copyfile(SOURCE / name, script)
        return self.run_process("/bin/bash", str(script), *args, check=False)

    def verdict(self, result, criterion, expected):
        self.assertRegex(result.stdout, rf"(?m)^{expected} {criterion}: ", result.stdout)
        self.assertEqual(len(re.findall(rf"(?m)^(PASS|FAIL) {criterion}: ", result.stdout)), 1)

    def test_qualifying_exact_tree(self):
        branch, tree = self.candidate(["pkg/changed.go", "menubar/Tests/narrow.swift"])
        self.write(tree, "untracked", "only in the source worktree\n")
        self.evidence(tree, (0, "go test ./pkg"))
        before = self.git("worktree", "list", "--porcelain")
        result = self.invoke("land-small.sh", branch)
        self.assertEqual(result.returncode, 0, result.stdout)
        for criterion in range(1, 8):
            self.verdict(result, criterion, "PASS")
        calls = self.log.read_text()
        self.assertRegex(calls, r"/merged \| go build \./\.\.\.")
        self.assertRegex(calls, r"/merged \| go vet \./\.\.\.")
        self.assertRegex(calls, r"/merged \| go test .* -count=1 \./pkg")
        self.assertEqual(self.git("worktree", "list", "--porcelain"), before)
        self.assertEqual(self.git("rev-parse", "main").strip(), self.main)
        self.assertNotIn("| window ", calls)
        self.assertTrue((tree / "untracked").exists())

    def test_static_and_conflict_red_controls(self):
        for criterion, paths in (
            (1, [f"file-{i}" for i in range(6)]),
            (2, ["internal/agents/reserved.txt"]),
            (3, ["ios/window.swift"]),
            (6, ["conflict"]),
        ):
            with self.subTest(criterion=criterion):
                branch, _ = self.candidate(paths)
                result = self.invoke("land-small.sh", branch, "--land")
                self.assertEqual(result.returncode, 1, result.stdout)
                self.verdict(result, criterion, "FAIL")
                for other in set(range(1, 7)) - {criterion}:
                    self.verdict(result, other, "PASS")
                self.verdict(result, 7, "FAIL")
        calls = self.log.read_text()
        self.assertNotIn("| go build", calls)
        self.assertNotIn("| window ", calls)
        self.assert_unmerged()

    def test_receipt_red_controls(self):
        for case, runs, expected in (
            ("other package", [(0, "go test ./elsewhere")], ("FAIL", "FAIL")),
            ("different command", [(1, "go test ./other"), (0, "go test ./pkg")], ("PASS", "FAIL")),
            ("reversed", [(0, "go test ./pkg"), (1, "go test ./pkg")], ("PASS", "FAIL")),
            ("matching", [(1, "go test ./pkg"), (0, "go test ./pkg")], ("PASS", "PASS")),
        ):
            with self.subTest(case=case):
                branch, tree = self.candidate(["pkg/changed.go"], "Evidence in slot receipts.")
                self.evidence(tree, *runs)
                result = self.invoke("land-small.sh", branch)
                self.verdict(result, 4, expected[0])
                self.verdict(result, 5, expected[1])
                self.assertEqual(result.returncode, int("FAIL" in expected), result.stdout)

    def test_held_window_refuses_landing(self):
        branch, tree = self.candidate(["pkg/changed.go"])
        self.evidence(tree, (0, "go test ./pkg"))
        self.git("config", "remote.origin.pushurl", str(self.root / "unused"))
        result = self.invoke("land-small.sh", branch, "--land")
        self.assertIn("write window held by another lane", result.stdout)
        self.assertNotEqual(result.returncode, 0)
        self.assert_unmerged()
        self.assertNotIn("| window hold", self.log.read_text())
        self.assertNotIn("| window release", self.log.read_text())

    def assert_unmerged(self):
        self.assertEqual(self.git("rev-parse", "main").strip(), self.main)
        self.assertEqual(self.git("status", "--porcelain"), "")
        self.assertFalse((self.repo / ".git" / "MERGE_HEAD").exists())
        self.assertFalse((self.root / "push").exists())

    def open_landing(self):
        self.env["FIXTURE_WINDOW_OPEN"] = "1"
        self.git("config", "remote.origin.pushurl", str(self.root / "unused"))
        hooks = self.root / "hooks"
        hooks.mkdir()
        self.git("config", "core.hooksPath", str(hooks))
        # Record the live holder from inside Git's merge hook. A pre-fix
        # script can still complete the stubbed path so the ordering fails red.
        hook = hooks / "pre-merge-commit"
        hook.write_text("""#!/bin/bash
set -eu
holder=$(cat "$FIXTURE_WINDOW" 2>/dev/null || true)
[ "$holder" = "${COMMANDEM_SESSION_ID:-}" ] || exit 97
printf '%s | merge holder=%s\\n' "$PWD" "$holder" >> "$FIXTURE_LOG"
""")
        hook.chmod(0o700)
        post_merge = hooks / "post-merge"
        post_merge.write_text("""#!/bin/bash
set -eu
[ "${FIXTURE_CHANGE_MERGE_TREE:-0}" = 1 ] || exit 0
old=$(git rev-parse HEAD)
echo extra > unexpected
git add unexpected
different=$(git commit-tree "$(git write-tree)" -p "$(git rev-parse HEAD^1)" -p "$(git rev-parse HEAD^2)" -m "Fixture altered merge")
git update-ref HEAD "$different" "$old"
""")
        post_merge.chmod(0o700)
        shutil.copy2(SOURCE / "git-hooks" / "commit-msg", hooks / "commit-msg")
        self.shim("make", """[ "$*" = install-native ] && [ "$PWD" = "$FIXTURE_REPO" ] || exit 97
holder=$(cat "$FIXTURE_WINDOW" 2>/dev/null || true)
[ "$holder" = "${COMMANDEM_SESSION_ID:-}" ] || exit 97
printf '%s | install %s holder=%s\\n' "$PWD" "$(git rev-parse HEAD)" "$holder" >> "$FIXTURE_LOG"
exit "${FIXTURE_INSTALL_EXIT:-0}"
""")

    def test_open_window_lands_exact_merge(self):
        branch, tree = self.candidate(
            ["pkg/changed.go"],
            "Red: TestFixture failed on the original base.\n\nMission: m-aaaaaaaa",
        )
        self.write(tree, "second-change", "second commit\n")
        self.commit(tree, "second change", "Mission-ID: m-bbbbbbbb\nMission: m-aaaaaaaa")
        self.evidence(tree, (0, "go test ./pkg"))
        head = self.git("rev-parse", branch).strip()
        qualified_tree = self.git("merge-tree", "--write-tree", self.main, head).strip()
        before = self.git("worktree", "list", "--porcelain").splitlines()
        self.open_landing()
        result = self.invoke("land-small.sh", branch, "--land")
        self.assertEqual(result.returncode, 0, result.stdout)
        for criterion in range(1, 8):
            self.verdict(result, criterion, "PASS")
        merged = self.git("rev-parse", "main").strip()
        self.assertEqual(self.git("show", "-s", "--format=%T %P", merged).strip(),
                         f"{qualified_tree} {self.main} {head}")
        self.assertEqual((self.root / "push").read_text().strip(), f"{merged}:refs/heads/main")
        calls = self.log.read_text()
        holder = re.search(r"(?m)^holder=(\S+)$", calls)
        self.assertIsNotNone(holder, calls)
        session = holder.group(1)
        events = [
            " | go test ", " | window check Commandem",
            " | window hold Commandem", f" | merge holder={session}",
            f" | install {merged} holder={session}",
            f" | push {merged}:refs/heads/main holder={session}",
            " | window release Commandem",
        ]
        offsets = [calls.index(event) for event in events]
        self.assertEqual(offsets, sorted(offsets), calls)
        self.assertEqual(calls.count(" | window hold Commandem"), 1)
        self.assertEqual(calls.count(" | window release Commandem"), 1)
        self.assertRegex(calls, r"(?m)\| window hold Commandem .*--tokenize --json$")
        self.assertRegex(calls, r"(?m)\| window release Commandem .*--hold-token-stdin$")
        self.assertFalse((self.root / "window").exists())
        self.assertNotIn("0000000000000000000000000000000000000000000000000000000000000001", calls + result.stdout)
        self.assertEqual(self.git("show", "-s", "--format=%(trailers:only)", merged).split(),
                         ["Mission:", "m-aaaaaaaa", "Mission:", "m-bbbbbbbb"])
        after = self.git("worktree", "list", "--porcelain").splitlines()
        before[1] = f"HEAD {merged}"
        self.assertEqual(after, before)

    def test_killed_landing_leaves_hold_until_expiry(self):
        branch, tree = self.candidate(["pkg/changed.go"])
        self.evidence(tree, (0, "go test ./pkg"))
        self.open_landing()
        script = self.scripts / "land-small.sh"
        shutil.copyfile(SOURCE / "land-small.sh", script)
        hook = self.root / "hooks" / "pre-merge-commit"
        original_hook = hook.read_text()
        hook.write_text(original_hook + 'echo ready > "$FIXTURE_REPO/../mid-hold"\nsleep 60\n')
        with subprocess.Popen(
            ("/bin/bash", str(script), branch, "--land"),
            cwd=self.repo, env=self.env, start_new_session=True,
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        ) as proc:
            try:
                deadline = time.monotonic() + 30
                while not (self.root / "mid-hold").exists() and proc.poll() is None and time.monotonic() < deadline:
                    time.sleep(0.02)
                self.assertTrue((self.root / "mid-hold").exists())
            finally:
                if proc.poll() is None:
                    os.killpg(proc.pid, signal.SIGKILL)
            self.assertEqual(proc.wait(timeout=5), -signal.SIGKILL)

        self.assertTrue((self.root / "window").exists())
        calls = self.log.read_text()
        self.assertIn("--ttl 45m --tokenize --json", calls)
        self.assertNotIn(" | window release", calls)
        hook.write_text(original_hook)
        self.git("reset", "--merge", self.main)
        blocked = self.invoke("land-small.sh", branch, "--land")
        self.assertNotEqual(blocked.returncode, 0, blocked.stdout)
        self.assert_unmerged()

        # Advance the fake window clock. The store test covers real expiry.
        self.env["FIXTURE_ADVANCE_CLOCK"] = "1"
        result = self.invoke("land-small.sh", branch, "--land")
        self.assertEqual(result.returncode, 0, result.stdout)
        self.assertFalse((self.root / "window").exists())

    def test_merge_hook_refusal_aborts_and_releases(self):
        branch, tree = self.candidate(["pkg/changed.go"])
        self.evidence(tree, (0, "go test ./pkg"))
        self.open_landing()
        (self.root / "hooks" / "commit-msg").write_text("#!/bin/bash\nexit 23\n")
        result = self.invoke("land-small.sh", branch, "--land")
        self.assertIn("normal merge or a hook refused landing", result.stdout)
        self.assertNotEqual(result.returncode, 0)
        self.assert_unmerged()
        calls = self.log.read_text()
        self.assertIn("| window release Commandem", calls)
        self.assertNotIn("| install ", calls)
        self.assertFalse((self.root / "window").exists())

    def test_landing_stops_if_merge_tree_differs(self):
        branch, tree = self.candidate(["pkg/changed.go"])
        self.evidence(tree, (0, "go test ./pkg"))
        self.open_landing()
        self.env["FIXTURE_CHANGE_MERGE_TREE"] = "1"
        result = self.invoke("land-small.sh", branch, "--land")
        self.assertIn("local merge differs from the qualified parents or tree", result.stdout)
        self.assertNotEqual(result.returncode, 0)
        calls = self.log.read_text()
        self.assertNotIn("| install ", calls)
        self.assertNotIn("| push ", calls)
        self.assertIn("| window release Commandem", calls)
        self.assertFalse((self.root / "window").exists())

    def test_install_failure_releases_without_push(self):
        branch, tree = self.candidate(["pkg/changed.go"])
        self.evidence(tree, (0, "go test ./pkg"))
        self.open_landing()
        self.env["FIXTURE_INSTALL_EXIT"] = "23"
        result = self.invoke("land-small.sh", branch, "--land")
        self.assertEqual(result.returncode, 23, result.stdout)
        calls = self.log.read_text()
        self.assertNotIn("| push ", calls)
        self.assertLess(calls.index(" | install "), calls.index(" | window release Commandem"))
        self.assertFalse((self.root / "window").exists())

    def test_push_failure_releases(self):
        branch, tree = self.candidate(["pkg/changed.go"])
        self.evidence(tree, (0, "go test ./pkg"))
        self.open_landing()
        self.env["FIXTURE_PUSH_EXIT"] = "23"
        result = self.invoke("land-small.sh", branch, "--land")
        self.assertEqual(result.returncode, 23, result.stdout)
        calls = self.log.read_text()
        self.assertLess(calls.index(" | push "), calls.index(" | window release Commandem"))
        self.assertFalse((self.root / "window").exists())

    def test_hold_refusal_does_not_release(self):
        branch, tree = self.candidate(["pkg/changed.go"])
        self.evidence(tree, (0, "go test ./pkg"))
        self.open_landing()
        self.env["FIXTURE_HOLD_REFUSE"] = "1"
        result = self.invoke("land-small.sh", branch, "--land")
        self.assertIn("could not acquire", result.stdout)
        self.assert_unmerged()
        self.assertNotIn("| window release", self.log.read_text())

    def test_branch_move_during_acquisition_refuses_and_releases(self):
        branch, tree = self.candidate(["pkg/changed.go"])
        self.evidence(tree, (0, "go test ./pkg"))
        self.open_landing()
        self.env["FIXTURE_ADVANCE_REF"] = f"refs/heads/{branch}"
        self.env["FIXTURE_MAIN"] = self.main
        result = self.invoke("land-small.sh", branch, "--land")
        self.assertIn("main or branch advanced", result.stdout)
        self.assert_unmerged()
        self.assertIn("| window release", self.log.read_text())
        self.assertFalse((self.root / "window").exists())

    def test_nightly_success_and_failure(self):
        self.shim("make", """[ "$*" = test ] && [ "$PWD" != "$FIXTURE_REPO" ] || exit 97
[ "$(git rev-parse HEAD)" = "$FIXTURE_MAIN" ] && [ -f main-only ] && [ ! -f untracked ] || exit 97
echo 'fixture suite ran'
exit "$FIXTURE_TEST_EXIT"
""")
        self.write(self.repo, "untracked", "primary-only\n")
        self.env["FIXTURE_MAIN"] = self.main
        before = self.git("worktree", "list", "--porcelain")
        for status in (0, 23):
            with self.subTest(status=status):
                self.env["FIXTURE_TEST_EXIT"] = str(status)
                result = self.invoke("nightly-suite.sh", str(self.repo))
                self.assertEqual(result.returncode, status, result.stdout)
                calls = self.log.read_text()
                self.assertIn("/main | slot run --label nightly -- make test", calls)
                logs = list((self.root / "logs").glob(f"{self.main}.*"))
                self.assertEqual(len(logs), 1 if status == 0 else 2)
                for log in logs:
                    self.assertIn("fixture suite ran", log.read_text())
                if status:
                    self.assertIn(f"--set 2 --expect-id m-now --add-task Nightly suite failed at {self.main}", calls)
                    self.assertIn("--task-state ask --step-kind task", calls)
                    self.assertIn("--task-note make test exited 23. Log:", calls)
                    self.assertTrue(any(str(log) in calls for log in logs))
                else:
                    self.assertNotIn("roadmap", calls)
                self.assertEqual(self.git("worktree", "list", "--porcelain"), before)

    def caffeinate_shim(self):
        self.shim("caffeinate", """printf '%s | caffeinate %s\\n' "$PWD" "$*" >> "$FIXTURE_LOG"
[ "$1" = -i ] || exit 97
shift
exec "$@"
""")

    def test_nightly_runs_the_suite_under_caffeinate(self):
        self.caffeinate_shim()
        self.shim("make", "echo 'fixture suite ran'\n")
        self.env["FIXTURE_MAIN"] = self.main
        result = self.invoke("nightly-suite.sh", str(self.repo))
        self.assertEqual(result.returncode, 0, result.stdout)
        calls = self.log.read_text()
        self.assertIn("| caffeinate -i commandem slot run --label nightly -- make test\n", calls)
        # The sleep guard wraps the suite, so it starts before the slot run.
        self.assertLess(calls.index("| caffeinate -i "), calls.index("| slot run --label nightly"))
        logs = list((self.root / "logs").glob(f"{self.main}.*"))
        self.assertTrue(any("running under caffeinate -i" in l.read_text() for l in logs))

    def test_nightly_still_runs_where_caffeinate_is_absent(self):
        # A PATH of symlinks to the tools the script needs, without caffeinate.
        farm = self.root / "farm"
        farm.mkdir()
        for tool in ("bash", "env", "dirname", "mktemp", "rm", "mkdir", "date", "cat", "uname", "sed"):
            found = shutil.which(tool)
            if found:
                (farm / tool).symlink_to(found)
        self.shim("make", "echo 'fixture suite ran'\n")
        self.env["FIXTURE_MAIN"] = self.main
        self.env["PATH"] = f"{self.bin}:{farm}"
        result = self.invoke("nightly-suite.sh", str(self.repo))
        self.assertEqual(result.returncode, 0, result.stdout)
        self.assertNotIn("caffeinate", self.log.read_text())
        self.assertIn("/main | slot run --label nightly -- make test", self.log.read_text())
        logs = list((self.root / "logs").glob(f"{self.main}.*"))
        self.assertTrue(any("caffeinate not found" in l.read_text() for l in logs))

    def test_nightly_runs_the_cheap_check(self):
        self.shim("make", "exit 0\n")
        self.env["FIXTURE_MAIN"] = self.main
        for check_exit in (0, 5):
            with self.subTest(check_exit=check_exit):
                self.log.write_text("")
                self.env["FIXTURE_CHECK_EXIT"] = str(check_exit)
                result = self.invoke("nightly-suite.sh", str(self.repo))
                calls = self.log.read_text()
                self.assertIn("| check Commandem\n", calls)
                verdict = "pass" if check_exit == 0 else "fail"
                logs = list((self.root / "logs").glob(f"{self.main}.*"))
                self.assertTrue(any(f"nightly-suite: result={verdict} project=Commandem at=" in l.read_text() for l in logs))
                self.assertEqual(result.returncode, check_exit, result.stdout)
                if check_exit:
                    self.assertIn("commandem check Commandem exit 5", result.stdout)
                    self.assertIn("--task-note commandem check Commandem exited 5. Log:", calls)
                else:
                    self.assertNotIn("roadmap", calls)


if __name__ == "__main__":
    unittest.main()
