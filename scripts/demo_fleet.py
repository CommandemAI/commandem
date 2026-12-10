#!/usr/bin/env python3
"""Seed the fictional Harbor demo fleet for the website window captures.

Ten invented projects in three groups (Harbor, Platform, Labs), real local Git
repositories, and the plain state files the real status pipeline reads, so the
sidebar's "Needs you" and "Active" counts come from `commandem stream`, not from
labels typed into a view:

  * running      agents.json runs in an in-flight phase
  * approval     an approvals/ entry owned by a live process
  * stalled      a Claude transcript where the user spoke last and went quiet
  * failing      a periodic check whose stored report really failed
  * queued       an agents.json run waiting for the runner
  * idle         Git history of varied age

Every name, path and message is fictional. Nothing here touches a real support
directory: --support and --home must be private paths (the same ones the capture
exports as COMMANDEM_SUPPORT_DIR and HOME).

    demo_fleet.py seed --root /tmp/c7-cw/fleet --support /tmp/c7-cw/support \
        --home /tmp/c7-cw/home

The app must run with COMMANDEM_TEMP_ATTENTION=1 when --root is under /tmp,
because attention rules exempt temporary folders by design.
"""
import argparse
import datetime as dt
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import demo_workspace as dw  # noqa: E402

GROUPS = (
    ("Harbor", "⚓", "Lending-desk apps for a neighborhood equipment library.",
     ["Harbor Desk", "Harbor API", "Harbor Pocket", "Harbor Guide", "Harbor Ops"]),
    ("Platform", "🛠", "Shared services behind the lending apps.",
     ["Tideline Auth", "Mooring Sync", "Lighthouse Metrics"]),
    ("Labs", "🧪", "Early experiments, not shipped.",
     ["Kiosk Sketch", "Lantern Translate"]),
)

# (slug, name, icon, campaign, missions, source, positive check, opposite check)
EXTRA = (
    ("tideline-auth", "Tideline Auth", "🔐", "Sign-in that never locks out a borrower", (
        ("Describe the sign-in rules", ("List the sign-in methods", "Define the lockout window", "Document fixture accounts")),
        ("Back off repeated failures", ("Compute the wait time", "Review the cap", "Keep messages free of personal data")),
        ("Add a staff override", ("Describe the override flow", "Review the audit trail", "Link the Ops runbook")),
        ("Explore passkeys", ("Sketch the enrollment screen", "Review shared-device privacy", "Defer hardware keys"))),
     'def lockout_seconds(failures):\n    if failures < 5:\n        return 0\n    return min(900, 30 * 2 ** (failures - 5))\n',
     'self.assertEqual(api["lockout_seconds"](3), 0)', 'self.assertEqual(api["lockout_seconds"](5), 30)'),
    ("mooring-sync", "Mooring Sync", "🔗", "Offline notes that always catch up", (
        ("Describe the sync queue", ("Define the batch size", "Describe retry order", "Document fixture notes")),
        ("Resume interrupted syncs", ("Persist the cursor", "Review duplicate handling", "Show the retry state")),
        ("Batch the nightly catch-up", ("Pick a batch size", "Review quiet hours", "Link the Pocket queue")),
        ("Explore delta sync", ("Sketch the change feed", "Review storage cost", "Defer conflict screens"))),
     'def next_batch(queue, size):\n    return list(queue[:size])\n',
     'self.assertEqual(api["next_batch"](["a", "b", "c"], 2), ["a", "b"])', 'self.assertEqual(api["next_batch"]([], 2), [])'),
    ("lighthouse-metrics", "Lighthouse Metrics", "📈", "Numbers a desk can trust", (
        ("Describe the weekly report", ("List the counted events", "Define a busy day", "Document fixture data")),
        ("Report checkout times", ("Compute a percentile", "Review the empty case", "Keep counts free of names")),
        ("Chart overdue loans", ("Pick the time window", "Review color contrast", "Link the Desk guide")),
        ("Explore trend alerts", ("Describe alert ownership", "Review notification limits", "Defer external paging"))),
     'def percentile(values, p):\n    ordered = sorted(values)\n    if not ordered:\n        return 0\n    index = int(len(ordered) * p / 100)\n    return ordered[min(index, len(ordered) - 1)]\n',
     'self.assertEqual(api["percentile"]([1, 2, 3, 4], 50), 3)',
     'self.assertEqual(api["percentile"]([10, 20, 30, 40, 50], 100), 50)'),
    ("kiosk-sketch", "Kiosk Sketch", "🖥", "A large-text self-service screen", (
        ("Describe the kiosk screen", ("List the three actions", "Define the text sizes", "Document fixture screens")),
        ("Scale text by distance", ("Compute the scale", "Review the cap", "Show a preview")),
        ("Sketch a return flow", ("Describe the scan step", "Review shared-device privacy", "Defer payment collection")),
        ("Explore voice prompts", ("Sketch the prompt list", "Review quiet hours", "Defer translated prompts"))),
     'def font_scale(distance_cm):\n    return round(1.0 + max(0, distance_cm - 40) / 100, 2)\n',
     'self.assertEqual(api["font_scale"](40), 1.0)', 'self.assertEqual(api["font_scale"](90), 1.5)'),
    ("lantern-translate", "Lantern Translate", "🏮", "Return notes in every desk language", (
        ("Describe the language list", ("List supported languages", "Define the fallback", "Document fixture phrases")),
        ("Pick a language", ("Match the preferred language", "Review the fallback", "Keep choices local")),
        ("Translate the return note", ("Choose the phrase set", "Review accessibility wording", "Link the Guide checklist")),
        ("Explore regional wording", ("List regional terms", "Review terminology ownership", "Defer machine translation"))),
     'def pick_language(preferred, available):\n    return preferred if preferred in available else "en"\n',
     'self.assertEqual(api["pick_language"]("es", ["en", "es"]), "es")', 'self.assertEqual(api["pick_language"]("fr", ["en", "es"]), "en")'),
)

