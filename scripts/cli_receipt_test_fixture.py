"""Owned fake Go/lipo pipeline for receipt tests; never invokes a compiler."""
import json
import os
import hashlib
from pathlib import Path
import shlex
import shutil
import subprocess

ROOT = Path(__file__).resolve().parents[1]


def prepare(case, install=True):
    repo, folder, env = case.repo, case.folder, case.env
    toolchain = folder / "toolchain"
    for name in ("bin", "pkg/tool/darwin_arm64", "pkg/include", "src/synthetic"):
        (toolchain / name).mkdir(parents=True, exist_ok=True)
    for name in ("compile", "asm", "link", "pack", "preprofile", "buildid"):
        (toolchain / "pkg/tool/darwin_arm64" / name).write_text("synthetic compiler fingerprint\n")
    (toolchain / "pkg/include/textflag.h").write_text("synthetic assembly include\n")
    (toolchain / "src/synthetic/builtin.go").write_text("package synthetic\n")
    modules = folder / "modules/dependency@v1.0.0"
    modules.mkdir(parents=True)
    (modules / "go.mod").write_text("module example.test/dependency\n")
    (modules / "dependency.go").write_text("package dependency\n")
    for relative, value in (("go.mod", "module example.test/fixture\ngo 1.27\n"),
                            ("go.sum", "synthetic dependency checksum\n"),
                            ("cmd/commandem/main.go", "package main\n//go:embed assets/*\n"),
                            ("cmd/commandem/assets/data.txt", "synthetic embed\n"),
                            (".gitignore", "menubar/.build/\n")):
        path = repo / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(value)
    for name in ("cli-install-receipt.py", "go_package_jobs.py"):
        shutil.copyfile(ROOT / "scripts" / name, repo / "scripts" / name)
    configuration = folder / "fake-go.json"
    configuration.write_text(json.dumps({"repo": str(repo), "toolchain": str(toolchain),
                                         "modules": str(modules), "calls": str(folder / "fake-calls.jsonl")}))
    env["CLI_RECEIPT_FAKE_CONFIG"] = str(configuration)
    go = toolchain / "bin/go"
    go.write_text(FAKE_GO)
    go.chmod(0o700)
    (case.bin / "go").symlink_to(go)
    # Make invokes this selector before the receipt helper. Keep selection on
    # the fixture launcher (including toolchain-selection tests); the real
    # selector can bypass fake PATH and choose the host's Homebrew Go.
    selector = repo / "scripts/go-toolchain.sh"
    selector.write_text('#!/bin/sh\nexec ' + shlex.quote(str(case.bin / "go")) + ' "$@"\n')
    selector.chmod(0o700)
    lipo = case.bin / "lipo"
    lipo.write_text(FAKE_LIPO)
    lipo.chmod(0o700)
    case.git("add", "go.mod", "go.sum", "cmd", ".gitignore", "Makefile", "scripts")
    case.git("commit", "-qm", "synthetic selected inputs and recipe")
    case.fixture_config = configuration
    if install:
        result = invoke(case, "install-native")
        case.assertEqual(result.returncode, 0, result.stdout + result.stderr)


def invoke(case, target):
    result = subprocess.run(["/usr/bin/make", target, "GOBINDIR=" + str(case.bin)],
                          cwd=case.repo, env=case.env, capture_output=True, text=True, timeout=60)
    evidence = os.environ.get("COMMANDEM_VERIFY_TEST_EVIDENCE_DIR")
    if evidence:
        directory = Path(evidence) / ("install-" + case._testMethodName)
        directory.mkdir(mode=0o700, exist_ok=True)
        ordinal = len(list(directory.glob("*.json"))) + 1
        stem = directory / str(ordinal)
        stem.with_suffix(".stdout.log").write_text(result.stdout)
        stem.with_suffix(".stderr.log").write_text(result.stderr)
        calls = case.folder / "fake-calls.jsonl"
        call_bytes = calls.read_bytes() if calls.exists() else b""
        stem.with_suffix(".calls.jsonl").write_bytes(call_bytes)
        stem.with_suffix(".json").write_text(json.dumps({"argv": result.args, "exit": result.returncode,
            "fixture_only": True, "real_build_install_or_provider": False,
            "fake_calls_sha256": hashlib.sha256(call_bytes).hexdigest()}, sort_keys=True) + "\n")
    return result


