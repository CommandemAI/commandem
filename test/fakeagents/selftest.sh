#!/usr/bin/env bash
# Self-test for the your-day fake agents: each speaks its provider's protocol
# well enough for the real adapters, and the control (never-result) really
# omits the terminal event. Needs only python3. Exit non-zero on any miss.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d /tmp/fakeagents-selftest.XXXXXX)"
trap 'rm -rf "${tmp}"' EXIT
export HOME="${tmp}" FAKE_AGENT_LOG="${tmp}/log"
fail() { echo "fakeagents selftest FAILED: $*" >&2; exit 1; }

turn='{"type":"user","message":{"role":"user","content":[{"type":"text","text":"hi there"}]}}'
out="$(printf '%s\n' "${turn}" | "${here}/claude" -p --input-format stream-json)"
case "${out}" in *'"type": "result"'*) ;; *) fail "claude reply has no result" ;; esac
test -n "$(find "${tmp}/.claude" -name '*.jsonl' 2>/dev/null)" || fail "claude wrote no transcript"

stuck="$(printf '%s\n' '{"type":"user","message":{"role":"user","content":"fake:never-result x"}}' \
  | "${here}/claude" -p --input-format stream-json)"
case "${stuck}" in *'"type": "result"'*) fail "never-result control emitted a result" ;; esac

"${here}/codex" exec --json -- "yo" | grep -q '"turn.completed"' || fail "codex"
"${here}/gemini" -o stream-json -p "yo" | grep -q '"type": "result"' || fail "gemini"
gem="$(find "${tmp}/.gemini/tmp" -name 'session-*.jsonl' 2>/dev/null | head -1)"
test -n "${gem}" || fail "gemini wrote no session file"
test "$(tail -n 1 "${gem}" | grep -c '"type": "gemini"')" = 1 || fail "gemini session does not end on the model answer"
stuckhome="$(mktemp -d "${tmp}/stuck.XXXXXX")"
HOME="${stuckhome}" "${here}/gemini" -o stream-json -p "fake:never-result yo" >/dev/null
gem="$(find "${stuckhome}/.gemini/tmp" -name 'session-*.jsonl' | head -1)"
test "$(grep -c '"type": "gemini"' "${gem}")" = 0 || fail "never-result control wrote a finished model answer"
"${here}/antigravity" --output-format stream-json -p "yo" | grep -q '"SUCCESS"' || fail "antigravity"
# doctor --live turn: the READY/TOKEN reply reads the file in the working directory and records the home it started under.
dl="$(mktemp -d "${tmp}/dl.XXXXXX")"; printf 'tok-123\n' > "${dl}/doctor-live-token.txt"
dlp='Reply READY and your model name. Line 2: TOKEN followed by the contents of the file doctor-live-token.txt'
(cd "${dl}" && CLAUDE_CONFIG_DIR="${dl}/acct" "${here}/claude" -p --model haiku --output-format stream-json -- "${dlp}") | grep -q 'TOKEN tok-123' || fail "claude headless doctor-live reply"
grep -q "\"CLAUDE_CONFIG_DIR\": \"${dl}/acct\"" "${FAKE_AGENT_LOG}" || fail "claude doctor-live did not record its home"
(cd "${dl}" && FAKE_DOCTOR_NO_TOKEN=1 "${here}/codex" exec --json -- "${dlp}") | grep -q 'tok-123' && fail "FAKE_DOCTOR_NO_TOKEN control still read the file"
"${here}/grok" models | grep -q 'Available models' || fail "grok models"
grokhome="${tmp}/grokhome"; mkdir -p "${grokhome}"
rpc='{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}
{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"/tmp"}}'
sid="$(printf '%s\n' "${rpc}" | GROK_HOME="${grokhome}" "${here}/grok" --sandbox workspace agent --no-leader stdio | sed -n 's/.*"sessionId": "\([^"]*\)".*/\1/p' | head -1)"
test -n "${sid}" || fail "grok session/new gave no session id"
two="{\"jsonrpc\":\"2.0\",\"id\":3,\"method\":\"session/load\",\"params\":{\"sessionId\":\"${sid}\"}}
{\"jsonrpc\":\"2.0\",\"id\":4,\"method\":\"session/prompt\",\"params\":{\"sessionId\":\"${sid}\",\"prompt\":[{\"type\":\"text\",\"text\":\"first\"}]}}
{\"jsonrpc\":\"2.0\",\"id\":5,\"method\":\"session/prompt\",\"params\":{\"sessionId\":\"${sid}\",\"prompt\":[{\"type\":\"text\",\"text\":\"second\"}]}}"
gout="$(printf '%s\n' "${two}" | GROK_HOME="${grokhome}" "${here}/grok" agent --no-leader stdio)"
case "${gout}" in *'I remember: first'*) ;; *) fail "grok second turn did not remember the first" ;; esac
case "${gout}" in *'"inputTokens": 22'*) ;; *) fail "grok did not report per-result usage" ;; esac
relaunch="$(printf '%s\n' "{\"jsonrpc\":\"2.0\",\"id\":6,\"method\":\"session/load\",\"params\":{\"sessionId\":\"${sid}\"}}" | GROK_HOME="${grokhome}" "${here}/grok" agent --no-leader stdio)"
case "${relaunch}" in *'"timestamp"'*'first'*) ;; *) fail "grok session/load did not replay timestamped history" ;; esac
grep -q '"event": "turn"' "${FAKE_AGENT_LOG}" || fail "no turn recorded in the fake log"
# Muse, goose, generic ACP and the local OpenAI-compatible server.
for n in muse goose acp local; do
  python3 "${here}/selftest_protocols.py" "${here}" "${n}" >/dev/null || fail "${n} protocol check"