SUBJECTS = {
    "tideline-auth": ("docs: sign-in rules", "feat: lockout window", "test: lockout"),
    "mooring-sync": ("docs: sync queue", "feat: next batch", "test: batching"),
    "lighthouse-metrics": ("docs: weekly report", "feat: percentile", "test: percentile"),
    "kiosk-sketch": ("docs: kiosk screen", "feat: font scale", "test: font scale"),
    "lantern-translate": ("docs: language list", "feat: pick language", "test: fallback"),
}

# Newest commit per project: (age in minutes, subject). Varied, believable ages.
RECENT = {
    "harbor-desk": (38, "feat(desk): show the return date at checkout"),
    "harbor-api": (95, "fix(api): reject overbooked requests"),
    "harbor-pocket": (22, "feat(pocket): keep unsent notes in order"),
    "harbor-guide": (310, "docs(guide): list the case contents for a return"),
    "harbor-ops": (1620, "docs(ops): record the expiry boundary"),
    "tideline-auth": (190, "feat(auth): cap the lockout at fifteen minutes"),
    "mooring-sync": (14, "feat(sync): persist the retry cursor"),
    "lighthouse-metrics": (75, "feat(metrics): add a checkout-time percentile"),
    "kiosk-sketch": (480, "chore(kiosk): sketch the large-text layout"),
    "lantern-translate": (4300, "docs(translate): list the supported languages"),
}


def git(repo, env, *args):
    subprocess.run(["git", "-c", "commit.gpgSign=false", "-c", "core.hooksPath=/dev/null", *args],
                   cwd=repo, env=env, check=True, capture_output=True, text=True)


