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

    # Follow-up observations have their own controls and scope. Do not turn
    # independent sources or unsigned payload decoding into integrity passes.
    if (args.study / 'future-agent-store/summary.json').exists():
        future = read('future-agent-store/summary.json')[1]
        assert future['case'] == 'future-agent-store'
        for call in future['calls']:
            assert call['agent_input_sha256'] == call['agent_after_sha256']
            put('future schema', call['surface'], 'FLAGGED' if call['stderr'] else 'OBSERVED',
                'Actual agents.json v999 read tolerance; unchanged bytes. Queue warns on refused reconciliation; not receipt-schema or mutation support.',
                'future-agent-store/future-agent-store.json')
    if (args.study / 'future-agent-surface/summary.json').exists():
        future = read('future-agent-surface/summary.json')[1]
        assert future['case'] == 'future-agent-store' and len(future['calls']) == 5
        for call in future['calls']:
            assert call['agents_before_sha256'] == call['agents_after_sha256']
            surface = {'overview': 'Overview', 'usage': 'Usage', 'run-reports': 'Run Reports',
                       'inbox': 'Inbox', 'attention': 'attention'}[call['surface']]
            put('future schema', surface, 'OBSERVED',
                'Actual agents-store v999 payload read, unchanged bytes; no mounted UI or unknown-field rewrite claim.',
                'future-agent-surface/future-agent-store.json')
    if (args.study / 'lock-contention/summary.json').exists():
        rows = read('lock-contention/summary.json')
        assert len(rows) == 16
        for row in rows:
            surface = {'overview': 'Overview', 'usage': 'Usage', 'run-reports': 'Run Reports', 'inbox': 'Inbox'}.get(row['surface'], row['surface'])
            if surface in SURFACES:
                put('lock contention', surface, 'LIMITED',
                    'Owned fcntl lock versus unrelated-lock control; actual read timing/descriptor observation and natural completion after release, not a timeout guarantee.',
                    'lock-contention/summary.json')
    if (args.study / 'PHYSICAL_SCOPE.json').exists():
        for fault in ['workspace mismatch', 'symlink mismatch']:
            put(fault, 'exit codes', 'LIMITED',
                'Actual gatecontract Evaluate/RunControl on owned roots; lexical path versus physical cwd/content observation, not a filesystem security boundary or all CLI readers.',
                'PHYSICAL_SCOPE.json')
    if (args.study / 'notification-decisions-r1/REVIEW.json').exists():
        review = read('notification-decisions-r1/REVIEW.json')
        assert review['instrument_verdict'] == 'QUALIFIED_NARROW_SAMPLE'
        assert review['counts']['refreshes'] == 21 and review['counts']['replay_calls'] == 63
        for fault in ['is_error with success subtype', 'lost result', 'provider dies before result']:
            put(fault, 'notifications', 'LIMITED',
                'Captured Inbox failure payload replay through real refresh: feed/count visible; run excluded from this native producer. No ProgressWatch, mounted badge or OS delivery.',
                'notification-decisions-r1/REVIEW.json')
        put('corrupt run store', 'notifications', 'OBSERVED',
            'Actual warning-empty Inbox replay becomes zero feed/count; no storage health claim. Separate controlled valid-JSON/nonzero exit clears seen data: retention gap.',
            'notification-decisions-r1/REVIEW.json')

    if (args.study / 'progress-watch-r1/REVIEW.json').exists():
        for fault in ['is_error with success subtype', 'provider dies before result']:
            put(fault, 'notifications', 'LIMITED',
                'Actual private ProgressWatch tick over captured failed terminal queue after explicit executing derivative; one intent and no repeats. Feed sample separate; no real provider transition or OS delivery.',
                'progress-watch-r1/REVIEW.json')
    if (args.study / 'hooks-r2/FAULT_REVIEW.json').exists():
        for fault in ['missing hook', 'hook crash']:
            for surface in ['debrief', 'queue', 'queue-receipts', 'exit codes']:
                put(fault, surface, 'FAILED',
                    'Actual missing/crashed generated-hook process; declared fake-provider reported-error control refuses, stderr-only/silent-success policies become success. Native provider semantics UNVERIFIED.',
                    'hooks-r2/FAULT_REVIEW.json')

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