def prepare_toolchain_selection(case):
    """Distinct launcher/selected roots expose auto versus local resolution."""
    selected = case.folder / "toolchain"
    launcher = case.folder / "launcher-go1.27.1"
    shutil.copytree(selected, launcher)
    (case.bin / "go").unlink()
    (case.bin / "go").symlink_to(launcher / "bin/go")
    config = json.loads(case.fixture_config.read_text())
    config["launcher_root"] = str(launcher)
    case.fixture_config.write_text(json.dumps(config))
    (case.repo / "go.mod").write_text("module example.test/fixture\ngo 1.26.0\ntoolchain go1.27.2\n")
    case.git("add", "go.mod")
    case.git("commit", "-qm", "synthetic preferred compiler selection")
    for name in ("GOTOOLCHAIN", "GOROOT"):
        case.env.pop(name, None)
    case.env.update(GOPROXY="off", GOSUMDB="off", GOENV="off", GOWORK="off")

    def record():
        evidence = os.environ.get("COMMANDEM_VERIFY_TEST_EVIDENCE_DIR")
        if evidence:
            directory = Path(evidence) / ("toolchain-" + case._testMethodName)
            directory.mkdir(mode=0o700)
            for name in ("fake-go.json", "fake-calls.jsonl"):
                shutil.copyfile(case.folder / name, directory / name)
    case.addCleanup(record)
    return selected, launcher


def selection_calls(case):
    return [row for row in (json.loads(line) for line in
            (case.folder / "fake-calls.jsonl").read_text().splitlines()) if "role" in row]


