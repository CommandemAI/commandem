# Bounded shape/internal-roll-up checker for caller-captured doctor stdout.
# No doctor/agent invocation or provenance verification. The POSIX reader
# refuses final-component symlinks and non-regular files; it is not ancestor
# containment or a snapshot against concurrent edits to a regular file.
import datetime, json, os, re, stat, sys

def reject(message):
    print("owners-eye report invalid: " + message)
    sys.exit(1)

def unique_object(pairs):
    out = {}
    for key, value in pairs:
        if key in out:
            raise ValueError("duplicate object key")
        out[key] = value
    return out

def need(ok, message):
    if not ok:
        reject(message)

def nonempty(v):
    return isinstance(v, str) and bool(v.strip())

def rolled(statuses):
    return "fail" if "fail" in statuses else "warn" if "warn" in statuses else "pass"

try:
    path = os.environ.get("COMMANDEM_GATE_FIXTURE", "owners-eye/doctor-report.json")
    # POSIX shell gates require these primitives; refuse rather than silently
    # following a link or blocking on a pipe when the platform lacks them.
    need(hasattr(os, "O_NOFOLLOW") and hasattr(os, "O_NONBLOCK"), "platform lacks bounded no-follow reader")
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK | getattr(os, "O_CLOEXEC", 0))
    try:
        info = os.fstat(fd)
        need(stat.S_ISREG(info.st_mode), "evidence must be a regular file")
        limit = 2 * 1024 * 1024
        need(info.st_size <= limit, "evidence exceeds 2 MiB")
        chunks, size = [], 0
        while size <= limit:
            chunk = os.read(fd, min(65536, limit + 1 - size))
            if not chunk:
                break
            chunks.append(chunk)
            size += len(chunk)
        need(size <= limit, "evidence grew beyond 2 MiB")
        text = b"".join(chunks).decode("utf-8")
    finally:
        os.close(fd)
    obj = json.loads(text, object_pairs_hook=unique_object,
                     parse_constant=lambda _: (_ for _ in ()).throw(ValueError("non-finite JSON")))
    need(isinstance(obj, dict), "top-level object required")
    need(set(obj) == {"schema", "command", "exit_code", "report", "limitations"}, "exact envelope fields required")
    need(obj["schema"] == "commandem.owners-eye.doctor-report.v1", "unknown report schema")
    need(obj["command"] == ["commandem", "doctor", "--owner-eye", "--json"], "unexpected command declaration")
    report = obj["report"]
    need(isinstance(report, dict), "report object required")
    need(set(report) == {"generated_at", "status", "checks"}, "current doctor report fields required")
    stamp = report["generated_at"]
    need(isinstance(stamp, str) and re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,9})?(?:Z|[+-][0-9]{2}:[0-9]{2})", stamp) is not None, "RFC3339 generation time required")
    parsed_stamp = datetime.datetime.fromisoformat(stamp.replace("Z", "+00:00"))
    need(parsed_stamp.year > 1, "zero generation time refused")
    checks = report["checks"]
    need(isinstance(checks, list) and len(checks) == 3, "exactly three checks required")
    statuses = {"pass", "warn", "fail"}
    seen = set()
    for check in checks:
        need(isinstance(check, dict), "check object required")
        need(set(check) == {"name", "status", "message", "findings"}, "complete check fields required")
        name = check["name"]
        need(name in {"notification_budget", "truthful_status", "render_sentinels"} and name not in seen, "missing, duplicate or unknown check")
        seen.add(name)
        need(check["status"] in statuses and nonempty(check["message"]), "check status/message required")
        findings = check["findings"]
        need(isinstance(findings, list), "findings must be a list")
        fs = []
        for finding in findings:
            need(isinstance(finding, dict), "finding object required")
            need({"name", "status", "message"} <= set(finding) <= {"name", "status", "message", "fix", "evidence"}, "current finding fields required")
            need(nonempty(finding["name"]) and nonempty(finding["message"]) and finding["status"] in statuses, "finding name/status/message required")
            if "fix" in finding: need(isinstance(finding["fix"], str), "fix must remain text")
            if "evidence" in finding: need(isinstance(finding["evidence"], dict), "evidence must remain an object")
            fs.append(finding["status"])
        need(check["status"] == rolled(fs), "check roll-up hides or invents a finding outcome")
    need(report["status"] == rolled([c["status"] for c in checks]), "report roll-up hides or invents a check outcome")
    need(type(obj["exit_code"]) is int and obj["exit_code"] == (1 if report["status"] == "fail" else 0), "exit/status mismatch")
    need(obj["limitations"] == ["No desktop capture or rendered UI verification.", "Report shape is checked; real input provenance is not independently verified by the artifact gate."], "explicit limits required")
except (OSError, ValueError, TypeError, KeyError) as error:
    reject(type(error).__name__)
print("owners-eye report shape and internal roll-up valid; provenance not independently verified")
