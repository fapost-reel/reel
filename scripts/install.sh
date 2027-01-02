#!/bin/sh
# Installs the program of a release of Reel: a trial for a narrow circle, not signed by Apple.
#
#   curl -fsSL https://raw.githubusercontent.com/fapost-reel/reel/main/scripts/install.sh | sh
#
# "| sh -s -- 0.6.0" in place of "| sh" installs that release. To remove Reel: rm ~/.local/bin/reel
# The checksum comes from the same place as the program: it proves that the download is whole, not who
# made it.
#
# All of it is in functions, called on the last line: a script cut off in the download does nothing.

set -eu

# The oldest macOS the program runs on. scripts/pack-program reads this line.
least=26
repo=fapost-reel/reel

fail() {
	echo "install: $1" >&2
	exit 1
}

fetch() {
	curl -fsSL --proto '=https' --connect-timeout 20 --retry 2 "$@"
}

# Whether the text is a number X.Y.Z and nothing else.
number() {
	case $1 in
	*[!0-9.]* | .* | *. | *..* | *.*.*.*) return 1 ;;
	*.*.*) return 0 ;;
	*) return 1 ;;
	esac
}

highest() {
	sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1
}

cleanup() {
	[ -z "$part" ] || rm -f "$part"
	[ -z "$tmp" ] || rm -rf "$tmp"
}

main() {
	[ "$#" -le 1 ] || fail "give at most one number of a release, as 0.6.0"
	[ "$(uname -s)" = Darwin ] || fail "Reel runs on macOS alone"
	# Under Rosetta uname says x86_64 on Apple Silicon too.
	if [ "$(uname -m)" != arm64 ] && [ "$(sysctl -n hw.optional.arm64 2>/dev/null)" != 1 ]; then
		fail "there is no program for Intel Macs yet: build Reel from its sources, https://github.com/$repo"
	fi
	macos=$(sw_vers -productVersion)
	[ "${macos%%.*}" -ge "$least" ] || fail "the program needs macOS $least or newer, and this Mac has $macos"
	# Where there are builds, "reel serve" runs the one chosen among them, whatever program started it.
	[ ! -e "$HOME/Library/Application Support/Reel/builds.json" ] ||
		fail "Reel on this Mac runs the build chosen on This Mac, not a program this script installs: update it with \`make stable\`"

	target=$HOME/.local/bin/reel
	old=
	[ ! -L "$target" ] || fail "$target is a link, which this script does not make: remove it first (rm $target)"
	if [ -e "$target" ]; then
		[ -f "$target" ] || fail "$target is no file, so this script did not put it there: remove it first"
		# The script itself comes on stdin, which no program it starts may read.
		said=$("$target" version </dev/null 2>/dev/null) || said=
		old=${said%%[+ ]*}
		number "$old" || fail "$target does not say which Reel it is: remove it first (rm $target)"
	fi

	if [ "$#" = 1 ]; then
		number "$1" || fail "\"$1\" is no number of a release: give it as 0.6.0"
		version=$1
	else
		# The whole list, since /releases/latest passes over pre-releases.
		list=$(fetch "https://api.github.com/repos/$repo/releases?per_page=100") ||
			fail "the list of releases cannot be read from GitHub: try again later"
		version=$(printf '%s\n' "$list" | grep -Eo '"tag_name": *"v[0-9]+\.[0-9]+\.[0-9]+"' |
			grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | highest)
		[ -n "$version" ] || fail "no trial program is published yet"
	fi
	if [ -n "$old" ] && [ "$old" != "$version" ] && [ "$(printf '%s\n' "$old" "$version" | highest)" = "$old" ]; then
		fail "$target is $old, newer than $version: an older Reel does not open the records a newer one kept"
	fi

	tmp='' part=''
	trap cleanup EXIT
	trap 'exit 1' INT TERM HUP
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/reel-install.XXXXXX")
	name=reel-$version-macos-arm64.tar.gz
	from=https://github.com/$repo/releases/download/v$version/$name
	{ fetch -o "$tmp/$name" "$from" && fetch -o "$tmp/sum" "$from.sha256"; } ||
		fail "Reel $version cannot be downloaded from $from"
	want=$(awk 'NR == 1 { print $1 }' "$tmp/sum")
	case $want in
	*[!0-9a-f]*) want= ;;
	esac
	[ "${#want}" = 64 ] || fail "$name.sha256 holds no checksum: nothing was installed"
	got=$(shasum -a 256 "$tmp/$name")
	[ "${got%% *}" = "$want" ] || fail "the checksum of $name does not match: nothing was installed"

	tar -xzf "$tmp/$name" -C "$tmp" reel || fail "$name cannot be unpacked: nothing was installed"
	said=$("$tmp/reel" version </dev/null 2>/dev/null) || said=
	case $said in
	"$version+"*) ;;
	*) fail "the program of $name is not Reel $version, or does not run on this Mac: nothing was installed" ;;
	esac

	# A new file put in place by a rename: macOS may end a signed program whose file is written over.
	mkdir -p "$HOME/.local/bin"
	part=$HOME/.local/bin/.reel.$$
	cp "$tmp/reel" "$part"
	chmod 755 "$part"
	mv -f "$part" "$target"
	echo "Reel $version is installed: $target${old:+, in place of $old}."
	after
}

# What a person still needs, and what comes next.
after() {
	# Without Apple's command line tools /usr/bin/git only opens a window that offers them.
	git=$(command -v git) || git=
	if [ -z "$git" ] || { [ "$git" = /usr/bin/git ] && ! xcode-select -p >/dev/null 2>&1; }; then
		echo "Missing: git. Install Apple's command line tools: xcode-select --install"
	fi
	command -v gh >/dev/null || command -v glab >/dev/null ||
		echo "Missing: gh for a project on GitHub, or glab for one on GitLab."
	command -v claude >/dev/null || echo "Missing: claude, which is Claude Code."
	echo "Xcode, Go and Node are not needed."

	reel=reel
	case :$PATH: in
	*":$HOME/.local/bin:"*) ;;
	*)
		reel=$target
		echo "$HOME/.local/bin is not on your PATH. To add it, put this line into ~/.zprofile:"
		echo "  export PATH=\"\$HOME/.local/bin:\$PATH\""
		;;
	esac
	first=$(command -v reel) || first=
	if [ -n "$first" ] && [ "$first" != "$target" ]; then
		reel=$target
		echo "Another reel comes first on your PATH: $first"
	fi
	echo "Next: $reel serve"
	echo "The token of the agents: https://github.com/$repo#first-run, step 2."
	echo "A Reel that runs goes on as the old one until it is stopped and started again."
	echo "Starting at login is not there yet for an installed program."
	echo "To remove Reel: rm ~/.local/bin/reel. Its records stay in ~/Library/Application Support/Reel, and the"
	echo "token in the Keychain, until you remove them (security delete-generic-password -s reel.node-token)."
}

# In braces, so that a line cut off after "main" does not call it without its arguments.
{ main "$@"; }
