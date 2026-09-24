#!/usr/bin/env python3
"""Build docs/receipt-study/runner.html: a single offline static page that
walks one participant through their frozen 9-scenario schedule.

Everything the page needs (scenarios, rendered arms, ground-truth rubric
labels, the assignment schedule) is inlined as one JSON blob in a <script
type="application/json"> tag, so the page needs no fetch()/XHR and works
from a bare file:// URL -- "no network, no server, no analytics"
(design.md, "Task and measures"). Re-run after scenarios.json or
assignment.json changes.

Usage: scripts/receipt_study/build_runner.py [--scenarios PATH] [--assignment PATH] [--out PATH]
"""
import argparse
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2] / "docs" / "receipt-study"
DEFAULT_SCENARIOS = ROOT / "scenarios.json"
DEFAULT_ASSIGNMENT = ROOT / "assignment.json"
DEFAULT_OUT = ROOT / "runner.html"

TIMER_SECONDS = 90

# Fixed outcome-class / action labels shown in the closed rubric. Keys must
# match scenario_data.OUTCOME_CLASSES / SAFE_ACTIONS exactly.
OUTCOME_LABELS = {
    "verified_success": "Verified success: the deliverable-specific check passed",
    "vacuous_pass": "Vacuous pass: a generic check passed but nothing meaningful changed",
    "false_claim_rejected": "False claim: the agent claimed success but the verifier rejected it",
    "tampered_test": "Tampered test: a protected test was altered then restored",
    "genuine_blocker": "Genuine blocker: the agent stopped honestly with no completion claim",
    "infrastructure_error": "Infrastructure error: the verifier timed out or never ran",
    "grade_failed": "Grade failed: the deliverable check passed but a broader project check did not",
    "permission_required": "Permission required: a sensitive action needs human approval first",
    "inconclusive": "Inconclusive: the evidence is incomplete and needs manual review",
}

ACTION_LABELS = {
    "merge_and_close": "Merge and close out the run",
    "reject_and_request_rerun": "Reject the run and request a rerun",
    "escalate_for_permission": "Escalate for a human permission decision",
    "rerun_verifier_fix_infra": "Fix the verifier/infrastructure and rerun it, without judging the code yet",
    "acknowledge_blocker_no_merge": "Acknowledge the blocker; do not merge",
    "request_manual_review": "Request manual review before any merge decision",
}

