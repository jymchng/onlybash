#!/bin/sh
# OnlyBash installer.
#
#   curl -fsSL https://onlybash.uvwx.ai/install.sh | sh
#
# Downloads the latest release for this OS/arch from GitHub, verifies it
# against the release's checksums.txt, and installs `onlybash` into
# $ONLYBASH_INSTALL_DIR (default: ~/.local/bin). No sudo is used.
#
# Environment:
#   ONLYBASH_VERSION      a tag to install, e.g. v0.8.13 (default: latest)
#   ONLYBASH_INSTALL_DIR  where to put the binary (default: ~/.local/bin)
#   GITHUB_TOKEN          optional, raises the GitHub API rate limit
set -eu

REPO="jymchng/onlybash"
INSTALL_DIR="${ONLYBASH_INSTALL_DIR:-$HOME/.local/bin}"

say() { printf '%s\n' "$*"; }
die() { printf 'onlybash install: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "needs $1"; }

need uname
need tar
if command -v curl >/dev/null 2>&1; then
	fetch() { curl -fsSL ${GITHUB_TOKEN:+-H "Authorization: Bearer $GITHUB_TOKEN"} "$1"; }
	fetch_to() { curl -fsSL -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
	fetch() { wget -qO- "$1"; }
	fetch_to() { wget -qO "$2" "$1"; }
else
	die "needs curl or wget"
fi

case "$(uname -s)" in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) die "unsupported OS $(uname -s); on Windows download the .zip from https://github.com/$REPO/releases" ;;
esac
case "$(uname -m)" in
	x86_64 | amd64) arch=amd64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*) die "unsupported architecture $(uname -m)" ;;
esac

tag="${ONLYBASH_VERSION:-}"
if [ -z "$tag" ]; then
	tag=$(fetch "https://api.github.com/repos/$REPO/releases/latest" |
		sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)
	[ -n "$tag" ] || die "could not find the latest release (set ONLYBASH_VERSION=vX.Y.Z)"
fi
version="${tag#v}"
archive="onlybash_${version}_${os}_${arch}.tar.gz"
base="https://github.com/$REPO/releases/download/$tag"

tmp=$(mktemp -d 2>/dev/null || mktemp -d -t onlybash)
trap 'rm -rf "$tmp"' EXIT INT TERM

say "Downloading onlybash $tag ($os/$arch)…"
fetch_to "$base/$archive" "$tmp/$archive" || die "download failed: $base/$archive"
fetch_to "$base/checksums.txt" "$tmp/checksums.txt" || die "download failed: checksums.txt"

want=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
[ -n "$want" ] || die "$archive is not listed in checksums.txt"
if command -v sha256sum >/dev/null 2>&1; then
	got=$(sha256sum "$tmp/$archive" | awk '{print $1}')
elif command -v shasum >/dev/null 2>&1; then
	got=$(shasum -a 256 "$tmp/$archive" | awk '{print $1}')
else
	die "needs sha256sum or shasum to verify the download"
fi
[ "$want" = "$got" ] || die "checksum mismatch for $archive (want $want, got $got)"

tar -xzf "$tmp/$archive" -C "$tmp" onlybash 2>/dev/null || tar -xzf "$tmp/$archive" -C "$tmp"
[ -f "$tmp/onlybash" ] || die "onlybash binary not found in $archive"

mkdir -p "$INSTALL_DIR"
install_target="$INSTALL_DIR/onlybash"
# Copied beside the target first: the rename is then one step, and a full disk
# or an interrupted copy leaves the installed program as it was.
new="$INSTALL_DIR/.onlybash-new-$$"
trap 'rm -rf "$tmp" "$new"' EXIT
trap 'exit 1' INT TERM
cp "$tmp/onlybash" "$new" && chmod 755 "$new" && mv -f "$new" "$install_target" ||
	die "cannot write $install_target (disk full? or set ONLYBASH_INSTALL_DIR to a writable directory)"

say "✓ Installed $("$install_target" version 2>/dev/null || echo "onlybash $tag") to $install_target"
case ":$PATH:" in
	*":$INSTALL_DIR:"*) ;;
	*) say ""
	   say "Add it to your PATH:"
	   say "  export PATH=\"$INSTALL_DIR:\$PATH\""
	   ;;
esac
# A running daemon keeps the old binary. Any command makes it switch: at once
# when it is idle, else when its turns and background shells end, and says so.
if "$install_target" status 2>/dev/null | grep -q '^daemon:  running'; then
	"$install_target" agents --json >/dev/null || true
fi
say ""
say "Get started:"
say "  onlybash auth login codex        # use your ChatGPT subscription, or"
say "  export ANTHROPIC_API_KEY=sk-...    # any provider: onlybash config providers"
say "  onlybash                           # start the TUI"

# Shell completion (PRD-053): print the line for the user's shell; the
# script is never edited from here.
case "$(basename "${SHELL:-}")" in
	bash) completion_line='echo '\''eval "$(onlybash completion bash)"'\'' >> ~/.bashrc' ;;
	zsh)  completion_line='echo '\''eval "$(onlybash completion zsh)"'\'' >> ~/.zshrc' ;;
	fish) completion_line='onlybash completion fish > ~/.config/fish/completions/onlybash.fish' ;;
	*)    completion_line='' ;;
esac
if [ -n "$completion_line" ]; then
	say ""
	say "Tab completion (commands, flags, sessions, models):"
	say "  $completion_line"
fi