done

# Mutations: each check must fail when its fake's key behavior is broken (a
# check that cannot fail proves nothing). Run against a scratch copy.
mut() { # <fake-name> <file> <sed-expression>
  local copy="${tmp}/mut-$1"
  rm -rf "${copy}"; cp -R "${here}" "${copy}"
  sed -i.bak "$3" "${copy}/$2"
  cmp -s "${copy}/$2" "${here}/$2" && fail "mutation for $1 changed nothing"
  if python3 "${here}/selftest_protocols.py" "${copy}" "$1" >/dev/null 2>&1; then
    fail "$1 selftest still passed with its key behavior broken ($2)"
  fi
}
mut muse muse 's/if p.get("excludeItems") is not True:/if False:/'
mut goose goose 's/print("1.51.0")/print("goose version v3.28.0")/'
mut acp fakeagent_common.py 's/for r in transcript_read(tpath(sid)):/for r in []:/'
mut local localserver 's/users\[:-1\]/[]/'
# Image input (m-08794a0d): each fake accepts an image only where the real peer would
# (recorded evidence, see selftest_images.py), and each check fails when broken.
python3 "${here}/selftest_images.py" "${here}" >/dev/null || fail "image selftest"
imut() { # <file> <sed-expression>
  local copy="${tmp}/imut"
  rm -rf "${copy}"; cp -R "${here}" "${copy}"
  sed -i.bak "$2" "${copy}/$1"
  cmp -s "${copy}/$1" "${here}/$1" && fail "image mutation for $1 changed nothing"
  if python3 "${copy}/selftest_images.py" "${copy}" >/dev/null 2>&1; then
    fail "image selftest still passed with $1 broken"
  fi
}
imut grok 's/"image": flag_true("FAKE_GROK_IMAGE")/"image": True/'
imut fakeagent_common.py 's/if not advertised:/if False:/'
imut fakeagent_common.py 's/if not any(real == a or real.startswith(a + os.sep) for a in allowed):/if False:/'
# Transcripts the history flows (F5) and stuck-turn recovery read.
grep -q '"task_complete"' "${tmp}"/.codex/sessions/*/*/*/rollout-*.jsonl || fail "codex rollout has no task_complete"
grep -q '"gemini"' "${tmp}"/.gemini/tmp/*/chats/session-*.jsonl || fail "gemini chat file not written"
grep -q '"end_turn"' "${tmp}"/.claude/projects/*/*.jsonl || fail "claude transcript has no end_turn"
# Controls: the silent variants record no ended turn (nothing may recover them).
silent="${tmp}/silent"; mkdir -p "${silent}"
HOME="${silent}" "${here}/codex" exec --json -- "fake:never-result x" >/dev/null
if grep -q '"task_complete"' "${silent}"/.codex/sessions/*/*/*/rollout-*.jsonl; then fail "silent codex control recorded an ended turn"; fi
echo "fakeagents selftest: PASS"
