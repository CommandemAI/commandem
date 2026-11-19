#!/usr/bin/env bash
# Runner test for scripts/your-day-report.py: a flow that aborts before recording must make a
# control count as SEEN FAILING and a normal run count as FAILED; a build or launch failure
# (no failed test case) must NOT make a control look red. Also mutation-checks itself: with the
# rule removed, the aborted-flow case must fail, so the test can be seen red.
# Run: scripts/your-day-report-test.sh   (no app, no build; seconds)
set -u
here="$(cd "$(dirname "$0")" && pwd)"
py="${here}/your-day-report.py"
tmp="$(mktemp -d /tmp/yd-report-test.XXXXXX)"
trap 'rm -rf "${tmp}"' EXIT
fails=0

# run_case NAME PYTHON FLOW_PARTS(pass|fail|none) LOG(failed|passed|empty) CONTROL EXPECT_VERDICT_EXIT
run_case() {
  local name="$1" script="$2" parts="$3" logk="$4" control="$5" want="$6"
  local d="${tmp}/${name}"; mkdir -p "${d}/parts"
  case "${parts}" in
    pass) echo '{"name":"F","pass":true,"evidence":[],"failure":""}' > "${d}/parts/F.json" ;;
    fail) echo '{"name":"F","pass":false,"evidence":[],"failure":"x"}' > "${d}/parts/F.json" ;;
  esac
  case "${logk}" in
    failed) echo "Test Case '-[YourDayTests.F1MenusTests testX]' failed (5.0 seconds)." > "${d}/swift-test.log" ;;
    passed) echo "Test Case '-[YourDayTests.F1MenusTests testX]' passed (5.0 seconds)." > "${d}/swift-test.log" ;;
    empty) : > "${d}/swift-test.log" ;;
  esac
  python3 "${script}" report "${d}/parts" "${d}/report.json" abc adhoc "${control}" "$([ "${logk}" = passed ] && echo 0 || echo 1)" "${d}" >/dev/null
  python3 "${script}" verdict "${d}/report.json" "${control}" >/dev/null
  local got=$?
  if [ "${got}" = "${want}" ]; then echo "ok   ${name}"; else echo "FAIL ${name}: verdict exit ${got}, wanted ${want}"; fails=$((fails + 1)); fi
}

#        name                   script parts logk   control  want
run_case aborted-control        "$py" none failed ctl 0   # control SEEN failing
run_case aborted-normal         "$py" none failed ""  1   # normal run FAILS
run_case buildfail-control      "$py" none empty  ctl 1   # no failed test case: not a red
run_case buildfail-normal       "$py" none empty  ""  1
run_case recorded-fail-control  "$py" fail failed ctl 0
run_case recorded-pass-normal   "$py" pass passed ""  0
run_case recorded-pass-control  "$py" pass passed ctl 1   # a control that does not fail is reported

# Mutation: drop the rule; the aborted-flow control case must now be wrong (the test can fail).
sed 's/if cases and not any/if False and cases and not any/' "${py}" > "${tmp}/mutant.py"
d="${tmp}/mut"; mkdir -p "${d}/parts"
echo "Test Case '-[T t]' failed (1.0 seconds)." > "${d}/swift-test.log"
python3 "${tmp}/mutant.py" report "${d}/parts" "${d}/report.json" abc adhoc ctl 1 "${d}" >/dev/null
python3 "${tmp}/mutant.py" verdict "${d}/report.json" ctl >/dev/null
if [ $? = 1 ]; then echo "ok   mutant (rule removed) is caught: aborted flow reads as not failing"
else echo "FAIL mutant not caught: the test cannot go red"; fails=$((fails + 1)); fi

[ "${fails}" = 0 ] && echo "your-day-report-test: PASS" || { echo "your-day-report-test: ${fails} FAILED"; exit 1; }
