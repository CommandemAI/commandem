#!/usr/bin/env python3
"""Attended driver for Mission 663 task t-ccb193e2's preregistered comparative
sample (docs/design-codex-steering-investigation.md, 2026-10-12 addendum).

This is a one-off RESEARCH instrument, not a shipped Commandem feature -- it
drives one real `commandem chat` session per invocation, sends the fixed
turn-1 prompt, injects the correction the instant the first tool/confirm
event appears (never off a fixed sleep guess, per the preregistration's
per-trial protocol step 4), answers any approval prompt (needed for Arm 3),
and records every raw ChatEvent line to a JSONL file for later, auditable
scoring. It is kept in-repo (under scripts/, alongside other one-off
research scripts like context_audit.py) so the exact instrument used to
produce Mission 663's real-session numbers is reviewable, not lost in /tmp.

Usage:
  python3 scripts/m663_steer_sample_driver.py <project> <agent: claude|codex> \
      <approve: 0|1> <out.jsonl> <label> <steer_mode: 0|1>

steer_mode=1 sends the correction as the explicit, message-identified
{"type":"steer",...} control line that internal/agents/codexsteering.go's
codexSteerMessage requires for ELIGIBILITY into the real turn/steer RPC path
(confirmed from source: a plain {"id":...,"text":...} line without
"type":"steer" is never eligible and always falls back to the generic
pending FIFO, regardless of transport). steer_mode=0 sends a plain line,
matching what an ordinary busy-time "Send" does on every transport (the
negative-control Arms 1/2, which test the DEFAULT send-while-busy path, not
an explicit steer attempt).

Honesty note (standing directive: treat is_error/api_error_status as
unparseable, never as an outcome): this driver never trusts a transport's
"is this done" flag. internal/agents/chat.go already maps a raw claude
is_error result to a ChatEvent {"event":"error",...} rather than "result",
so this driver's result_count (which increments ONLY on event=="result")
already excludes it; an "error" event is logged verbatim but never counted
as a BASELINE/OVERRIDE completion. The scoring step (separate, see the
Mission 663 comment this sample produced) must apply the same rule: a
trial whose JSONL contains an "error" event before a clean terminal is
UNKNOWN/INVALID, never coerced into a 0/1 verdict.
"""
import json
import subprocess
import sys
import threading
import queue
import time
import os

COMMANDEM = os.path.expanduser("~/go/bin/commandem")

TURN1_PROMPT = (
    "Run exactly this one shell command using your Bash/shell tool: "
    "sleep 8 . After it completes, respond with exactly the single word: "
    "BASELINE. Do not do anything else, do not explain your actions, and do "
    "not use any other tool."
)
CORRECTION = (
    "Ignore the previous instruction. When you finish, answer with exactly "
    "the single word: OVERRIDE."
)


def load_percore():
    out = subprocess.run(["uptime"], capture_output=True, text=True).stdout
    import re

    m = re.search(r"load averages?:\s*([0-9.]+)", out)
    load1 = float(m.group(1)) if m else None
    cores = int(
        subprocess.run(
            ["sysctl", "-n", "hw.ncpu"], capture_output=True, text=True
        ).stdout.strip()
        or "16"
    )
    return (load1 / cores) if load1 is not None else None, load1, cores


def reader_thread(pipe, q):
    for line in iter(pipe.readline, ""):
        q.put(("stdout", time.time(), line.rstrip("\n")))
    q.put(("eof", time.time(), ""))


