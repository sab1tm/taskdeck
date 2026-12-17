#!/bin/sh
# Install the latest TaskDeck release on Linux or macOS.
#
#   curl -fsSL https://raw.githubusercontent.com/sab1tm/taskdeck/main/install.sh | sh
#
# TASKDECK_INSTALL_DIR overrides the target directory (default: /usr/local/bin).
# Everything runs inside main, so a partially downloaded script does nothing.
set -eu

repo="sab1tm/taskdeck"

main() {
	case "$(uname -s)" in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) fail "unsupported OS: $(uname -s)" ;;
	esac
	case "$(uname -m)" in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) fail "unsupported architecture: $(uname -m)" ;;
	esac
	need curl
	need tar

	archive="taskdeck_${os}_${arch}.tar.gz"
	base="https://github.com/$repo/releases/latest/download"
	dir="${TASKDECK_INSTALL_DIR:-/usr/local/bin}"

	tmp="$(mktemp -d)"
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 130' INT TERM

	echo "Downloading $archive"
	curl -fsSL -o "$tmp/$archive" "$base/$archive"
	curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"
	verify "$tmp" "$archive"
	tar -xzf "$tmp/$archive" -C "$tmp" taskdeck

	sudo=""
	if ! mkdir -p "$dir" 2>/dev/null || [ ! -w "$dir" ]; then
		command -v sudo >/dev/null 2>&1 ||
			fail "cannot write to $dir; rerun with TASKDECK_INSTALL_DIR=\$HOME/.local/bin"
		sudo="sudo"
		echo "Writing to $dir requires sudo"
		sudo mkdir -p "$dir"
	fi
	$sudo install -m 755 "$tmp/taskdeck" "$dir/taskdeck"

	echo "Installed $("$dir/taskdeck" --version) to $dir/taskdeck"
	case ":$PATH:" in
	*":$dir:"*) ;;
	*) echo "Note: add $dir to PATH" ;;
	esac
}

verify() {
	expected="$(awk -v name="$2" '$2 == name { print $1 }' "$1/checksums.txt")"
	[ -n "$expected" ] || fail "no checksum for $2"
	if command -v sha256sum >/dev/null 2>&1; then
		actual="$(sha256sum "$1/$2" | awk '{ print $1 }')"
	elif command -v shasum >/dev/null 2>&1; then
		actual="$(shasum -a 256 "$1/$2" | awk '{ print $1 }')"
	else
		fail "sha256sum or shasum is required"
	fi
	[ "$actual" = "$expected" ] || fail "checksum mismatch for $2"
}

need() {
	command -v "$1" >/dev/null 2>&1 || fail "$1 is required"
}

fail() {
	echo "taskdeck install: $1" >&2
	exit 1
}

main "$@"
