#!/opt/homebrew/bin/python3.13
"""Local review only: three actual simulated sessions, no provider usage.

Run from Terminal for its existing window-capture authorization. Set
COMMANDEM_CAPTURE_READINESS_ONLY=1 to exercise every state without images.
Never captures a display or another app; each image request binds the child PID.
"""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import shutil

ROOT = Path(__file__).resolve().parents[1]
BASE = "91b0edc1c96decc5f1ce51c66984ca2db268d8e5"

def main():
    if len(sys.argv) != 1 or sys.flags.optimize:
        raise ValueError("unoptimized no-argument capture required")
    os.umask(0o077)
    mode = os.environ.get("COMMANDEM_CAPTURE_READINESS_ONLY")
    if mode not in (None, "1"):
        raise ValueError("readiness must be 1 or absent")
    app = ROOT / "menubar/.build/debug/CommandemMenuBar"
    cli = ROOT / "menubar/.build/harbor-capture-cli-91b0edc1c"
    if hashlib.file_digest(cli.open("rb"), "sha256").hexdigest() != '65561e557b8fc9bd7e15462b9384b635a21020da0cc35c98a96517d8d9e6b828':
        raise ValueError("pinned private CLI required; no installed-binary fallback")
    subprocess.run(["git", "merge-base", "--is-ancestor", BASE, "HEAD"], cwd=ROOT, check=True)
    evidence = Path.home() / "Library/Application Support/commandem/orchestration/evidence/codex-harbor-coordination-20261112"
    evidence.mkdir(parents=True, exist_ok=True)
    run = Path(tempfile.mkdtemp(prefix="readiness-" if mode else "capture-", dir=evidence)).resolve()
    version = subprocess.check_output([str(cli), "version"], text=True, timeout=10, env={"PATH":os.defpath, "HOME":str(run), "COMMANDEM_HOME":str(run/"version-state"), "COMMANDEM_NO_DOTENV":"1"})
    if "91b0edc1c" not in version:
        raise ValueError("approved CLI stamp required")
    dirty = subprocess.check_output(["git", "status", "--porcelain"], cwd=ROOT, text=True).strip()
    if not mode and dirty:
        raise ValueError("actual capture requires a committed clean source tree")
    result = {"ui_worktree_dirty": bool(dirty), "ui_base": BASE, "ui_build": "private fixed debug build; not the installed app", "cli_base": BASE, "harness": subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip(),
              "app_sha256": hashlib.file_digest(app.open('rb'), 'sha256').hexdigest(),
              "cli_sha256": hashlib.file_digest(cli.open('rb'), 'sha256').hexdigest(),
              "layout_variant": os.environ.get("COMMANDEM_HARBOR_LAYOUT_COMPARISON","production"), "readiness_only": mode == "1", "real_provider_turns": 0, "passed": False, "themes": {}}
    print(run, flush=True)
    failed = False
    for theme in ("light", "dark"):
        output = run / theme
        output.mkdir(mode=0o700)
        argv = [sys.executable, str(ROOT / 'scripts/probe_harbor_simulation.py'),
                '--app-executable', str(app), '--cli', str(cli), '--output-root', str(output), '--theme', theme, '--layout', os.environ.get('COMMANDEM_HARBOR_LAYOUT_COMPARISON','production')]
        if mode: argv.append('--readiness-only')
        child_exit,child_error=None,None
        with (run / (theme+'.log')).open('xb') as log:
            try:
                child = subprocess.run(['/usr/bin/caffeinate','-d','-i',*argv], cwd=ROOT, stdout=log, stderr=subprocess.STDOUT, timeout=360)
                child_exit=child.returncode
            except subprocess.TimeoutExpired:
                child_error='CAPTURE_THEME_FAILURE: '+theme+': probe exceeded its 360-second outer budget; process closure is unverified'
                result['themes'][theme] = {'exit': None, 'log': str(run/(theme+'.log')),
                    'passed': False, 'error': child_error, 'failure': 'probe_outer_timeout',
                    'process_closure': 'unverified'}
                result['passed'] = False
                result['error'] = child_error
                result['stopped_after_theme'] = theme
                (run/'RESULT.json').write_text(json.dumps(result, indent=2))
                # The timed-out harness may have left its app alive. Persist
                # the failure before reading partial verdicts or starting dark.
                raise SystemExit(1)
        packets = list(output.glob('app-simulation-probe-*/SIMULATION_LAUNCH.json'))
        simulation = list(output.glob('app-simulation-probe-*/SIMULATION_RESULT.json'))
        probes = list(output.glob('app-simulation-probe-*/PROBE_RESULT.json'))
        row = {'exit': child_exit, 'log':str(run/(theme+'.log'))}
        if len(packets) == 1:
            row['isolated_root'] = json.loads(packets[0].read_text())['root']
            row['images'] = [str(p) for p in sorted((Path(row['isolated_root'])/'coordination-captures').glob('*.png'))]
        if row.get('images'):
            destination=run/'png';destination.mkdir(mode=0o700,exist_ok=True)
            row['original_images']=row['images']
            row['images']=[]
            for source in row['original_images']:
                target=destination/Path(source).name
                shutil.copyfile(source,target)
                row['images'].append(str(target))
        if len(simulation)==1: row['result'] = json.loads(simulation[0].read_text())
        if len(probes)==1:
            row['probe'] = json.loads(probes[0].read_text())
            row['shutdown'] = row['probe'].get('shutdown')
            if row['probe'].get('error'):child_error=row['probe']['error'] if child_error is None else child_error+'; '+row['probe']['error']
        elif child_error is None:child_error='exactly one probe verdict required; app result alone does not verify process closure'
        if child_exit != 0 and child_error is None:child_error='probe exited with status '+str(child_exit)
        row['passed']=child_exit==0 and row.get('probe',{}).get('passed') is True and child_error is None
        if not row['passed']:row['error']=child_error or 'probe did not verify all simulation and shutdown gates'
        result['themes'][theme] = row
        failed |= not row['passed']
        result['passed']=not failed and len(result['themes'])==2
        errors=[name+': '+value['error'] for name,value in result['themes'].items() if value.get('error')]
        result['error']='; '.join(errors) if errors else None
        (run/'RESULT.json').write_text(json.dumps(result, indent=2))
    if failed: raise SystemExit(1)
    print('Both themes completed; inspect every PNG before approval.', flush=True)

if __name__ == '__main__': main()
