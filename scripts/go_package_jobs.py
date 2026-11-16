#!/usr/bin/env python3
"""Resolve the shared Go package cap without evaluating shell input.

Go's default package parallelism follows the machine's CPU count. Multiple
hook processes can therefore multiply compiler work even with a build slot.
Hooks share this explicit cap and retain any lower limit already in GOFLAGS.
"""

import os
import re
import shlex
import sys
from typing import Mapping, Optional


def _positive_integer(value: str, setting: str) -> int:
    if re.fullmatch(r"[0-9]+", value) is None:
        raise ValueError("{} must be a positive ASCII integer".format(setting))
    try:
        result = int(value)
    except ValueError:
        raise ValueError("{} must be a positive ASCII integer".format(setting)) from None
    if result < 1:
        raise ValueError("{} must be a positive ASCII integer".format(setting))
    return result


def resolve_package_jobs(env: Optional[Mapping[str, str]] = None) -> int:
    """Return the requested cap, bounded by every explicit GOFLAGS -p cap.

    Invalid cap settings raise ValueError before a hook can start Go. Other
    GOFLAGS remain untouched; callers pass the original environment to Go.
    """
    if env is None:
        env = os.environ
    requested = env.get("COMMANDEM_GO_JOBS", "")
    jobs = _positive_integer(requested, "COMMANDEM_GO_JOBS") if requested else 4
    try:
        flags = shlex.split(env.get("GOFLAGS", ""))
    except ValueError as error:
        raise ValueError("GOFLAGS cannot be parsed: {}".format(error)) from None

    index = 0
    while index < len(flags):
        flag = flags[index]
        if flag == "-p":
            index += 1
            if index == len(flags):
                raise ValueError("GOFLAGS -p requires a positive ASCII integer")
            jobs = min(jobs, _positive_integer(flags[index], "GOFLAGS -p"))
        elif flag.startswith("-p="):
            jobs = min(jobs, _positive_integer(flag[3:], "GOFLAGS -p"))
        elif flag.startswith(("-p", "--p")):
            # These are distinct Go flags, not concatenated -p values. Refuse
            # other p-prefixed forms, including --p, rather than risk a cap
            # the resolver and Go interpret differently.
            name = flag.split("=", 1)[0]
            if name not in ("-pgo", "-pkgdir", "-parallel"):
                raise ValueError("GOFLAGS package cap must use -p=N or -p N")
        index += 1
    return jobs


def main() -> int:
    try:
        jobs = resolve_package_jobs()
    except ValueError as error:
        print("go-package-jobs: {}".format(error), file=sys.stderr)
        return 2
    print(jobs)
    return 0


if __name__ == "__main__":
    sys.exit(main())