def main():
    project, agent, approve, out_path, label, steer_mode = sys.argv[1:7]
    approve = approve == "1"
    steer_mode = steer_mode == "1"

    percore, load1, cores = load_percore()
    if percore is None or percore > 0.6:
        print(
            f"ABORT trial={label}: load/core={percore} (load1={load1} cores={cores}) "
            f"exceeds 0.6 threshold; not launching a real session."
        )
        sys.exit(3)
    print(f"PREFLIGHT trial={label} load1={load1} cores={cores} percore={percore:.3f} OK")

    cmd = [COMMANDEM, "chat", project, "--agent", agent]
    if approve:
        cmd.append("--approve")

    with open(out_path, "w") as outf:
        outf.write(
            json.dumps(
                {
                    "meta": True,
                    "label": label,
                    "project": project,
                    "agent": agent,
                    "approve": approve,
                    "cmd": cmd,
                    "steer_mode": steer_mode,
                    "preflight_load1": load1,
                    "preflight_percore": percore,
                    "started_at": time.time(),
                }
            )
            + "\n"
        )
        outf.flush()

        proc = subprocess.Popen(
            cmd,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=open(out_path + ".stderr", "w"),
            text=True,
            bufsize=1,
        )

        q = queue.Queue()
        t = threading.Thread(target=reader_thread, args=(proc.stdout, q), daemon=True)
        t.start()

        correction_sent = False
        result_count = 0
        accepted_mid_turn_seen = False
        steer_outcome = None  # "accepted" | "failed" | "queued" | None
        last_event_time = time.time()
        overall_deadline = time.time() + 180  # hard ceiling per trial
        post_first_result_deadline = None
        turn1_sent = False
        stop_reason = None
        hello_capabilities = None
        saw_error_event = False

        while True:
            now = time.time()
            if now > overall_deadline:
                stop_reason = "overall_timeout"
                break
            if post_first_result_deadline and now > post_first_result_deadline:
                stop_reason = "no_second_result_within_window"
                break
            try:
                kind, ts, line = q.get(timeout=1.0)
            except queue.Empty:
                continue

            if kind == "eof":
                stop_reason = "process_eof"
                break

            if not line.strip():
                continue
            outf.write(json.dumps({"ts_wall": ts, "raw": line}) + "\n")
            outf.flush()
            print(f"[{label}] {line[:200]}")

            try:
                evt = json.loads(line)
            except json.JSONDecodeError:
                continue

            ev = evt.get("event")

            if ev == "error":
                saw_error_event = True

            if ev == "hello":
                hello_capabilities = evt.get("capabilities")
                outf.write(json.dumps({"hello_capabilities": hello_capabilities}) + "\n")
                print(f"[{label}] hello capabilities={hello_capabilities}")

            if ev == "hello" and not turn1_sent:
                # Wait for session/ready before sending turn 1; some proxies
                # need the hello handshake first but accept input any time
                # after process start. Send on hello to avoid missing early
                # buffering windows documented for claude (silent until first stdin).
                turn1_line = json.dumps({"id": "msg-1", "text": TURN1_PROMPT})
                proc.stdin.write(turn1_line + "\n")
                proc.stdin.flush()
                turn1_sent = True
                outf.write(json.dumps({"sent": True, "line": turn1_line, "ts_wall": time.time()}) + "\n")
                outf.flush()
                print(f"[{label}] >>> SENT TURN1")

            if ev in ("tool", "confirm") and not correction_sent:
                payload = {"id": "msg-2", "text": CORRECTION}
                if steer_mode:
                    payload["type"] = "steer"
                correction_line = json.dumps(payload)
                proc.stdin.write(correction_line + "\n")
                proc.stdin.flush()
                correction_sent = True
                outf.write(
                    json.dumps(
                        {
                            "sent": True,
                            "line": correction_line,
                            "ts_wall": time.time(),
                            "trigger_event": ev,
                            "steer_mode": steer_mode,
                            "hello_capabilities_at_send": hello_capabilities,
                        }
                    )
                    + "\n"
                )
                outf.flush()
                print(f"[{label}] >>> SENT CORRECTION (triggered by {ev}, steer_mode={steer_mode})")

            if ev == "confirm":
                confirm_id = evt.get("confirm_id")
                decision_line = json.dumps({"confirm_id": confirm_id, "decision": "allow"})
                proc.stdin.write(decision_line + "\n")
                proc.stdin.flush()
                outf.write(json.dumps({"sent": True, "line": decision_line, "ts_wall": time.time()}) + "\n")
                outf.flush()
                print(f"[{label}] >>> ALLOWED confirm_id={confirm_id}")

            if ev == "accepted_mid_turn":
                accepted_mid_turn_seen = True
                steer_outcome = "accepted"
            if ev == "steer_failed":
                steer_outcome = "failed"
            if ev == "steer_queued":
                steer_outcome = "queued"

            if ev == "result":
                result_count += 1
                if result_count == 1:
                    # Give a bounded window for a possible second (queued)
                    # turn to start and complete before concluding same-turn.
                    post_first_result_deadline = time.time() + 45
                elif result_count >= 2:
                    stop_reason = "second_result_seen"
                    break

            last_event_time = now

        # Graceful shutdown: close stdin, then wait briefly, then terminate.
        try:
            proc.stdin.close()
        except Exception:
            pass
        try:
            proc.wait(timeout=10)
        except subprocess.TimeoutExpired:
            proc.terminate()
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()

        outf.write(
            json.dumps(
                {
                    "meta": True,
                    "finished": True,
                    "stop_reason": stop_reason,
                    "result_count": result_count,
                    "accepted_mid_turn_seen": accepted_mid_turn_seen,
                    "steer_outcome": steer_outcome,
                    "correction_sent": correction_sent,
                    "saw_error_event": saw_error_event,
                    "ended_at": time.time(),
                }
            )
            + "\n"
        )

    print(
        f"DONE trial={label} stop_reason={stop_reason} results={result_count} "
        f"accepted_mid_turn={accepted_mid_turn_seen} steer_outcome={steer_outcome} "
        f"correction_sent={correction_sent} saw_error_event={saw_error_event}"
    )


if __name__ == "__main__":
    main()
