#!/usr/bin/env python3
"""Install/verify a CLI with a local, fail-closed producer receipt.

A commit label is not an input manifest. Resolve compiler-selected sources and
embeds before AND after building, bind actual Go build metadata and artifact
bytes, and publish under one lock. Verification reruns that resolver using the
recorded build configuration; a later non-Go commit need not reinstall the CLI.
An old install without a receipt stays unqualified until a real install occurs.
"""
import argparse
import contextlib
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys
import tempfile

from go_package_jobs import resolve_package_jobs

SCHEMA = 1
TARGET = "./cmd/commandem"
FILE_FIELDS = ("GoFiles", "CgoFiles", "CompiledGoFiles", "CFiles", "CXXFiles",
               "MFiles", "HFiles", "FFiles", "SFiles", "SwigFiles", "SwigCXXFiles",
               "SysoFiles", "EmbedFiles")
# These affect compilation/selection. Transport, cache and credential settings
# are not build inputs. Selected dependency bytes and module identities ARE.
ENV_KEYS = ("GO111MODULE", "GODEBUG", "GOFIPS140", "GOHOSTARCH", "GOHOSTOS", "GOOS", "GOARCH", "GOAMD64", "GOARM64", "GOARM", "GO386", "GOMIPS",
            "GOMIPS64", "GOPPC64", "GORISCV64", "GOWASM", "GOEXPERIMENT", "GOFLAGS",
            "GOROOT", "GOPATH", "GOMODCACHE", "GOWORK", "GOENV", "GOTOOLCHAIN")


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def command(argv, repo, env=None):
    result = subprocess.run([str(x) for x in argv], cwd=repo, env=env,
                            capture_output=True, timeout=600)
    require(result.returncode == 0, "inspection/build command failed: " + str(argv[0])
            + " " + str(argv[1]) + " (exit " + str(result.returncode) + ")")
    return result.stdout


def git(repo, *args):
    return command(["git", "--no-optional-locks", "-C", repo, *args], repo).decode().strip()


def records(raw):
    decoder = json.JSONDecoder()
    text = raw.decode()
    result = []
    while text.strip():
        item, end = decoder.raw_decode(text.lstrip())
        result.append(item)
        text = text.lstrip()[end:]
    return result


def regular(path):
    path = Path(path)
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    try:
        before = os.fstat(fd)
        require(stat.S_ISREG(before.st_mode), "not a regular file: " + str(path))
        digest = hashlib.sha256()
        chunks = []
        while True:
            part = os.read(fd, 1024 * 1024)
            if not part:
                break
            digest.update(part)
            chunks.append(part)
        after = os.fstat(fd)
        require((before.st_ino, before.st_dev, before.st_size, before.st_mtime_ns,
                 before.st_ctime_ns, before.st_mode) ==
                (after.st_ino, after.st_dev, after.st_size, after.st_mtime_ns,
                 after.st_ctime_ns, after.st_mode), "file changed while reading")
        return b"".join(chunks), {"sha256": digest.hexdigest(), "size": before.st_size,
                                 "mode": stat.S_IMODE(before.st_mode)}
    finally:
        os.close(fd)


def decode_json(path):
    raw, stamp = regular(path)
    require(stamp["mode"] == 0o600 and path.stat().st_uid == os.getuid(),
            "CLI producer receipt must be owned and mode 0600")
    data = json.loads(raw)
    require(isinstance(data, dict) and data.get("schema") == SCHEMA,
            "unsupported CLI producer receipt")
    return data, raw