FAKE_GO = r'''#!/usr/bin/env python3
import hashlib,json,os,pathlib,subprocess,sys
c=json.loads(pathlib.Path(os.environ['CLI_RECEIPT_FAKE_CONFIG']).read_text())
a=sys.argv[1:]; r=pathlib.Path(c['repo']); tc=pathlib.Path(c['toolchain']); dep=pathlib.Path(c['modules'])
effective_goenv=os.environ.get('GOENV')
reported_goenv='' if effective_goenv=='off' else (effective_goenv or str(pathlib.Path(os.environ['HOME'])/'Library/Application Support/go/env'))
version=c.get('toolchain_version','go1.27.2'); call={'tool':'fake-go','argv':a,'GOARCH':os.environ.get('GOARCH') or 'arm64','effective_GOENV':effective_goenv,'reported_GOENV':reported_goenv}
if 'launcher_root' in c:
 role='selected' if pathlib.Path(__file__).resolve()==pathlib.Path(c['toolchain'])/'bin/go' else 'launcher'
 mode=os.environ.get('GOTOOLCHAIN') or 'auto'; pinned=os.environ.get('GOROOT')
 preferred='toolchain go1.27.2' in (r/'go.mod').read_text()
 selected=role=='selected' or bool(pinned and pathlib.Path(pinned)==pathlib.Path(c['toolchain'])) or (mode!='local' and preferred)
 unavailable=role=='launcher' and mode!='local' and not pinned and preferred and c.get('preferred_unavailable',False)
 tc=pathlib.Path(pinned) if pinned else pathlib.Path(c['toolchain'] if selected else c['launcher_root'])
 version='go1.27.2' if role=='selected' or (mode!='local' and preferred) else 'go1.27.1'
 call.update(role=role,executable=str(pathlib.Path(__file__).resolve()),GOTOOLCHAIN=os.environ.get('GOTOOLCHAIN'),GOROOT=pinned,GOPROXY=os.environ.get('GOPROXY'),GOSUMDB=os.environ.get('GOSUMDB'),reported_root=str(tc),reported_version=version,preferred_delivered=preferred,preferred_unavailable=bool(unavailable))
 with open(c['calls'],'a') as f: f.write(json.dumps(call)+'\n')
 if unavailable:
  print('synthetic preferred toolchain unavailable; no download permitted',file=sys.stderr);sys.exit(43)
else:
 with open(c['calls'],'a') as f: f.write(json.dumps(call)+'\n')
def git(*v): return subprocess.check_output(['git','--no-optional-locks',*v],cwd=r).decode().strip()
e={k:os.environ.get(k,'') for k in ('GOAMD64','GOARM64','GOARM','GO386','GOMIPS','GOMIPS64','GOPPC64','GORISCV64','GOWASM','GOEXPERIMENT','GOFLAGS','GOCACHEPROG','GODEBUG','GO111MODULE','GOFIPS140')}
e.update(GOOS='darwin',GOARCH=os.environ.get('GOARCH') or 'arm64',GOENV=reported_goenv,GOWORK='off',GOTOOLCHAIN=os.environ.get('GOTOOLCHAIN') or 'auto' if 'launcher_root' in c else 'local',GOVERSION=version,GOROOT=str(tc),GOTOOLDIR=str(tc/'pkg/tool/darwin_arm64'),GOPATH=str(r.parent/'gopath'),GOMODCACHE=str(dep.parent),GOMOD=str(r/'go.mod'),GOBIN='')
if a==['env','GOROOT'] and c.get('selection_root_override') is not None: e['GOROOT']=c['selection_root_override']
if a[0]=='env':
 if '-json' in a: print(json.dumps(e))
 else: print(e.get(a[1],''))
elif a[0]=='list':
 if c.get('list_failure'): sys.exit(4)
 module={'Path':'example.test/dependency','Version':'v1.0.0','Sum':'h1:synthetic','GoMod':str(dep/'go.mod')}
 rows=[{'ImportPath':'synthetic','Name':'synthetic','Dir':str(tc/'src/synthetic'),'GoFiles':['builtin.go'],'Standard':True},
       {'ImportPath':'example.test/dependency','Name':'dependency','Dir':str(dep),'GoFiles':['dependency.go'],'Module':module},
       {'ImportPath':'example.test/fixture/cmd/commandem','Name':'main','Dir':str(r/'cmd/commandem'),'GoFiles':sorted(p.name for p in (r/'cmd/commandem').glob('*.go')),'SFiles':sorted(p.name for p in (r/'cmd/commandem').glob('*.s')),'HFiles':sorted(p.name for p in (r/'cmd/commandem').glob('*.h')),'EmbedFiles':sorted(str(p.relative_to(r/'cmd/commandem')) for p in (r/'cmd/commandem/assets').glob('*') if p.is_file()),'Imports':['example.test/dependency','synthetic'],'Module':{'Path':'example.test/fixture','Main':True,'GoMod':str(r/'go.mod')}}]
 for row in rows: print(json.dumps(row))
elif a[0]=='build':
 if c.get('build_failure'): sys.exit(5)
 path=pathlib.Path(a[a.index('-o')+1]); sha=git('rev-parse','HEAD')
 status=subprocess.check_output(['git','--no-optional-locks','status','--porcelain=v1','-z','--untracked-files=normal'],cwd=r)
 values={'GOARCH':e['GOARCH'],'GOOS':e['GOOS'],'CGO_ENABLED':'0','vcs':'git','vcs.revision':sha,'vcs.modified':'true' if status else 'false','-buildmode':'exe','-compiler':'gc','-ldflags':a[a.index('-ldflags')+1]}
 if (r/'cmd/commandem/default.pgo').exists(): values['-pgo']='default.pgo'
 values.update(c.get('metadata_settings',{}))
 info={'GoVersion':e['GOVERSION'],'Path':'example.test/fixture/cmd/commandem','Main':{'Path':'example.test/fixture','Version':'(devel)'},'Deps':[{'Path':'example.test/dependency','Version':'v1.0.0','Sum':'h1:synthetic'}],'Settings':[{'Key':k,'Value':v} for k,v in values.items()]}
 info.update(c.get('metadata',{}))
 path.write_bytes(b'#!/bin/sh\nexit 91\n#FAKE-BUILD-INFO\n'+json.dumps(info,sort_keys=True).encode());path.chmod(0o700)
 if c.get('drift_selected'): (r/'cmd/commandem/main.go').write_text('package main\n// changed during fake build\n')
 if c.get('drift_external_selected'): (dep/'dependency.go').write_text('package dependency\n// synthetic external selected input changed during fake build\n')
 if c.get('drift_head'):
  (r/'fake-doc.md').write_text('changed head during fake build\n');git('add','fake-doc.md');git('commit','-qm','drift')
elif a[:3]==['version','-m','-json']:
 data=pathlib.Path(a[3]).read_bytes(); print(data.split(b'#FAKE-BUILD-INFO\n',1)[1].decode())
else: sys.exit(3)
'''

