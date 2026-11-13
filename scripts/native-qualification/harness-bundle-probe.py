#!/usr/bin/env python3
"""Run an already-built exact-source isolation probe; never build or launch UI.

The boxed opposite checks Bundle/resources and bundle nonmutation. The plain
opposite checks executable-name preference domains using independent defaults.
Only unique synthetic domains and a new private root are used.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import plistlib
import shutil
import subprocess
import tempfile
import uuid


def bundle_bytes(bundle):
    result = {}
    for path in sorted(bundle.rglob("*")):
        if path.is_symlink():
            result[str(path.relative_to(bundle))] = ["link", os.readlink(path)]
        elif path.is_file():
            result[str(path.relative_to(bundle))] = ["file", hashlib.sha256(path.read_bytes()).hexdigest()]
        else:
            result[str(path.relative_to(bundle))] = ["directory"]
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--probe-executable", required=True, type=Path)
    parser.add_argument("--root", required=True, type=Path)
    args = parser.parse_args()
    os.umask(0o077)
    executable = args.probe_executable.resolve(strict=True)
    if not executable.is_file() or not os.access(executable, os.X_OK):
        parser.error("already-built exact-source probe executable required")
    root = args.root
    if not root.is_absolute() or root.parent.resolve(strict=True) != root.parent or root.exists() or root.is_symlink():
        parser.error("new physical absolute probe root required")
    root.mkdir(mode=0o700)
    name = "HarnessStartupProbe-" + uuid.uuid4().hex[:12]
    identifier = "com.commandem.harness-startup-fixture." + uuid.uuid4().hex
    bundle = root / "Fixture.app"
    for relative in ["home", "tmp", "output", "Fixture.app", "Fixture.app/Contents",
                     "Fixture.app/Contents/MacOS", "Fixture.app/Contents/Resources"]:
        (root / relative).mkdir(mode=0o700)
    boxed = bundle / "Contents/MacOS" / name
    plain = root / name
    for target in [boxed, plain]:
        shutil.copyfile(executable, target); target.chmod(0o700)
    (bundle / "Contents/Info.plist").write_bytes(plistlib.dumps({
        "CFBundleExecutable": name, "CFBundleIdentifier": identifier, "CFBundlePackageType": "APPL"}))
    (bundle / "Contents/Resources/HarnessStartupSentinel.txt").write_text("fixture-resource\n")
    env = {"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "HOME": str(root / "home"),
           "CFFIXED_USER_HOME": str(root / "home"), "TMPDIR": str(root / "tmp"), "LANG": "en_US.UTF-8"}
    tokens = {}
    rows = {}
    bad_info = {}
    bad_domains = []
    errors = []

    def read_key(domain):
        result = subprocess.run(["/usr/bin/defaults", "read", domain, "harness.startup.sentinel"],
                                env=env, capture_output=True, text=True, timeout=5)
        return result.stdout.strip() if result.returncode == 0 else None

    def run(label, binary, harness):
        output = root / "output" / (label + ".json")
        tokens[label] = "synthetic-" + uuid.uuid4().hex
        child_env = dict(env, HARNESS_STARTUP_PROBE_OUTPUT=str(output), HARNESS_STARTUP_PROBE_TOKEN=tokens[label])
        if harness:
            child_env["COMMANDEM_SNAPSHOT"] = str(root / "output")
        result = subprocess.run([str(binary)], env=child_env, capture_output=True, text=True, timeout=15)
        (root / "output" / (label + ".log")).write_text(result.stdout + result.stderr)
        if result.returncode != 0 or not output.exists():
            raise RuntimeError(label + ": probe did not exit0 with observation")
        row = json.loads(output.read_text())
        rows[label] = row
        if row["isolated"] != harness:
            errors.append(label + ": unexpected isolation decision")
        if row.get("application_bundle_repeated_lookup_same") is not True:
            errors.append(label + ": repeated application bundle lookup did not retain its cached identity")
        if harness:
            alias = Path(row["argv0"])
            if row["process_name"] != name + "-harness":
                errors.append(label + ": executable-name semantics changed")
            if alias.is_relative_to(root) or alias.parent.exists():
                errors.append(label + ": alias was internal or normal-exit cleanup did not remove its directory")
        return row

    before_domain = read_key(name)
    before_identifier_domain = read_key(identifier)
    before_bundle = bundle_bytes(bundle)
    main_bundle_preserved = None
    suffix_domain_received = {}

    def verify_domains(label):
        received = read_key(name + "-harness") == tokens[label]
        suffix_domain_received[label] = received
        if not received:
            errors.append(label + ": independent suffix-domain read did not receive this invocation's sentinel")
        if read_key(name) != before_domain or read_key(identifier) != before_identifier_domain:
            errors.append(label + ": original executable-name or boxed identifier domain changed")

    def reject_bad_box(kind):
        bad_bundle = root / ("Bad-" + kind + ".app")
        macos = bad_bundle / "Contents/MacOS"
        macos.mkdir(parents=True, mode=0o700)
        binary = macos / name
        shutil.copyfile(executable, binary); binary.chmod(0o700)
        bad_identifier = "com.commandem.harness-startup-fixture." + uuid.uuid4().hex
        bad_domains.append(bad_identifier)
        info = {"CFBundleExecutable": name, "CFBundleIdentifier": bad_identifier, "CFBundlePackageType": "APPL"}
        if kind == "wrong-executable":
            other = macos / "ExistingOther"
            shutil.copyfile(executable, other); other.chmod(0o700)
            info["CFBundleExecutable"] = other.name
        if kind == "missing-identifier":
            del info["CFBundleIdentifier"]
        if kind != "missing-info":
            (bad_bundle / "Contents/Info.plist").write_bytes(plistlib.dumps(info))
        output = root / "output" / ("bad-" + kind + ".json")
        child_env = dict(env, COMMANDEM_SNAPSHOT=str(root / "output"),
                         HARNESS_STARTUP_PROBE_OUTPUT=str(output),
                         HARNESS_STARTUP_PROBE_TOKEN="synthetic-bad-" + uuid.uuid4().hex)
        log = root / "output" / ("bad-" + kind + ".log")
        try:
            child = subprocess.run([str(binary)], env=child_env, capture_output=True, text=True, timeout=15)
            log.write_text(child.stdout + child.stderr)
            reason = ("boxed harness application executable does not match the running executable"
                      if kind == "wrong-executable" else "boxed harness application metadata has no valid bundle identifier")
            reason_matched = reason in child.stderr
            observation = {"exit": child.returncode, "success_json": output.exists(), "log": str(log),
                           "expected_exit": 78, "expected_reason": reason, "reason_matched": reason_matched,
                           "scope": "actual boxed product probe; snapshot marker only; no seeded admission"}
            if output.exists():
                observation["raw_unexpected_success"] = json.loads(output.read_text())
            bad_info[kind] = observation
            if child.returncode != 78 or output.exists() or not reason_matched:
                errors.append("bad-" + kind + ": actual boxed invalid metadata must exit78 without success JSON")
        except (OSError, ValueError, subprocess.SubprocessError) as error:
            bad_info[kind] = {"exit": None, "instrument_error": str(error)}
            errors.append("bad-" + kind + ": invalid control delivery: " + str(error))

    def reject_missing_marker():
        kind = "missing-harness-marker"
        directory = None
        alias = None
        target = str(boxed.resolve(strict=True))
        try:
            previous = rows.get("boxed-harness", {})
            prior_alias = Path(previous.get("argv0", ""))
            parent = prior_alias.parent.parent
            if (previous.get("isolated") is not True or previous.get("process_name") != name + "-harness"
                    or not prior_alias.is_absolute() or prior_alias.name != name + "-harness"
                    or not prior_alias.parent.name.startswith("commandem-harness-")
                    or parent.resolve(strict=True) != parent or prior_alias.parent.exists()):
                raise ValueError("validated prior external alias path is required for marker-omission control")
            directory = Path(tempfile.mkdtemp(prefix="commandem-harness-", dir=parent))
            directory.chmod(0o700)
            alias = directory / (name + "-harness")
            alias.symlink_to(target)
            output = root / "output" / ("bad-" + kind + ".json")
            # Base environment has no harness/seed markers. Only the probe's
            # output/token inputs remain, so its own argument guard cannot
            # produce the expected reserved-name refusal accidentally.
            child_env = dict(env, HARNESS_STARTUP_PROBE_OUTPUT=str(output),
                             HARNESS_STARTUP_PROBE_TOKEN="synthetic-marker-omission-" + uuid.uuid4().hex)
            child = subprocess.run([str(alias)], env=child_env, capture_output=True, text=True, timeout=15)
            log = root / "output" / ("bad-" + kind + ".log")
            log.write_text(child.stdout + child.stderr)
            reason = "reserved harness executable requires an explicit harness request"
            observation = {"exit": child.returncode, "success_json": output.exists(), "log": str(log),
                           "expected_exit": 78, "expected_reason": reason,
                           "reason_observed": reason in child.stderr,
                           "scope": "actual owned external alias, no harness/seed marker"}
            if output.exists():
                observation["raw_unexpected_success"] = json.loads(output.read_text())
            bad_info[kind] = observation
            if child.returncode != 78 or output.exists() or reason not in child.stderr:
                errors.append("bad-" + kind + ": reserved alias must exit78 without success JSON and name its missing request")
        except (OSError, ValueError, subprocess.SubprocessError) as error:
            bad_info[kind] = {"exit": None, "instrument_error": str(error)}
            errors.append("bad-" + kind + ": invalid control delivery: " + str(error))
        finally:
            # subprocess.run has waited (including its timeout kill path).
            # Remove only the manually created link and empty owned directory.
            try:
                if alias is not None and alias.is_symlink() and os.readlink(alias) == target:
                    alias.unlink()
                if directory is not None:
                    directory.rmdir()
                bad_info.setdefault(kind, {})["manual_alias_cleanup"] = True
            except FileNotFoundError:
                bad_info.setdefault(kind, {})["manual_alias_cleanup"] = True
            except OSError as error:
                bad_info.setdefault(kind, {})["manual_alias_cleanup"] = False
                errors.append("bad-" + kind + ": owned manual alias cleanup unverified: " + str(error))

    try:
        normal = run("boxed-normal", boxed, False)
        isolated = run("boxed-harness", boxed, True)
        main_bundle_preserved = all(normal[key] == isolated[key] for key in ["bundle_path", "bundle_identifier", "resource"])
        verify_domains("boxed-harness")  # Before plain can overwrite the shared suffix domain.
        for key in ["application_bundle_path", "application_bundle_identifier", "application_resource"]:
            if normal[key] != isolated[key]:
                errors.append("boxed: explicit original application accessor lost " + key)
        if (normal["bundle_path"] != str(bundle) or normal["bundle_identifier"] != identifier
                or normal["resource"] != "fixture-resource\n"):
            errors.append("boxed normal opposite did not observe the actual fixture bundle/resource")
        run("plain-normal", plain, False)
        run("plain-harness", plain, True)
        verify_domains("plain-harness")
    except (OSError, RuntimeError, ValueError, subprocess.SubprocessError) as error:
        errors.append(str(error))
    for kind in ["wrong-executable", "missing-info", "missing-identifier"]:
        reject_bad_box(kind)
    reject_missing_marker()
    unchanged = before_bundle == bundle_bytes(bundle)
    if not unchanged:
        errors.append("boxed: fixture bundle changed")
    result = {"passed": not errors, "errors": errors, "bundle_unchanged": unchanged, "observations": rows,
              "rawMainBundlePreserved": main_bundle_preserved,
              "raw_main_bundle_contract": "preservation was refuted; raw observations remain; explicit application accessor must preserve original app identity/resources",
              "suffix_domain_received": suffix_domain_received,
              "bad_info_opposites": bad_info,
              "scope": "actual probe processes; normal exit only; real-app startup and SIGKILL selfcheck remain separate"}
    (root / "RESULT.json").write_text(json.dumps(result, indent=2) + "\n")
    # Remove only these unique synthetic preference domains. Keep fixture/logs
    # and any failed alias cleanup evidence for root review.
    for domain in [name, name + "-harness", identifier, *bad_domains]:
        subprocess.run(["/usr/bin/defaults", "delete", domain], env=env, capture_output=True, timeout=5)
    print(json.dumps(result), flush=True)
    return 0 if result["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
