#!/usr/bin/env bash
set -euo pipefail
tmp=$(mktemp -d)
export CODEX_HOME="$tmp/home"
mkdir -p "$CODEX_HOME"
tool=./codex-health-linux-x64
trap 'if [[ -n ${pid:-} ]]; then kill "$pid" 2>/dev/null || true; fi; rm -rf "$tmp"' EXIT
"$tool" check-hook-only-install
"$tool" install
test ! -e "$CODEX_HOME/config.toml"
cp "$CODEX_HOME/hooks.json" "$tmp/hooks"
cat >"$tmp/settings" <<'CONF'
[tui]
status_line = ["model-name"]
status_line_provider = { server = "other", tool = "custom" }
CONF
cp "$tmp/settings" "$CODEX_HOME/config.toml"
"$tool" install
cmp "$tmp/settings" "$CODEX_HOME/config.toml"
"$tool" mcp enable
"$tool" mcp enable
"$tool" mcp disable
cmp "$tmp/hooks" "$CODEX_HOME/hooks.json"
grep -Fx 'status_line_provider = { server = "other", tool = "custom" }' "$CODEX_HOME/config.toml"
"$tool" mcp enable
sed -i 's/server = "other"/server = "codex-health"/' "$CODEX_HOME/config.toml"
cp "$CODEX_HOME/config.toml" "$tmp/legacy"
"$tool" install
cmp "$tmp/legacy" "$CODEX_HOME/config.toml"
if "$tool" mcp disable; then exit 1; fi
"$tool" watch demo m >"$tmp/log" &
pid=$!
wait_for() {
  for i in {1..80}; do
    if grep -q "$1" "$tmp/log"; then return; fi
    sleep .1
  done
  cat "$tmp/log"
  exit 1
}
wait_for Waiting
for thread in other demo; do
  printf '{"hook_event_name":"PostModelRequest","status":"completed","kind":"sampling","thread_id":"%s","request_id":"1","model":"m","response_metadata":{"headers_available":true,"top_p":0.8}}\n' "$thread" | "$tool" collect
done
wait_for 'top_p=0.8'
sleep 1.2
kill -TERM "$pid"
wait "$pid"
pid=
cat "$tmp/log"
test "$(wc -l < "$tmp/log")" -eq 2
grep -q 'demo m .*1/1' "$tmp/log"

printf '{"window":1}\n' > "$CODEX_HOME/codex-health/settings.json"
sample() {
  printf '{"hook_event_name":"PostModelRequest","status":"completed","kind":"sampling","thread_id":"demo","request_id":"%s","model":"m","response_metadata":%s}\n' "$1" "$2" | "$tool" collect
}
sample 2 null
sample 3 null
sample 4 '{"transport":"websocket"}'
"$tool" watch demo m >"$tmp/log" &
pid=$!
wait_for 'HDR ? '
if grep -q 'daemon version' "$tmp/log"; then exit 1; fi
for id in 5 6 7; do sample "$id" null; done
wait_for 'daemon version'
sample 8 null
sleep 1.2
kill -TERM "$pid"
wait "$pid"
pid=
test "$(grep -c 'daemon version' "$tmp/log")" -eq 1
