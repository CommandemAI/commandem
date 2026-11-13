#!/usr/bin/env python3
"""Create an owned, offline Harbor demonstration workspace. Never reset one."""
import argparse
import datetime as dt
import hashlib
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess


class SeedError(ValueError):
    pass


PROJECTS = (
    ("harbor-desk", "Harbor Desk", "🧰", "A clear lending counter", (
        ("Describe the equipment catalog", ("List equipment categories", "Define checkout terms", "Document the fixture catalog")),
        ("Explain a desk checkout", ("Show the return date", "Review staff wording", "Avoid collecting borrower identity")),
        ("Add a reservation handoff", ("Show availability from API", "Link the Pocket pickup", "Review unavailable equipment")),
        ("Explore a kiosk layout", ("Sketch a large-text screen", "Review shared-device privacy", "Defer payment collection"))),
     'def can_checkout(available, overdue):\n    return available > 0 and not overdue\n\nRETURN_NOTE = "Check the case and accessories."\n',
     'self.assertTrue(api["can_checkout"](2, False))', 'self.assertFalse(api["can_checkout"](2, True))'),
    ("harbor-api", "Harbor API", "⚓", "Reliable reservation rules", (
        ("Describe reservation capacity", ("Define capacity units", "Describe open reservations", "Document fixture rules")),
        ("Reject overbooked requests", ("Compute available equipment", "Review zero-capacity response", "Keep responses free of personal data")),
        ("Expose pickup windows", ("Describe pickup boundaries", "Share Guide wording", "Review expired reservations")),
        ("Explore maintenance holds", ("Model unavailable stock", "Review staff overrides", "Defer vendor integration"))),
     'def remaining(capacity, reserved):\n    if capacity < 0 or reserved < 0:\n        raise ValueError("counts must be nonnegative")\n    return max(0, capacity - reserved)\n',
     'self.assertEqual(api["remaining"](5, 2), 3)', 'self.assertEqual(api["remaining"](2, 5), 0)'),
    ("harbor-pocket", "Harbor Pocket", "📱", "An understandable pickup companion", (
        ("Describe offline pickup notes", ("Define the local note format", "Exclude borrower identity", "Document synthetic examples")),
        ("Make retry behavior clear", ("Keep unsent notes ordered", "Review offline wording", "Show when a retry is needed")),
        ("Connect pickup reminders", ("Use API pickup windows", "Link the Guide checklist", "Review quiet hours")),
        ("Explore shared-device mode", ("Sketch a clear exit", "Review local-data retention", "Defer push notifications"))),
     'def pending_notes(notes):\n    return [note["label"] for note in notes if not note["sent"]]\n',
     'self.assertEqual(api["pending_notes"]([{"label": "tripod", "sent": False}]), ["tripod"])',
     'self.assertEqual(api["pending_notes"]([{"label": "tripod", "sent": True}]), [])'),
    ("harbor-guide", "Harbor Guide", "📘", "Practical equipment guidance", (
        ("Describe a return checklist", ("List the case contents", "Define a gentle inspection", "Document fixture instructions")),
        ("Explain a late return", ("State the contact route", "Review nonjudgmental language", "Avoid promising automatic penalties")),
        ("Publish a pickup walkthrough", ("Match Pocket terminology", "Link Desk opening hours", "Review accessibility wording")),
        ("Explore translated guidance", ("List language priorities", "Review terminology ownership", "Defer machine translation"))),
     'def return_items(category):\n    return {"camera": ("camera", "battery", "case"), "tripod": ("tripod", "bag")}.get(category, ())\n',
     'self.assertEqual(api["return_items"]("camera"), ("camera", "battery", "case"))',
     'self.assertEqual(api["return_items"]("unknown"), ())'),
    ("harbor-ops", "Harbor Ops", "🛟", "A reviewable public launch", (
        ("Describe local retention rules", ("Name the retained fields", "Document the expiry boundary", "Exclude production credentials")),
        ("Prepare the launch checklist", ("Review empty-state screenshots", "Confirm the demo disclosure", "Keep the runner stopped")),
        ("Review family readiness", ("Read Desk and API plans", "Check Pocket and Guide copy", "Record unverified work explicitly")),
        ("Explore operational alerts", ("Describe alert ownership", "Review notification limits", "Defer external monitoring"))),
     'def expired(age_days, retention_days):\n    if age_days < 0 or retention_days < 0:\n        raise ValueError("days must be nonnegative")\n    return age_days >= retention_days\n',
     'self.assertTrue(api["expired"](30, 30))', 'self.assertFalse(api["expired"](29, 30))'),
)

