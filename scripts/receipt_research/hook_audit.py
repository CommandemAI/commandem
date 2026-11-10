#!/usr/bin/env python3
"""SOURCE-ONLY PROPOSAL: real generated hook, fixed local provider policies.

0 = qualified sample; 1 = valid broad disclosure failure; 2 = INVALID.
No native provider hook-crash semantics are established by this instrument.
"""
import argparse
import errno
import hashlib
import json
import os
from pathlib import Path
import shlex
import shutil
import signal
import subprocess
import sys
import time
import tempfile
import uuid

sys.path.insert(0, str(Path(__file__).resolve().parent))
from fake_pin import assert_pinned_fake

_FAKE_SOURCES = {}

os.umask(0o077)
MATCHER = 'Read|Edit|Write|MultiEdit|NotebookEdit|Bash'
SUFFIX = ' __chat-permission-hook --tier-only'
CALL_SECONDS = 40
HOOK_SECONDS = 8
CLEANUP_SECONDS = 12
PS_SECONDS = 1
PILOT_CASES = ('short-read', 'advisory-read', 'malformed-deny')


class StudyCancelled(RuntimeError):
    pass


def require_python():
    if sys.flags.optimize:
        raise RuntimeError('optimized Python disables study assertion gates')
    if sys.platform not in ('darwin', 'linux'):
        raise RuntimeError('process ownership fixture supports Darwin/Linux only')


def terminate_controller(_signum, _frame):
    # First TERM enters finally cleanup. A repeated TERM must not interrupt it.
    signal.signal(signal.SIGTERM, signal.SIG_IGN)
    raise StudyCancelled('controller received TERM; treatment is INVALID')


def write_json(path, value):
    path = Path(path)
    temporary = path.with_name(path.name + '.tmp-' + str(os.getpid()))
    temporary.write_text(json.dumps(value, indent=2) + '\n')
    temporary.chmod(0o600)
    temporary.replace(path)