def harden(root, now, env):
    """Hygiene files so the health audit is quiet, extra roadmap rows for the
    Desk, one recent commit per project, a real remote name for status."""
    projects = root / "projects"
    for repo in sorted(projects.iterdir()):
        (repo / ".gitignore").write_text(".build/\nnode_modules/\n__pycache__/\n*.pyc\n.env\n.DS_Store\n")
        (repo / "ruff.toml").write_text('line-length = 100\n')
        (repo / ".pre-commit-config.yaml").write_text(
            "repos:\n  - repo: https://github.com/astral-sh/ruff-pre-commit\n    rev: v0.6.0\n    hooks:\n      - id: ruff\n")
        tests = repo / "tests"
        tests.mkdir(exist_ok=True)
        (tests / "test_harbor_rules.py").write_text(
            '"""Offline fixture rule checks."""\nimport subprocess, sys\n\n\ndef test_rules():\n'
            '    assert subprocess.run([sys.executable, "-I", "checks.py"],\n'
            '                          cwd=str(__file__).rsplit("/tests/", 1)[0]).returncode == 0\n')
        manifest = repo / "commandem.toml"
        text = manifest.read_text()
        text = re.sub(r'^note = "Seeded scenario status[^\n]*\n', "", text, flags=re.M)
        # demo_workspace marks three tasks per project "ask" (owner steps). On ten projects that is
        # 30 "Needs you" items; the story here is three (approval, stalled session, failing check).
        text = re.sub(r'^state = "ask"\n', "", text, flags=re.M)
        if "[hooks]" not in text:
            text = text.replace('tags = ["demo", "harbor"]\n',
                                'tags = ["demo", "harbor"]\n\n[hooks]\nroadmap_push_binding = false\n'
                                'memory_capture_hook = false\nticket_stamp_hook = false\n', 1)
        manifest.write_text(text)
        git(repo, env, "remote", "add", "origin", "https://example.invalid/harbor.git")
    desk = projects / "harbor-desk" / "commandem.toml"
    text = desk.read_text()
    for task in ("Show the return date", "Avoid collecting borrower identity", "Show availability from API",
                 "Match Pocket terminology"):
        text = re.sub(r'(title = "%s"\n)(?!done)' % re.escape(task), r"\1done = true\n", text, count=1)
    # Five Missions in all, so the Plan board and its list both fit in one window.
    extra = (("Link the Pocket pickup", "now", ("Show the pickup window", "Match Pocket terminology", "Review unavailable equipment"), (1, 0, 0)),)
    for n, (title, status, tasks, done) in enumerate(extra):
        text += f'\n[[mission]]\nid = "{dw.identity("m", "desk-extra", str(n))}"\ntitle = "{title}"\nstatus = "{status}"\ncampaign = "A clear lending counter"\n'
        for i, (task, d) in enumerate(zip(tasks, done)):
            text += f'\n[[mission.task]]\nid = "{dw.identity("t", "desk-extra", str(n), str(i))}"\ntitle = "{task}"\n' + ("done = true\n" if d else "")
    desk.write_text(text)
    # Lighthouse's check really fails: the percentile off-by-one the opposite
    # test catches (the stored report below is the real output of this run).
    lh = projects / "lighthouse-metrics"
    src = (lh / "harbor.py").read_text()
    (lh / "harbor.py").write_text(src.replace("return ordered[min(index, len(ordered) - 1)]",
                                              "return ordered[index - 1]"))
    for repo in sorted(projects.iterdir()):
        stamp = (now - dt.timedelta(minutes=RECENT[repo.name][0])).strftime("%Y-%m-%dT%H:%M:%S+00:00")
        e = dict(env, GIT_AUTHOR_DATE=stamp, GIT_COMMITTER_DATE=stamp)
        git(repo, e, "add", "-A")
        git(repo, e, "commit", "-m", RECENT[repo.name][1])
        if repo.name == "harbor-desk":
            git(repo, e, "checkout", "-b", "feature/return-date")


PROBE = (
    "import json, runpy\n"
    "ns = runpy.run_path('checks.py', run_name='probe')\n"
    "out = []\n"
    "for name in ('test_healthy', 'test_opposite'):\n"
    "    try:\n"
    "        getattr(ns['Rules'](name), name)()\n"
    "        out.append({'name': name, 'ok': True})\n"
    "    except AssertionError as error:\n"
    "        out.append({'name': name, 'ok': False, 'msg': str(error)})\n"
    "print(json.dumps(out))\n"
)


def real_check(repo):
    """Run the project's two real offline checks; return (exit code, results)."""
    proc = subprocess.run([sys.executable, "-I", "-c", PROBE], cwd=repo, capture_output=True, text=True)
    results = json.loads(proc.stdout.strip().splitlines()[-1])
    return (0 if all(r["ok"] for r in results) else 1), results


def jsonl(path, lines):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("".join(json.dumps(x) + "\n" for x in lines))


