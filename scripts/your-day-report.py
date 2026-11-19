#!/usr/bin/env python3
"""Report and verdict logic for scripts/your-day.sh (split out so it can be tested).

  your-day-report.py report PARTS REPORT BUILD SIGNED CONTROL TEST_STATUS RUNDIR
  your-day-report.py verdict REPORT CONTROL

Rule (added after a control wrongly counted as "did not fail"): a failed XCTest case that wrote
no failed flow record is itself a FAILED flow, "flow did not report". Without it an assertion
that aborts a flow before it records leaves no failure on file, and a control (or a normal
run) would silently not-fail. A compile or launch failure has no failed test case in the
log, so it is not turned into a failing flow: a control must be seen failing by a flow.
"""
import glob
import json
import os
import re
import sys


def failed_cases(log_path):
    try:
        text = open(log_path, errors="replace").read()
    except OSError:
        return []
    return re.findall(r"Test Case '([^']+)' failed", text)


def build_report(parts, report, build, signed, control, status, rundir):
    flows, meta = [], {}
    for path in sorted(glob.glob(os.path.join(parts, "*.json"))):
        data = json.load(open(path))
        if os.path.basename(path) == "_meta.json":
            meta = data
        else:
            flows.append(data)
    cases = failed_cases(os.path.join(rundir, "swift-test.log"))
    if cases and not any(not f["pass"] for f in flows):
        flows.append({"name": "flow did not report", "pass": False, "evidence": [],
                      "failure": "failed test case(s) wrote no failing flow record: " + ", ".join(cases)})
    doc = {"flows": flows, "build": build, "signed_identity": signed,
           "screen_recording": meta.get("screen_recording", "unknown"),
           "control": control or None, "swift_test_exit": int(status), "run_dir": rundir}
    json.dump(doc, open(report, "w"), indent=2, sort_keys=True)
    print("your-day: report", report)
    for f in flows:
        print("  %-28s %s%s" % (f["name"], "PASS" if f["pass"] else "FAIL",
                                ("  " + f["failure"][:160]) if f["failure"] else ""))
    if not flows:
        print("  no flows recorded (build or launch failed); see %s/swift-test.log" % rundir)


def verdict(report, control):
    doc = json.load(open(report))
    flows = doc["flows"]
    all_pass = bool(flows) and all(f["pass"] for f in flows)
    if control:
        # A red control must be SEEN failing: at least one flow recorded and failed.
        ok = bool(flows) and any(not f["pass"] for f in flows)
        print("your-day: control %s: %s" % (control, "SEEN FAILING (good)" if ok else "DID NOT FAIL (the flow cannot catch this)"))
        return 0 if ok else 1
    return 0 if all_pass and doc["swift_test_exit"] == 0 else 1


if __name__ == "__main__":
    if sys.argv[1] == "report":
        build_report(*sys.argv[2:8], sys.argv[8])
    else:
        sys.exit(verdict(sys.argv[2], sys.argv[3]))
