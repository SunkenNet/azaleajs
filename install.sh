#!/bin/sh
# Installs the azaleajs CLI from a GitHub release: the build for this OS and CPU, checked against the release's
# SHA256SUMS, into ~/.local/bin, and puts that directory on PATH in your shell's startup file when it is not there yet.
#
#   curl -fsSL https://github.com/SunkenNet/azaleajs/releases/latest/download/install.sh | sh
#   curl -fsSL .../install.sh | sh -s -- --version 0.2.0 --dir /usr/local/bin --no-modify-path
#
# Options (or the environment): --version V (AZALEAJS_VERSION, default the latest release), --dir D
# (AZALEAJS_INSTALL_DIR, default ~/.local/bin), --no-modify-path (AZALEAJS_NO_MODIFY_PATH=1).
# A private repository: log the GitHub CLI in (gh auth login), or set GITHUB_TOKEN.
# Afterwards `azaleajs update` keeps it current, and it says when a newer release is out.
set -eu

REPO="${AZALEAJS_REPO:-SunkenNet/azaleajs}"
VERSION="${AZALEAJS_VERSION:-latest}"
DIR="${AZALEAJS_INSTALL_DIR:-$HOME/.local/bin}"
MODIFY_PATH=1
[ -n "${AZALEAJS_NO_MODIFY_PATH:-}" ] && MODIFY_PATH=0
MARKER="# added by the azaleajs installer"

say() { printf 'azaleajs-install: %s\n' "$*" >&2; }
die() { say "$*"; exit 1; }

while [ $# -gt 0 ]; do
    case "$1" in
        --version) [ $# -ge 2 ] || die "--version needs a value"; VERSION="$2"; shift 2 ;;
        --dir) [ $# -ge 2 ] || die "--dir needs a value"; DIR="$2"; shift 2 ;;
        --no-modify-path) MODIFY_PATH=0; shift ;;
        -h | --help)
            echo "usage: install.sh [--version V] [--dir D] [--no-modify-path]"
            exit 0 ;;
        *) die "unknown option $1 (--help lists them)" ;;
    esac
done
case "$VERSION" in latest) TAG="" ;; v*) TAG="$VERSION" ;; *) TAG="v$VERSION" ;; esac

case "$(uname -s)" in
    Linux) os=unknown-linux-gnu ;;
    Darwin) os=apple-darwin ;;
    *) die "no build for $(uname -s); on Windows use install.ps1, elsewhere build it: cargo build --release -p azaleajs-cli" ;;
esac
case "$(uname -m)" in
    x86_64 | amd64) arch=x86_64 ;;
    aarch64 | arm64) arch=aarch64 ;;
    *) die "no build for $(uname -m)" ;;
esac
asset="azaleajs-$arch-$os"

if command -v sha256sum >/dev/null 2>&1; then
    sha256() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
    sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
    die "neither sha256sum nor shasum is installed"
fi

tmp=$(mktemp -d "${TMPDIR:-/tmp}/azaleajs-install.XXXXXX")
trap 'rm -rf "$tmp"' EXIT INT TERM

# get <url> <file> [header...]
get() {
    url=$1 out=$2
    shift 2
    n=$#
    if command -v curl >/dev/null 2>&1; then
        # Turn each header argument into -H <header>, in place.
        while [ "$n" -gt 0 ]; do set -- "$@" -H "$1"; shift; n=$((n - 1)); done
        curl -fsSL --retry 2 "$@" -o "$out" "$url"
    elif command -v wget >/dev/null 2>&1; then
        while [ "$n" -gt 0 ]; do set -- "$@" "--header=$1"; shift; n=$((n - 1)); done
        wget -q "$@" -O "$out" "$url"
    else
        die "neither curl nor wget is installed"
    fi
}