def write_state(root, support, home, now):
    iso = lambda t: t.strftime("%Y-%m-%dT%H:%M:%SZ")  # noqa: E731
    ago = lambda m: now - dt.timedelta(minutes=m)  # noqa: E731
    projects = root / "projects"
    dirs = {p.name: str(p) for p in projects.iterdir()}
    names = {p[0]: p[1] for p in dw.PROJECTS}
    # Registry: replace the seeded entries.
    reg = support / "projects"
    if reg.exists():
        shutil.rmtree(reg)
    reg.mkdir(parents=True)
    for slug, name in names.items():
        text = f'name = {json.dumps(name)}\nworking_dir = {json.dumps(dirs[slug])}\nforge = "none"\n'
        if slug == "lighthouse-metrics":
            text += 'check_command = "python3 -I checks.py"\ncheck_interval_minutes = 30\n'
        (reg / (slug + ".toml")).write_text(text)
    groups = support / "groups"
    if groups.exists():
        shutil.rmtree(groups)
    groups.mkdir(parents=True)
    for name, emoji, desc, members in GROUPS:
        (groups / (name.lower() + ".toml")).write_text(
            f'name = {json.dumps(name)}\nemoji = {json.dumps(emoji, ensure_ascii=False)}\n'
            f'description = {json.dumps(desc)}\nmembers = {json.dumps(members)}\n')

    def run(rid, project, agent, model, task, phase, minutes, live=None):
        r = {"run_id": rid, "project": project, "agent": agent, "model": model, "task": task, "phase": phase,
             "enqueued_at": iso(ago(minutes + 1)), "unattended": True}
        if phase in ("executing", "planning"):
            r["started_at"] = iso(ago(minutes))
        return r

    runs = [
        run("run-h1", "Harbor Desk", "claude", "sonnet", "Show the return date on checkout", "executing", 18),
        run("run-h2", "Harbor Desk", "codex", "gpt-5", "Link the Pocket pickup", "executing", 9),
        run("run-h5", "Harbor Desk", "antigravity", "default", "Review the pickup wording", "executing", 4),
        run("run-h6", "Harbor Pocket", "grok", "grok-4", "Draft the pickup reminder wording", "executing", 7),
        run("run-h3", "Mooring Sync", "codex", "gpt-5", "Resume interrupted syncs", "executing", 6),
        run("run-h4", "Kiosk Sketch", "claude", "sonnet", "Try a large-text kiosk screen", "queued", 2),
    ]
    agents = {
        "Harbor Desk": {"agent": "claude", "project": "Harbor Desk", "task": "Show the return date on checkout",
                        "plan": "", "phase": "executing", "model": "sonnet", "created_at": iso(ago(18)),
                        "updated_at": iso(ago(1)), "run_id": "run-h1"},
        "Mooring Sync": {"agent": "codex", "project": "Mooring Sync", "task": "Resume interrupted syncs",
                         "plan": "", "phase": "executing", "model": "gpt-5", "created_at": iso(ago(6)),
                         "updated_at": iso(ago(1)), "run_id": "run-h3"},
    }
    (support / "agents.json").write_text(json.dumps({"schema_version": 2, "agents": agents, "runs": runs}, indent=2))

    # Approval: owned by a live process (a long sleep) so the registry keeps it.
    sleeper = subprocess.Popen(["sleep", "7200"], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                               stderr=subprocess.DEVNULL, start_new_session=True)
    started = subprocess.run(["ps", "-p", str(sleeper.pid), "-o", "lstart="], capture_output=True, text=True).stdout.strip()
    appr = support / "approvals"
    if appr.exists():
        shutil.rmtree(appr)
    appr.mkdir(parents=True)
    (appr / "appr-h1.json").write_text(json.dumps({
        "id": "appr-h1", "project": "Harbor Pocket", "tool": "Bash", "preview": "python3 -I checks.py",
        "socket": str(support / "appr-h1.sock"), "owner_pid": sleeper.pid, "proc_started": started,
        "created_at": iso(ago(2)), "pattern": "python3 -I checks.py", "kind": "gate"}, indent=2))
    (support / "demo_fleet_sleeper.pid").write_text(str(sleeper.pid))

    # Stalled: you spoke last in the Claude transcript, 48 minutes ago.
    claude = home / ".claude" / "projects"
    if claude.exists():
        shutil.rmtree(claude)
    tdir = claude / re.sub(r"[^A-Za-z0-9]", "-", dirs["tideline-auth"])
    spoke = ago(48)
    jsonl(tdir / "7c1e2a90-0000-4000-8000-000000000001.jsonl", [
        {"type": "assistant", "timestamp": iso(ago(57)) .replace("Z", ".000Z"),
         "message": {"role": "assistant", "model": "claude-sonnet-4-5",
                     "content": [{"type": "text", "text": "The lockout window is capped at fifteen minutes. Want the staff override next?"}]}},
        {"type": "user", "timestamp": iso(spoke).replace("Z", ".000Z"),
         "message": {"role": "user", "content": "Yes. Add the override, and keep the audit entry free of names."}},
    ])
    ts = spoke.timestamp()
    for f in tdir.glob("*.jsonl"):
        os.utime(f, (ts, ts))

    # Recently active Claude sessions (the agent spoke last) so running projects
    # read "working Nm ago" in the sidebar, the way the real app marks them.
    for slug, minutes, text in (("harbor-desk", 2, "Running the offline checks after the checkout change."),
                                ("mooring-sync", 4, "Reading the retry cursor before changing the resume path.")):
        d = claude / re.sub(r"[^A-Za-z0-9]", "-", dirs[slug])
        when = ago(minutes)
        jsonl(d / ("5a7d0e11-0000-4000-8000-0000000000%02d.jsonl" % minutes), [
            {"type": "user", "timestamp": iso(ago(minutes + 6)).replace("Z", ".000Z"),
             "message": {"role": "user", "content": "Go ahead."}},
            {"type": "assistant", "timestamp": iso(when).replace("Z", ".000Z"),
             "message": {"role": "assistant", "model": "claude-sonnet-4-5",
                         "content": [{"type": "text", "text": text}]}}])
        for f in d.glob("*.jsonl"):
            os.utime(f, (when.timestamp(), when.timestamp()))

    # Failing check: the real result of running the project's own check.
    code, results = real_check(root / "projects" / "lighthouse-metrics")
    report = {"project": "Lighthouse Metrics", "check_command": "python3 -I checks.py",
              "working_dir": dirs["lighthouse-metrics"], "results": results, "exit_code": code,
              "duration_ms": 180, "started_at": iso(ago(11))}
    (support / "check_state.json").write_text(json.dumps(
        {"schema_version": 1, "reports": {"Lighthouse Metrics": report}}, indent=2))
    extras = write_profile_and_usage(support, home, names, now)
    # Stale caches from earlier fixtures would mask the new state.
    for stale in ("snapshot-cache.json", "health.json", "action_summaries.json", "mission_land_cache.json"):
        (support / stale).unlink(missing_ok=True)
    return {"check_exit": code, "check_results": results, **extras}


