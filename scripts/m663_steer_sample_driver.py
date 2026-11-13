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
    cores = 16
    for sysctl_bin in ("/usr/sbin/sysctl", "sysctl"):
        try:
            out2 = subprocess.run(
                [sysctl_bin, "-n", "hw.ncpu"], capture_output=True, text=True
            ).stdout.strip()
            if out2:
                cores = int(out2)
            break
        except FileNotFoundError:
            continue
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
    allow_load = os.environ.get("M663_ALLOW_LOAD") == "1"
    if percore is None or percore > 0.6:
        if not allow_load:
            print(
                f"ABORT trial={label}: load/core={percore} (load1={load1} cores={cores}) "
                f"exceeds 0.6 threshold; not launching a real session. "
                f"Set M663_ALLOW_LOAD=1 to run anyway (owner-waived gate only)."
            )
            sys.exit(3)
        print(
            f"PREFLIGHT trial={label} load1={load1} cores={cores} percore={percore:.3f} "
            f"OVER THRESHOLD -- proceeding anyway: M663_ALLOW_LOAD=1 (owner waived the "
            f"quiet-machine gate 2026-10-12; timing from this trial is NOT valid for C6)."
        )
    else:
        print(f"PREFLIGHT trial={label} load1={load1} cores={cores} percore={percore:.3f} OK")

    # Explicit --mode default is REQUIRED, not cosmetic: this machine's global
    # settings.toml carries default_mode = "plan" (an owner standing pref,
    # confirmed via `commandem prefs --json`), and resolveModeCobra's
    # precedence is explicit-flag > global-pref > hardcoded-default. Without
    # an explicit flag every trial silently resolves to Mode="plan", and
    # CodexApprovalEnabled() refuses whenever Mode=="plan" REGARDLESS of
    # --approve/InteractiveApproval (internal/agents/codexapproval.go) -- so
    # an unflagged Arm 3 invocation silently degrades to the Arm 1 unwatched
    # path with no error, discoverable only by checking hello.capabilities
    # for "steer" (absent) and the absence of any "confirm" event. The
    # preregistration's arms are literally "Claude default proxy" / "Codex
    # watched (--approve)" -- i.e. the DOCUMENTED default ("interactive chat
    # defaults --mode default", docs/dev-workflow.md CLI conventions), not whatever a
    # personal global pref happens to be. Pin it explicitly so the sample
    # matches the design's stated configuration regardless of local prefs.
    cmd = [COMMANDEM, "chat", project, "--agent", agent, "--mode", "default"]
    if approve:
        cmd.append("--approve")

    # CRITICAL isolation, discovered mid-sample (2026-10-12 23:4x): this
    # driver itself runs inside an attended `commandem chat` session (its
    # own process environment carries COMMANDEM_CHAT_APPROVE=1,
    # COMMANDEM_CHAT_AUTONOMY=full, COMMANDEM_CHAT_ALLOW_OVERRIDE=1,
    # COMMANDEM_CHAT_ADDRESS=..., COMMANDEM_APPROVAL_CONVERSATION=..., etc --
    # the desktop/CLI's own env-based skew-safe dual-source pattern,
    # documented in chat.go: `approve || os.Getenv("COMMANDEM_CHAT_APPROVE")
    # == "1"`, same OR pattern for autonomy/allow-elevated/allow-override).
    # subprocess.Popen inherits the FULL parent environment by default, so
    # every trial launched without this isolation silently ran under THIS
    # session's ambient approve=true/autonomy=full regardless of whether
    # --approve was passed on the argv -- invalidating Arm 1/2 (meant to be
    # UNwatched/no-elevated-approval) as well as any Arm 3 reading, since
    # none of them reflect the arm's INTENDED configuration. Strip every
    # COMMANDEM_*/POLARIS_* var and rely solely on the explicit argv flags
    # above, which is what the preregistration's arm definitions actually
    # specify.
    clean_env = {
        k: v
        for k, v in os.environ.items()
        if not k.startswith("COMMANDEM_") and not k.startswith("POLARIS_")
    }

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
                    "stripped_ambient_env_keys": sorted(
                        k
                        for k in os.environ
                        if k.startswith("COMMANDEM_") or k.startswith("POLARIS_")
                    ),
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
            env=clean_env,
        )

        q = queue.Queue()
        t = threading.Thread(target=reader_thread, args=(proc.stdout, q), daemon=True)
        t.start()

        correction_sent = False
        result_count = 0
        accepted_mid_turn_seen = False
        steer_outcome = None  # "accepted" | "failed" | "queued" | None
        last_event_time = time.time()
        # Widened 2026-10-12 23:xx under an owner-waived quiet-machine gate
        # (load/core was well above the 0.6 preregistration threshold at run
        # time): a tight deadline under real contention risks a FALSE
        # timeout that misclassifies a slow-but-real acceptance as
        # dropped/unknown, corrupting the load-insensitive boolean outcomes
        # the owner asked to still be scored normally. Widening costs
        # nothing but wall-clock patience.
        overall_deadline = time.time() + 420  # hard ceiling per trial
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
                    # Widened to 120s alongside overall_deadline above, same
                    # load-tolerance rationale.
                    post_first_result_deadline = time.time() + 120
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