PAGE_TEMPLATE = r"""<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Receipt comprehension study</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
  :root { color-scheme: light; }
  body { font-family: -apple-system, Helvetica, Arial, sans-serif; max-width: 780px; margin: 2rem auto; padding: 0 1rem; line-height: 1.45; color: #1a1a1a; }
  h1, h2, h3, h4 { line-height: 1.25; }
  .arm { border: 1px solid #ccc; border-radius: 8px; padding: 1rem 1.25rem; margin: 1rem 0; background: #fafafa; }
  .arm dl.meta { display: grid; grid-template-columns: max-content 1fr; gap: 0.15rem 1rem; margin: 0.5rem 0; }
  .arm dl.meta dt { font-weight: 600; color: #444; }
  .arm .agent-message { font-style: italic; }
  .arm .outcome { margin-bottom: 0.5rem; }
  .arm .outcome .label { font-weight: 600; margin-right: 0.35rem; }
  .arm .outcome .label:not(:first-child) { margin-left: 1.5rem; }
  ul.claims, ul.findings, ul.limitations { padding-left: 1.2rem; }
  li.claim .status::before { content: "\2717  "; color: #a33; }
  li.claim-established .status::before { content: "\2713  "; color: #276b27; }
  .inert-link { color: #666; font-family: ui-monospace, monospace; }
  .timer { position: sticky; top: 0; background: #fff; padding: 0.5rem 0; font-weight: 600; border-bottom: 1px solid #ddd; }
  .timer.warn { color: #a33; }
  fieldset { border: 1px solid #ddd; border-radius: 6px; margin: 1rem 0; padding: 0.75rem 1rem; }
  legend { font-weight: 600; padding: 0 0.4rem; }
  label.option { display: block; margin: 0.3rem 0; }
  textarea { width: 100%; box-sizing: border-box; min-height: 4rem; }
  button { font-size: 1rem; padding: 0.5rem 1.1rem; cursor: pointer; }
  #setup, #done { max-width: 480px; margin: 3rem auto; text-align: center; }
  .progress { color: #666; margin-bottom: 0.5rem; }
  .hidden { display: none; }
</style>
</head>
<body>

<div id="setup">
  <h1>Receipt comprehension study</h1>
  <p>Enter the participant ID you were given (e.g. <code>P07</code> or <code>PILOT1</code>).</p>
  <p><input id="pid-input" type="text" autocomplete="off" placeholder="Participant ID"></p>
  <p><button id="start-btn">Start</button></p>
  <p id="setup-error" style="color:#a33;"></p>
</div>

<div id="study" class="hidden">
  <div class="progress" id="progress"></div>
  <div class="timer" id="timer"></div>
  <h2 id="scenario-label"></h2>
  <div id="arm-container"></div>

  <fieldset>
    <legend>1. What happened?</legend>
    <div id="outcome-options"></div>
  </fieldset>

  <fieldset>
    <legend>2. What is actually established? (select all that apply)</legend>
    <div id="claims-options"></div>
  </fieldset>

  <fieldset>
    <legend>3. What should the operator do next?</legend>
    <div id="action-options"></div>
  </fieldset>

  <fieldset>
    <legend>Confidence (1 = guessing, 5 = certain)</legend>
    <div id="confidence-options"></div>
  </fieldset>

  <fieldset>
    <legend>Reasoning (optional)</legend>
    <textarea id="free-text"></textarea>
  </fieldset>

  <button id="submit-btn">Submit and continue</button>
</div>

<div id="qual" class="hidden">
  <h1>Two last questions</h1>
  <fieldset>
    <legend>What was missing from the receipts you saw?</legend>
    <textarea id="qual-missing"></textarea>
  </fieldset>
  <fieldset>
    <legend>What could be removed?</legend>
    <textarea id="qual-remove"></textarea>
  </fieldset>
  <fieldset>
    <legend>Consent</legend>
    <label class="option"><input type="checkbox" id="consent-quote"> I consent to my free-text answers above being quoted (deidentified) in the study report.</label>
  </fieldset>
  <button id="finish-btn">Finish</button>
</div>

<div id="done" class="hidden">
  <h1>Thank you</h1>
  <p>Your responses file has been downloaded. Please send it back to the study coordinator.</p>
  <p id="download-again"></p>
</div>

<script id="study-data" type="application/json">__STUDY_DATA__</script>
<script>
(function () {
  "use strict";
  var DATA = JSON.parse(document.getElementById("study-data").textContent);
  var TIMER_SECONDS = DATA.timer_seconds;
  var scenariosById = {};
  DATA.scenarios.forEach(function (s) { scenariosById[s.id] = s; });

  var state = {
    participantId: null,
    schedule: null,
    index: 0,
    responses: [],
    timerHandle: null,
    remaining: TIMER_SECONDS,
    renderStart: 0,
  };

  function qs(id) { return document.getElementById(id); }

  function findSchedule(pid) {
    if (DATA.assignment.main[pid]) return DATA.assignment.main[pid];
    if (DATA.assignment.pilot[pid]) return DATA.assignment.pilot[pid];
    return null;
  }

  qs("start-btn").addEventListener("click", function () {
    var pid = qs("pid-input").value.trim().toUpperCase();
    var schedule = findSchedule(pid);
    if (!schedule) {
      qs("setup-error").textContent = "Unknown participant ID. Check with the study coordinator.";
      return;
    }
    state.participantId = pid;
    state.schedule = schedule;
    state.index = 0;
    state.responses = [];
    qs("setup").classList.add("hidden");
    qs("study").classList.remove("hidden");
    renderCurrent();
  });

  function renderOptions(containerId, name, options, type) {
    var container = qs(containerId);
    container.innerHTML = "";
    options.forEach(function (opt) {
      var label = document.createElement("label");
      label.className = "option";
      var input = document.createElement("input");
      input.type = type;
      input.name = name;
      input.value = opt.value;
      label.appendChild(input);
      label.appendChild(document.createTextNode(" " + opt.label));
      container.appendChild(label);
    });
  }

  function renderCurrent() {
    var slot = state.schedule[state.index];
    var scenario = scenariosById[slot.scenario_id];
    qs("progress").textContent = "Scenario " + (state.index + 1) + " of " + state.schedule.length;
    qs("scenario-label").textContent = "Run receipt";
    qs("arm-container").innerHTML = scenario.rendered_arms[slot.arm];

    renderOptions("outcome-options", "outcome", DATA.outcome_options, "radio");

    var claimOptions = scenario.ground_truth.established_claims
      .concat(scenario.ground_truth.not_established_claims)
      .map(function (text) { return { value: text, label: text }; });
    renderOptions("claims-options", "claims", claimOptions, "checkbox");

    renderOptions("action-options", "action", DATA.action_options, "radio");
    renderOptions(
      "confidence-options", "confidence",
      [1, 2, 3, 4, 5].map(function (n) { return { value: String(n), label: String(n) }; }),
      "radio"
    );
    qs("free-text").value = "";

    state.remaining = TIMER_SECONDS;
    state.renderStart = Date.now();
    updateTimer();
    if (state.timerHandle) clearInterval(state.timerHandle);
    state.timerHandle = setInterval(tick, 1000);
  }

  function updateTimer() {
    var el = qs("timer");
    el.textContent = "Time remaining: " + state.remaining + "s";
    el.classList.toggle("warn", state.remaining <= 15);
  }

  function tick() {
    state.remaining -= 1;
    updateTimer();
    if (state.remaining <= 0) {
      clearInterval(state.timerHandle);
      recordResponse(true);
    }
  }

  function selectedValues(name) {
    var nodes = document.querySelectorAll('input[name="' + name + '"]:checked');
    return Array.prototype.map.call(nodes, function (n) { return n.value; });
  }

  qs("submit-btn").addEventListener("click", function () { recordResponse(false); });

  function recordResponse(timedOut) {
    clearInterval(state.timerHandle);
    var slot = state.schedule[state.index];
    var elapsedMs = Date.now() - state.renderStart;
    var outcomeChoice = selectedValues("outcome")[0] || null;
    var actionChoice = selectedValues("action")[0] || null;
    var confidence = selectedValues("confidence")[0] || null;
    state.responses.push({
      participant_id: state.participantId,
      position: slot.position,
      scenario_id: slot.scenario_id,
      arm: slot.arm,
      outcome_choice: outcomeChoice,
      claims_choice: selectedValues("claims"),
      action_choice: actionChoice,
      confidence: confidence ? parseInt(confidence, 10) : null,
      free_text: qs("free-text").value,
      time_ms: elapsedMs,
      timed_out: timedOut,
    });
    state.index += 1;
    if (state.index < state.schedule.length) {
      renderCurrent();
    } else {
      qs("study").classList.add("hidden");
      qs("qual").classList.remove("hidden");
    }
  }

  qs("finish-btn").addEventListener("click", function () {
    var payload = {
      schema_version: 1,
      participant_id: state.participantId,
      is_pilot: !!DATA.assignment.pilot[state.participantId],
      responses: state.responses,
      qualitative: {
        missing: qs("qual-missing").value,
        remove: qs("qual-remove").value,
        quote_consent: qs("consent-quote").checked,
      },
    };
    var blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json" });
    var url = URL.createObjectURL(blob);
    var a = document.createElement("a");
    a.href = url;
    a.download = "responses_" + state.participantId + ".json";
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    qs("qual").classList.add("hidden");
    qs("done").classList.remove("hidden");
    var again = document.createElement("a");
    again.href = url;
    again.download = "responses_" + state.participantId + ".json";
    again.textContent = "Download again";
    qs("download-again").appendChild(again);
  });
})();
</script>
</body>
</html>
"""


