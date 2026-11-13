#!/usr/bin/env python3
"""Backstop for the visual/soak harnesses: the owner's REAL preference domains
must be unchanged after a harness run, however it ended.

  prefs_guard.py begin  DIR   # export each guarded domain to DIR/<domain>.plist
  prefs_guard.py verify DIR   # re-export, diff, restore on change, exit 1 loudly

Trigger (2026-11-12): killed `make snapshots` runs left the owner's chat style
at vsCode + Green because the harness restored prefs in a `defer`. The harness
now runs in a throwaway domain (HarnessPrefsIsolation.swift); this is the
independent control that proves it, and repairs the domain if it ever fails.

Domains: COMMANDEM_PREFS_GUARD_DOMAINS (comma list) else the debug-binary
domain and the installed-app domain. If the installed app is RUNNING, a change
in the installed-app domain is reported but not treated as the harness's
fault (the live app legitimately writes its own window state).
"""
import os
import plistlib
import subprocess
import sys
import tempfile

DEFAULT = ["CommandemMenuBar", "com.scarcrux.commandem.menubar"]
LIVE_APP_DOMAIN = "com.scarcrux.commandem.menubar"


def domains():
    v = os.environ.get("COMMANDEM_PREFS_GUARD_DOMAINS")
    return [d for d in v.split(",") if d] if v else DEFAULT


def read_text(domain):
    """Canonical text of the domain (`defaults read` sorts keys), or None if absent."""
    r = subprocess.run(["defaults", "read", domain], capture_output=True)
    if r.returncode != 0:
        return None
    return r.stdout.decode("utf-8", "replace")


def by_key(text):
    """Split `defaults read` output into {top-level key: block text}."""
    out, cur = {}, None
    for line in (text or "").splitlines():
        if line.startswith("    ") and not line.startswith("     ") and "=" in line:
            cur = line.strip().split(" =", 1)[0].strip('"')
            out[cur] = line + "\n"
        elif cur is not None and line != "}":
            out[cur] += line + "\n"
    return out


def plist_path(d, domain):
    return os.path.join(d, domain + ".plist")


def text_path(d, domain):
    return os.path.join(d, domain + ".txt")


def begin(d):
    os.makedirs(d, exist_ok=True)
    for dom in domains():
        text = read_text(dom)
        marker = plist_path(d, dom) + ".absent"
        if text is None:
            open(marker, "w").close()
            continue
        if os.path.exists(marker):
            os.remove(marker)
        # Binary plist export is the restore source; the text is the comparand.
        subprocess.run(["defaults", "export", dom, plist_path(d, dom)], check=True)
        with open(text_path(d, dom), "w") as f:
            f.write(text)
    print("commandem: prefs-guard: saved %s" % ", ".join(domains()))


def app_running():
    return subprocess.run(["pgrep", "-f", "Commandem.app/Contents/MacOS/"],
                          capture_output=True).returncode == 0


def verify(d):
    bad = False
    for dom in domains():
        absent = os.path.exists(plist_path(d, dom) + ".absent")
        before = None if absent else open(text_path(d, dom)).read()
        after = read_text(dom)
        if before == after:
            print("commandem: prefs-guard: %s unchanged (%d keys)" % (dom, len(by_key(after))))
            continue
        b, a = by_key(before), by_key(after)
        changed = sorted(k for k in set(a) | set(b) if a.get(k) != b.get(k))
        advisory = dom == LIVE_APP_DOMAIN and app_running()
        print("commandem: prefs-guard: %s CHANGED %d key(s)%s: %s" % (
            dom, len(changed),
            " (installed app is running; not restoring)" if advisory else "",
            ", ".join(k[:80] for k in changed)))
        if advisory:
            continue
        bad = True
        if absent:
            subprocess.run(["defaults", "delete", dom], capture_output=True)
        else:
            # `defaults import` MERGES, so drop the domain first to make the
            # restore exact (keys added by the run must go too).
            subprocess.run(["defaults", "delete", dom], capture_output=True)
            subprocess.run(["defaults", "import", dom, plist_path(d, dom)], check=False)
        print("commandem: prefs-guard: restored %s to its pre-run state" % dom)
    if bad:
        print("commandem: FAIL -- a harness run changed the real preferences. The domain was restored;")
        print("  the isolation in HarnessPrefsIsolation.swift was bypassed. Fix that before trusting any harness run.")
        sys.exit(1)


if __name__ == "__main__" and len(sys.argv) == 3 and sys.argv[1] in ("begin", "verify"):
    (begin if sys.argv[1] == "begin" else verify)(sys.argv[2])
else:
    sys.exit("usage: prefs_guard.py begin|verify DIR")