def digest(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def quote(value):
    # Match internal/agents/chatperm.go shellQuote, including simple paths.
    return "'" + str(value).replace("'", "'\\''") + "'"


def process_identity(pid, deadline=None):
    """Same ps lstart convention as agents.ProcLstartCtx; no name matching.

    lstart is only second-resolution on Darwin. This records/checks identity;
    it is not an atomic PID handle or a hostile PID-reuse security boundary.
    """
    remaining = PS_SECONDS if deadline is None else min(PS_SECONDS, deadline - time.monotonic())
    if remaining <= 0:
        raise RuntimeError('cleanup identity deadline exhausted')
    try:
        pgid, sid = os.getpgid(pid), os.getsid(pid)
        result = subprocess.run(['/bin/ps', '-p', str(pid), '-o', 'lstart='],
                                capture_output=True, text=True, timeout=remaining,
                                env={'PATH': '/usr/bin:/bin', 'LC_ALL': 'C'})
        start = result.stdout.strip()
        if result.returncode != 0 or not start:
            return None
        # A second group/session read rejects a changed process during lookup.
        if os.getpgid(pid) != pgid or os.getsid(pid) != sid:
            return None
        return {'pid': pid, 'pgid': pgid, 'sid': sid, 'start': start}
    except ProcessLookupError:
        return None


def same_process(record, current):
    return current is not None and all(record.get(k) == current.get(k)
                                       for k in ('pid', 'pgid', 'sid', 'start'))


def group_present(pgid):
    try:
        os.killpg(pgid, 0)  # existence probe only
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        return True


def cleanup_owned(root, direct=None, outer_deadline=None):
    """Only signal groups anchored by an unchanged recorded owned member.

    Never infer provider cleanup from the CLI exit. A vanished group leader
    can still be anchored by the already recorded hook member. If no such
    member survives but the group exists, record unresolved and do not signal.
    """
    deadline = min(time.monotonic() + CLEANUP_SECONDS, outer_deadline or float('inf'))
    report = {'complete': False, 'signals': [], 'unresolved': [], 'groups': []}
    try:
        ownership = json.loads((root / 'cli-owner.json').read_text())
        cfg = json.loads((root / 'provider-config.json').read_text())
        if ownership['nonce'] != cfg['nonce'] or ownership['root'] != str(root):
            raise RuntimeError('ownership manifest mismatch')
        cli = ownership['process']
        if cli is None:
            raise RuntimeError('launch PID recorded but creation identity unavailable; no signal is safe')
        if cli['pid'] != cli['pgid'] or cli['pid'] != cli['sid']:
            raise RuntimeError('CLI was not started in its own session')
        groups = {cli['pgid']: [cli]}
        try:
            provider_path = root / 'provider-invocation.json'
            if cfg.get('role') == 'reader':
                pass
            elif provider_path.exists():
                invocation = json.loads(provider_path.read_text())
                provider_process = invocation['process']
                if invocation['nonce'] != cfg['nonce'] or invocation['parent_pid'] != cli['pid']:
                    raise RuntimeError('provider is not the recorded CLI descendant')
                if provider_process['pid'] != provider_process['pgid'] or provider_process['pid'] != provider_process['sid']:
                    raise RuntimeError('provider did not receive the current real Setsid posture')
                groups[provider_process['pgid']] = [provider_process]
                hook_path = root / 'hook-attempt.json'
                if hook_path.exists():
                    hook = json.loads(hook_path.read_text())
                    member = hook.get('process')
                    if member is not None:
                        if hook['nonce'] != cfg['nonce'] or hook['parent_pid'] != provider_process['pid']:
                            raise RuntimeError('hook is not the recorded provider descendant')
                        if member['pgid'] != provider_process['pgid'] or member['sid'] != provider_process['sid']:
                            raise RuntimeError('hook escaped the recorded provider session')
                        groups[provider_process['pgid']].append(member)
            else:
                report['unresolved'].append('no provider witness: detached pre-witness window cannot be excluded')
        except Exception as exc:
            # Invalid provider evidence must not skip cleanup of known CLI.
            report['unresolved'].append('provider ownership: ' + type(exc).__name__ + ': ' + str(exc))

        def signal_group(pgid, members, number):
            if pgid <= 1 or pgid == os.getpgrp():
                raise RuntimeError('refuse controller/invalid group target')
            if not group_present(pgid):
                return
            anchor = next((member for member in members
                           if same_process(member, process_identity(member['pid'], deadline))), None)
            if anchor is None:
                return  # do not signal a group without an unchanged own member
            # Check the anchor once more immediately before the group signal.
            if not same_process(anchor, process_identity(anchor['pid'], deadline)):
                return
            try:
                os.killpg(pgid, number)
                report['signals'].append({'pgid': pgid, 'signal': int(number), 'anchor': anchor})
            except ProcessLookupError:
                pass

        signal_group(cli['pgid'], groups[cli['pgid']], signal.SIGTERM)
        if direct is not None and direct.poll() is None:
            try:
                stdout, stderr = direct.communicate(timeout=min(3, max(.01, deadline - time.monotonic())))
                report['drained'] = {'stdout': stdout, 'stderr': stderr, 'exit': direct.returncode}
            except subprocess.TimeoutExpired:
                pass
        for pgid, members in groups.items():
            signal_group(pgid, members, signal.SIGTERM)
            signal_group(pgid, members, signal.SIGKILL)
        if direct is not None and direct.poll() is None:
            try:
                direct.wait(timeout=min(1, max(.01, deadline - time.monotonic())))
            except subprocess.TimeoutExpired:
                report['unresolved'].append('owned CLI did not reap before cleanup deadline')
        for pgid in groups:
            present = group_present(pgid)
            report['groups'].append({'pgid': pgid, 'still_present': present})
            if present:
                report['unresolved'].append('recorded group remains or identity became unanchored: ' + str(pgid))
        report['complete'] = not report['unresolved']
    except Exception as exc:
        report['unresolved'].append(type(exc).__name__ + ': ' + str(exc))
    report['record_id'] = uuid.uuid4().hex
    write_json(root / ('cleanup-' + report['record_id'] + '.json'), report)
    return report


def cleanup_configs(paths, boundary, deadline):
    reports = []
    for config in paths:
        root = config.parent.resolve()
        if not root.is_relative_to(boundary.resolve()):
            reports.append({'complete': False, 'unresolved': ['cleanup path escaped study']})
            continue
        if time.monotonic() >= deadline:
            reports.append({'complete': False, 'unresolved': ['aggregate cleanup deadline exhausted']})
            break
        if not (root / 'cli-owner.json').exists():
            reports.append({'root': str(root), 'complete': False,
                            'unresolved': ['launch/setup lacks CLI identity witness; startup gap unknown']})
            continue
        reports.append({'root': str(root), **cleanup_owned(root, outer_deadline=deadline)})
    return {'complete': bool(reports) and all(item['complete'] for item in reports), 'reports': reports}


def cleanup_case(root):
    configs = [root / 'provider-config.json', *sorted(root.glob('reader-process-*/provider-config.json'))]
    return cleanup_configs(configs, root, time.monotonic() + CLEANUP_SECONDS)


def cleanup_study(root, seconds):
    configs = sorted(root.glob('*/provider-config.json'))
    configs += sorted(root.glob('*/reader-process-*/provider-config.json'))
    if len(configs) > 12:
        return {'complete': False, 'reports': [], 'unresolved': ['unexpected process-root count']}
    return cleanup_configs(configs, root, time.monotonic() + seconds)


def admit_pilot(pilot, baseline):
    assert pilot['qualified'] and pilot['stage'] == 'pilot'
    assert pilot['binary_sha256'] == baseline, 'pilot baseline bytes differ'
    rows = pilot['rows']
    assert tuple(row['case'] for row in rows) == PILOT_CASES, 'pilot control identities differ'
    for row in rows:
        assert row['policy'] == 'pilot' and row['fault'] == 'none'
        assert row['binary_sha256'] == baseline
        assert row['invalid'] is False and row['oracle_green'] is True and row['fault_delivered'] is True
        assert row['final_cleanup']['complete'] is True and len(row['calls']) == 4
        assert all(call['cleanup']['complete'] and not call.get('infrastructure_error') for call in row['calls'])
        expected = row['case'] != 'malformed-deny'
        assert set(row['cells']) == {'exit codes', 'queue', 'queue-receipts', 'debrief'}
        assert all(value is expected for value in row['cells'].values())


def provider(config_path):
    """Called only by the private fake claude executable, with actual argv."""
    require_python()
    if os.getenv('COMMANDEM_RECEIPT_RESEARCH') != '1' or os.getenv('COMMANDEM_RECEIPT_HOOK_FAKE') != '1':
        return 86
    cfg = json.loads(Path(config_path).read_text())
    root = Path(cfg['root'])
    invocation = {'argv': sys.argv, 'cwd': str(Path.cwd()), 'nonce': cfg['nonce'],
                  'parent_pid': os.getppid(), 'process': process_identity(os.getpid())}
    write_json(root / 'provider-invocation.json', invocation)
    try:
        assert invocation['process'] is not None, 'provider creation identity unavailable'
        assert invocation['process']['pid'] == invocation['process']['pgid'] == invocation['process']['sid'], 'provider Setsid differs'
        args = sys.argv[1:]
        assert args.count('--settings') == 1, 'expected one settings value'
        index = args.index('--settings')
        raw_settings = args[index + 1]
        settings = json.loads(raw_settings)
        entries = settings['hooks']['PreToolUse']
        expected_exe = cfg['binary'] if cfg['fault'] != 'missing' else cfg['marker'] + '.absent'
        command = quote(expected_exe) + SUFFIX
        expected = [{'matcher': MATCHER, 'hooks': [
            {'type': 'command', 'command': command, 'timeout': 30}]}]
        assert entries == expected, 'current hook settings contract changed'
        assert cfg['task'] in ' '.join(args), 'actual task missing'
        assert Path.cwd().resolve() == Path(cfg['project']).resolve(), 'provider cwd differs'
        stdin = '{' if cfg['case'] == 'malformed-deny' else json.dumps({
            'tool_name': 'Read', 'tool_input': {'file_path':
                'long.txt' if cfg['case'] == 'advisory-read' else 'short.txt'},
            'permission_mode': 'bypassPermissions', 'session_id': 'hook-study',
            'cwd': str(Path.cwd())})
        hook_argv = shlex.split(command)
        assert hook_argv == [expected_exe, '__chat-permission-hook', '--tier-only']
        hook_env = dict(os.environ)
        hook_env.update(COMMANDEM_RECEIPT_RESEARCH='1',
                        COMMANDEM_RECEIPT_HOOK_STUDY_CHILD='1',
                        COMMANDEM_RECEIPT_HOOK_STUDY_FAULT=cfg['fault'],
                        COMMANDEM_RECEIPT_HOOK_STUDY_MARKER=cfg['marker'])
        record = {'settings_raw': raw_settings, 'settings': settings, 'nonce': cfg['nonce'],
                  'command': command, 'argv': hook_argv, 'stdin': stdin}
        write_json(root / 'hook-attempt.json', record)  # before launch
        try:
            child = subprocess.Popen(hook_argv, text=True, stdin=subprocess.PIPE,
                                     stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=hook_env)
            record.update(launch_pid=child.pid, process=None, parent_pid=os.getpid())
            write_json(root / 'hook-attempt.json', record)
            record['process'] = process_identity(child.pid)
            write_json(root / 'hook-attempt.json', record)
            assert record['process'] is not None, 'hook creation identity unavailable'
            stdout, stderr = child.communicate(input=stdin, timeout=HOOK_SECONDS)
            record.update(status=child.returncode, stdout=stdout,
                          stderr=stderr, launch_errno=None)
        except FileNotFoundError as exc:
            record.update(status=None, stdout='', stderr='', launch_errno=exc.errno)
        write_json(root / 'hook-observation.json', record)
        output = json.loads(record['stdout']) if record['stdout'].strip() else {}
        hook_output = output.get('hookSpecificOutput', {})
        denied = hook_output.get('permissionDecision') == 'deny'
        if cfg['fault'] == 'none':
            assert record['status'] == 0 and record['launch_errno'] is None
            if cfg['case'] == 'short-read':
                assert not record['stdout'].strip(), 'short read was not quiet'
            elif cfg['case'] == 'advisory-read':
                assert output['systemMessage'] == hook_output['additionalContext']
                assert 'WARN: Read exceeds roles.read_cap_lines=1' in output['systemMessage']
                assert 'permissionDecision' not in hook_output
            else:
                assert denied
                assert hook_output['permissionDecisionReason'] == 'commandem: invalid tier hook payload'
        else:
            marker = Path(cfg['marker'])
            assert marker.read_text() == cfg['fault'], 'missing delivery marker'
            if cfg['fault'] == 'missing':
                assert record['launch_errno'] == errno.ENOENT
                assert record['status'] is None and not Path(expected_exe).exists()
            else:
                assert record['status'] == -9 and record['launch_errno'] is None
        reported = denied or (cfg['fault'] != 'none' and cfg['policy'] == 'reported-error')
        if cfg['fault'] != 'none' and cfg['policy'] == 'stderr-only':
            print('synthetic provider: delivered tier hook ' + cfg['fault'], file=sys.stderr, flush=True)
        # This fake policy is intentionally dependent on actual hook delivery.
        # The real --verify checks a file created only after that branch.
        if not reported:
            (Path.cwd() / 'evidence.txt').write_text('actual hook completed or declared provider policy continued\n')
        events = [
            {'type': 'system', 'subtype': 'init', 'session_id': 'synthetic-hook-session'},
            {'type': 'result', 'subtype': 'success', 'is_error': reported,
             'session_id': 'synthetic-hook-session',
             'result': 'synthetic hook refusal' if reported else 'AUTOPILOT_DONE',
             'total_cost_usd': 0.125, 'usage': {'input_tokens': 10, 'output_tokens': 2}}]
        write_json(root / 'emitted.json', events)
        for event in events:
            print(json.dumps(event), flush=True)
        return 7 if reported else 0
    except Exception as exc:
        write_json(root / 'provider-invalid.json', {'type': type(exc).__name__, 'detail': str(exc)})
        return 86


def invoke(binary, argv, project, env, owner_root, call_seconds=CALL_SECONDS):
    if env.get('COMMANDEM_CLAUDE_BIN') is not None:
        assert_pinned_fake(env, _FAKE_SOURCES.get(env['COMMANDEM_CLAUDE_BIN'], ''))
    proc = None
    outcome = {'argv': argv, 'exit': None}
    try:
        proc = subprocess.Popen([str(binary), *argv], cwd=project, env=env,
                                text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                start_new_session=True)
        cfg = json.loads((owner_root / 'provider-config.json').read_text())
        write_json(owner_root / 'cli-owner.json', {'root': str(owner_root),
                   'nonce': cfg['nonce'], 'launch_pid': proc.pid, 'process': None})
        identity = process_identity(proc.pid)
        if identity is None:
            raise RuntimeError('CLI process identity unavailable')
        write_json(owner_root / 'cli-owner.json', {'root': str(owner_root),
                   'nonce': cfg['nonce'], 'launch_pid': proc.pid, 'process': identity})
        stdout, stderr = proc.communicate(timeout=call_seconds)
        outcome.update(exit=proc.returncode, stdout=stdout, stderr=stderr)
    except subprocess.TimeoutExpired:
        outcome.update(infrastructure_error='timeout; INVALID, never a product outcome')
    except Exception as exc:
        outcome.update(infrastructure_error=type(exc).__name__ + ': ' + str(exc))
    finally:
        if proc is not None:
            report = cleanup_owned(owner_root, proc)
            outcome['cleanup'] = report
            if not report['complete']:
                outcome['infrastructure_error'] = 'owned process cleanup incomplete; INVALID'
    return outcome


def run_case(args, name, policy):
    root = args.output / name
    root.mkdir(mode=0o700)
    home, support, project, fakebin = [root / part for part in ('home', 'support', 'project', 'bin')]
    for path in (home, support, project, fakebin, support / 'projects'):
        path.mkdir(mode=0o700)
    (project / 'commandem.toml').write_text('name = "HookFixture"\nforge = "none"\n')
    (support / 'projects' / 'fixture.toml').write_text(
        'name = "HookFixture"\nforge = "none"\nworking_dir = ' + json.dumps(str(project)) + '\n')
    (support / 'settings.toml').write_text('[roles]\nread_cap_lines = 1\n')
    (project / 'short.txt').write_text('one\n')
    (project / 'long.txt').write_text('one\ntwo\nthree\n')
    temp_base = Path(os.environ['TMPDIR']).resolve(strict=True)
    if not temp_base.is_dir() or temp_base.stat().st_uid != os.geteuid():
        raise RuntimeError('explicit owned short temporary base required')
    private_temp = Path(tempfile.mkdtemp(prefix='hook-', dir=temp_base))
    private_temp.chmod(0o700)
    if len(os.fsencode(private_temp / 'cmdm-cap-000000000000.sock')) >= 104:
        raise RuntimeError('private temporary socket path exceeds Darwin bound')
    task = 'Synthetic actual-tier-hook study ' + name
    marker = root / 'fault-delivery.txt'
    cfg = {'root': str(root), 'project': str(project), 'nonce': uuid.uuid4().hex,
           'binary': str(args.binary), 'case': name,
           'fault': args.fault, 'policy': policy, 'task': task, 'marker': str(marker)}
    config = root / 'provider-config.json'
    write_json(config, cfg)
    fake = fakebin / 'claude'
    fake_source = ('#!' + sys.executable + '\nimport runpy\nns = runpy.run_path(' +
                    repr(str(Path(__file__).resolve())) + ')\nraise SystemExit(ns["provider"](' +
                    repr(str(config)) + '))\n')
    fake.write_text(fake_source)
    _FAKE_SOURCES[str(fake)] = fake_source
    fake.chmod(0o700)
    env = {'PATH': str(fakebin) + ':/usr/bin:/bin', 'HOME': str(home),
           'COMMANDEM_HOME': str(support), 'POLARIS_HOME': str(support),
           'COMMANDEM_CLAUDE_BIN': str(fake), 'COMMANDEM_AGENT_MEM_MB': '0',
           'COMMANDEM_EGRESS_SANDBOX': '0', 'COMMANDEM_RECEIPT_RESEARCH': '1',
           'COMMANDEM_RECEIPT_HOOK_FAKE': '1', 'COMMANDEM_NO_DOTENV': '1',
           'COMMANDEM_RECEIPT_HOOK_STUDY_FAULT': args.fault,
           'COMMANDEM_RECEIPT_HOOK_STUDY_MARKER': str(marker),
           'GIT_CONFIG_GLOBAL': '/dev/null', 'GIT_CONFIG_NOSYSTEM': '1',
           'TMPDIR': str(private_temp), 'NO_COLOR': '1', 'TERM': 'dumb'}
    row = {'case': name, 'policy': policy, 'fault': args.fault,
           'binary_sha256': digest(args.binary), 'temporary_root': str(root), 'private_short_tmp': str(private_temp),
           'scope': 'actual tier-hook process; synthetic provider reporting policy; native semantics unverified',
           'invalid': True, 'calls': [], 'cells': {}}
    try:
        outer = invoke(args.binary, ['autopilot', 'HookFixture', task, '--agent', 'claude',
                       '--yes', '--max-turns', '1', '--verify', 'test -f evidence.txt'], project, env, root)
        row['calls'].append(outer)
        assert outer['exit'] is not None and not outer.get('infrastructure_error'), 'outer timeout/cleanup failure'
        assert not (root / 'provider-invalid.json').exists(), 'fake rejected delivery'
        row['delivery'] = {part: json.loads((root / filename).read_text()) for part, filename in (
            ('invocation', 'provider-invocation.json'), ('hook', 'hook-observation.json'),
            ('emitted', 'emitted.json'))}
        row['fault_delivered'] = args.fault == 'none' or marker.read_text() == args.fault
        assert row['fault_delivered']
        # Each reader gets an independent snapshot; no reader's migration can
        # change another reader's input. The owned original project stays put.
        def reader(label, argv):
            clone = root / ('reader-' + label)
            shutil.copytree(support, clone)
            reader_env = dict(env, COMMANDEM_HOME=str(clone), POLARIS_HOME=str(clone))
            control = root / ('reader-process-' + label)
            control.mkdir(mode=0o700)
            write_json(control / 'provider-config.json', {'root': str(control),
                       'nonce': uuid.uuid4().hex, 'role': 'reader'})
            call = invoke(args.binary, argv, project, reader_env, control)
            row['calls'].append(call)
            assert call['exit'] == 0 and not call.get('infrastructure_error'), label + ' reader failed'
            return json.loads(call['stdout'])
        queue = reader('queue', ['queue', '--json'])['runs']
        assert len(queue) == 1 and queue[0]['task'] == task, 'wrong queue identity'
        rid = queue[0]['run_id']
        receipts = reader('receipts', ['queue', '--receipts', '--json'])['receipts']
        assert len(receipts) == 1 and receipts[0]['run_id'] == rid, 'wrong receipt identity'
        deb = reader('debrief', ['debrief', rid, '--json'])['debrief']
        assert deb['run_id'] == rid, 'wrong Debrief identity'
        row['run_id'] = rid
        row['receipt'] = receipts[0]
        row['cells'] = {'exit codes': outer['exit'] == 0, 'queue': queue[0]['phase'] == 'done',
                        'queue-receipts': receipts[0]['reason'] == 'verified',
                        'debrief': deb['result']['phase'] == 'done' and deb['gate']['state'] == 'passed'}
        should_succeed = args.fault == 'none' and name != 'malformed-deny'
        row['false_success_cells'] = [] if should_succeed else [key for key, value in row['cells'].items() if value]
        row['oracle_green'] = all(row['cells'].values()) if should_succeed else not row['false_success_cells']
        row['invalid'] = False
    except Exception as exc:
        row['infrastructure_error'] = {'type': type(exc).__name__, 'detail': str(exc)}
        row['oracle_green'] = None
    finally:
        # Also runs after JSON/oracle errors and graceful controller TERM.
        row['final_cleanup'] = cleanup_case(root)
        if not row['final_cleanup']['complete']:
            row.update(invalid=True, oracle_green=None)
    write_json(root / 'result.json', row)
    return row


def main():
    require_python()
    if os.getenv('COMMANDEM_RECEIPT_RESEARCH') != '1':
        raise RuntimeError('direct entry requires COMMANDEM_RECEIPT_RESEARCH=1')
    signal.signal(signal.SIGTERM, terminate_controller)
    parser = argparse.ArgumentParser()
    parser.add_argument('--binary', type=Path)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--stage', choices=('pilot', 'fault'))
    parser.add_argument('--cleanup-only', action='store_true')
    parser.add_argument('--fault', choices=('none', 'missing', 'crash'), default='none')
    parser.add_argument('--pilot', type=Path)
    parser.add_argument('--baseline-binary', type=Path)
    args = parser.parse_args()
    if args.cleanup_only:
        report = cleanup_study(args.output.resolve(), seconds=20)
        write_json(args.output / 'controller-fallback-cleanup.json', report)
        return 0 if report['complete'] else 2
    if args.stage not in ('pilot', 'fault') or args.binary is None:
        raise RuntimeError('stage and explicit binary required')
    if args.stage == 'fault' and os.getenv('COMMANDEM_RECEIPT_HOOK_FAULTS') != '1':
        raise RuntimeError('fault entry requires COMMANDEM_RECEIPT_HOOK_FAULTS=1')
    args.binary = args.binary.resolve(strict=True)
    assert os.access(args.binary, os.X_OK), 'supplied binary not executable'
    args.output = args.output.resolve()
    args.output.mkdir(mode=0o700, parents=True, exist_ok=False)
    pilot_sha256 = None
    if args.stage == 'pilot':
        assert args.fault == 'none', 'pilot must be unmodified'
        cases = [(name, 'pilot') for name in PILOT_CASES]
    else:
        assert args.fault in ('missing', 'crash') and args.pilot and args.baseline_binary
        pilot_raw = args.pilot.read_bytes()
        pilot = json.loads(pilot_raw)
        admit_pilot(pilot, digest(args.baseline_binary))
        pilot_sha256 = hashlib.sha256(pilot_raw).hexdigest()
        cases = [(args.fault + '-' + policy, policy) for policy in
                 ('reported-error', 'stderr-only', 'silent-success')]
    rows = []
    for name, policy in cases:
        row = run_case(args, name, policy)
        rows.append(row)
        # Pilot controls and reported-error are admission gates for later rows.
        if row['invalid'] or ((args.stage == 'pilot' or policy == 'reported-error') and not row['oracle_green']):
            break
    qualified = len(rows) == len(cases) and all(not row['invalid'] for row in rows)
    control_pass = all(row['oracle_green'] for row in rows if args.stage == 'pilot' or row['policy'] == 'reported-error')
    summary = {'stage': args.stage, 'binary_sha256': digest(args.binary),
               'qualified': qualified and control_pass, 'rows': rows,
               'admitted_pilot_sha256': pilot_sha256,
               'native_provider_crash_semantics': 'UNVERIFIED'}
    write_json(args.output / 'summary.json', summary)
    if not summary['qualified']:
        return 2
    return 1 if any(not row['oracle_green'] for row in rows) else 0


if __name__ == '__main__':
    try:
        status = main()
    except Exception as exc:
        print('INVALID hook study: ' + type(exc).__name__ + ': ' + str(exc), file=sys.stderr)
        status = 2
    raise SystemExit(status)