# Short, different local histories make the sidebar readable. These describe
# the source/check fixtures below, not a delivered app or a provider outcome.
COMMIT_SUBJECTS = {
    "harbor-desk": ("docs: desk scenario", "feat: checkout rule", "test: overdue loans"),
    "harbor-api": ("docs: capacity rules", "feat: capacity rule", "test: capacity"),
    "harbor-pocket": ("docs: pending notes", "feat: pending notes", "test: pending notes"),
    "harbor-guide": ("docs: return list", "feat: return items", "test: checklist"),
    "harbor-ops": ("docs: retention", "feat: expiry rule", "test: expiry"),
}


def identity(prefix, *parts):
    return prefix + "-" + hashlib.sha256("/".join(parts).encode()).hexdigest()[:8]


def quote(value):
    return json.dumps(value)


def write(path, text):
    with path.open("x", encoding="utf-8", newline="\n") as stream:
        stream.write(text)
    path.chmod(0o600)


def directory(path):
    path.mkdir(mode=0o700)


def admitted_root(root, environment):
    spelling = os.fspath(root)
    root = Path(root)
    if not root.is_absolute() or spelling != os.path.abspath(spelling):
        raise SeedError("root must be absolute and canonical (no dot segments)")
    # lstat every existing component, including the destination: exists() alone
    # misses dangling symlinks. No destination is ever reused, even if empty.
    for part in [*reversed(root.parents), root]:
        try:
            mode = part.lstat().st_mode
        except FileNotFoundError:
            if part != root:
                raise SeedError("root parent must already exist")
            continue
        if stat.S_ISLNK(mode):
            raise SeedError("root and parents must not be symlinks")
        if part == root:
            raise SeedError("destination already exists; choose a new root")
        if not stat.S_ISDIR(mode):
            raise SeedError("root parent is not a directory")
    if any(key.startswith("GIT_") for key in environment):
        raise SeedError("inherited GIT_* settings refused; use a clean caller environment")
    return root


def manifest(project, index):
    slug, name, icon, campaign, missions, *_ = project
    lines = [f"name = {quote(name)}", f"icon_emoji = {json.dumps(icon, ensure_ascii=False)}",
             'forge = "none"', 'tags = ["demo", "harbor"]', "", "[[campaign]]",
             f'id = "{identity("c", slug)}"', f"title = {quote(campaign)}", 'status = "now"',
             'theater = "Harbor public launch"',
             'why = "Synthetic equipment-lending plan; no agent or gate has run."']
    for number, ((title, tasks), status) in enumerate(zip(missions, ["done", "now", "next", "later"])):
        lines += ["", "[[mission]]", f'id = "{identity("m", slug, str(number))}"',
                  f"title = {quote(title)}", f"status = {quote(status)}", f"campaign = {quote(campaign)}",
                  'note = "Seeded scenario status, not verified implementation or run evidence."']
        if number == 2 and index > 0:
            previous = PROJECTS[index - 1]
            ref = previous[1] + "@" + identity("m", previous[0], "1")
            lines += [f"depends_on = [{quote(ref)}]"]
        for task_index, task in enumerate(tasks):
            lines += ["", "[[mission.task]]", f'id = "{identity("t", slug, str(number), str(task_index))}"',
                      f"title = {quote(task)}"]
            if number == 0:
                lines += ["done = true"]
            elif task_index == 1:
                lines += ['state = "ask"']
            elif number == 3 and task_index == 2:
                lines += ['state = "skip"']
    return "\n".join(lines) + "\n"


