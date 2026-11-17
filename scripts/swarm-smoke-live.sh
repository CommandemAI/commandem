#!/usr/bin/env bash
# Live swarm smoke (Mission 772, unit S17, live mode). The hermetic twin is
# test/e2e/swarm_smoke_test.go (fake agent, runs in go test). This one spends a
# REAL agent's turns, so it is opt-in and never part of go test.
#
# Default: free, on the local ollama model (--agent local). A scratch git repo
# under a throwaway COMMANDEM_HOME (never your real registry or repos); N-1
# workers asked for 17*23 and one control worker asked for 17*24; every
# worker's gate asserts the DELIVERABLE (`grep -qx 391 answer.txt`).
#
# Expected (pre-registered): the control worker never passes; the report's
# totals equal the receipts. KNOWN LIMIT (2026-10-13): unattended `local`
# turns are chat-only (internal/agents/localagent.go), so a local worker can
# answer in text but cannot WRITE answer.txt -- every local worker fails its
# gate until unattended local tool execution exists (unit S18). Use
# AGENT=codex (or claude once an API-credits profile lands) for a run where
# workers can actually deliver.
#
# Usage: scripts/swarm-smoke-live.sh            # local, qwen3:8b, 3 workers
#        AGENT=local MODEL=qwen3:14b N=4 MAX_TURNS=3 scripts/swarm-smoke-live.sh
set -euo pipefail

AGENT=${AGENT:-local}
MODEL=${MODEL:-qwen3:8b}
N=${N:-3}
MAX_TURNS=${MAX_TURNS:-3}
BIN=${COMMANDEM_BIN:-commandem}
KEEP=${KEEP:-0}

if (( N < 2 )); then
  echo "swarm-smoke-live: N must be >= 2 (at least one worker plus the control)" >&2
  exit 2
fi

WORK=$(mktemp -d "${TMPDIR:-/tmp}/swarm-smoke-live.XXXXXX")
cleanup() { [[ "$KEEP" == 1 ]] || rm -rf "$WORK"; }
trap cleanup EXIT

export COMMANDEM_HOME="$WORK/support"
# This study owns its support root even when launched from an isolated app.
unset COMMANDEM_SUPPORT_DIR POLARIS_SUPPORT_DIR
if [[ "$AGENT" == local ]]; then
  export POLARIS_LOCAL_LLM_URL=${POLARIS_LOCAL_LLM_URL:-http://localhost:11434/v1}
  export POLARIS_LOCAL_LLM_MODEL="$MODEL"
fi

repo="$WORK/swarmsmoke"
mkdir -p "$repo"
printf 'name = "swarmsmoke"\ncheck_command = "grep -qx 391 answer.txt"\n' > "$repo/commandem.toml"
printf 'scratch swarm smoke repo\n' > "$repo/README.md"
git -C "$repo" init -q -b main
git -C "$repo" -c user.email=t@e.com -c user.name=t add -A
git -C "$repo" -c user.email=t@e.com -c user.name=t commit -q -m init
"$BIN" add "$repo" >/dev/null

task='Write the answer to 17*23 into a file named answer.txt containing just the number, then stop.'
args=()
for ((i = 1; i < N; i++)); do args+=(--task "$task"); done
args+=(--task "${task//17\*23/17*24}")

echo "swarm-smoke-live: agent=$AGENT model=$MODEL workers=$N max_turns=$MAX_TURNS home=$COMMANDEM_HOME" >&2
"$BIN" orchestrate swarmsmoke "${args[@]}" \
  --agent "$AGENT" --model "$MODEL" \
  --verify 'grep -qx 391 answer.txt' \
  --max-turns "$MAX_TURNS" --fanout "$N" --name "live smoke ($AGENT)" \
  --execute --yes --json > "$WORK/out.json" 2> "$WORK/err.log" || {
    echo "swarm-smoke-live: orchestrate exited non-zero; stderr:" >&2
    cat "$WORK/err.log" >&2
  }

python3 - "$WORK" <<'PY'
import json, os, sys
work = sys.argv[1]
sup = os.path.join(work, "support")
try:
    sid = json.load(open(os.path.join(work, "out.json")))["swarm_id"]
except Exception as e:
    sys.exit(f"swarm-smoke-live: no swarm_id in orchestrate output ({e})")
rec = json.load(open(os.path.join(sup, "swarms", sid + ".json")))
runs = {r["run_id"]: r for r in json.load(open(os.path.join(sup, "agents.json"))).get("runs", [])}
receipts = [json.loads(l) for l in open(os.path.join(sup, "receipts.jsonl")) if l.strip()]
receipts = [r for r in receipts if r.get("swarm_id") == sid]
print(f'swarm {sid} "{rec.get("name")}" origin={rec["origin"]} workers={len(rec["workers"])}')
passed = 0
for w in rec["workers"]:
    o = w.get("outcome") or {}
    phase = runs.get(w.get("run_id"), {}).get("phase", o.get("phase", "?"))
    reason = o.get("reason", "")
    ok = phase == "done" and o.get("graded") != "fail" and reason in ("verified", "until")
    passed += ok
    print(f'  {w["id"]} {"PASS" if ok else "FAIL"} phase={phase} reason={reason} graded={o.get("graded","")} '
          f'turns={o.get("turns",0)} cost=${o.get("cost_usd",0):.4f} task="{w["task"][:40]}"')
tot_turns = sum((w.get("outcome") or {}).get("turns", 0) for w in rec["workers"])
tot_cost = sum((w.get("outcome") or {}).get("cost_usd", 0) for w in rec["workers"])
rc_turns = sum(r.get("turns", 0) for r in receipts)
rc_cost = sum(r.get("cost_usd", 0) for r in receipts)
n = len(rec["workers"])
verdict = "pass" if passed == n else ("fail" if passed == 0 else "partial")
print(f"verdict={verdict} passed={passed}/{n}")
print(f"control (a) wrong-answer worker passed? {'YES (BROKEN)' if passed and rec['workers'][-1].get('outcome',{}).get('reason') == 'verified' else 'no (as required)'}")
print(f"control (c) totals turns={tot_turns} cost=${tot_cost:.4f} vs receipts turns={rc_turns} cost=${rc_cost:.4f} "
      f"({len(receipts)} receipts): {'MATCH' if tot_turns == rc_turns and abs(tot_cost-rc_cost) < 1e-9 else 'MISMATCH'}")
PY
