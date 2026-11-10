"""Gate that the no-spend studies run only against their own fake claude.

COMMANDEM_CLAUDE_BIN falls through to the real claude (/opt/homebrew/bin or
PATH) when the override is stale, and a real claude can use the owner's
keychain login. So before every call the study asserts the pinned file
exists, is the regular executable it just wrote, and that PATH cannot reach a
real install. Raises RuntimeError; callers must let it fail the run.
"""
import os
from pathlib import Path


def assert_pinned_fake(env, expected_source):
    pin = env.get('COMMANDEM_CLAUDE_BIN')
    if not pin:
        raise RuntimeError('fake claude pin missing: COMMANDEM_CLAUDE_BIN not set')
    p = Path(pin)
    if p.is_symlink() or not p.is_file():
        raise RuntimeError('pinned claude is missing or not a regular file: ' + pin)
    if not os.access(p, os.X_OK):
        raise RuntimeError('pinned claude is not executable: ' + pin)
    if p.read_text() != expected_source:
        raise RuntimeError('pinned claude is not the fake this study wrote: ' + pin)
    for part in env.get('PATH', '').split(':'):
        if 'homebrew' in part or part.startswith('/usr/local'):
            raise RuntimeError('PATH can reach a real claude install: ' + part)
