#!/usr/bin/env python3
"""Capture real CLI inputs for presentation consumers, never infer mounted UI."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

os.umask(0o077)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--binary', type=Path, required=True)
    parser.add_argument('--study', type=Path, required=True)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--future-store-only', action='store_true')
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=False)
    sources = [(name, args.study / 'provider-pilot' / (name + '.json'))
               for name in ['healthy', 'failed-verifier', 'is-error']]
    sources += [(name, args.study / 'additional-provider-faults' / (name + '.json'))
                for name in ['lost-result', 'provider-death', 'missing-cost', 'zero-cost', 'partial-token']]
    sources += [(name, args.study / 'reader-matrix' / (name + '.json'))
                for name in ['torn-tail', 'corrupt-receipts', 'oversize-line',
                             'missing-receipt', 'corrupt-run-store', 'future-clock', 'stale-check-state']]
    if args.future_store_only:
        sources = [('healthy', args.study / 'provider-pilot/healthy.json'),
                   ('future-agent-store', args.study / 'future-agent-store/future-agent-store.json')]
    rows = []
    for name, source in sources:
        seed = json.loads(source.read_text())
        src = Path(seed['temporary_root']) / 'support'
        original_project = src.parent / 'project'
        # Fault-reader copies intentionally discarded registrations. Use only
        # the original local fake-provider project, never the owner's registry.
        if not original_project.exists():
            healthy = json.loads((args.study / 'provider-pilot' / 'healthy.json').read_text())
            original_project = Path(healthy['temporary_root']) / 'project'
        temp = Path(os.environ['TMPDIR']).resolve()
        for owned in [src.resolve(), original_project.resolve()]:
            if not owned.is_relative_to(temp):
                raise RuntimeError('source escaped explicitly owned scratch')
        rid = seed.get('run_id') or seed['receipt']['run_id']
        specs = [
            ('overview', ['projects', 'dashboard', 'ReceiptFixture', '--json']),
            ('usage', ['tokens', '--all-agents', '--archive-only', '--json']),
            ('run-reports', ['queue', '--receipts', '--group-by', 'agent,account,model,effort', '--json']),
            ('inbox', ['inbox', '--json']),
            ('attention', ['status', 'ReceiptFixture', '--json']),
        ]
        row = {'case': name, 'source': str(source), 'run_id': rid, 'calls': [],
               'scope': 'actual CLI payloads only; no mounted UI or notification delivery',
               'binary_sha256': hashlib.sha256(args.binary.read_bytes()).hexdigest()}
        for surface, argv in specs:
            root = Path(tempfile.mkdtemp(prefix='receipt-surface-'))
            home, support, project = root / 'home', root / 'support', root / 'project'
            home.mkdir(mode=0o700)
            shutil.copytree(src, support)
            shutil.copytree(original_project, project)
            shutil.rmtree(support / 'projects', ignore_errors=True)
            (support / 'projects').mkdir(mode=0o700)
            (support / 'projects' / 'fixture.toml').write_text(
                'name = "ReceiptFixture"\nforge = "none"\nworking_dir = ' + json.dumps(str(project)) + '\n')
            env = {'PATH': '/usr/bin:/bin', 'HOME': str(home), 'COMMANDEM_HOME': str(support),
                   'POLARIS_HOME': str(support), 'TMPDIR': str(root), 'NO_COLOR': '1',
                   'GIT_CONFIG_GLOBAL': '/dev/null', 'GIT_CONFIG_NOSYSTEM': '1'}
            agents = support / 'agents.json'
            agents_before = hashlib.sha256(agents.read_bytes()).hexdigest()
            receipt = support / 'receipts.jsonl'
            before = hashlib.sha256(receipt.read_bytes()).hexdigest() if receipt.exists() else None
            proc = subprocess.run([str(args.binary.resolve()), *argv], cwd=project, env=env,
                                  capture_output=True, text=True, timeout=30)
            payload = None
            if proc.stdout.strip():
                try:
                    payload = json.loads(proc.stdout)
                except ValueError:
                    pass
            call = {'surface': surface, 'argv': argv, 'exit': proc.returncode,
                    'stdout': proc.stdout, 'stderr': proc.stderr, 'temporary_root': str(root),
                    'json_delivered': payload is not None, 'receipt_before_sha256': before,
                    'agents_before_sha256': agents_before,
                    'agents_after_sha256': hashlib.sha256(agents.read_bytes()).hexdigest(),
                    'receipt_after_sha256': hashlib.sha256(receipt.read_bytes()).hexdigest() if receipt.exists() else None}
            row['calls'].append(call)
            if name == 'healthy' and (payload is None or proc.returncode != 0):
                raise RuntimeError('healthy CLI payload unavailable for ' + surface)
        (args.output / (name + '.json')).write_text(json.dumps(row, indent=2) + '\n')
        rows.append(row)
        print(json.dumps({'case': name, 'calls': [{'surface': c['surface'], 'exit': c['exit'],
              'json_delivered': c['json_delivered']} for c in row['calls']]}), flush=True)
    (args.output / 'summary.json').write_text(json.dumps(rows, indent=2) + '\n')


if __name__ == '__main__':
    main()
