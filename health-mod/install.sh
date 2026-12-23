#!/usr/bin/env bash
set -euo pipefail
[[ $(uname -sm) == 'Linux x86_64' ]] || { echo 'Linux x86_64 required' >&2; exit 1; }
repo=nickrunning/codex
root=${XDG_DATA_HOME:-"$HOME/.local/share"}/codex-health
bin=${CODEX_BIN_DIR:-"$HOME/.local/bin"}
[[ "$root" = /* && "$bin" = /* ]] || exit 1
mkdir -p "$root" "$bin"
tmp=$(mktemp -d "$root/.stage.XXXXXXXX")
link=$(mktemp -d "$bin/.codex-link.XXXXXXXX")
trap 'rm -rf "$tmp" "$link"' EXIT
get() { curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 "$1" -o "$2"; }
tag=${CODEX_HEALTH_TAG:-}
if [[ -z "$tag" ]]; then
  get "https://api.github.com/repos/$repo/releases?per_page=100" "$tmp/list"
  tag=$(grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"health-v[0-9]+\.[0-9]+\.[0-9]+-r[0-9]+"' "$tmp/list" | cut -d '"' -f4 | sort -V | tail -1 || true)
fi
[[ "$tag" =~ ^health-v[0-9]+\.[0-9]+\.[0-9]+-r[0-9]+$ ]] || { echo 'No published health release found' >&2; exit 1; }
url=https://github.com/$repo/releases/download/$tag
pkg=codex-health-linux-x64.tar.gz
get "$url/$pkg" "$tmp/$pkg"
get "$url/$pkg.sha256" "$tmp/check"
read -r digest asset <"$tmp/check"
[[ "$asset" == "$pkg" && "$digest" =~ ^[0-9a-f]{64}$ ]]
(cd "$tmp"; printf '%s  %s\n' "$digest" "$pkg" | sha256sum -c -)
mkdir "$tmp/package"
tar --no-same-owner -xzf "$tmp/$pkg" -C "$tmp/package"
"$tmp/package/bin/codex" --version
dest="$root/$tag-${digest:0:12}"
if [[ ! -d "$dest" ]]; then mv -T "$tmp/package" "$dest"; fi
[[ -x "$dest/bin/codex" ]]
ln -s "$dest/bin/codex" "$link/codex"
if [[ -e "$bin/codex" || -L "$bin/codex" ]]; then
  [[ ! -d "$bin/codex" ]] || exit 1
  cp -P "$bin/codex" "$link/previous"
  mv -Tf "$link/previous" "$bin/codex.previous"
fi
mv -Tf "$link/codex" "$bin/codex"
echo "Installed $tag at $bin/codex. Use /statusline to select model-health-10 or model-health-20."
echo "Ensure $bin precedes other Codex installations in PATH."