FIXTURES = Path(__file__).resolve().parent / "fixtures" / "demo_fleet"


def write_profile_and_usage(support, home, names, now):
    """Icons, owner profile, named accounts and usage numbers, all as the plain
    files the real readers use (icons/, claude_usage.json, account registries)."""
    iso = lambda t: t.strftime("%Y-%m-%dT%H:%M:%SZ")  # noqa: E731
    icons = support / "icons"
    if icons.exists():
        shutil.rmtree(icons)
    icons.mkdir(parents=True)
    for slug, name in names.items():
        shutil.copyfile(FIXTURES / (slug + ".png"), icons / (name + ".png"))
    demo = support / "demo_fleet"
    demo.mkdir(exist_ok=True)
    shutil.copyfile(FIXTURES / "profile.png", demo / "profile.png")
    (demo / "profile.json").write_text(json.dumps({"name": "Sam Rivera", "handle": "samr"}))
    # Named accounts: Claude "work", Codex "personal" (registries are plain JSON).
    work = support / "agent-accounts" / "claude" / "work"
    work.mkdir(parents=True, exist_ok=True)
    (support / "agent-accounts" / "claude" / "accounts.json").write_text(json.dumps(
        {"profiles": [{"name": "work", "home": str(work), "managed": True}]}))
    personal = support / "agent-accounts" / "codex" / "personal"
    personal.mkdir(parents=True, exist_ok=True)
    (support / "codex_accounts.json").write_text(json.dumps(
        {"profiles": [{"name": "personal", "home": str(personal), "managed": True}]}))
    # Claude usage in the cache `commandem statusline` writes (default and work).
    def claude_cache(profile):
        return {"schema_version": 2, "captured_at": iso(now), "profile": profile, "rate_limits": {
            "five_hour": {"used_percentage": 18, "resets_at": int((now + dt.timedelta(hours=3, minutes=12)).timestamp())},
            "seven_day": {"used_percentage": 34, "resets_at": int((now + dt.timedelta(days=3, hours=9)).timestamp())}}}
    (support / "claude_usage.json").write_text(json.dumps(claude_cache("default")))
    (work / "usage.json").write_text(json.dumps(claude_cache("work")))
    # Codex quota has no cache seam in the Go reader (it asks the provider's app
    # server), so the capture harness decodes this file with the app's own
    # CodexQuotaReport decoder. Antigravity has no percentage meter in the app.
    (demo / "codex_quota.json").write_text(json.dumps({
        "account": "personal", "checkedAt": iso(now),
        "rateLimits": {"limitId": "codex",
                       "primary": {"usedPercent": 12, "windowDurationMins": 300,
                                   "resetsAt": (now + dt.timedelta(hours=3, minutes=40)).timestamp()},
                       "secondary": {"usedPercent": 31, "windowDurationMins": 10080,
                                     "resetsAt": (now + dt.timedelta(days=4, hours=2)).timestamp()}}}))
    return {"icons": len(names), "accounts": ["claude:work", "codex:personal"]}