def state_dir(repo, create=False):
    common = Path(git(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")).resolve(strict=True)
    state = common / "commandem-hook"
    if create:
        state.mkdir(mode=0o700, exist_ok=True)
    info = state.lstat()
    require(stat.S_ISDIR(info.st_mode) and not state.is_symlink()
            and info.st_uid == os.getuid() and not info.st_mode & 0o022,
            "CLI producer state is missing, redirected or writable by another user")
    return state


@contextlib.contextmanager
def locked(state, write=False):
    flags = os.O_RDWR | os.O_CREAT if write else os.O_RDONLY
    fd = os.open(state / "cli-install.lock", flags | os.O_NOFOLLOW, 0o600)
    try:
        info = os.fstat(fd)
        require(stat.S_ISREG(info.st_mode) and info.st_uid == os.getuid()
                and stat.S_IMODE(info.st_mode) == 0o600, "unsafe CLI producer lock")
        try:
            fcntl.flock(fd, (fcntl.LOCK_EX if write else fcntl.LOCK_SH) | fcntl.LOCK_NB)
        except BlockingIOError:
            raise ValueError("CLI install/verification is in progress")
        yield
    finally:
        os.close(fd)


def encode_path(path, repo):
    path = Path(path)
    require(path.is_absolute(), "relative compiler input directory")
    # Directory links (e.g. Homebrew's selected Go root) resolve once; input
    # FILE links are rejected by regular(), so their target cannot move unseen.
    path = path.parent.resolve(strict=True) / path.name
    try:
        return "$REPO/" + path.relative_to(repo).as_posix()
    except ValueError:
        return str(path)


def expand(value, repo):
    return value.replace("$REPO/", str(repo) + "/")


def normalize(value, repo):
    return value.replace(str(repo) + "/", "$REPO/")


def module_identity(module):
    require(not module.get("Replace"), "local/replaced modules need an explicitly supported receipt contract")
    return {key: (module.get(key) or "") for key in ("Path", "Version", "Sum")}


class RefusalDiagnostics:
    """Private fingerprint evidence; never a replayable install receipt."""

    def __init__(self, action):
        self.action = action
        self.stage = "preflight"
        self.architecture = None
        self.before = self.envelope("unavailable", "no trusted input reference captured")
        self.after = self.envelope("unavailable", "input resolver has not run")

    @staticmethod
    def envelope(status, reason, manifest=None):
        # Keep environment instructions private, even if callers put sensitive
        # values in a compiler setting. File paths and fingerprints remain named.
        if manifest is not None:
            manifest = dict(manifest)
            if "build_env" in manifest:
                manifest["build_env"] = {
                    key: {"sha256": hashlib.sha256(str(value).encode()).hexdigest(),
                          "size": len(str(value).encode())}
                    for key, value in manifest["build_env"].items()}
        return {"status": status, "reason": reason, "manifest": manifest}

    def prepare(self, stage, arch=None, reference=None):
        self.stage = stage
        self.architecture = arch
        # A malformed receipt must not be described as a complete fingerprint
        # inventory. This labels diagnostics only; qualification guards remain
        # in the original pipeline.
        complete = (isinstance(reference, dict)
                    and {"build_env", "go_version", "go", "main_module", "modules",
                         "packages", "files"} <= reference.keys()
                    and all(isinstance(reference[key], str) and reference[key]
                            for key in ("go_version", "go", "main_module"))
                    and isinstance(reference["build_env"], dict)
                    and set(ENV_KEYS) <= reference["build_env"].keys()
                    and all(isinstance(key, str) and isinstance(value, str)
                            for key, value in reference["build_env"].items())
                    and isinstance(reference["files"], dict) and bool(reference["files"])
                    and all(isinstance(path, str) and path for path in reference["files"])
                    and isinstance(reference["packages"], list) and bool(reference["packages"])
                    and isinstance(reference["modules"], list)
                    and all(isinstance(module, dict)
                            and {"Path", "Version", "Sum"} <= module.keys()
                            and all(isinstance(module[key], str)
                                    for key in ("Path", "Version", "Sum"))
                            and bool(module["Path"])
                            for module in reference["modules"])
                    and all(isinstance(package, dict)
                            and {"path", "name", "files", "imports", "default_godebug",
                                 "generated_inputs"} <= package.keys()
                            and all(isinstance(package[key], str)
                                    for key in ("path", "name", "default_godebug"))
                            and bool(package["path"]) and bool(package["name"])
                            and all(isinstance(package[key], list)
                                    and all(isinstance(value, str) for value in package[key])
                                    for key in ("files", "imports", "generated_inputs"))
                            and bool(package["files"])
                            and all(path in reference["files"] for path in package["files"])
                            for package in reference["packages"])
                    and all(isinstance(stamp, dict)
                            and set(stamp) == {"sha256", "size", "mode"}
                            and isinstance(stamp["sha256"], str)
                            and re.fullmatch(r"[0-9a-f]{64}", stamp["sha256"])
                            and type(stamp["size"]) is int
                            and type(stamp["mode"]) is int
                            for stamp in reference["files"].values()))
        self.before = (self.envelope("complete", "selected input fingerprints captured", reference)
                       if complete else self.envelope(
                           "unavailable", "no complete trusted input reference captured"))
        self.after = self.envelope("unavailable", "inputs not resampled at this stage")

    def capture(self, repo, arch, build_env=None, reference=None, stage="snapshot"):
        self.prepare(stage, arch, reference)
        observed = {}
        try:
            inputs, env = snapshot(repo, arch, build_env, observed=observed)
        except (OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError) as error:
            self.after = self.envelope("partial" if observed else "unavailable",
                                       type(error).__name__ + ": " + str(error),
                                       observed or None)
            raise
        self.after = self.envelope("complete", "selected input fingerprints captured", inputs)
        return inputs, env

    @staticmethod
    def summary(value, present, field):
        if not present:
            return {"present": False}
        raw = json.dumps(value, sort_keys=True, separators=(",", ":")).encode()
        result = {"present": True, "sha256": hashlib.sha256(raw).hexdigest()}
        if (field.startswith("/manifest/files/") and field.endswith("/sha256")
                and isinstance(value, str) and re.fullmatch(r"[0-9a-f]{64}", value)):
            result["file_sha256"] = value
        return result

    @classmethod
    def difference(cls, before, after, field=""):
        result = []
        if isinstance(before, dict) and isinstance(after, dict):
            for key in sorted(set(before) | set(after)):
                pointer = field + "/" + str(key).replace("~", "~0").replace("/", "~1")
                if key in before and key in after:
                    result.extend(cls.difference(before[key], after[key], pointer))
                else:
                    result.append({"field": pointer,
                                   "before": cls.summary(before.get(key), key in before, pointer),
                                   "after": cls.summary(after.get(key), key in after, pointer)})
        elif before != after:
            result.append({"field": field,
                           "before": cls.summary(before, True, field),
                           "after": cls.summary(after, True, field)})
        return result

    def persist(self, error):
        refusal = {"type": type(error).__name__, "reason": str(error)}
        differences = self.difference(self.before, self.after)
        if not differences:
            # A metadata/lock/publication refusal need not imply input drift.
            differences = [{"field": "/refusal", "before": {"present": False},
                            "after": self.summary(refusal, True, "/refusal")}]
        bundle = {"diagnostic_schema": 1, "action": self.action,
                  "stage": self.stage, "architecture": self.architecture,
                  "manifest_kind": "selected-input-fingerprints", "replayable": False,
                  "redactions": ["manifest.build_env values replaced by SHA256/size"],
                  "refusal": refusal, "before": self.before, "after": self.after,
                  "differences": differences}
        # Never use caller-controlled TMPDIR or traverse a refused receipt-state
        # path. The fixed sticky system temporary directory survives build cleanup.
        base = Path("/var/tmp").resolve(strict=True)
        info = base.lstat()
        require(stat.S_ISDIR(info.st_mode) and info.st_uid == 0
                and info.st_mode & stat.S_ISVTX, "unsafe refusal diagnostic base")
        folder = Path(tempfile.mkdtemp(prefix="commandem-cli-refusal-", dir=base))
        directory_fd = None
        published = False
        try:
            directory_fd = os.open(folder, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
            info = os.fstat(directory_fd)
            require(stat.S_ISDIR(info.st_mode) and info.st_uid == os.getuid()
                    and stat.S_IMODE(info.st_mode) == 0o700,
                    "unsafe refusal diagnostic directory")
            path = folder / "diagnostic.json"
            atomic_bytes(path, (json.dumps(bundle, sort_keys=True) + "\n").encode())
            info = path.lstat()
            require(stat.S_ISREG(info.st_mode) and info.st_uid == os.getuid()
                    and stat.S_IMODE(info.st_mode) == 0o600,
                    "unsafe refusal diagnostic artifact")
            os.fsync(directory_fd)
            published = True
            return path
        finally:
            if directory_fd is not None:
                os.close(directory_fd)
            if not published:
                # This unpredictable mode0700 directory belongs only to this attempt.
                # Never remove a bundle whose successful publication was reported.
                shutil.rmtree(folder)


def snapshot(repo, arch, build_env=None, observed=None):
    observed = observed if observed is not None else {}
    env = dict(os.environ)
    if build_env is not None:
        env.update({key: expand(value, repo) for key, value in build_env.items()})
    env.update(CGO_ENABLED="0", GOARCH=arch, GOTOOLCHAIN="local", GOPROXY="off", GOSUMDB="off")
    initial_go = shutil.which("go", path=env.get("PATH"))
    require(initial_go, "Go inspection tool is missing")
    settings = json.loads(command([initial_go, "env", "-json"], repo, env))
    go = Path(settings["GOROOT"]) / "bin/go"
    require(go.is_file(), "selected Go toolchain executable is missing")
    # Query the selected toolchain directly; do not let auto-download switch it
    # between the inventory and the build.
    settings = json.loads(command([go, "env", "-json"], repo, env))
    require(not settings.get("GOCACHEPROG"), "external Go cache programs are outside the receipt contract")
    require(settings.get("GOFIPS140", "off") in ("", "off"),
            "FIPS toolchain/module selection needs an explicitly supported receipt contract")
    flags = settings.get("GOFLAGS", "")
    require(not flags or re.fullmatch(r"-p(?:=| )[1-9][0-9]*", flags),
            "unsupported GOFLAGS for a complete CLI receipt (only -p is supported)")
    config = {key: normalize(str(settings.get(key, "")), repo) for key in ENV_KEYS}
    config["GOTOOLCHAIN"] = "local"
    config["GOROOT"] = str(Path(settings["GOROOT"]).resolve(strict=True))
    # Go reports an explicitly disabled environment file as an empty path.
    # Replaying empty would enable its default file; retain the effective off.
    if env.get("GOENV") == "off" and settings.get("GOENV") == "":
        config["GOENV"] = "off"
    observed.update(build_env=config, go_version=settings["GOVERSION"], go=str(go))
    # An implicit GOENV file can change settings between reads. The resolved
    # settings AND the actual file bytes are part of the manifest.
    files = {}
    observed["files"] = files
    tracked = {}
    object_format = git(repo, "rev-parse", "--show-object-format")
    require(object_format in ("sha1", "sha256"), "unsupported Git object format")
    for entry in command(["git", "ls-tree", "-rz", "HEAD"], repo).split(b"\0"):
        if entry:
            header, name = entry.split(b"\t", 1)
            mode, kind, oid = header.decode().split()
            tracked[os.fsdecode(name)] = (mode, kind, oid)

    def add(path):
        path = Path(path)
        observed["attempted_input"] = str(path)
        key = encode_path(path, repo)
        observed["attempted_input"] = key
        raw, stamp = regular(path)
        # Preserve the actual observation even if the tracked-input guard refuses.
        files[key] = stamp
        if key.startswith("$REPO/"):
            relative = key[6:]
            expected = tracked.get(relative)
            require(expected is not None and expected[1] == "blob"
                    and expected[0] in ("100644", "100755"),
                    "untracked/redirected compiler input: " + relative)
            object_hash = hashlib.new(object_format, b"blob " + str(len(raw)).encode() + b"\0" + raw).hexdigest()
            mode = "100755" if stamp["mode"] & 0o111 else "100644"
            require(object_hash == expected[2] and mode == expected[0],
                    "modified selected compiler input: " + relative)
        observed.pop("attempted_input", None)
        return key

    tool_dir = Path(settings["GOTOOLDIR"])
    require(tool_dir.is_dir() and not tool_dir.is_symlink(), "missing/redirected Go tool directory")
    # Include the tool suite conservatively: pack/preprofile/buildid can also
    # participate, not just compile/asm/link. A new tool file changes the proof.
    tool_paths = [go] + sorted(tool_dir.iterdir())
    for path in tool_paths:
        add(path)
    include = Path(settings["GOROOT"]) / "pkg/include"
    require(include.is_dir() and not include.is_symlink(), "missing/redirected compiler include directory")
    for path in sorted(include.iterdir()):
        add(path)
    goenv = settings.get("GOENV", "")
    if goenv and goenv != "off" and Path(goenv).exists():
        add(Path(goenv))
    gomod = settings.get("GOMOD", "")
    require(gomod and gomod != os.devnull, "CLI producer is not in a Go module")
    descriptors = [Path(gomod), Path(gomod).with_name("go.sum")]
    work = settings.get("GOWORK", "")
    if work and work != "off":
        descriptors += [Path(work), Path(work).with_name("go.work.sum")]
    for path in descriptors:
        if path.exists():
            add(path)
    packages = records(command([go, "list", "-mod=readonly", "-deps", "-compiled", "-json", TARGET], repo, env))
    require(packages, "empty selected Go package inventory")
    package_rows = []
    modules = {}
    main_module = None
    observed.update(packages=package_rows, modules=[])
    for package in packages:
        require(not package.get("Error") and not package.get("DepsErrors") and not package.get("Incomplete"),
                "incomplete selected Go package inventory")
        require(not package.get("CgoFiles") and not package.get("SwigFiles") and not package.get("SwigCXXFiles"),
                "CGO/SWIG inputs are outside the pure-Go install contract")
        directory = Path(package["Dir"])
        selected = set()
        for field in FILE_FIELDS:
            for name in package.get(field, []):
                path = Path(name) if Path(name).is_absolute() else directory / name
                selected.add(add(path))
        require(selected, "package has no selected compiler inputs")
        # Go's default PGO profile is not a GoFiles/EmbedFiles entry. Preserve
        # the existing -pgo=auto semantics and inventory it explicitly.
        if package["Name"] == "main" and (directory / "default.pgo").exists():
            selected.add(add(directory / "default.pgo"))
        # Pure-Go assembly may include headers. Only literal includes resolved
        # by the assembler's package/GOROOT include paths are admitted; never
        # assume an arbitrary external preprocessor dependency was inventoried.
        # HFiles lists headers present in a package, including unused C-only
        # headers with CGO disabled. Fingerprint them above, but interpret only
        # headers reached from selected assembler roots as assembly inputs.
        pending = [directory / name for name in package.get("SFiles", [])]
        visited = set()
        generated = set()
        while pending:
            path = pending.pop()
            if str(path) in visited:
                continue
            visited.add(str(path))
            raw, _ = regular(path)
            for line in raw.decode("utf-8").splitlines():
                if re.match(r"\s*#\s*include\b", line):
                    match = re.fullmatch(r'\s*#\s*include\s+"([^"\n]+)"\s*(?://.*)?', line)
                    require(match is not None, "unsupported assembly include expression")
                    if match[1] == "go_asm.h":
                        # cmd/compile emits this header from this package's
                        # selected GoFiles (-asmhdr); its compiler and all of
                        # those bytes are already inventoried, not an arbitrary
                        # missing-file exception.
                        generated.add("cmd/compile:-asmhdr:go_asm.h")
                        continue
                    local = directory / match[1]
                    target = local if local.exists() else include / match[1]
                    selected.add(add(target))
                    pending.append(target)
        module = package.get("Module")
        if module:
            for path_key in ("GoMod",):
                if module.get(path_key):
                    add(Path(module[path_key]))
            identity = module_identity(module)
            if module.get("Main"):
                require(main_module is None or main_module == identity["Path"], "ambiguous main module")
                main_module = identity["Path"]
            else:
                modules[identity["Path"]] = identity
            observed.update(main_module=main_module,
                            modules=[modules[k] for k in sorted(modules)])
        package_rows.append({"path": package["ImportPath"], "name": package["Name"],
                             "files": sorted(selected), "imports": sorted(package.get("Imports", [])),
                             "default_godebug": package.get("DefaultGODEBUG", ""),
                             "generated_inputs": sorted(generated)})
    require(main_module and any(p["path"] == main_module + "/cmd/commandem" and p["name"] == "main"
                               for p in package_rows), "wrong selected CLI main package")
    data = {"build_env": config, "go_version": settings["GOVERSION"], "go": str(go.resolve(strict=True)),
            "main_module": main_module, "modules": [modules[k] for k in sorted(modules)],
            "packages": sorted(package_rows, key=lambda p: p["path"]), "files": files}
    return data, env


def build_info(go, path, repo):
    # Inspect bytes, never execute the installed CLI or an agent/provider.
    rows = records(command([go, "version", "-m", "-json", path], repo,
                           dict(os.environ, GOTOOLCHAIN="local", GOPROXY="off", GOSUMDB="off")))
    require(len(rows) == 1 and isinstance(rows[0], dict), "missing/ambiguous CLI build metadata")
    return dict(rows[0])


def check_info(info, inputs, producer, arch):
    require(info.get("GoVersion") == inputs["go_version"], "CLI toolchain metadata mismatch")
    require(info.get("Path") == inputs["main_module"] + "/cmd/commandem"
            and info.get("Main", {}).get("Path") == inputs["main_module"], "CLI module metadata mismatch")
    settings = info.get("Settings", [])
    require(isinstance(settings, list) and len({s.get("Key") for s in settings}) == len(settings),
            "ambiguous CLI build settings")
    values = {s["Key"]: s["Value"] for s in settings}
    expected = {"GOARCH": arch, "GOOS": inputs["build_env"]["GOOS"], "CGO_ENABLED": "0",
                "vcs": "git", "vcs.revision": producer["sha"],
                "vcs.modified": "true" if producer["modified"] else "false",
                "-ldflags": "-X main.version=" + producer["version"], "-buildmode": "exe", "-compiler": "gc"}
    arch_env = {"amd64": "GOAMD64", "arm64": "GOARM64", "arm": "GOARM", "386": "GO386",
                "mips": "GOMIPS", "mipsle": "GOMIPS", "mips64": "GOMIPS64", "mips64le": "GOMIPS64",
                "ppc64": "GOPPC64", "ppc64le": "GOPPC64", "riscv64": "GORISCV64", "wasm": "GOWASM"}.get(arch)
    for key in (arch_env, "GOEXPERIMENT"):
        if key and inputs["build_env"].get(key):
            expected[key] = inputs["build_env"][key]
    main = next(p for p in inputs["packages"] if p["path"] == info["Path"])
    if main["default_godebug"]:
        expected["DefaultGODEBUG"] = main["default_godebug"]
    has_pgo = any(path.endswith("/default.pgo") for path in main["files"])
    require(values.get("-pgo") == ("default.pgo" if has_pgo else None), "CLI PGO metadata mismatch")
    require(not any(key in values for key in ("-race", "-cover", "-trimpath", "-gcflags", "-asmflags",
                                              "-tags", "-msan", "-asan", "-gccgoflags")),
            "CLI has unrequested compiler flags")
    require(all(values.get(key) == value for key, value in expected.items()),
            "CLI producer/flags/VCS metadata mismatch")
    dependencies = sorted((module_identity(dep) for dep in info.get("Deps", [])), key=lambda d: d["Path"])
    require(dependencies == inputs["modules"], "CLI dependency metadata mismatch")


def producer(repo):
    sha = git(repo, "rev-parse", "HEAD")
    require(re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", sha), "invalid CLI producer commit")
    status = command(["git", "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=normal"], repo)
    return {"sha": sha, "version": git(repo, "describe", "--tags", "--always", "--dirty"),
            "modified": bool(status), "status_sha256": hashlib.sha256(status).hexdigest()}


def atomic_bytes(path, raw, mode=0o600):
    fd, temporary = tempfile.mkstemp(prefix=".cli-receipt-", dir=path.parent)
    try:
        os.fchmod(fd, mode)
        with os.fdopen(fd, "wb") as stream:
            stream.write(raw)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def sync_directory(path):
    fd = os.open(path, os.O_RDONLY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def install(repo, destination, mode, diagnostic=None):
    diagnostic = diagnostic or RefusalDiagnostics("install-" + mode)
    diagnostic.prepare("install-preflight")
    # Same linked-worktree refusal as Make, including direct helper invocation.
    if git(repo, "rev-parse", "--path-format=absolute", "--git-dir") != git(repo, "rev-parse", "--path-format=absolute", "--git-common-dir"):
        require(bool(os.environ.get("COMMANDEM_INSTALL_FROM_WORKTREE")), "install only from the primary checkout (linked worktree refused)")
        print("cli: deliberate COMMANDEM_INSTALL_FROM_WORKTREE override", file=sys.stderr)
    state = state_dir(repo, create=True)
    destination.parent.mkdir(parents=True, exist_ok=True)
    require(destination.parent.resolve() == destination.parent and not destination.is_symlink(),
            "CLI destination is redirected")
    with locked(state, write=True):
        before = producer(repo)
        arches = ["arm64", "amd64"] if mode == "universal" else [json.loads(command(["go", "env", "-json"], repo))["GOARCH"]]
        with tempfile.TemporaryDirectory(prefix=".commandem-install-", dir=destination.parent) as folder:
            folder = Path(folder)
            slices = {}
            paths = []
            for arch in arches:
                inputs, env = diagnostic.capture(repo, arch, stage="install-initial")
                diagnostic.prepare("install-build-and-metadata", arch, inputs)
                path = folder / arch
                # Package concurrency changes resource use, not artifact inputs.
                # Respect the selected toolchain's supported lower GOFLAGS cap
                # without adding this invocation's override to the receipt.
                jobs_env = dict(env, GOFLAGS=inputs["build_env"]["GOFLAGS"])
                jobs = resolve_package_jobs(jobs_env)
                command([inputs["go"], "build", "-p", str(jobs), "-mod=readonly", "-buildvcs=true", "-ldflags",
                         "-X main.version=" + before["version"], "-o", path, TARGET], repo, env)
                info = build_info(inputs["go"], path, repo)
                check_info(info, inputs, before, arch)
                after, _ = diagnostic.capture(repo, arch, inputs["build_env"], inputs,
                                              "install-after-build")
                require(after == inputs, "selected CLI inputs/configuration changed during build")
                slices[arch] = {"inputs": inputs, "build_info": info, "artifact": regular(path)[1]}
                paths.append(path)
            diagnostic.stage = "install-artifact-assembly"
            artifact = paths[0]
            lipo_tool = None
            if mode == "universal":
                lipo_path = shutil.which("lipo")
                require(lipo_path, "lipo is missing")
                lipo_path = Path(lipo_path).resolve(strict=True)
                lipo_tool = {"path": str(lipo_path), "artifact": regular(lipo_path)[1]}
                artifact = folder / "universal"
                command([lipo_path, "-create", "-output", artifact, *paths], repo)
                for arch in arches:
                    extracted = folder / (arch + "-extracted")
                    command([lipo_path, artifact, "-thin", arch, "-output", extracted], repo)
                    require(regular(extracted)[1]["sha256"] == slices[arch]["artifact"]["sha256"],
                            "universal CLI slice differs from verified build")
            for arch, row in slices.items():
                after, _ = diagnostic.capture(repo, arch, row["inputs"]["build_env"],
                                              row["inputs"], "install-before-publication")
                require(after == row["inputs"], "selected CLI inputs changed before publication")
            diagnostic.stage = "install-publication"
            require(lipo_tool is None or regular(Path(lipo_tool["path"]))[1] == lipo_tool["artifact"],
                    "lipo changed during universal build")
            require(producer(repo) == before, "CLI producer changed during build")
            receipt = {"schema": SCHEMA, "producer": before, "mode": mode, "destination": str(destination),
                       "binary": regular(artifact)[1], "slices": slices, "lipo": lipo_tool}
            require(receipt["binary"]["mode"] & 0o100, "built CLI is not executable")
            # Flock shields the multi-file publication. A crash between replaces
            # leaves a digest/marker mismatch, which verification must refuse.
            with artifact.open("rb") as stream:
                os.fsync(stream.fileno())
            os.replace(artifact, destination)
            atomic_bytes(state / "last-installed-go-receipt.json",
                         (json.dumps(receipt, sort_keys=True) + "\n").encode())
            atomic_bytes(state / "last-installed-go-sha", (before["sha"] + "\n").encode())
            sync_directory(destination.parent)
            sync_directory(state)
    print("cli: installed " + mode + " producer " + before["sha"] + " with input receipt")


def verify(repo, destination, diagnostic=None):
    diagnostic = diagnostic or RefusalDiagnostics("verify")
    diagnostic.prepare("verify-preflight")
    state = state_dir(repo)
    receipt_path = state / "last-installed-go-receipt.json"
    require(receipt_path.exists(), "CLI producer receipt is missing; a normal install is required")
    with locked(state):
        receipt, receipt_bytes = decode_json(receipt_path)
        marker, _ = regular(state / "last-installed-go-sha")
        recorded = receipt["producer"]
        require(marker == (recorded["sha"] + "\n").encode(), "CLI producer marker/receipt mismatch")
        require(receipt["destination"] == str(destination) and destination.parent.resolve() == destination.parent,
                "CLI producer receipt is bound to another destination")
        require(regular(destination)[1] == receipt["binary"], "installed CLI does not match its producer digest/mode")
        require(command(["git", "merge-base", "--is-ancestor", recorded["sha"], "HEAD"], repo) == b"",
                "CLI producer is not an ancestor of the requested source")
        before = producer(repo)
        require(receipt["mode"] in ("native", "universal") and isinstance(receipt["slices"], dict)
                and (len(receipt["slices"]) == 1 if receipt["mode"] == "native"
                     else set(receipt["slices"]) == {"arm64", "amd64"}), "invalid CLI architecture receipt")
        with tempfile.TemporaryDirectory(prefix="cm-cli-inspect-") as folder:
            for arch, row in receipt["slices"].items():
                inputs, _ = diagnostic.capture(repo, arch, row["inputs"]["build_env"],
                                               row["inputs"], "verify-against-receipt")
                require(inputs == row["inputs"], "CLI compiler-selected inputs/configuration differ from producer")
                diagnostic.stage = "verify-artifact-and-metadata"
                artifact = destination
                if receipt["mode"] == "universal":
                    artifact = Path(folder) / arch
                    lipo_tool = receipt["lipo"]
                    require(regular(Path(lipo_tool["path"]))[1] == lipo_tool["artifact"],
                            "universal CLI inspection tool differs from producer")
                    command([lipo_tool["path"], destination, "-thin", arch, "-output", artifact], repo)
                require(regular(artifact)[1]["sha256"] == row["artifact"]["sha256"], "installed CLI slice differs from producer")
                info = build_info(inputs["go"], artifact, repo)
                check_info(info, inputs, recorded, arch)
                require(info == row["build_info"], "installed CLI build metadata differs from producer")
                after, _ = diagnostic.capture(repo, arch, row["inputs"]["build_env"],
                                              inputs, "verify-after-metadata")
                require(after == inputs, "CLI inputs changed during verification")
        for arch, row in receipt["slices"].items():
            after, _ = diagnostic.capture(repo, arch, row["inputs"]["build_env"],
                                          row["inputs"], "verify-final")
            require(after == row["inputs"], "CLI inputs changed before verification completed")
        diagnostic.stage = "verify-evidence-stability"
        require(receipt["lipo"] is None or regular(Path(receipt["lipo"]["path"]))[1] == receipt["lipo"]["artifact"],
                "universal CLI inspection tool changed during verification")
        require(producer(repo) == before and regular(destination)[1] == receipt["binary"]
                and regular(receipt_path)[0] == receipt_bytes
                and regular(state / "last-installed-go-sha")[0] == marker,
                "CLI producer evidence changed during verification")
    print("cli: installed digest/build metadata match producer " + recorded["sha"])
    print("cli: compiler-selected Go/embed inputs are compatible with the requested source")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("install-native", "install-universal", "verify"))
    parser.add_argument("--repo", required=True, type=Path)
    parser.add_argument("--destination", required=True, type=Path)
    args = parser.parse_args()
    diagnostic = RefusalDiagnostics(args.action)
    try:
        repo = args.repo.resolve(strict=True)
        require(Path(git(repo, "rev-parse", "--show-toplevel")).resolve() == repo, "repo must be the worktree root")
        destination = args.destination.absolute()
        if args.action == "verify":
            verify(repo, destination, diagnostic)
        else:
            install(repo, destination, args.action.removeprefix("install-"), diagnostic)
    except (OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError) as error:
        print("verify-install: CLI producer verification refused: " + str(error), file=sys.stderr)
        try:
            path = diagnostic.persist(error)
            print("verify-install: refusal diagnostics: " + str(path), file=sys.stderr)
        except (OSError, ValueError, KeyError, TypeError) as persistence_error:
            print("verify-install: refusal diagnostics could not be persisted: "
                  + type(persistence_error).__name__, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
