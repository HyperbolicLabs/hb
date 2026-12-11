#!/bin/sh

# Installs hb from a GitHub Release of HyperbolicLabs/hb.
#
#   curl -fsSL https://github.com/HyperbolicLabs/hb/releases/latest/download/install.sh | sh
#
#   HB_VERSION  release tag to install (default: the latest release)
#   HB_BIN_DIR  directory to install into (default: ~/.local/bin)

set -eu

releases=https://github.com/HyperbolicLabs/hb/releases
version=${HB_VERSION:-}
bin_dir=${HB_BIN_DIR:-$HOME/.local/bin}

log() { printf 'hb: %s\n' "$*" >&2; }
fail() {
	log "error: $*"
	exit 1
}

case "$(uname -s)" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail "unsupported operating system: $(uname -s)" ;;
esac

case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) fail "unsupported architecture: $(uname -m)" ;;
esac

if command -v curl >/dev/null 2>&1; then
	fetch() { curl -fsSL --proto '=https' --tlsv1.2 -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
	fetch() { wget -q -O "$2" "$1"; }
else
	fail 'curl or wget is required to download hb'
fi

if command -v sha256sum >/dev/null 2>&1; then
	sha256sum='sha256sum'
elif command -v shasum >/dev/null 2>&1; then
	sha256sum='shasum -a 256'
else
	fail 'sha256sum or shasum is required to verify the download'
fi

if [ -n "$version" ]; then
	url="$releases/download/$version"
else
	url="$releases/latest/download"
fi

asset="hb_${os}_${arch}"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

log "downloading $asset from ${version:-the latest release}"
fetch "$url/$asset" "$tmp/$asset" || fail "could not download $url/$asset"
fetch "$url/checksums.txt" "$tmp/checksums.txt" || fail "could not download $url/checksums.txt"

# Check only this platform's line from checksums.txt.
(
	cd "$tmp"
	grep "  $asset\$" checksums.txt >expected.txt &&
		$sha256sum -c expected.txt >/dev/null
) || fail "checksum verification failed for $asset"

mkdir -p "$bin_dir"
install -m 0755 "$tmp/$asset" "$bin_dir/hb"
log "installed hb $("$bin_dir/hb" --version) to $bin_dir/hb"

case ":$PATH:" in
*":$bin_dir:"*) ;;
*) log "add $bin_dir to your PATH" ;;
esac