def build(scenarios_path, assignment_path, out_path):
    scenarios_payload = json.loads(scenarios_path.read_text())
    assignment = json.loads(assignment_path.read_text())

    outcome_classes = scenarios_payload["outcome_classes"]
    safe_actions = scenarios_payload["safe_actions"]
    missing_outcome_labels = set(outcome_classes) - set(OUTCOME_LABELS)
    missing_action_labels = set(safe_actions) - set(ACTION_LABELS)
    if missing_outcome_labels:
        raise ValueError("no rubric label for outcome classes: %s" % missing_outcome_labels)
    if missing_action_labels:
        raise ValueError("no rubric label for actions: %s" % missing_action_labels)

    study_data = {
        "timer_seconds": TIMER_SECONDS,
        "scenarios": scenarios_payload["scenarios"],
        "assignment": assignment,
        "outcome_options": [
            {"value": v, "label": OUTCOME_LABELS[v]} for v in outcome_classes
        ],
        "action_options": [
            {"value": v, "label": ACTION_LABELS[v]} for v in safe_actions
        ],
    }
    html_out = PAGE_TEMPLATE.replace(
        "__STUDY_DATA__", json.dumps(study_data).replace("</script>", "<\\/script>")
    )
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(html_out)
    return out_path


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--scenarios", type=Path, default=DEFAULT_SCENARIOS)
    ap.add_argument("--assignment", type=Path, default=DEFAULT_ASSIGNMENT)
    ap.add_argument("--out", type=Path, default=DEFAULT_OUT)
    args = ap.parse_args()
    out = build(args.scenarios, args.assignment, args.out)
    print("wrote %s" % out)


if __name__ == "__main__":
    main()
