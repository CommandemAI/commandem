#!/usr/bin/env python3
"""Explicit, offline drift check for indexed TypeScript/Kotlin client files.

The existing Makefile owns generator versions/options. Only git-indexed client
artifacts are compared; additional ignored output is deliberately irrelevant.
No baseline is updated. Node/npm remain optional development dependencies.

Exit 0: exact match; exit 1: drift/missing input or output; exit 2: the check
could not complete (including an empty inventory or an offline tool failure).
This checks generated-source freshness, not consumer builds or conformance.
"""

from __future__ import annotations

import argparse
from contextlib import contextmanager
from dataclasses import dataclass
import math
import os
from pathlib import Path, PurePosixPath
import re
import signal
import stat
import subprocess
import sys
import tempfile
from typing import Mapping


DEFAULT_TIMEOUT = 180.0
CLIENT_PATHS = ("contract/gen/typescript/*.ts", "contract/gen/kotlin/*.kt")
GENERATE_TARGETS = ("generate-contract-ts", "generate-contract-kotlin")
_ARTIFACT = re.compile(r"contract/gen/(typescript|kotlin)/([A-Za-z0-9][A-Za-z0-9_.-]*)\.(ts|kt)\Z")
_SAFE_OUTPUT = re.compile(r"/[A-Za-z0-9_./-]+\Z")


class CheckError(RuntimeError):
    """An incomplete check, with a safe diagnostic rather than child output."""


@dataclass(frozen=True)
class Artifact:
    path: str
    language: str
    basename: str

    @property
    def schema_path(self) -> Path:
        return Path("contract/schema") / (self.basename + ".v1.json")

    @property
    def generated_path(self) -> Path:
        return Path(self.language) / PurePosixPath(self.path).name


@dataclass(frozen=True)
class Failure:
    path: str
    reason: str


@dataclass(frozen=True)
class CheckResult:
    checked: int
    failures: tuple[Failure, ...]


def _signal_group(process: subprocess.Popen, sig: int) -> None:
    try:
        os.killpg(process.pid, sig)
    except ProcessLookupError:
        pass


def run_process(argv, *, cwd, env, timeout):
    """Run one owned POSIX session; timeout never leaves make's children alive."""
    if os.name != "posix":
        raise CheckError("this development gate requires POSIX make/process groups")
    process = subprocess.Popen(argv, cwd=cwd, env=env, stdout=subprocess.PIPE,
                               stderr=subprocess.PIPE, start_new_session=True)
    try:
        output, diagnostic = process.communicate(timeout=timeout)
    except (subprocess.TimeoutExpired, KeyboardInterrupt):
        _signal_group(process, signal.SIGTERM)
        try:
            process.communicate(timeout=2)
        except subprocess.TimeoutExpired:
            _signal_group(process, signal.SIGKILL)
            process.communicate(timeout=2)
        finally:
            # A descendant may have closed the pipes but ignored TERM.
            _signal_group(process, signal.SIGKILL)
        raise
    return subprocess.CompletedProcess(argv, process.returncode, output, diagnostic)


def _timeout(value: float) -> float:
    if not math.isfinite(value) or value <= 0:
        raise CheckError("generator timeout must be positive and finite")
    return value


def tracked_artifacts(repo: Path, *, runner=run_process, env=None) -> tuple[Artifact, ...]:
    try:
        result = runner(["git", "ls-files", "--cached", "-z", "--", *CLIENT_PATHS],
                        cwd=repo, env=env, timeout=15.0)
    except (OSError, subprocess.TimeoutExpired) as error:
        raise CheckError("git index inventory could not complete") from error
    if result.returncode != 0:
        raise CheckError(f"git index inventory failed (exit {result.returncode})")
    if not isinstance(result.stdout, bytes) or (result.stdout and not result.stdout.endswith(b"\0")):
        raise CheckError("git index inventory was not a complete NUL-delimited byte stream")
    paths = result.stdout.split(b"\0")[:-1] if result.stdout else []
    artifacts = []
    for raw in paths:
        try:
            path = raw.decode("ascii")
        except UnicodeDecodeError as error:
            raise CheckError("unsupported non-ASCII indexed client artifact name") from error
        match = _ARTIFACT.fullmatch(path)
        if not match or (match[1], match[3]) not in (("typescript", "ts"), ("kotlin", "kt")):
            raise CheckError("unsupported indexed client artifact path")
        artifacts.append(Artifact(path, match[1], match[2]))
    if not artifacts:
        raise CheckError("no indexed TypeScript/Kotlin client artifacts; comparison cannot pass empty")
    if len({artifact.path for artifact in artifacts}) != len(artifacts):
        raise CheckError("duplicate indexed client paths (resolve index conflicts before checking)")
    return tuple(sorted(artifacts, key=lambda artifact: artifact.path))