FAKE_LIPO = r'''#!/usr/bin/env python3
import base64,json,os,pathlib,sys
a=sys.argv[1:]
if os.environ.get('CLI_RECEIPT_FAKE_CONFIG'):
 c=json.loads(pathlib.Path(os.environ['CLI_RECEIPT_FAKE_CONFIG']).read_text())
 with open(c['calls'],'a') as f: f.write(json.dumps({'tool':'fake-lipo','argv':a})+'\n')
if '-create' in a:
 if os.environ.get('CLI_RECEIPT_FAKE_LIPO_FAIL'): sys.exit(6)
 out=pathlib.Path(a[a.index('-output')+1]);files=a[a.index('-output')+2:]
 out.write_bytes(b'FAKE-FAT\n'+json.dumps({p:base64.b64encode(pathlib.Path(f).read_bytes()).decode() for p,f in zip(('arm64','amd64'),files)},sort_keys=True).encode());out.chmod(0o700)
elif '-thin' in a:
 out=pathlib.Path(a[a.index('-output')+1]);data=pathlib.Path(a[0]).read_bytes()
 out.write_bytes(base64.b64decode(json.loads(data.split(b'\n',1)[1])[a[a.index('-thin')+1]]));out.chmod(0o700)
else: os.execv('/usr/bin/lipo',['/usr/bin/lipo',*a])
'''


def prepare_go_make_harness(folder):
    """Prepare only: real Git is confined to a fresh owned scratch repository.

    Go's buildhooks tests share these fake compiler/metadata/lipo implementations;
    preparation must not install first or their exact build counts become false.
    """
    from types import SimpleNamespace
    folder = Path(folder).resolve(strict=True)
    assert folder.is_dir() and not any(folder.iterdir()), "scratch directory must be empty"
    real_git = shutil.which("git")
    assert real_git, "Git is required for the scratch producer repository"
    case = SimpleNamespace(folder=folder, repo=folder / "repo", bin=folder / "bin")
    for path in (case.repo, case.bin, folder / "home", folder / "tmp", folder / "empty-hooks"):
        path.mkdir(mode=0o700)
    case.env = {"PATH": os.environ["PATH"], "HOME": str(folder / "home"),
                "TMPDIR": str(folder / "tmp"), "GIT_CONFIG_GLOBAL": os.devnull,
                "GIT_CONFIG_NOSYSTEM": "1", "GIT_OPTIONAL_LOCKS": "0",
                "GOPROXY": "off", "GOSUMDB": "off", "GOENV": "off",
                "GOWORK": "off", "GOTOOLCHAIN": "local", "GOTELEMETRY": "off"}

    def git(*args):
        return subprocess.run([real_git, "-C", str(case.repo), *args], env=case.env,
                              check=True, capture_output=True, text=True, timeout=15).stdout

    def equal(actual, expected, message=""):
        assert actual == expected, message

    case.git, case.assertEqual = git, equal
    git("init", "-q", "--template=" + str(folder / "empty-hooks"))
    git("config", "core.hooksPath", str(folder / "empty-hooks"))
    git("config", "user.name", "Fixture")
    git("config", "user.email", "fixture@users.noreply.github.com")
    (case.repo / "scripts").mkdir()
    shutil.copyfile(ROOT / "Makefile", case.repo / "Makefile")
    prepare(case, install=False)
    # Only directory identity is simulated, as in the old Make harness. All
    # source/status/tree/history commands delegate to actual scratch Git.
    shim = case.bin / "git"
    shim.write_text('''#!/bin/sh
printf 'git %s\\n' "$*" >> "$FAKE_GIT_LOG"
case "$*" in
  *--git-common-dir*) printf '%s\\n' "$FAKE_GIT_COMMON_DIR"; exit 0 ;;
  *--git-dir*) printf '%s\\n' "$FAKE_GIT_DIR"; exit 0 ;;
esac
exec "$REAL_GIT" "$@"
''')
    shim.chmod(0o700)
    case.env.update(PATH=str(case.bin) + ":" + case.env["PATH"], REAL_GIT=real_git,
                    FAKE_GIT_LOG=str(folder / "git-calls.log"),
                    FAKE_GIT_DIR=str(case.repo / ".git"), FAKE_GIT_COMMON_DIR=str(case.repo / ".git"))
    return {"root": str(case.repo), "fake_bin": str(case.bin),
            "log": str(folder / "fake-calls.jsonl"), "git_dir": str(case.repo / ".git"),
            "env": case.env, "preparation_builds": 0, "scratch_git_only": True}


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser(description="Prepare shared fake tools for Go Make recipe tests; never install")
    parser.add_argument("--prepare-go-make-harness", type=Path)
    args = parser.parse_args()
    if args.prepare_go_make_harness is not None:
        print(json.dumps(prepare_go_make_harness(args.prepare_go_make_harness)))
