package watermarkhook

// driverSource is part of the binding generation, not downloaded or taken from
// settings. -I -B -S excludes Python environment/site customizations; only this
// explicit pinned source directory is appended. The Python installation's
// standard library/dynamic loader remain an external trust dependency.
const driverSource = `import contextlib, io, json, os, pathlib, resource, stat, subprocess, sys

SCRIPTS, MODE, ROOT, TARGET = sys.argv[1:]
LIMIT = 65536
class Rejected(Exception):
    pass
class DiscardBounded:
    def __init__(self): self.count = 0
    def write(self, value):
        self.count += len(value.encode('utf-8', errors='replace'))
        if self.count > LIMIT: raise Rejected('output bound')
        return len(value)
    def flush(self): pass

def identity(path):
    s = os.lstat(path)
    if not stat.S_ISREG(s.st_mode) or s.st_size > 16777216:
        raise Rejected('target type')
    return (s.st_dev, s.st_ino, s.st_size, s.st_mtime_ns)

def physical_target():
    if not os.path.isabs(TARGET) or os.path.normpath(TARGET) != TARGET:
        raise Rejected('target spelling')
    if os.path.commonpath([ROOT, TARGET]) != ROOT or TARGET == ROOT:
        raise Rejected('target scope')
    current = pathlib.Path(TARGET)
    for component in [current] + list(current.parents):
        if component.is_symlink(): raise Rejected('target link')
    return identity(TARGET)

def emit(outcome, residual=False):
    sys.__stdout__.write(json.dumps({'version':1, 'outcome':outcome, 'residual':bool(residual)}, separators=(',',':')) + '\n')

def main():
    if MODE not in ('check','clean'): raise Rejected('mode')
    resource.setrlimit(resource.RLIMIT_FSIZE, (16777216, 16777216))
    original = physical_target()
    payload = sys.stdin.read(1048577)
    if len(payload.encode('utf-8')) > 1048576: raise Rejected('payload bound')
    data = json.loads(payload)
    if data.get('hook_event_name') != 'PostToolUse': raise Rejected('event')
    target_input = data.get('tool_input', {})
    if target_input.get('file_path') != TARGET or target_input.get('notebook_path') != TARGET:
        raise Rejected('payload target')
    # The explicit pinned scripts closure can use only stdlib/site-free imports.
    sys.path.insert(0, SCRIPTS)
    capture = DiscardBounded()
    cleaner_completions = []
    def bounded_cleaner(argv, **kwargs):
        # Upstream's sole permitted child: add isolation flags it otherwise
        # omits, and bound the report it normally captures without a cap.
        expected = os.path.join(SCRIPTS, 'clean_file.py')
        if (not isinstance(argv, list) or len(argv) != 6 or
            argv[:3] != [sys.executable, expected, TARGET] or
            argv[3] != '-o' or argv[5] != '--json'):
            raise Rejected('unexpected subprocess')
        output = os.path.abspath(argv[4])
        if (os.path.dirname(output) != os.path.dirname(TARGET) or
            not os.path.basename(output).startswith('.' + os.path.basename(TARGET) + '.') or
            os.path.islink(output) or not stat.S_ISREG(os.lstat(output).st_mode)):
            raise Rejected('cleaner output scope')
        if physical_target() != original: raise Rejected('changed before cleaner')
        child = subprocess.Popen([sys.executable, '-I', '-B', '-S'] + argv[1:],
                                 stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                                 stdin=subprocess.DEVNULL, cwd=ROOT)
        try:
            # At most 64KiB is retained. A stalled read is killed with the
            # whole owned session by the Go deadline, never accepted as success.
            report = child.stdout.read(LIMIT + 1)
            if len(report) > LIMIT: raise Rejected('cleaner output bound')
            code = child.wait(timeout=8)
        except BaseException:
            child.kill()
            try: child.wait(timeout=1)
            except BaseException: pass
            raise
        finally:
            child.stdout.close()
        cleaner_completions.append(code)
        return subprocess.CompletedProcess(argv, code, report.decode('utf-8'), '')
    subprocess.run = bounded_cleaner
    with contextlib.redirect_stdout(capture), contextlib.redirect_stderr(capture):
        from audit_lib import scan_file, is_actionable
        import hook_written_file
        inspected = scan_file(pathlib.Path(TARGET))
        if not isinstance(inspected, dict) or not isinstance(inspected.get('kind'), str):
            raise Rejected('inspection shape')
        if physical_target() != original: raise Rejected('changed during inspection')
        if inspected['kind'] == 'unknown':
            outcome, residual = 'unsupported', False
        else:
            actionable = bool(is_actionable(inspected))
            # Guard upstream's final destination replace. Path-based inspection
            # and external clean_file.py still have a race window; this is not
            # a filesystem sandbox or protection from a hostile same-UID writer.
            real_replace = os.replace
            def guarded_replace(src, dst, *args, **kwargs):
                if os.path.abspath(os.fspath(dst)) != TARGET:
                    raise Rejected('unexpected replace destination')
                if physical_target() != original: raise Rejected('changed before replace')
                return real_replace(src, dst, *args, **kwargs)
            if MODE == 'clean': os.replace = guarded_replace
            try:
                sys.stdin = io.StringIO(payload)
                code = hook_written_file.main(['--mode', MODE])
            finally:
                os.replace = real_replace
            if MODE == 'check':
                if physical_target() != original: raise Rejected('changed during check')
                if (actionable and code != 2) or (not actionable and code != 0):
                    raise Rejected('hook completion mismatch')
                outcome, residual = ('findings' if actionable else 'checked_clear'), actionable
            else:
                if code != 0: raise Rejected('clean hook failed')
                if len(cleaner_completions) != 1: raise Rejected('cleaner completion missing')
                physical_target()
                if cleaner_completions[0] == 2:
                    if physical_target() != original: raise Rejected('unsupported clean changed file')
                    outcome, residual = 'unsupported', False
                else:
                    post = scan_file(pathlib.Path(TARGET))
                    if not isinstance(post, dict) or post.get('kind') in (None, 'unknown'):
                        raise Rejected('post-clean inspection unavailable')
                    outcome, residual = 'clean_attempted', bool(is_actionable(post))
    emit(outcome, residual)

try:
    main()
except BaseException:
    # No traceback, path, imported-source text, original bytes or upstream
    # additionalContext crosses the adapter boundary.
    sys.__stderr__.write('watermark runtime did not confirm inspection\n')
    sys.exit(1)
`