def _regular_bytes(path: Path) -> bytes:
    if not stat.S_ISREG(path.lstat().st_mode):
        raise OSError("not a regular file")
    return path.read_bytes()


def _input_failures(repo: Path, artifacts) -> tuple[Failure, ...]:
    failures = []
    for artifact in artifacts:
        for relative, reason in ((artifact.schema_path, "missing or nonregular matching schema"),
                                 (Path(artifact.path), "missing or nonregular indexed baseline")):
            try:
                _regular_bytes(repo / relative)
            except OSError:
                failures.append(Failure(relative.as_posix(), reason))
    return tuple(failures)


def compare_artifacts(repo: Path, generated_root: Path, artifacts) -> tuple[Failure, ...]:
    """Compare exact bytes, including comments, whitespace and final newlines."""
    artifacts = tuple(artifacts)
    if not artifacts:
        raise CheckError("no indexed client artifacts; comparison cannot pass empty")
    failures = list(_input_failures(repo, artifacts))
    for artifact in artifacts:
        try:
            baseline = _regular_bytes(repo / artifact.path)
        except OSError:
            continue  # Already reported by input admission above.
        try:
            generated = _regular_bytes(generated_root / artifact.generated_path)
        except OSError:
            failures.append(Failure(artifact.path, "missing or nonregular regenerated output"))
            continue
        if baseline != generated:
            failures.append(Failure(artifact.path, "exact bytes differ from the pinned generator output"))
    return tuple(failures)


@contextmanager
def private_workspace(caller_environ: Mapping[str, str]):
    # The existing recipes expand their output directory without shell quotes.
    # Keep the output independent of repository/TMPDIR spaces without changing
    # those recipes or putting generated files into the working tree.
    candidates = (caller_environ.get("TMPDIR"), tempfile.gettempdir(), "/tmp")
    for candidate in dict.fromkeys(path for path in candidates if path):
        parent = Path(candidate).resolve()
        if not _SAFE_OUTPUT.fullmatch(str(parent)):
            continue
        try:
            directory = tempfile.TemporaryDirectory(prefix="cm-contract-clients-", dir=parent)
        except OSError:
            continue
        try:
            workspace = Path(directory.name)
            workspace.chmod(0o700)
            yield workspace
        finally:
            directory.cleanup()
        return
    raise CheckError("cannot create a private ASCII/shell-safe temporary generator directory")


def child_environment(workspace: Path, caller_environ: Mapping[str, str]) -> dict[str, str]:
    """Keep caller tools/cache paths, never ambient tokens or npm configuration."""
    home = workspace / "home"
    home.mkdir(mode=0o700)
    configs = []
    for name in ("empty-user.npmrc", "empty-global.npmrc"):
        path = workspace / name
        descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        os.close(descriptor)
        configs.append(path)
    original_home = caller_environ.get("HOME") or str(Path.home())
    cache = caller_environ.get("npm_config_cache") or caller_environ.get("NPM_CONFIG_CACHE")
    if cache is None:
        cache = str(Path(original_home) / ".npm")
    elif cache == "~" or cache.startswith("~/"):
        cache = str(Path(original_home) / cache[2:]) if cache != "~" else original_home
    environment = {
        "PATH": caller_environ.get("PATH", os.defpath), "HOME": str(home),
        "LANG": "C", "LC_ALL": "C", "TZ": "UTC", "TMPDIR": str(workspace),
        "npm_config_cache": str(Path(cache).absolute()),
        "npm_config_userconfig": str(configs[0]), "npm_config_globalconfig": str(configs[1]),
        "npm_config_offline": "true", "npm_config_audit": "false", "npm_config_fund": "false",
        "npm_config_update_notifier": "false", "npm_config_ignore_scripts": "true",
        "GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off", "GOENV": "off",
        "GOWORK": "off", "GOTELEMETRY": "off", "GIT_CONFIG_NOSYSTEM": "1",
    }
    for name in ("GOROOT", "GOMODCACHE", "GOCACHE"):
        if caller_environ.get(name):
            environment[name] = caller_environ[name]
    return environment


