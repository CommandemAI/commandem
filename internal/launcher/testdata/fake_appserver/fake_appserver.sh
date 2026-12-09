#!/bin/sh
# Fake Codex app-server: records each JSON-RPC line it receives to $FAKE_APPSERVER_LOG
# and the CODEX_HOME / HTTPS_PROXY it was started with.
echo "args=$*" >> "$FAKE_APPSERVER_LOG"
echo "CODEX_HOME=$CODEX_HOME" >> "$FAKE_APPSERVER_LOG"
echo "HTTPS_PROXY=$HTTPS_PROXY" >> "$FAKE_APPSERVER_LOG"
while IFS= read -r line; do
  echo "rpc=$line" >> "$FAKE_APPSERVER_LOG"
  echo '{"id":1,"result":{}}'
done