# The release's public download URLs; then the GitHub CLI; then the API with GITHUB_TOKEN (private repositories).
fetch() {
    if [ -n "${AZALEAJS_DOWNLOAD_BASE:-}" ]; then
        base="${AZALEAJS_DOWNLOAD_BASE%/}"
    elif [ -n "$TAG" ]; then
        base="https://github.com/$REPO/releases/download/$TAG"
    else
        base="https://github.com/$REPO/releases/latest/download"
    fi
    if get "$base/$asset" "$tmp/$asset" 2>/dev/null && get "$base/SHA256SUMS" "$tmp/SHA256SUMS" 2>/dev/null; then
        return 0
    fi
    [ -z "${AZALEAJS_DOWNLOAD_BASE:-}" ] || die "could not download $asset from $base"
    if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
        say "downloading with the GitHub CLI"
        gh release download $TAG -R "$REPO" -p "$asset" -p SHA256SUMS -D "$tmp" --clobber && return 0
    fi
    token="${GITHUB_TOKEN:-${GH_TOKEN:-}}"
    [ -n "$token" ] || die "could not download $asset from $REPO (a private repository needs gh auth login or GITHUB_TOKEN)"
    say "downloading with GITHUB_TOKEN"
    api="https://api.github.com/repos/$REPO/releases/latest"
    [ -n "$TAG" ] && api="https://api.github.com/repos/$REPO/releases/tags/$TAG"
    get "$api" "$tmp/release.json" "Authorization: Bearer $token" "Accept: application/vnd.github+json" ||
        die "no release at $api"
    for name in "$asset" SHA256SUMS; do
        # In the pretty-printed release JSON each asset's "url" comes before its "name".
        url=$(awk -v want="$name" '
            /"url": "https:\/\/api\.github\.com\/repos\/.*\/releases\/assets\// { split($0, a, "\""); last = a[4] }
            /"name": / { split($0, a, "\""); if (a[4] == want) { print last; exit } }' "$tmp/release.json")
        [ -n "$url" ] || die "the release has no $name (no build for this platform?)"
        get "$url" "$tmp/$name" "Authorization: Bearer $token" "Accept: application/octet-stream" ||
            die "downloading $name failed"
    done
}

say "installing $asset (${TAG:-latest release}) from $REPO"
fetch
expected=$(awk -v want="$asset" '{ name = $2; sub(/^\*/, "", name); if (name == want) print tolower($1) }' "$tmp/SHA256SUMS")
[ -n "$expected" ] || die "SHA256SUMS has no line for $asset"
actual=$(sha256 "$tmp/$asset")
[ "$expected" = "$actual" ] || die "checksum mismatch for $asset: expected $expected, got $actual"

mkdir -p "$DIR" 2>/dev/null || die "cannot create $DIR (choose another with --dir, or run with sudo)"
[ -w "$DIR" ] || die "$DIR is not writable (choose another with --dir, or run with sudo)"
chmod 755 "$tmp/$asset"
mv -f "$tmp/$asset" "$DIR/azaleajs"
say "installed $DIR/azaleajs"

case ":$PATH:" in
    *":$DIR:"*) on_path=1 ;;
    *) on_path=0 ;;
esac
if [ "$on_path" = 0 ]; then
    if [ "$MODIFY_PATH" = 1 ]; then
        shell=$(basename "${SHELL:-sh}")
        case "$shell" in
            zsh) rc="${ZDOTDIR:-$HOME}/.zshrc"; line="export PATH=\"$DIR:\$PATH\"" ;;
            bash)
                rc="$HOME/.bashrc"
                [ "$os" = apple-darwin ] && rc="$HOME/.bash_profile"
                line="export PATH=\"$DIR:\$PATH\"" ;;
            fish) rc="$HOME/.config/fish/conf.d/azaleajs.fish"; line="fish_add_path \"$DIR\"" ;;
            *) rc="$HOME/.profile"; line="export PATH=\"$DIR:\$PATH\"" ;;
        esac
        if grep -qsF "$line" "$rc"; then
            say "$rc already puts $DIR on PATH; open a new shell"
        else
            mkdir -p "$(dirname "$rc")"
            printf '\n%s\n%s\n' "$MARKER" "$line" >> "$rc"
            say "added $DIR to PATH in $rc; open a new shell, or run: $line"
        fi
    else
        say "$DIR is not on PATH; add it, or run $DIR/azaleajs"
    fi
fi

"$DIR/azaleajs" --version