def regenerate(repo: Path, generated_root: Path, *, env, runner=run_process,
               timeout=DEFAULT_TIMEOUT) -> None:
    timeout = _timeout(timeout)
    output = generated_root.resolve()
    info = generated_root.lstat()
    if (not _SAFE_OUTPUT.fullmatch(str(output)) or generated_root.is_symlink()
            or not stat.S_ISDIR(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o700
            or info.st_uid != os.getuid() or any(output.iterdir())):
        raise CheckError("generator output must be a fresh private ASCII/shell-safe directory")
    if output == repo.resolve() or repo.resolve() in output.parents:
        raise CheckError("generator output must be outside the repository; no baseline update is supported")
    argv = ["make", "--no-print-directory", "--jobs=1", *GENERATE_TARGETS,
            f"CONTRACT_GEN_DIR={output}", f"GOBINDIR={output.parent / 'unused-bin'}"]
    # The command-line GOBINDIR also bypasses Makefile's unrelated immediate
    # `go env` expansion; neither schema nor C# generation is requested.
    try:
        result = runner(argv, cwd=repo, env=env, timeout=timeout)
    except subprocess.TimeoutExpired as error:
        raise CheckError(f"offline client generation timed out after {timeout:g}s; no comparison was accepted") from error
    except OSError as error:
        raise CheckError("offline client generator could not launch; cached tools are required") from error
    if result.returncode != 0:
        raise CheckError(f"offline client generation failed (exit {result.returncode}); cached tools are required and no comparison was accepted")


def run_check(repo: Path, *, runner=run_process, environ=None,
              timeout=DEFAULT_TIMEOUT) -> CheckResult:
    _timeout(timeout)
    repo = Path(repo).resolve()
    caller = os.environ if environ is None else environ
    with private_workspace(caller) as workspace:
        env = child_environment(workspace, caller)
        artifacts = tracked_artifacts(repo, runner=runner, env=env)
        failures = _input_failures(repo, artifacts)
        if failures:
            return CheckResult(len(artifacts), failures)
        output = workspace / "generated"
        output.mkdir(mode=0o700)
        regenerate(repo, output, env=env, runner=runner, timeout=timeout)
        return CheckResult(len(artifacts), compare_artifacts(repo, output, artifacts))


def main(argv=None, *, runner=run_process, environ=None, stdout=None, stderr=None) -> int:
    stdout = sys.stdout if stdout is None else stdout
    stderr = sys.stderr if stderr is None else stderr
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo-root", type=Path, default=Path(__file__).resolve().parents[1])
    parser.add_argument("--timeout", type=float, default=DEFAULT_TIMEOUT,
                        help="positive finite timeout in seconds for serialized generation (default: 180)")
    args = parser.parse_args(argv)
    try:
        result = run_check(args.repo_root, runner=runner, environ=environ, timeout=args.timeout)
    except (CheckError, OSError) as error:
        # CheckError messages are authored here; raw child/config errors can
        # contain credentials or owner paths and are never printed.
        message = str(error) if isinstance(error, CheckError) else "private gate setup or file access failed"
        print(f"contract clients: ERROR: {message}", file=stderr)
        return 2
    if result.failures:
        for failure in result.failures:
            print(f"contract clients: FAIL: {failure.path}: {failure.reason}", file=stderr)
        print("contract clients: baseline unchanged; inspect drift before explicitly regenerating tracked artifacts", file=stderr)
        return 1
    print(f"contract clients: PASS: {result.checked} indexed TypeScript/Kotlin artifacts match exact offline generator bytes", file=stdout)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
