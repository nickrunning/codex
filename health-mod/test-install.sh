#!/usr/bin/env bash
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export HOME="$tmp" XDG_DATA_HOME="$tmp/data" CODEX_HOME="$tmp/config" CODEX_BIN_DIR="$tmp/bin" PATH="$tmp:$PATH"
unset CODEX_HOOKS_TAG CODEX_MONITOR_TAG
mkdir -p "$tmp/pkg/bin" "$tmp/assets" "$CODEX_HOME"
printf '[tui]\nstatus_line = ["model-name"]\n' >"$tmp/config.orig"
cp "$tmp/config.orig" "$CODEX_HOME/config.toml"
cp ./codex-health-linux-x64 "$tmp/assets/"
(cd "$tmp/assets"; sha256sum codex-health-linux-x64 > codex-health-linux-x64.sha256)
cat >"$tmp/curl" <<'CURL'
#!/usr/bin/env bash
set -eu
while [[ "$1" != -o ]]; do url=$1; shift; done
echo "$url" >> "$HOME/requests"
if [[ "$url" == *per_page* && ${FAIL_LIST:-0} == 1 ]]; then
  echo 'curl: (22) HTTP 403' >&2
  exit 22
fi
if [[ "$url" == */codex-health-linux-x64 && ${FAIL_ASSET:-0} == 1 ]]; then exit 22; fi
case "$url" in
  *per_page*) echo '[{"tag_name":"hooks-v0.177.4-r10"},{"tag_name":"hooks-v0.180.0-r1"},{"tag_name":"hooks-v0.177.4-r2"},{"tag_name":"monitor-v1.1.0-r4"}]' > "$2" ;;
  */codex-hooks-linux-x64.tar.gz)
    tag=$(basename "$(dirname "$url")")
    printf '#!/bin/bash\necho %s\n' "$tag" > "$HOME/pkg/bin/codex"
    cat >> "$HOME/pkg/bin/codex" <<'CLI'
if [[ "$*" == "app-server daemon update --from-cli --yes" ]]; then
  daemon="$CODEX_HOME/packages/app-server-daemon"
  mkdir -p "$daemon/current/bin"
  cp "$0" "$daemon/current/bin/codex"
  echo sync >> "$HOME/syncs"
fi
CLI
    chmod +x "$HOME/pkg/bin/codex"
    tar czf "$2" -C "$HOME/pkg" .
    (cd "$(dirname "$2")"; sha256sum codex-hooks-linux-x64.tar.gz) > "$HOME/assets/codex-hooks-linux-x64.tar.gz.sha256" ;;
  *) cp "$HOME/assets/${url##*/}" "$2" ;;
esac
CURL
chmod +x "$tmp/curl"
check() {
  local expected=$1
  shift
  bash install.sh "$@" 2>"$tmp/install.log" || { cat "$tmp/install.log" >&2; exit 1; }
  [[ $("$CODEX_BIN_DIR/codex" --version) == "$expected" ]]
  cmp "$tmp/config.orig" "$CODEX_HOME/config.toml"
}
check hooks-v0.177.4-r10 0.177.4
daemon="$CODEX_HOME/packages/app-server-daemon/current/bin/codex"
cmp "$daemon" "$XDG_DATA_HOME/codex-response-hooks/hooks-v0.177.4-r10/bin/codex"
check hooks-v0.177.4-r10 0.177.4
if grep -q 'Daemon sync deferred' "$tmp/install.log"; then exit 1; fi
check hooks-v0.180.0-r1
grep -q 'Daemon sync deferred' "$tmp/install.log"
check hooks-v0.177.4-r2 --version hooks-v0.177.4-r2
grep -q 'daemon update --from-cli' "$tmp/install.log"
cmp "$daemon" "$XDG_DATA_HOME/codex-response-hooks/hooks-v0.177.4-r10/bin/codex"
[[ $(wc -l < "$tmp/syncs") == 1 ]]
check hooks-v0.177.4-r10 --version=0.177.4
if bash install.sh 0.177.5 || bash install.sh --version || bash install.sh bad; then exit 1; fi
[[ $("$CODEX_BIN_DIR/codex" --version) == hooks-v0.177.4-r10 ]]

export FAIL_LIST=1
check hooks-v0.177.4-r2 0.177.4
grep -q '/monitor-v1.1.0-r5/codex-health-linux-x64$' "$tmp/requests"
if bash install.sh 0.177.5; then exit 1; fi
: > "$tmp/requests"
CODEX_MONITOR_TAG=monitor-v1.1.0-r5 check hooks-v0.177.4-r2 hooks-v0.177.4-r2
if grep -q 'api.github.com' "$tmp/requests"; then exit 1; fi
if FAIL_ASSET=1 bash install.sh 0.180.0 2>"$tmp/err"; then exit 1; fi
grep -F 'https://github.com/nickrunning/codex/releases/download/monitor-v1.1.0-r5/codex-health-linux-x64' "$tmp/err"
[[ $("$CODEX_BIN_DIR/codex" --version) == hooks-v0.177.4-r2 ]]
