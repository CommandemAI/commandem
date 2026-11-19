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
"${here}/antigravity" --output-format stream-json -p "yo" | grep -q '"SUCCESS"' || fail "antigravity"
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
echo "fakeagents selftest: PASS"