def unread(support, home):
    """Two unread board messages through the real verb, into the private dir."""
    cli = shutil.which("commandem") or os.path.expanduser("~/go/bin/commandem")
    env = {"PATH": os.defpath + ":/opt/homebrew/bin", "HOME": str(home), "COMMANDEM_HOME": str(support),
           "COMMANDEM_SUPPORT_DIR": str(support)}
    sent = 0
    for target, text in (("Harbor API", "Pocket needs the pickup window by Friday."),
                         ("Harbor Guide", "Desk wording changed; please re-read the return checklist.")):
        done = subprocess.run([cli, "tell", target, text], env=env, capture_output=True, text=True)
        sent += done.returncode == 0
    return sent


SQUADRON = ("Link the Pocket pickup lanes", "Harbor Desk", "desk-lead", (
    # (member, role, agent, model, task, status)
    ("desk-lead", "coordinator", "claude", "sonnet", "Coordinate the pickup-window change", "running"),
    ("pocket-build", "builder", "codex", "gpt-5", "Show the pickup window in Pocket", "running"),
    ("pocket-copy", "writer", "grok", "grok-4", "Draft the pickup reminder wording", "running"),
    ("api-check", "checker", "claude", "haiku", "Run the offline checks for the API change", "waiting_build_slot"),
    ("guide-docs", "writer", "antigravity", "default", "Update the return checklist wording", "done"),
))


def squadron(support, home):
    """One open squadron through the real verbs (never hand-written JSON), so the
    Bridge squadron section is populated. Returns the member count."""
    cli = shutil.which("commandem") or os.path.expanduser("~/go/bin/commandem")
    env = {"PATH": os.defpath + ":/opt/homebrew/bin", "HOME": str(home), "COMMANDEM_HOME": str(support),
           "COMMANDEM_SUPPORT_DIR": str(support)}

    def verb(*args):
        done = subprocess.run([cli, "squadron", *args], env=env, capture_output=True, text=True)
        if done.returncode:
            raise subprocess.SubprocessError(f"squadron {args[0]}: {done.stderr.strip()}")
        return done.stdout.strip()

    title, project, coordinator, members = SQUADRON
    sid = verb("new", project, "--title", title, "--as", coordinator)
    for name, role, agent, model, task, status in members:
        verb("join", project, "--squadron", sid, "--as", name, "--role", role, "--agent", agent, "--model", model,
             "--task", task, "--status", "running" if status == "done" else status)
        if status == "done":
            verb("leave", project, "--squadron", sid, "--as", name, "--done")
    return len(members)


GUARD_PROJECT = "Harbor Desk"
GUARD_MISSION = "Link the Pocket pickup"
GUARD = (
    # (member, role, agent, model, duty, reason)
    ("desk-lead", "coordinator", "claude", "sonnet", "active", ""),
    ("pocket-build", "builder", "codex", "gpt-5", "active", ""),
    ("kiosk-build", "builder", "antigravity", "default", "standby", ""),
    ("desk-review", "reviewer", "grok", "grok-4", "standby", ""),
    ("night-watch", "checker", "claude", "haiku", "parked", "Off shift until the Friday pickup window opens"),
)


