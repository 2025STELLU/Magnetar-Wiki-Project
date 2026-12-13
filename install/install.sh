#!/bin/sh
# Installs a MagnetarWiki release on Linux or macOS.
#
#   curl -fsSL https://github.com/2025STELLU/Magnetar-Wiki-Project/releases/latest/download/install.sh | sh
#   curl -fsSL <mirror>/latest/download/install.sh | sh
#
# Options:
#   --version <vX.Y.Z>  release to install; defaults to the newest
#   --dir <directory>   where magnetar and all of its data go; defaults to the
#                       current directory, which has to be empty
#   --mirror <url>      mirror to use when GitHub cannot be reached; it is also
#                       written into magnetar.toml for later updates
#   --user <account>    account that owns the directory when run as root;
#                       defaults to the account sudo was run from
#   --no-path           do not make magnetar runnable by name
set -eu

releases="${MAGNETAR_RELEASES_URL:-https://github.com/2025STELLU/Magnetar-Wiki-Project/releases}"
# A mirror that hands out this script writes its own address here, so the
# script downloads from that mirror without trying GitHub first.
served_by=""
version=""
dir=""
mirror="${MAGNETAR_MIRROR:-$served_by}"
owner=""
add_path=1

say() { printf '%s\n' "$*"; }
fail() { printf 'install.sh: %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --version) [ $# -ge 2 ] || fail "--version needs a value"; version="$2"; shift 2 ;;
    --dir) [ $# -ge 2 ] || fail "--dir needs a value"; dir="$2"; shift 2 ;;
    --mirror) [ $# -ge 2 ] || fail "--mirror needs a value"; mirror="$2"; shift 2 ;;
    --user) [ $# -ge 2 ] || fail "--user needs a value"; owner="$2"; shift 2 ;;
    --no-path) add_path=0; shift ;;
    -h|--help)
      say "Usage: install.sh [--version vX.Y.Z] [--dir directory] [--mirror url] [--user account] [--no-path]"
      exit 0 ;;
    *) fail "unknown option $1" ;;
  esac
done
mirror="${mirror%/}"
if [ -n "$served_by" ] && [ -z "${MAGNETAR_RELEASES_URL:-}" ]; then
  releases="$served_by"
fi
releases="${releases%/}"

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "this script installs on Linux and macOS; on Windows use install.ps1" ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) fail "no release is built for $(uname -m)" ;;
esac

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL --connect-timeout 15 --retry 2 -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q -T 15 -O "$2" "$1"; }
else
  fail "curl or wget is needed"
fi
if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
  sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
  fail "sha256sum or shasum is needed"
fi
command -v tar >/dev/null 2>&1 || fail "tar is needed"

if [ "$(id -u)" -eq 0 ]; then
  if [ -z "$owner" ] && [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != root ]; then
    owner="$SUDO_USER"
  fi
  [ "$owner" != root ] || owner=""
  [ -z "$owner" ] || id "$owner" >/dev/null 2>&1 || fail "no account named $owner"
  [ -n "$owner" ] || [ "$os" = linux ] || fail "on macOS magnetar does not run as root; run this from an ordinary account, or pass --user <account>"
else
  [ -z "$owner" ] || fail "--user only applies when running as root"
