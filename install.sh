#!/bin/sh
# Installs hb from a GitHub Release of HyperbolicLabs/hb.
# Requires the GitHub CLI (gh), logged in to an account that can read the repo.
#
#   HB_VERSION  release tag to install (default: the latest release)
#   HB_BIN_DIR  directory to install into (default: ~/.local/bin)
set -eu

repo=HyperbolicLabs/hb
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

if command -v sha256sum >/dev/null 2>&1; then
	sha256sum='sha256sum'
elif command -v shasum >/dev/null 2>&1; then
	sha256sum='shasum -a 256'
else
	fail 'sha256sum or shasum is required to verify the download'
fi

command -v gh >/dev/null 2>&1 || fail 'install the GitHub CLI (gh), then run: gh auth login'

asset="hb_${os}_${arch}"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# With no tag, gh downloads from the latest release.
log "downloading $asset from ${version:-the latest release}"
gh release download ${version:+"$version"} --repo "$repo" --dir "$tmp" \
	--pattern "$asset" --pattern checksums.txt ||
	fail "could not download $asset; check that gh can read $repo"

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