def admirals_guard(support, home):
    """One standing squadron (UI label "Admiral's Guard") through the real verbs:
    five members on mixed duty and claimed tasks on its Mission board. Members
    stay silent like the regular seed (no in-process flag). Returns the member count."""
    cli = shutil.which("commandem") or os.path.expanduser("~/go/bin/commandem")
    env = {"PATH": os.defpath + ":/opt/homebrew/bin", "HOME": str(home), "COMMANDEM_HOME": str(support),
           "COMMANDEM_SUPPORT_DIR": str(support)}

    def verb(*args):
        done = subprocess.run([cli, "squadron", *args], env=env, capture_output=True, text=True)
        if done.returncode:
            raise subprocess.SubprocessError(f"squadron {args[0]}: {done.stderr.strip()}")
        return done.stdout.strip()

    sid = verb("new", GUARD_PROJECT, "--standing", "--as", GUARD[0][0])
    out = subprocess.run([cli, "roadmap", "--json", GUARD_PROJECT], env=env, cwd=support, capture_output=True, text=True)
    missions = json.loads(out.stdout)["missions"] if out.returncode == 0 else []
    mid = next((m.get("id") for m in missions if m.get("title") == GUARD_MISSION), "")
    if not mid:
        raise subprocess.SubprocessError("roadmap: the pickup Mission was not found")
    verb("link", GUARD_PROJECT, sid, "--mission", mid)
    for name, role, agent, model, duty, reason in GUARD:
        verb("join", GUARD_PROJECT, "--squadron", sid, "--as", name, "--role", role, "--agent", agent,
             "--model", model, "--task", "Standing duty: " + role, "--dir", str(support / "guard_lanes" / name))
        if duty != "active":
            verb("duty", GUARD_PROJECT, sid, "--as", name, "--" + duty, *(["--reason", reason] if reason else []))
    verb("queue", GUARD_PROJECT, sid, "--resume")
    # Claims last: a claim wakes a member to active, and duty is refused while one is held.
    for name in ("desk-lead", "pocket-build"):
        verb("claim", GUARD_PROJECT, sid, "--as", name)
    return len(GUARD)


ADMIRAL_HOST = "Harbor API"  # the first project by name: the pane that hosts the Admiral chat
ADMIRAL_SESSION = "a11d0a01-0000-4000-8000-000000000001"
ADMIRAL_TURNS = (
    ("user", "Status on the pickup-window work? Put every lane on it."),
    ("assistant", "Four lanes, one squadron. Claude coordinates the Desk change and owns the checkout copy."),
    ("assistant", "Codex builds the pickup window in Pocket. Antigravity updates the return checklist wording in the Guide."),
    ("assistant", "Grok drafts the pickup reminder text. All four work under the same rules and each keeps its evidence."),
    ("user", "Good. Tell me when something needs me."),
    ("assistant", "One decision is waiting: how long Pocket holds a reserved item. It is in your steps with two options."),
)

OWNER_STEP = ("Choose how long Pocket holds a reserved item",
              "Pocket and Desk both need the hold length before the pickup window ships.",
              ("Hold for 24 hours", "Hold for 48 hours"))


def cli_env(support, home):
    return {"PATH": os.defpath + ":/opt/homebrew/bin", "HOME": str(home), "COMMANDEM_HOME": str(support),
            "COMMANDEM_SUPPORT_DIR": str(support)}


def admiral(support, home, root, now):
    """Bring the Admiral online through the real verb and write the synthetic Claude session the
    Admiral chat resumes (a made-up transcript in the demo HOME, never a real one). Returns the
    transcript path and writes demo_fleet/admiral_defaults.sh, the app preferences the guest sets
    so the chat resumes it (the host never touches real preferences)."""
    cli = shutil.which("commandem") or os.path.expanduser("~/go/bin/commandem")
    done = subprocess.run([cli, "admiral", "resume"], env=cli_env(support, home), capture_output=True, text=True)
    if done.returncode:
        raise subprocess.SubprocessError(f"admiral resume: {done.stderr.strip()}")
    repo = root / "projects" / "harbor-api"
    iso = lambda t: t.strftime("%Y-%m-%dT%H:%M:%S.000Z")  # noqa: E731
    lines = []
    for i, (who, text) in enumerate(ADMIRAL_TURNS):
        when = now - dt.timedelta(minutes=30 - 4 * i)
        msg = {"role": who, "content": text} if who == "user" else {
            "role": who, "model": "claude-sonnet-4-5", "content": [{"type": "text", "text": text}]}
        lines.append({"type": who, "timestamp": iso(when), "sessionId": ADMIRAL_SESSION, "cwd": str(repo), "message": msg})
    path = home / ".claude" / "projects" / re.sub(r"[^A-Za-z0-9]", "-", str(repo)) / (ADMIRAL_SESSION + ".jsonl")
    jsonl(path, lines)
    ns = ADMIRAL_HOST + "\x01admiral"
    demo = support / "demo_fleet"
    demo.mkdir(exist_ok=True)
    (demo / "admiral_session.json").write_text(json.dumps(
        {"host": ADMIRAL_HOST, "namespace": ns, "session": ADMIRAL_SESSION, "transcript": str(path)}))
    (demo / "admiral_defaults.sh").write_text(
        "# Run by live-snapshots-guest.sh with HOME=cw-home: point the Admiral chat at the staged session.\n"
        f"d=com.scarcrux.commandem.menubar\nns=$(printf 'Harbor API\\001admiral')\n"
        f"defaults write $d commandem.admiralTab.namespace -string \"$ns\"\n"
        f"defaults write $d \"commandem.chatLiveSessionByPane.claude.$ns\" -string {ADMIRAL_SESSION}\n")
    return str(path)


