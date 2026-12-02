#!/usr/bin/env python3
"""Stage the fictional Harbor demo fleet for a click-window capture in the VM.

Seeds scripts/demo_fleet.py on the host under a private /private/tmp work dir,
activates the Midnight theme in the seeded support dir, then rewrites every host
path to the guest path so the guest app reads it in place. Three directories are
produced for vm-run.sh --stage-extra: live-support, cw-fleet and cw-home.

    cw_harbor_stage.py WORKDIR GUEST_RUN_DIR

The approval's owner process is a host pid; the guest starts its own (see
live-snapshots-guest.sh, CW_HARBOR=1). No real project, path or account is read.
"""
import os
import re
import shutil
import signal
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent


def main(argv):
    if len(argv) != 3:
        print(__doc__, file=sys.stderr)
        return 2
    work = Path(argv[1])
    guest = argv[2].rstrip("/")
    if "/private/tmp/" not in os.path.realpath(work) + "/":
        print(f"refused: {work} must be under /private/tmp", file=sys.stderr)
        return 2
    work.mkdir(parents=True, exist_ok=True)
    work = Path(os.path.realpath(work))
    support, fleet, home = work / "live-support", work / "cw-fleet", work / "cw-home"
    for d in (support, home):
        d.mkdir(parents=True, exist_ok=True)
    clean = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    subprocess.run([sys.executable, str(HERE / "demo_fleet.py"), "seed", "--root", str(fleet),
                    "--support", str(support), "--home", str(home)], check=True, env=clean)
    pidfile = support / "demo_fleet_sleeper.pid"
    if pidfile.exists():  # the seed's host sleeper is useless in the guest
        try:
            os.kill(int(pidfile.read_text().strip()), signal.SIGTERM)
        except (OSError, ValueError):
            pass
        pidfile.unlink()
    env = dict(clean, COMMANDEM_SUPPORT_DIR=str(support))
    subprocess.run(["commandem", "theme", "use", "Commandem Midnight"], check=True, env=env,
                   stdout=subprocess.DEVNULL)
    # Standing directives current: without a managed block every project reads "behind on
    # directives" and the Notifications screen carries a directive-sync row. Apply, then commit
    # so the working trees stay clean.
    benv = dict(env, HOME=str(home), COMMANDEM_HOME=str(support), COMMANDEM_NO_DEMOTE="1")
    subprocess.run(["commandem", "brief", "--apply"], check=True, env=benv, stdout=subprocess.DEVNULL)
    gid = ["-c", "user.name=Commandem Demo", "-c", "user.email=demo@users.noreply.github.com", "-c", "commit.gpgSign=false"]
    for repo in sorted((fleet / "projects").iterdir()):
        subprocess.run(["git", "-C", str(repo), *gid, "add", "-A"], check=True, env=clean, stdout=subprocess.DEVNULL)
        subprocess.run(["git", "-C", str(repo), *gid, "commit", "-q", "-m", "docs: sync standing directives"],
                       check=True, env=clean, stdout=subprocess.DEVNULL)
    # Rewrite host paths to guest paths in text files (never inside .git objects).
    mapping = {str(support): f"{guest}/live-support", str(fleet): f"{guest}/cw-fleet", str(home): f"{guest}/cw-home"}
    changed = 0
    for root in (support, fleet, home):
        for p in root.rglob("*"):
            if not p.is_file() or p.is_symlink() or ".git/objects" in str(p):
                continue
            try:
                text = p.read_text()
            except (UnicodeDecodeError, OSError):
                continue
            new = text
            for old, dst in mapping.items():
                new = new.replace(old, dst)
            if new != text:
                p.write_text(new)
                changed += 1
    # Claude transcript directories are named after the (now guest) project path.
    proj = home / ".claude" / "projects"
    if proj.is_dir():
        for d in list(proj.iterdir()):
            for old, dst in mapping.items():
                if d.name == re.sub(r"[^A-Za-z0-9]", "-", old) or d.name.startswith(re.sub(r"[^A-Za-z0-9]", "-", old)):
                    new_name = re.sub(r"[^A-Za-z0-9]", "-", dst) + d.name[len(re.sub(r"[^A-Za-z0-9]", "-", old)):]
                    d.rename(proj / new_name)
                    break
    leftovers = subprocess.run(["grep", "-rIl", "--exclude-dir=objects", str(work)] + [str(support), str(home)],
                               capture_output=True, text=True).stdout.split()
    print(f"cw_harbor_stage: rewrote {changed} files; host-path leftovers: {len(leftovers)}")
    for p in leftovers[:5]:
        print("  leftover:", p)
    return 1 if leftovers else 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
