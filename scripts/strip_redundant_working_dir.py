#!/usr/bin/env python3
"""Drop a manifest's `working_dir` line when it merely restates the manifest's
own directory.

registry.ProjectFromManifest resolves an ABSENT working_dir to the manifest's
directory (internal/registry/manifest.go:120), so an absolute path pointing
there carries no information -- it only pins the file to one machine, which is
why 37 of 47 manifests are gitignored or left uncommitted. A working_dir that
points ELSEWHERE is a real override and is never touched.

Dry-run by default.
"""
import json, os, re, subprocess, sys

PAT = re.compile(r'^([ \t]*)working_dir\s*=\s*["\']([^"\']*)["\'][^\n]*\n', re.M)

def expand(p):
    return os.path.realpath(os.path.expanduser(p)) if p else ""

def main(apply=False):
    out = subprocess.run([os.path.expanduser("~/go/bin/commandem"), "projects", "--json"],
                         capture_output=True, text=True, timeout=120).stdout
    stripped = kept = 0
    for p in json.loads(out).get("projects", []):
        wd = p.get("WorkingDir") or ""
        f = os.path.join(wd, "commandem.toml")
        if not os.path.exists(f):
            continue
        txt = open(f, errors="replace").read()
        m = PAT.search(txt)
        if not m:
            continue
        val = m.group(2).strip()
        # "" and "." both resolve to the manifest dir (manifest.go:120), so
        # they are redundant in the same way an equal absolute path is.
        if val not in ("", ".") and expand(val) != os.path.realpath(wd):
            print(f"  KEEP    {p['Name']:34s} points elsewhere: {m.group(2)}")
            kept += 1
            continue
        if apply:
            open(f, "w").write(PAT.sub("", txt, count=1))
        stripped += 1
    print(f"\n{'APPLIED' if apply else 'DRY RUN'}: {stripped} redundant, {kept} real overrides kept")
    if not apply:
        print("re-run with --apply")

if __name__ == "__main__":
    main("--apply" in sys.argv)
