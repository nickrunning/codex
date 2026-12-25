#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $(uname -sm) == 'Linux x86_64' ]] || { echo 'Linux x86_64 required' >&2; exit 1; }
repo=nickrunning/codex
root=${XDG_DATA_HOME:-"$HOME/.local/share"}/codex-response-hooks
bin=${CODEX_BIN_DIR:-"$HOME/.local/bin"}
[[ "$root" = /* && "$bin" = /* ]] || exit 1
mkdir -p "$root" "$bin"
tmp=$(mktemp -d "$root/.stage.XXXXXXXX")
stage=$(mktemp -d "$bin/.hooks.XXXXXXXX")
trap 'rm -rf "$tmp" "$stage"' EXIT
get() {
  local rc
  curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 "$1" -o "$2" || {
    rc=$?
    printf 'Download failed (curl %s): %s\n' "$rc" "$1" >&2
    return "$rc"
  }
}
usage() { echo "Usage: bash install.sh [--version] [0.177.4 | hooks-v0.177.4-r2 | latest]" >&2; }
case ${1:-} in
  -h|--help) usage; exit 0 ;;
  --version) [[ $# == 2 && -n $2 ]] || { usage; exit 2; }; shift ;;
  --version=*) [[ $# == 1 && -n ${1#*=} ]] || { usage; exit 2; }; set -- "${1#*=}" ;;
esac
(( $# <= 1 )) || { usage; exit 2; }
want=${1-${CODEX_HOOKS_TAG:-latest}}
semver='[0-9]+\.[0-9]+\.[0-9]+'
if [[ $want =~ ^hooks-v${semver}-r[0-9]+$ ]]; then
  core=$want
elif [[ $want == latest || $want =~ ^v?${semver}$ ]]; then
  core=
else
  usage; exit 2
fi
helper=${CODEX_MONITOR_TAG:-}
if [[ -z $core || -z $helper ]]; then
  if get "https://api.github.com/repos/$repo/releases?per_page=100" "$tmp/list" &&
     grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"(hooks|monitor)-v[0-9]+\.[0-9]+\.[0-9]+-r[0-9]+"' "$tmp/list" | cut -d '"' -f4 | sort -V > "$tmp/tags" && [[ -s "$tmp/tags" ]]; then
    : # Live discovery succeeded.
  else
    echo 'Release list unavailable. Using known releases (may not be the newest).' >&2
    printf '%s\n' hooks-v0.177.4-r2 hooks-v0.180.0-r1 monitor-v1.1.0-r5 > "$tmp/tags"
  fi
  if [[ -z $core ]]; then
    prefix=hooks-v
    if [[ $want != latest ]]; then prefix="hooks-v${want#v}-r"; fi
    core=$(awk -v prefix="$prefix" 'index($0,prefix)==1 {tag=$0} END {print tag}' "$tmp/tags")
  fi
  if [[ -z $helper ]]; then helper=$(awk '/^monitor-v/ {tag=$0} END {print tag}' "$tmp/tags"); fi
fi
[[ $core =~ ^hooks-v${semver}-r[0-9]+$ ]] || { echo "No matching hooks release for $want. Use an exact hooks-vX.Y.Z-rN tag for older releases." >&2; exit 1; }
[[ $helper =~ ^monitor-v${semver}-r[0-9]+$ ]] || { echo 'Missing monitor release' >&2; exit 1; }
echo "Selected $core + $helper" >&2
download(){
  local url=https://github.com/$repo/releases/download/$1 name=$2 digest asset
  get "$url/$name" "$tmp/$name"
  get "$url/$name.sha256" "$tmp/$name.sha256"
  read -r digest asset <"$tmp/$name.sha256"
  [[ "$asset" == "$name" && "$digest" =~ ^[0-9a-f]{64}$ ]]
  (cd "$tmp"; printf '%s  %s\n' "$digest" "$name" | sha256sum -c -)
}
pkg=codex-hooks-linux-x64.tar.gz
dest="$root/$core"
if [[ ! -x "$dest/bin/codex" ]]; then
  download "$core" "$pkg"
  mkdir "$tmp/pkg"
  tar --no-same-owner -xzf "$tmp/$pkg" -C "$tmp/pkg"
  "$tmp/pkg/bin/codex" --version
  mv -T "$tmp/pkg" "$dest"
fi
download "$helper" codex-health-linux-x64
install -m755 "$tmp/codex-health-linux-x64" "$stage/codex-health"
# Older helpers implicitly edit the status line. Never run their installer.
"$stage/codex-health" check-hook-only-install 2>/dev/null || { echo 'Hook-only installation requires monitor 1.1.0 or newer.' >&2; exit 1; }
printf '%s\n' '#!/usr/bin/env bash'  'export CODEX_RESPONSE_METADATA="${CODEX_RESPONSE_METADATA:-1}"' > "$stage/codex"
printf 'exec %q "$@"\n' "$dest/bin/codex" >> "$stage/codex"
chmod 755 "$stage/codex"
"$stage/codex" --version
for name in codex-health codex; do
  [[ ! -d "$bin/$name" ]]
  if [[ -e "$bin/$name" || -L "$bin/$name" ]] && ! cmp -s "$bin/$name" "$stage/$name"; then
    cp -P "$bin/$name" "$stage/$name.previous"
    mv -Tf "$stage/$name.previous" "$bin/$name.previous"
  fi
done
changed=0
if ! cmp -s "$stage/codex-health" "$bin/codex-health"; then
  mv -Tf "$stage/codex-health" "$bin/codex-health"
  changed=1
fi
if ! "$bin/codex-health" install; then
  if (( changed )); then
    rm -f "$bin/codex-health"
    if [[ -e "$bin/codex-health.previous" || -L "$bin/codex-health.previous" ]]; then mv -Tf "$bin/codex-health.previous" "$bin/codex-health"; fi
  fi
  exit 1
fi
mv -Tf "$stage/codex" "$bin/codex"
echo "Installed $core + $helper in $bin. Review the new PostModelRequest command in /hooks before use."

# Use the CLI's own confirmation and restart safeguards for existing installations.
home=${CODEX_HOME:-"$HOME/.codex"}
daemon="$home/packages/app-server-daemon"
daemon_matches() {
  [[ ! -e "$daemon/auto-update-version" ]] && cmp -s "$dest/bin/codex" "$daemon/current/bin/codex"
}
if ! daemon_matches; then
  update=("$bin/codex" app-server daemon update --from-cli)
  result=
  if [[ ! -e "$home/app-server-daemon" && ! -e "$daemon/current" && ! -e "$home/packages/standalone/current" ]]; then
    result=$("${update[@]}" --yes)
  elif [[ -t 2 ]] && ( : </dev/tty ) 2>/dev/null; then
    # curl | bash owns stdin. A declined update returns success with no JSON.
    result=$("${update[@]}" </dev/tty)
  fi
  if [[ -z $result ]]; then
    printf 'Daemon sync deferred. Active work may be interrupted by a restart. When ready, run: %q app-server daemon update --from-cli\n' "$bin/codex" >&2
  elif ! daemon_matches; then
    echo 'Daemon package does not match the selected Mod. Check codex app-server daemon version.' >&2
    exit 1
  else
    echo "Daemon pinned to $core."
  fi
fi