fi
[ -n "$dir" ] || dir="$PWD"
case "$dir" in
  /*) ;;
  *) dir="$PWD/$dir" ;;
esac

if [ -e "$dir/magnetar" ]; then
  fail "$dir already holds magnetar; update it with: $dir/magnetar update"
fi
if [ -d "$dir" ] && [ -n "$(ls -A "$dir" 2>/dev/null)" ]; then
  fail "$dir is not empty; run this from an empty directory, or pass --dir with a new or empty one"
fi
if [ "$(id -u)" -eq 0 ] && [ -z "$owner" ]; then
  parent="$dir"
  while [ ! -d "$parent" ]; do
    parent="$(dirname "$parent")"
  done
  while :; do
    mode="$(stat -c %a "$parent" 2>/dev/null || echo 755)"
    [ $(( ${mode#"${mode%?}"} & 1 )) -eq 1 ] ||
      fail "$parent is closed to other accounts, and magnetar runs its PostgreSQL under an account of its own that could not reach $dir; install somewhere like /opt/magnetar or /srv/magnetar"
    [ "$parent" != / ] || break
    parent="$(dirname "$parent")"
  done
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT INT TERM

download() {
  if fetch "$releases/$1" "$2" 2>/dev/null; then
    return 0
  fi
  if [ -n "$mirror" ] && [ "$mirror" != "$releases" ]; then
    say "GitHub could not be reached, trying $mirror"
    fetch "$mirror/$1" "$2" && return 0
  fi
  return 1
}

package_line() {
  awk -v want="\"$os-$arch\"" -v key="\"$1\"" '
    index($0, want) { inside = 1; next }
    inside && index($0, key) {
      sub(/^[^:]*:[ \t]*"?/, ""); sub(/"?,?[ \t\r]*$/, ""); print; exit
    }
    inside && /}/ { exit }
  ' "$work/latest.json"
}

if [ -z "$version" ]; then
  download latest/download/latest.json "$work/latest.json" || fail "could not fetch latest.json; check the network, or pass --mirror"
  version="$(awk -F'"' '/"version"/ { print $4; exit }' "$work/latest.json")"
  file="$(package_line file)"
  want="$(package_line sha256)"
  [ -n "$version" ] && [ -n "$file" ] && [ -n "$want" ] || fail "latest.json has no package for $os-$arch"
else
  case "$version" in v*) ;; *) version="v$version" ;; esac
  file="magnetar-$version-$os-$arch.tar.gz"
  download "download/$version/SHA256SUMS" "$work/SHA256SUMS" || fail "could not fetch the checksums of $version; does that release exist?"
  want="$(awk -v f="$file" '$2 == f { print $1; exit }' "$work/SHA256SUMS")"
  [ -n "$want" ] || fail "release $version has no package for $os-$arch"
fi

say "Downloading magnetar $version for $os-$arch"
download "download/$version/$file" "$work/$file" || fail "could not download $file"
got="$(sha256 "$work/$file")"
[ "$got" = "$want" ] || fail "$file has sha256 $got, want $want; the download is damaged or was altered"

mkdir -p "$work/unpacked"
tar -xzf "$work/$file" -C "$work/unpacked"
top="$work/unpacked/magnetar-$version-$os-$arch"
[ -x "$top/magnetar" ] || fail "$file does not hold magnetar"

mkdir -p "$dir"
cp "$top/magnetar" "$dir/magnetar"
for doc in LICENSE NOTICE; do
  [ ! -f "$top/$doc" ] || cp "$top/$doc" "$dir/$doc"
done
chmod 755 "$dir/magnetar"
if [ -n "$mirror" ]; then
  "$dir/magnetar" update mirror -data-dir "$dir" "$mirror" >/dev/null 2>&1 ||
    say "Could not write the mirror into $dir/magnetar.toml; set it later with: $dir/magnetar update mirror $mirror"
fi
if [ -n "$owner" ]; then
  chown -R "$owner" "$dir"
fi
say "Installed magnetar $version into $dir"

if [ "$add_path" -eq 1 ]; then
  "$dir/magnetar" path install || say "magnetar is installed, but could not be made runnable by name; run $dir/magnetar path install later"
fi

say ""
say "Next, create the site from that directory:"
say "  cd $dir"
if [ -n "$owner" ]; then
  create='./magnetar createsite -slug main -title "My Wiki" -headline "A wiki" -domain wiki.example.org -media-domain files.example.org'
  if command -v sudo >/dev/null 2>&1; then
    say "  sudo -u $owner $create"
  else
    say "  su -s /bin/sh $owner -c '$create'"
  fi
  say "To start it at boot, run as root from that directory:"
  say "  ./magnetar service install -user $owner"
else
  say "  ./magnetar createsite -slug main -title \"My Wiki\" -headline \"A wiki\" -domain wiki.example.org -media-domain files.example.org"
fi
say "See the README: https://github.com/2025STELLU/Magnetar-Wiki-Project/blob/main/README.md"