def checks(project):
    positive, opposite = project[-2:]
    return ('"""Offline fixture-rule checks; no provider, network or production data."""\n'
            'from pathlib import Path\nimport runpy\nimport unittest\n\n'
            'api = runpy.run_path(str(Path(__file__).with_name("harbor.py")))\n\n'
            'class Rules(unittest.TestCase):\n'
            f'    def test_healthy(self):\n        {positive}\n'
            f'    def test_opposite(self):\n        {opposite}\n\n'
            'if __name__ == "__main__":\n    unittest.main()\n')


def seed_workspace(root, day, *, environment=None):
    """Seed new files only. Failure leaves owned partial output for inspection."""
    environment = dict(os.environ if environment is None else environment)
    root = admitted_root(root, environment)
    if type(day) is not dt.date:
        raise SeedError("date must be a calendar date")
    git = shutil.which("git", path=os.defpath)
    if not git:
        raise SeedError("system git is required")
    directory(root)  # Exclusive mkdir; a concurrent creator is never overwritten.
    for name in ["state", "projects", "home", "providers"]:
        directory(root / name)
    for name in ["projects", "groups", "weeks"]:
        directory(root / "state" / name)
    for name in ["claude", "codex", "gemini"]:
        directory(root / "providers" / name)
    write(root / "state/agents.runner.stop", "stop\n")
    env = {"PATH": os.defpath, "HOME": str(root / "home"), "LC_ALL": "C", "TZ": "UTC",
           "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.devnull,
           "GIT_CONFIG_SYSTEM": os.devnull, "GIT_TERMINAL_PROMPT": "0",
           "GIT_AUTHOR_NAME": "Commandem Demo", "GIT_AUTHOR_EMAIL": "demo@users.noreply.github.com",
           "GIT_COMMITTER_NAME": "Commandem Demo", "GIT_COMMITTER_EMAIL": "demo@users.noreply.github.com"}

    def git_run(repo, *args):
        try:
            return subprocess.run([git, "-c", "core.hooksPath=" + str(root / "home"),
                                   "-c", "commit.gpgSign=false", "-c", "core.autocrlf=false", *args],
                                  cwd=repo, env=env, check=True, capture_output=True,
                                  text=True, timeout=20).stdout.strip()
        except (subprocess.SubprocessError, OSError) as error:
            raise SeedError("local Git seed failed; partial owned root retained") from error

    project_records = []
    for index, project in enumerate(PROJECTS):
        slug, name, _, _, missions, source, *_ = project
        repo = root / "projects" / slug
        directory(repo)
        write(root / "state/projects" / (slug + ".toml"),
              f"name = {quote(name)}\nworking_dir = {quote(str(repo))}\nforge = \"none\"\n")
        git_run(repo, "init", "--initial-branch=main", "--object-format=sha1", "--template=" + str(root / "home"))
        commits = []
        for step, title in enumerate(COMMIT_SUBJECTS[slug]):
            stamp = f"{day.isoformat()}T12:0{step}:00+00:00"
            env.update(GIT_AUTHOR_DATE=stamp, GIT_COMMITTER_DATE=stamp)
            if step == 0:
                write(repo / "README.md", f"# {name}\n\nSynthetic equipment-lending demonstration repository.\n"
                      "Mission/task completion and Git history are seeded illustrations, not verified delivery.\n"
                      "No borrower identity, real provider, production service or credential is present.\n\n"
                      "Run the real offline rule checks: `python3 -I checks.py`.\n")
                write(repo / "commandem.toml", manifest(project, index))
            elif step == 1:
                write(repo / "harbor.py", '"""Synthetic local equipment-lending rule."""\n' + source)
            else:
                write(repo / "checks.py", checks(project))
            git_run(repo, "add", "--", ".")
            git_run(repo, "commit", "-m", title)
            commits.append(git_run(repo, "rev-parse", "HEAD"))
        if index == 0:
            file = repo / "harbor.py"
            file.write_text(file.read_text().replace("Check the case and accessories.", "Check the case, accessories, and return-date label."))
        project_records.append({"slug": slug, "name": name, "campaign_id": identity("c", slug),
                                "mission_ids": [identity("m", slug, str(n)) for n in range(4)],
                                "task_ids": [identity("t", slug, str(n), str(t)) for n in range(4) for t in range(3)],
                                "commits": commits})
    write(root / "state/groups/harbor.toml", 'name = "Harbor"\nemoji = "⚓"\n'
          'description = "Synthetic equipment-lending family; independent local roadmaps."\n'
          'members = ' + json.dumps([p[1] for p in PROJECTS]) + "\n")
    year, week, _ = day.isocalendar()
    week_id = f"{year}-W{week:02}"
    committed = [{"ref": p[1] + "@" + identity("m", p[0], "1"), "project": p[1], "mission": 2,
                  "title": p[4][1][0], "committed_at": day.isoformat() + "T12:03:00Z"} for p in PROJECTS[:3]]
    write(root / "state/weeks" / (week_id + ".json"), json.dumps({"schema_version": 1, "week": week_id,
          "committed": committed}, indent=2) + "\n")
    marker = {"schema_version": 1, "purpose": "seeded-demo-workspace", "date": day.isoformat(),
              "week": week_id, "classification": "synthetic planning data and Git history; real local source files",
              "generator_sha256": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
              "counts": {"projects": 5, "campaigns": 5, "missions": 20, "tasks": 60, "commits": 15,
                         "dirty_repositories": 1, "week_commitments": 3},
              "projects": project_records, "dirty_path": "projects/harbor-desk/harbor.py",
              "verified_outcomes": [], "local_checks": "Available but not executed by seed; no fabricated receipt or usage."}
    write(root / ".commandem-demo-workspace.json", json.dumps(marker, indent=2) + "\n")
    write(root / "README.md", "# Harbor equipment-lending demonstration\n\n"
          "Five real local repositories, synthetic plans and three synthetic commits each.\n"
          "Seeded done/tasks/history are not verified product outcomes. The one dirty Desk wording change is deliberate.\n"
          "No receipts, usage, agents, credentials or provider configuration are invented.\n"
          "The runner remains stopped; provider homes and the private HOME remain empty.\n"
          "Checks are real stdlib programs but seed does not run them or claim their result.\n"
          "Use state as COMMANDEM_HOME only under separately authorized native admission.\n"
          "Reset means choosing a new destination; this tool never removes or replaces an existing root.\n")
    # Git stores object files read-only by default; keep the entire owned seed
    # private, including its internal metadata, without touching the caller umask.
    for current, dirs, files in os.walk(root):
        Path(current).chmod(0o700)
        for name in files:
            (Path(current) / name).chmod(0o600)
    return marker


def calendar_date(value):
    try:
        day = dt.date.fromisoformat(value)
    except ValueError as error:
        raise argparse.ArgumentTypeError("date must be YYYY-MM-DD") from error
    if value != day.isoformat():
        raise argparse.ArgumentTypeError("date must be YYYY-MM-DD")
    return day


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="action", required=True)
    seed = sub.add_parser("seed", help="create a new owned workspace, never reset")
    seed.add_argument("--root", required=True)
    seed.add_argument("--date", required=True, type=calendar_date)
    args = parser.parse_args(argv)
    try:
        marker = seed_workspace(args.root, args.date)
    except (SeedError, OSError) as error:
        parser.exit(1, f"seed refused: {error}\n")
    print(json.dumps({"root": args.root, "purpose": marker["purpose"], "counts": marker["counts"]}))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
