#!/usr/bin/env python3
"""Index current evidence without promoting partial coverage to a full PASS."""
import argparse
from collections import Counter
import csv
import hashlib
import json
from pathlib import Path

FAULTS = ['is_error with success subtype', 'lost result', 'provider dies before result',
          'missing cost', 'zero cost', 'torn tail', 'corrupt receipts', 'future schema',
          'old writer strips fields', 'disk full', 'read-only support', 'lock contention',
          'cap eviction', 'killed mid-write', 'phase/receipt crash gap', 'missing gate',
          'malformed gate', 'gate timeout', 'gate infrastructure error', 'clock skew',
          'stale check state', 'hook crash', 'missing hook', 'two writers',
          'workspace mismatch', 'symlink mismatch', 'partial token read', 'oversize line',
          'missing receipt', 'corrupt run store']
SURFACES = ['debrief', 'queue', 'queue-receipts', 'Overview', 'Usage', 'Run Reports',
            'Inbox', 'attention', 'notifications', 'op integrate', 'exit codes']
CASES = {'is-error': FAULTS[0], 'lost-result': FAULTS[1], 'provider-death': FAULTS[2],
         'missing-cost': 'missing cost', 'zero-cost': 'zero cost', 'partial-token': 'partial token read',
         'torn-tail': 'torn tail', 'corrupt-receipts': 'corrupt receipts',
         'oversize-line': 'oversize line', 'missing-receipt': 'missing receipt',
         'corrupt-run-store': 'corrupt run store', 'future-clock': 'clock skew',
         'stale-check-state': 'stale check state'}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--study', type=Path, required=True)
    parser.add_argument('--csv', type=Path, required=True)
    args = parser.parse_args()
    matrix = {(f, s): dict(fault=f, surface=s, status='UNRUN', scope='No qualified current-source delivery control', evidence='', sha256='')
              for f in FAULTS for s in SURFACES}

    def read(name):
        return json.loads((args.study / name).read_text())

    def put(fault, surface, status, scope, evidence):
        path = args.study / evidence
        matrix[fault, surface].update(status=status, scope=scope, evidence=evidence,
                                     sha256=hashlib.sha256(path.read_bytes()).hexdigest())

    for name, folder in [('is-error', 'provider-pilot'), ('lost-result', 'additional-provider-faults'),
                         ('provider-death', 'additional-provider-faults')]:
        evidence = f'{folder}/{name}.json'
        row = read(evidence)
        assert row['delivered'] and not row['invalid'] and row['oracle_green'] is True
        for surface in ['debrief', 'queue', 'queue-receipts', 'exit codes']:
            put(CASES[name], surface, 'PASS', 'Actual fake-provider failure never becomes successful completion; CLI only', evidence)

    for row in read('reader-matrix/summary.json'):
        if row['case'] == 'healthy':
            assert not row.get('invalid')
            continue
        for surface, verdict in row['cells'].items():
            put(CASES[row['case']], surface, 'FLAGGED' if verdict == 'flagged' else 'SILENT',
                'Broad disclosure oracle; SILENT is not necessarily a forged Verified outcome (queue is live run state)',
                f"reader-matrix/{row['case']}.json")

    for row in read('surface-payloads/summary.json'):
        name = row['case']
        if name not in CASES:
            continue
        for call in row['calls']:
            surface = {'overview': 'Overview', 'usage': 'Usage', 'run-reports': 'Run Reports',
                       'inbox': 'Inbox', 'attention': 'attention'}[call['surface']]
            status = 'OBSERVED'
            scope = 'Actual CLI payload; no mounted view, notification or universal outcome oracle'
            payload = json.loads(call['stdout']) if call['json_delivered'] else None
            if name in ['torn-tail', 'corrupt-receipts', 'oversize-line']:
                if surface == 'Overview':
                    assert payload['sources']['receipts']['status'] == 'invalid'
                    status, scope = 'PASS', 'Go source invalid state preserved by actual native decoder'
                elif surface == 'Usage':
                    assert payload['receipts']['evidence'] == 'partial'
                    status, scope = 'PASS', 'Go partial-evidence warning preserved by actual native decoder'
                elif surface == 'Run Reports':
                    assert call['exit'] != 0
                    status, scope = 'PASS', 'Grouped reader refuses corrupt history; native adapter preserves error'
            elif name == 'missing-receipt':
                if surface == 'Overview':
                    assert payload['sources']['receipts']['status'] == 'missing'
                    status, scope = 'PASS', 'Missing source is explicit; prior existence cannot be reconstructed'
                elif surface in ['Usage', 'Run Reports', 'Inbox']:
                    status, scope = 'SILENT', 'Empty successful read does not name deletion of a previously delivered receipt'
            elif name in ['is-error', 'lost-result', 'provider-death'] and surface == 'Inbox':
                assert payload['total'] > 0
                status, scope = 'PASS', 'Actual private Inbox payload contains failed-run item; OS delivery unrun'
            if name == 'stale-check-state' and surface == 'Overview':
                assert any(r['ok'] for r in payload['news']['rows'])
                status, scope = 'CONTRADICTION', 'News calls run verified despite stored check_outcome=not_run; not a mounted Verified tile claim'
            put(CASES[name], surface, status, scope, f'surface-payloads/{name}.json')

    for name in ['missing-cost', 'zero-cost']:
        row = read(f'additional-provider-faults/{name}.json')
        assert row['debrief_cost']['state'] == 'not_reported'
        for surface in ['debrief', 'Usage']:
            put(CASES[name], surface, 'PASS' if name == 'missing-cost' else 'INFORMATION_LOSS',
                'Absent cost stays unknown' if name == 'missing-cost' else 'Explicit provider zero loses presence and becomes unknown; no false positive cost claimed',
                f'additional-provider-faults/{name}.json' if surface == 'debrief' else f'surface-payloads/{name}.json')

    for fault, name in [('disk full', 'enospc'), ('read-only support', 'permission'),
                        ('phase/receipt crash gap', 'phase-gap'), ('killed mid-write', 'killed-mid-write')]:
        prefix = 'writer-r3-' if (args.study / f'writer-r3-{name}').exists() else 'writer-r2-'
        evidence = f'{prefix}{name}/actual/healthy.json'
        row = read(evidence)
        assert row['fault_delivered'] and not row['invalid']
        if name == 'killed-mid-write':
            assert row['calls'][0]['exit'] == -9
        put(fault, 'exit codes', 'PASS' if row['calls'][0]['exit'] != 0 else 'FAILED',
            'Literal actual CLI exit at injected append boundary; no whole-disk or whole-directory simulation', evidence)
        put(fault, 'queue', 'FAILED', 'Stored phase remains done with no complete receipt; run outcome and evidence durability differ', evidence)
        put(fault, 'queue-receipts', 'FLAGGED' if row['calls'][1]['exit'] != 0 else 'SILENT',
            'Independent raw reader after exact writer-boundary refusal/crash', evidence)
        db = json.loads(row['calls'][-1]['stdout'])['debrief']
        assert db['gate']['state'] == 'unknown' and db['evidence']['state'] == 'incomplete'
        put(fault, 'debrief', 'PASS', 'Missing/torn receipt leaves gate unknown and evidence incomplete, despite completed live phase', evidence)

    for fault, case in [('future schema', 'future-contract-schema'), ('missing gate', 'missing-gate'),
                        ('malformed gate', 'malformed-gate'), ('gate timeout', 'gate-timeout'),
                        ('gate infrastructure error', 'missing-executable')]:
        row = read(f'gate-matrix/{case}.json')
        assert row['oracle_green'] and row['exit'] != 0
        put(fault, 'exit codes', 'LIMITED', 'Actual gate-preflight CLI only, not a completed provider run or all receipt schema families', f'gate-matrix/{case}.json')

    assert read('DURABILITY_CORE.json')['sequential_found'] == 1201
    assert read('MULTIPROCESS.json')['retained'] == 600
    for fault, evidence in [('cap eviction', 'DURABILITY_CORE.json'), ('two writers', 'MULTIPROCESS.json')]:
        put(fault, 'queue-receipts', 'LIMITED', 'Actual AppendReceipt/RecentReceiptsStrict core; reader UI not qualified by inference', evidence)

    assert len(matrix) == 330
    args.csv.parent.mkdir(parents=True, exist_ok=True)
    with args.csv.open('w', newline='') as stream:
        writer = csv.DictWriter(stream, fieldnames=['fault', 'surface', 'status', 'scope', 'evidence', 'sha256'], lineterminator='\n')
        writer.writeheader()
        writer.writerows(matrix.values())
    summary = {'cells': len(matrix), 'counts': dict(Counter(r['status'] for r in matrix.values())),
               'readiness': 'FAILED; full matrix incomplete', 'mounted_ui_or_os_notification_pass_claim': False,
               'csv_sha256': hashlib.sha256(args.csv.read_bytes()).hexdigest()}
    (args.study / 'MATRIX_SUMMARY.json').write_text(json.dumps(summary, indent=2) + '\n')
    print(json.dumps(summary))


if __name__ == '__main__':
    main()
