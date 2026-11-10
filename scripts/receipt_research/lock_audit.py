#!/usr/bin/env python3
"""Observe real private readers with actual contended/unrelated flock controls."""
import argparse
import fcntl
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time

os.umask(0o077)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--binary', type=Path, required=True)
    parser.add_argument('--baseline', type=Path, required=True)
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    args.output.mkdir(mode=0o700, parents=True, exist_ok=False)
    seed = json.loads(args.baseline.read_text())
    assert seed['delivered'] and not seed['invalid'] and seed['oracle_green']
    src = Path(seed['temporary_root']) / 'support'
    rid = seed['receipt']['run_id']
    owned = Path(os.environ['TMPDIR']).resolve()
    assert src.resolve().is_relative_to(owned)
    specs = [('queue-receipts', ['queue', '--receipts', '--json']),
             ('debrief', ['debrief', rid, '--json']),
             ('Usage', ['tokens', '--all-agents', '--archive-only', '--json']),
             ('Run Reports', ['queue', '--receipts', '--group-by', 'agent,account,model,effort', '--json']),
             ('Overview', ['projects', 'dashboard', 'ReceiptFixture', '--json']),
             ('Inbox', ['inbox', '--json']),
             ('attention', ['status', 'ReceiptFixture', '--json']),
             ('queue', ['queue', '--json'])]
    rows = []
    for surface, argv in specs:
        for treatment in ['unrelated-lock', 'receipt-lock']:
            root = Path(tempfile.mkdtemp(prefix='receipt-lock-'))
            support, home, project = root / 'support', root / 'home', root / 'project'
            shutil.copytree(src, support)
            shutil.copytree(src.parent / 'project', project)
            home.mkdir(mode=0o700)
            shutil.rmtree(support / 'projects')
            (support / 'projects').mkdir(mode=0o700)
            (support / 'projects/fixture.toml').write_text(
                'name = "ReceiptFixture"\nforge = "none"\nworking_dir = '+json.dumps(str(project))+'\n')
            receipt = support / 'receipts.jsonl'
            before = hashlib.sha256(receipt.read_bytes()).hexdigest()
            lock_path = support / ('receipts.jsonl.lck' if treatment == 'receipt-lock' else 'unrelated.lck')
            env = {'PATH': '/usr/bin:/bin', 'HOME': str(home), 'COMMANDEM_HOME': str(support),
                   'POLARIS_HOME': str(support), 'TMPDIR': str(root), 'NO_COLOR': '1',
                   'GIT_CONFIG_GLOBAL': '/dev/null', 'GIT_CONFIG_NOSYSTEM': '1'}
            with lock_path.open('a+b') as lock:
                fcntl.flock(lock, fcntl.LOCK_EX)
                # Independent descriptor proves that this exact inode is
                # really contended, rather than inferring from elapsed time.
                opposed = False
                with lock_path.open('a+b') as probe:
                    try:
                        fcntl.flock(probe, fcntl.LOCK_EX | fcntl.LOCK_NB)
                    except BlockingIOError:
                        opposed = True
                assert opposed
                start = time.monotonic()
                proc = subprocess.Popen([str(args.binary.resolve()), *argv], cwd=project, env=env,
                                        stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
                finished_held = False
                fd_seen = False
                try:
                    stdout, stderr = proc.communicate(timeout=0.5)
                    finished_held = True
                except subprocess.TimeoutExpired:
                    listing = subprocess.run(['/usr/sbin/lsof', '-a', '-p', str(proc.pid), '-Fn'],
                                             capture_output=True, text=True, timeout=5)
                    names = [line[1:] for line in listing.stdout.splitlines() if line.startswith('n')]
                    fd_seen = any(Path(name).resolve() == lock_path.resolve() for name in names)
                    (args.output / (surface.replace(' ', '-')+'-'+treatment+'-owned-fds.log')).write_text(listing.stdout)
                fcntl.flock(lock, fcntl.LOCK_UN)
                if not finished_held:
                    stdout, stderr = proc.communicate(timeout=15)
            parsed = json.loads(stdout)
            assert isinstance(parsed, dict) and proc.returncode == 0
            assert hashlib.sha256(receipt.read_bytes()).hexdigest() == before
            row = {'surface': surface, 'treatment': treatment, 'argv': argv,
                   'pid': proc.pid, 'exit': proc.returncode, 'elapsed': time.monotonic()-start,
                   'completed_while_lock_held': finished_held, 'held_inode_contended': opposed,
                   'child_opened_held_lock': fd_seen, 'stdout': stdout, 'stderr': stderr,
                   'receipt_sha256_unchanged': before, 'temporary_root': str(root),
                   'scope': 'actual CLI reader and actual advisory lock; bounded release, no automatic timeout claim'}
            rows.append(row)
            (args.output / (surface.replace(' ', '-')+'-'+treatment+'.json')).write_text(json.dumps(row, indent=2)+'\n')
            if treatment == 'unrelated-lock' and not finished_held:
                raise RuntimeError('healthy unrelated-lock control too slow; no contention grade')
            if surface == 'queue-receipts' and treatment == 'receipt-lock' and (finished_held or not fd_seen):
                raise RuntimeError('receipt-lock pilot failed delivery/discrimination')
            print(json.dumps({k: row[k] for k in ['surface', 'treatment', 'exit', 'completed_while_lock_held', 'child_opened_held_lock']}), flush=True)
    (args.output / 'summary.json').write_text(json.dumps(rows, indent=2)+'\n')


if __name__ == '__main__':
    main()
