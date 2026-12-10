#!/bin/sh
# Installs inaba on the machine you code on, from this repo's GitHub releases:
#
#   curl -fsSL <your server>/install.sh | sh      (what the web UI's Add host shows, with the server filled in)
#   curl -fsSL https://raw.githubusercontent.com/Alex4386/inaba/main/scripts/install.sh | sh   (asks for the server)
#
# Linux, or macOS with --cli: puts inaba in $INABA_BIN_DIR (~/.local/bin), signs it in to the server
# and runs it in the background with `inaba ezmode install`. macOS: installs Inaba.app and opens it.
# Windows has install.ps1, which this points to there. Run it again to update in place. Flags go after `sh -s --`:
#   --server URL     the inaba-server to sign in to (or $INABA_SERVER)
#   --pre-release    newest prerelease too (or INABA_CHANNEL=pre-release)
#   --release        published releases only, stopping if there is none (or INABA_CHANNEL=release);
#                    otherwise the newest prerelease is taken when no release is out yet
#   --cli            on macOS, the command-line host instead of the app
#   --no-https-upgrade  stay on the http the server guessed, without trying https (or INABA_NO_HTTPS_UPGRADE=1)
# INABA_APP_DIR puts Inaba.app somewhere other than /Applications (~/Applications if that is not writable).
set -eu

repo=Alex4386/inaba
# inaba-server serves this script with its own address here, and guessed_http=1 when it only guessed the http:
# fetched over plain http, with no proxy it trusts saying how the browser reached it.
default_server=''
guessed_http=''
server=${INABA_SERVER:-$default_server}
channel=${INABA_CHANNEL:-release}
# Asked for by name: no falling back to a prerelease.
chosen=${INABA_CHANNEL:+1}
bin_dir=${INABA_BIN_DIR:-$HOME/.local/bin}
cli=
no_https_upgrade=${INABA_NO_HTTPS_UPGRADE:-}

say() { printf '%s\n' "$@"; }
die() {
	say "inaba: $*" >&2
	exit 1
}

while [ $# -gt 0 ]; do
	case $1 in
	--server) [ $# -gt 1 ] || die "--server needs a URL"; server=$2; shift ;;
	--server=*) server=${1#--server=} ;;
	--pre-release) channel=pre-release chosen=1 ;;
	--release) channel=release chosen=1 ;;
	--cli) cli=1 ;;
	--no-https-upgrade) no_https_upgrade=1 ;;
	*) die "unknown option $1" ;;
	esac
	shift
done
case $channel in release | pre-release) ;; *) die "INABA_CHANNEL is release or pre-release, not $channel" ;; esac

case $(uname -s) in
Linux) os=linux ;;
Darwin) os=darwin ;;
MINGW* | MSYS* | CYGWIN* | Windows_NT)
	ps1=https://raw.githubusercontent.com/$repo/main/scripts/install.ps1
	[ -z "$server" ] || ps1=${server%/}/install.ps1
	die "Windows has its own installer; in PowerShell, run: irm $ps1 | iex" ;;
*) die "this script knows Linux and macOS; grab inaba for $(uname -s) from https://github.com/$repo/releases" ;;
esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) die "there is no build for $(uname -m); see https://github.com/$repo/releases" ;;
esac

if command -v curl >/dev/null 2>&1; then
	fetch() { curl -fsSL -A inaba-install -o "$2" "$1"; }
	# Whether url answers, giving up after a few seconds.
	answers() { curl -fsS -A inaba-install --max-time 5 -o /dev/null "$1" 2>/dev/null; }
elif command -v wget >/dev/null 2>&1; then
	fetch() { wget -q -U inaba-install -O "$2" "$1"; }
	answers() { wget -q -U inaba-install -T 5 -t 1 -O /dev/null "$1"; }
else
	die "needs curl or wget"
fi
if command -v sha256sum >/dev/null 2>&1; then
	sha256() { sha256sum "$1" | cut -d' ' -f1; }
else
	sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
fi
# Runs a command that may ask something with the terminal as its input: under curl | sh, stdin is the script.
with_tty() {
	if (: </dev/tty) 2>/dev/null; then "$@" </dev/tty; else "$@"; fi
}

# The server guessed http: if it answers over https too, that is offered instead, yes unless told no.
# One that does not stays on http.
if [ -n "$guessed_http" ] && [ -z "$no_https_upgrade" ] && [ "$server" = "$default_server" ] && [ "${server#http://}" != "$server" ]; then
	secure="https://${server#http://}"
	if answers "$secure/v1/config"; then
		answer=y
		if (: </dev/tty) 2>/dev/null; then
			printf '%s answers over HTTPS too. Use %s? [Y/n] ' "$server" "$secure" >/dev/tty
			read -r answer </dev/tty || answer=y
		fi
		case $answer in [nN]*) ;; *) server=$secure ;; esac
	fi
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# The newest published release (prereleases too on pre-release), as internal/selfupdate picks it.
# A release's tag_name, prerelease and published_at come in that order, before its first nested object;
# a draft's published_at is null, so it does not match.
fetch "https://api.github.com/repos/$repo/releases?per_page=50" "$tmp/releases.json"
# newest PRERELEASE: the newest tag whose prerelease is PRERELEASE, an extended regexp.
newest() {
	tr -d '\n' <"$tmp/releases.json" |
		grep -oE '"tag_name": *"[^"]*"[^{]*"prerelease": *'"$1"'[^{]*"published_at": *"[^"]*"' |
		sed 's/^"tag_name": *"\([^"]*\)".*"published_at": *"\([^"]*\)"$/\2 \1/' | sort -r | head -n1 | cut -d' ' -f2
}
if [ "$channel" = pre-release ]; then tag=$(newest '(true|false)'); else tag=$(newest false); fi
if [ -z "$tag" ] && [ -z "$chosen" ]; then
	tag=$(newest true)
	[ -z "$tag" ] || say "No release is out yet: installing the newest prerelease, $tag."
