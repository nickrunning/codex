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
get() { curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 "$1" -o "$2"; }
get "https://api.github.com/repos/$repo/releases?per_page=100" "$tmp/list"
latest() {
  grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"'"$1"'[0-9]+\.[0-9]+\.[0-9]+-r[0-9]+"' "$tmp/list" | cut -d '"' -f4 | sort -V | tail -1 || true
}
core=${CODEX_HOOKS_TAG:-$(latest hooks-v)}
helper=${CODEX_MONITOR_TAG:-$(latest monitor-v)}
[[ "$core" =~ ^hooks-v[0-9]+\.[0-9]+\.[0-9]+-r[0-9]+$ && "$helper" =~ ^monitor-v[0-9]+\.[0-9]+\.[0-9]+-r[0-9]+$ ]] || { echo 'Missing published hooks or monitor release' >&2; exit 1; }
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