def owner_step(support, home):
    """One routed owner decision through the real roadmap verb, on Harbor Desk's pickup Mission."""
    cli = shutil.which("commandem") or os.path.expanduser("~/go/bin/commandem")
    env = cli_env(support, home)
    out = subprocess.run([cli, "roadmap", "--json", "Harbor Desk"], env=env, cwd=support, capture_output=True, text=True)
    missions = json.loads(out.stdout)["missions"] if out.returncode == 0 else []
    number = next((i for i, m in enumerate(missions, 1) if m.get("title") == "Link the Pocket pickup"), 0)
    if not number:
        raise subprocess.SubprocessError("roadmap: the pickup Mission was not found")
    title, why, options = OWNER_STEP
    note = f"{why} The chosen length is relayed to the lanes.\n\n```options\n" + "\n".join(options) + "\n```"
    done = subprocess.run([cli, "roadmap", "--set", str(number), "--add-task", title, "--task-state", "ask",
                           "--step-kind", "decision", "--task-note", note, "Harbor Desk"],
                          env=env, cwd=support, capture_output=True, text=True)
    if done.returncode:
        raise subprocess.SubprocessError(f"roadmap: {done.stderr.strip()}")
    return number


def seed(root, support, home):
    now = dt.datetime.now(dt.timezone.utc).replace(microsecond=0)
    dw.PROJECTS = dw.PROJECTS + EXTRA
    dw.COMMIT_SUBJECTS = {**dw.COMMIT_SUBJECTS, **SUBJECTS}
    dw.seed_workspace(root, now.date())
    env = {"PATH": os.defpath, "HOME": str(home), "LC_ALL": "C", "TZ": "UTC", "GIT_CONFIG_NOSYSTEM": "1",
           "GIT_CONFIG_GLOBAL": os.devnull, "GIT_TERMINAL_PROMPT": "0",
           "GIT_AUTHOR_NAME": "Commandem Demo", "GIT_AUTHOR_EMAIL": "demo@users.noreply.github.com",
           "GIT_COMMITTER_NAME": "Commandem Demo", "GIT_COMMITTER_EMAIL": "demo@users.noreply.github.com"}
    harden(root, now, env)
    info = write_state(root, support, home, now)
    info["unread_sent"] = unread(support, home)
    info["squadron_members"] = squadron(support, home)
    info["guard_members"] = admirals_guard(support, home)
    info["admiral_transcript"] = admiral(support, home, root, now)
    info["owner_step_mission"] = owner_step(support, home)
    git(root / "projects" / "harbor-desk", env, "commit", "-am", "docs(desk): ask for the pickup hold length")
    return info


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("action", choices=["seed"])
    ap.add_argument("--root", required=True, help="new, nonexistent fleet root")
    ap.add_argument("--support", required=True, help="private COMMANDEM_SUPPORT_DIR to overwrite")
    ap.add_argument("--home", required=True, help="private HOME for Claude transcripts")
    args = ap.parse_args(argv)
    support, home = Path(args.support), Path(args.home)
    for p in (support, home):
        if not p.is_dir() or "/private/tmp/" not in os.path.realpath(p) + "/":
            ap.exit(2, f"refused: {p} must be an existing private temp directory\n")
    try:
        info = seed(Path(args.root), support, home)
    except (dw.SeedError, OSError, subprocess.SubprocessError) as error:
        ap.exit(1, f"seed refused: {error}\n")
    print(json.dumps({"root": args.root, "projects": len(dw.PROJECTS), **info}))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