fi
hint=
[ "$channel" = pre-release ] || [ -z "$chosen" ] || hint=" (only prereleases? pass --pre-release)"
[ -n "$tag" ] || die "found no $channel on https://github.com/$repo/releases$hint"

# download NAME: fetches a file of the release and checks it against the release's SHA256SUMS.
download() {
	base="https://github.com/$repo/releases/download/$tag"
	[ -f "$tmp/SHA256SUMS" ] || fetch "$base/SHA256SUMS" "$tmp/SHA256SUMS"
	want=$(awk -v n="$1" '$2 == n || $2 == "*" n { print $1 }' "$tmp/SHA256SUMS")
	[ -n "$want" ] || die "SHA256SUMS of $tag does not list $1"
	say "Downloading $1"
	fetch "$base/$1" "$tmp/$1"
	[ "$(sha256 "$tmp/$1")" = "$want" ] || die "$1 does not match its SHA256SUMS entry; nothing was changed"
}

if [ "$os" = darwin ] && [ -z "$cli" ]; then
	dmg="inaba-app_${tag}_darwin_universal.dmg"
	download "$dmg"
	apps=${INABA_APP_DIR:-/Applications}
	[ -w "$apps" ] || { apps=$HOME/Applications; mkdir -p "$apps"; }
	# An app that is running is quit first, so it is not swapped out from under itself.
	if pgrep -f '/Inaba.app/Contents/MacOS/' >/dev/null 2>&1; then
		osascript -e 'quit app id "me.alex4386.inaba.client"' >/dev/null 2>&1 || true
		i=0
		while pgrep -f '/Inaba.app/Contents/MacOS/' >/dev/null 2>&1 && [ $i -lt 30 ]; do sleep 1; i=$((i + 1)); done
	fi
	hdiutil attach -nobrowse -quiet -mountpoint "$tmp/mnt" "$tmp/$dmg"
	rm -rf "$apps/Inaba.app.new"
	ditto "$tmp/mnt/Inaba.app" "$apps/Inaba.app.new" || { hdiutil detach -quiet "$tmp/mnt"; exit 1; }
	hdiutil detach -quiet "$tmp/mnt"
	rm -rf "$apps/Inaba.app"
	mv "$apps/Inaba.app.new" "$apps/Inaba.app"
	# The app's setup starts from the server it is told of, unless it already has one.
	if [ -n "$server" ] && [ -z "$(defaults read me.alex4386.inaba.client server 2>/dev/null)" ]; then
		defaults write me.alex4386.inaba.client server "$server"
	fi
	say "Installed Inaba $tag in $apps. Opening it: it walks you through signing in."
	open "$apps/Inaba.app"
	exit 0
fi

archive="inaba_${tag}_${os}_${arch}.tar.gz"
download "$archive"
tar -xzf "$tmp/$archive" -C "$tmp"
mkdir -p "$bin_dir"
had=
[ -e "$bin_dir/inaba" ] && had=1
# Moved into place in one step, so a host running the old one keeps its file until it restarts.
cp "$tmp/inaba_${tag}_${os}_${arch}/inaba" "$bin_dir/.inaba.new"
chmod 755 "$bin_dir/.inaba.new"
mv -f "$bin_dir/.inaba.new" "$bin_dir/inaba"
# Beside it, the desktop helper, which shares a GNOME, KDE or COSMIC screen through its portal (releases from before it
# have none).
helper="$tmp/inaba_${tag}_${os}_${arch}/inaba-desktop-helper"
if [ -e "$helper" ]; then
	cp "$helper" "$bin_dir/.inaba-desktop-helper.new"
	chmod 755 "$bin_dir/.inaba-desktop-helper.new"
	mv -f "$bin_dir/.inaba-desktop-helper.new" "$bin_dir/inaba-desktop-helper"
fi
say "Installed inaba $tag in $bin_dir."
case ":$PATH:" in
*":$bin_dir:"*) ;;
*) say "$bin_dir is not on your PATH. Add this to your shell's profile:" "" "    export PATH=\"$bin_dir:\$PATH\"" "" ;;
esac
inaba=$bin_dir/inaba

if [ -n "$had" ]; then
	# An update: the host, if it runs, restarts into the new build (it asks first if a turn would end).
	# shortcut: a machine installed before but never signed in is not signed in now; run the commands below then.
	with_tty "$inaba" restart || say "Restart it later with inaba restart. Never signed in here? inaba login --server URL, then inaba ezmode install."
	exit 0
fi
# Taken straight from GitHub, it was not told the server: it asks, when there is someone to answer.
if [ -z "$server" ] && (: </dev/tty) 2>/dev/null; then
	printf 'The address you open inaba at, to sign this machine in to (Enter to skip): ' >/dev/tty
	read -r server </dev/tty || server=
fi
if [ -z "$server" ]; then
	say "Next, sign it in and run it in the background:" "" \
		"    inaba login --server URL   # URL: the address you open inaba at" \
		"    inaba ezmode install"
	exit 0
fi
"$inaba" login --server "$server"
with_tty "$inaba" ezmode install
