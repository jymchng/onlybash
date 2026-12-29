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
#   ONLYBASH_VERSION      the version to install, e.g. 0.8.13 (default: latest)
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

# Before the download: whoever may not write there need not wait for it.
mkdir -p "$INSTALL_DIR" 2>/dev/null ||
	die "cannot create $INSTALL_DIR (set ONLYBASH_INSTALL_DIR to a directory you can write to)"
[ -w "$INSTALL_DIR" ] ||
	die "you may not write to $INSTALL_DIR. Set ONLYBASH_INSTALL_DIR to a directory of your own, or leave it out for ~/.local/bin."
known=
[ -d "${ONLYBASH_HOME:-$HOME/.onlybash}" ] && known=1

tmp=$(mktemp -d 2>/dev/null || mktemp -d -t onlybash)
trap 'rm -rf "$tmp"' EXIT INT TERM

releases="https://github.com/$REPO/releases"
network="Check the network, and HTTPS_PROXY if you need a proxy, then run this again."
tag="${ONLYBASH_VERSION:-}"
case "$tag" in [0-9]*) tag="v$tag" ;; esac
if [ -z "$tag" ]; then
	if ! fetch "https://api.github.com/repos/$REPO/releases/latest" >"$tmp/latest" 2>"$tmp/why"; then
		why=$(head -n 1 "$tmp/why")
		case "$why" in
			*403* | *429*) die "GitHub answers no more requests from this address for now. Wait an hour, or set ONLYBASH_VERSION to a version listed at $releases and run this again." ;;
			*) die "cannot reach GitHub (${why:-no answer}). $network" ;;
		esac
	fi
	tag=$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$tmp/latest" | head -n 1)
	[ -n "$tag" ] || die "something else answers in GitHub's place, such as a network's sign-in page. Open $releases in a browser, then run this again."
fi
version="${tag#v}"
archive="onlybash_${version}_${os}_${arch}.tar.gz"
base="https://github.com/$REPO/releases/download/$tag"

say "Downloading onlybash $tag ($os/$arch)…"
fetch_to "$base/$archive" "$tmp/$archive" 2>"$tmp/why" || {
	why=$(tail -n 1 "$tmp/why")
	case "$why" in
		*404*) die "There is no version ${ONLYBASH_VERSION:-$tag} for $os/$arch. $releases lists them." ;;
		*) die "download failed: $base/$archive (${why:-no answer}). $network" ;;
	esac
}
fetch_to "$base/checksums.txt" "$tmp/checksums.txt" || die "download failed: checksums.txt. $network"

want=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
[ -n "$want" ] || die "$archive is not listed in checksums.txt"
if command -v sha256sum >/dev/null 2>&1; then
	got=$(sha256sum "$tmp/$archive" | awk '{print $1}')
elif command -v shasum >/dev/null 2>&1; then
	got=$(shasum -a 256 "$tmp/$archive" | awk '{print $1}')
else
	die "needs sha256sum or shasum to verify the download"
fi
[ "$want" = "$got" ] || die "checksum mismatch for $archive (want $want, got $got). The download is damaged or was changed; nothing was installed. Run this again."

# -o: the files belong to who installs, not to the numbers in the archive, which
# root of a container without root rights cannot set.
why=$(tar -xozf "$tmp/$archive" -C "$tmp" onlybash 2>&1) ||
	die "cannot unpack $archive in $tmp ($(printf '%s\n' "$why" | head -n 1)). Nothing was changed. If the disk is full, free some space or set TMPDIR to a folder with room, then run this again."
[ -f "$tmp/onlybash" ] || die "onlybash binary not found in $archive"

install_target="$INSTALL_DIR/onlybash"
# A link is followed, as `onlybash update` does: replaced by a file, the program it
# leads to would stay behind in its old version.
if [ -L "$install_target" ]; then
	real=$(readlink -f "$install_target" 2>/dev/null) || real=""
	if [ -f "$real" ] && [ "${real##*/}" = onlybash ] && [ -w "${real%/*}" ]; then
		install_target=$real
	fi
fi
# Copied beside the target first: the rename is then one step, and a full disk
# or an interrupted copy leaves the installed program as it was.
new="${install_target%/*}/.onlybash-new-$$"
trap 'rm -rf "$tmp" "$new"' EXIT
trap 'exit 1' INT TERM
cp "$tmp/onlybash" "$new" && chmod 755 "$new" && mv -f "$new" "$install_target" ||
	die "cannot write $install_target (disk full? or set ONLYBASH_INSTALL_DIR to a writable directory)"

say "✓ Installed $("$install_target" version 2>/dev/null || echo "onlybash $tag") to $install_target"
case ":$PATH:" in
	*":$INSTALL_DIR:"*)
		first=$(command -v onlybash 2>/dev/null || true)
		case "$first" in
			/*)
				if ! [ "$first" -ef "$install_target" ]; then
					sudo=; [ -w "$(dirname "$first")" ] || sudo="sudo "
					say ""
					say "⚠ Another onlybash starts first: $first ($("$first" version 2>/dev/null | head -n 1 | cut -c 1-60))"
					say "  To use the one just installed, remove it:"
					say "  ${sudo}rm '$first'"
				fi ;;
		esac
		;;
	*) say ""
	   say "Your shell does not look in $INSTALL_DIR yet. Run:"
	   path_line="export PATH=\"$INSTALL_DIR:\$PATH\""
	   case "$(basename "${SHELL:-}")" in
		fish) say "  fish_add_path $INSTALL_DIR" ;;
		zsh)  say "  echo '$path_line' >> ~/.zshrc && $path_line" ;;
		bash) say "  echo '$path_line' >> ~/.bashrc && $path_line" ;;
		*)    say "  echo '$path_line' >> ~/.profile && $path_line" ;;
	   esac
	   ;;
esac
# A running daemon keeps the old binary. Any command makes it switch: at once
# when it is idle, else when its turns and background shells end, and says so.
if "$install_target" status 2>/dev/null | grep -q '^daemon:  running'; then
	"$install_target" agents --json >/dev/null || true
fi
[ -z "$known" ] || exit 0 # an update: the person knows the rest

# Shell completion (PRD-053): print the line for the user's shell; the
# script is never edited from here.
case "$(basename "${SHELL:-}")" in
	bash) completion_line='echo '\''eval "$(onlybash completion bash)"'\'' >> ~/.bashrc' ;;
	zsh)  completion_line='echo '\''eval "$(onlybash completion zsh)"'\'' >> ~/.zshrc' ;;
	fish) completion_line='mkdir -p ~/.config/fish/completions && onlybash completion fish > ~/.config/fish/completions/onlybash.fish' ;;
	*)    completion_line='' ;;
esac
if [ -n "$completion_line" ]; then
	say ""
	say "Tab completion (commands, flags, sessions, models):"
	say "  $completion_line"
fi

say ""
say "Start it:"
say "  onlybash         # in the folder of a project; asks how to sign in"
