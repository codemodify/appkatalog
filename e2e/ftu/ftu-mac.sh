#!/bin/sh
# ftu-mac.sh ROOT: the first-time-user gate's part on the test Mac, as its
# SSH user, everything in ROOT (a scratch folder, its own HOME), never the
# owner's data, apps, keychain or login items, and no sudo:
#   - App Katalog's .pkg is read (pkgutil --expand-full: its payload, its
#     receipt's files), not installed: installer -pkg is for the whole
#     machine and needs sudo (said as notrun); its programs run from the
#     payload, with HOME=ROOT/home, setup --no-service (no launchd agent);
#   - each app: install, Run (the GUI, its daemon), Run's Terminal (a
#     stand-in terminal: script(1) in a pty, so no Terminal.app window
#     opens), Run's Browser not run (macOS' open would show the owner's
#     browser): the WUI's server checked by itself; the system libraries
#     (libmpv: MacPorts' is there; taking it away needs sudo); update; remove;
#   - every process it started stopped, the leftovers outside ROOT looked for.
# Lines as ftu-unix.sh's into ROOT/results.txt, "done" last.
set -u
ROOT=$1
H=$ROOT/home
RESULTS=$ROOT/results.txt
SHOTS=$ROOT/shots
mkdir -p "$H" "$SHOTS"
: >"$RESULTS"
put() { echo "$*" | tee -a "$RESULTS"; }
ok() { put "ok   $*"; }
bad() { put "FAIL $*"; }
note() { put "note $*"; }
notrun() { put "notrun $*"; }
check() { what=$1; shift; if out=$("$@" 2>&1); then ok "$what"; else bad "$what: $(printf '%s' "$out" | tail -n 6 | tr '\n' ' ' | cut -c1-600)"; fi; }

# the leftovers' baseline outside ROOT: the real home's LaunchAgents, Login Items' files, /Applications, /usr/local
base() {
	{ ls -1 "$HOME/Library/LaunchAgents" 2>/dev/null | sed 's/^/agents: /'
	  ls -1 /Applications 2>/dev/null | sed 's/^/apps: /'
	  ls -1 /usr/local/bin 2>/dev/null | sed 's/^/usr-local-bin: /'
	  ls -1 "$HOME/Library/Application Support" 2>/dev/null | sed 's/^/support: /'
	  launchctl list 2>/dev/null | awk '{print "launchctl: " $3}' | grep -v 'launchctl: \(application\.\)\{0,1\}com\.apple\.'
	} | sort -u
}
base >"$ROOT/base.txt"

PKG=$ROOT/site/appkatalog-macos-amd64.pkg
SUITE_URL=file://$ROOT/site/suite
# gate.py --site-url: the live site (ROOT/live.txt: its URL, the apps' registry's, the .pkg's name): the .pkg downloaded from it
LIVE=
if [ -f "$ROOT/live.txt" ]; then
	LIVE=1 SITE=$(sed -n 1p "$ROOT/live.txt") SUITE_URL=$(sed -n 2p "$ROOT/live.txt")
	mkdir -p "$ROOT/site"
	check "download $(basename "$PKG") from $SITE/" curl -fsSL -o "$PKG" "$SITE/$(basename "$PKG")"
fi
PKGID=net.appkatalog.pkg.appkatalog
MODE=${2:-payload}
PW=
if [ "$MODE" = pkg ]; then
	# the owner's approval (2026-11-28): the .pkg installed for the whole machine and taken out again;
	# sudo's password read once from this script's stdin, kept in this shell's memory, given to sudo -S
	# on its stdin by a builtin (never on a command line, in a file or a log); sudo only for the
	# installer, the removal and the receipt
	IFS= read -r PW || PW=
	asroot() { printf '%s\n' "$PW" | sudo -S -p '' "$@"; }
	check "install appkatalog: installer -pkg $(basename "$PKG") -target / (the whole machine, with sudo)" asroot /usr/sbin/installer -pkg "$PKG" -target /
	check "install appkatalog: its receipt ($PKGID)" sh -c "pkgutil --pkgs | grep -qx '$PKGID'"
	BIN=/usr/local/bin
	[ -x "$BIN/appkatalog" ] && ok "install appkatalog: its programs in /usr/local/bin: $(pkgutil --only-files --files $PKGID | grep '^usr/local/bin/' | sed 's|.*/||' | tr '\n' ' ')" || bad "install appkatalog: no /usr/local/bin/appkatalog"
else
	notrun "install appkatalog: installer -pkg $(basename "$PKG") installs for the whole machine and needs sudo (run with the pkg mode, the owner's approval)"
	notrun "install appkatalog: appkatalog.sh | sh installs the same .pkg through sudo (never run here)"
	check "install appkatalog: the .pkg reads (pkgutil --expand-full)" pkgutil --expand-full "$PKG" "$ROOT/pkg"
	PAYLOAD=$(find "$ROOT/pkg" -type d -name Payload | head -n 1)
	BIN=$(find "$PAYLOAD" -type f -name appkatalog -perm -u+x | head -n 1)
	[ -n "$BIN" ] || { bad "install appkatalog: no appkatalog in the .pkg's payload"; put done; exit 1; }
	BIN=$(dirname "$BIN")
	ok "install appkatalog: its programs in the payload: $(ls "$BIN" | tr '\n' ' ')"
fi

STANDIN=$ROOT/standin
mkdir -p "$STANDIN"
cat >"$STANDIN/ftu-terminal" <<EOF
#!/bin/sh
[ "\$1" = -e ] && shift
n=\$(date +%s)
sleep 10 | TERM=xterm-256color script -q -F "$SHOTS/terminal-\$n.txt" "\$@" >/dev/null 2>&1 &
p=\$!
sleep 6
kill \$p 2>/dev/null
EOF
chmod 755 "$STANDIN/ftu-terminal"

as() { # the person, in the scratch home
	env -i HOME="$H" USER="$USER" LOGNAME="$USER" SHELL=/bin/sh TMPDIR="$ROOT/tmp" LANG=en_US.UTF-8 \
		PATH="$H/.appkatalog/bin:$BIN:/usr/bin:/bin:/usr/sbin:/sbin" TERMINAL="$STANDIN/ftu-terminal" sh -c "$1"
}
mkdir -p "$ROOT/tmp"
mine() { pgrep -f "$ROOT/" 2>/dev/null; }
upids() { pgrep -f "$ROOT/home/.appkatalog/.*/($(printf %s "$1" | tr , '|'))( |\$)" 2>/dev/null; }

check "install appkatalog: appkatalog setup --no-service (no launchd agent: the owner's login items untouched)" as "appkatalog setup --no-service --no-path"
check "install appkatalog: the daemon answers" as "appkatalog daemon start >/dev/null 2>&1; sleep 2; appkatalog daemon status"
i=0
until as "appkatalog registry list" 2>/dev/null | grep -q "codemodify.net.*listed by" || [ $i -ge 90 ]; do
	[ $((i % 30)) != 15 ] || as "appkatalog registry refresh" >/dev/null 2>&1
	sleep 2; i=$((i + 2))
done
if as "appkatalog registry list" 2>/dev/null | grep -q "codemodify.net.*listed by"; then
	ok "registry: a fresh App Katalog has codemodify.net's registry through appkatalog.net's directory"
else
	bad "registry: codemodify.net's registry not listed through the directory in 90 s"
	check "registry: the suite registry added by hand instead" as "appkatalog registry add $SUITE_URL/ --key $(cat "$ROOT/suite-root.pub")"
fi
check "registry: the suite's apps are listed" as "appkatalog list | grep -q codemodify.net/"
# App Katalog's own things are not apps of its list (the owner, 2026-12-03)
n=$(as "appkatalog list" 2>/dev/null | grep -c '^appkatalog\.net/')
[ "$n" = 0 ] && ok "own: appkatalog list shows nothing of appkatalog.net (App Katalog, its runtime)" || bad "own: appkatalog list shows $n appkatalog.net entries"
as "appkatalog registry list" 2>/dev/null | grep -q ' appkatalog\.net ' && bad "own: appkatalog registry list shows appkatalog.net" || ok "own: appkatalog registry list does not show appkatalog.net"
selfv=$(as "appkatalog self" 2>/dev/null | sed -n 's/^version *//p')
akv=$(as "appkatalog --version" 2>/dev/null | awk '{print $NF}')
[ -n "$selfv" ] && [ "$selfv" = "$akv" ] && ok "own: appkatalog self (About) says App Katalog $selfv" || bad "own: appkatalog self says '$selfv', appkatalog --version '$akv'"

# App Katalog's own GUI (macOS: the thin GUI, WKWebView through AppKit without cgo, goframework
# v0.0.6), started as the person does, in the scratch home, then ended
if [ -x "$BIN/appkatalog-gui" ]; then
	as "nohup '$BIN/appkatalog-gui' >'$ROOT/ak-gui.log' 2>&1 &"
	sleep 10
	if pgrep -f "$BIN/appkatalog-gui" >/dev/null; then
		ok "run appkatalog: its GUI (appkatalog-gui) is running after 10 s"
	else
		bad "run appkatalog: its GUI ended within 10 s: $(tail -n 4 "$ROOT/ak-gui.log" 2>/dev/null | tr '\n' ' ' | cut -c1-400)"
	fi
	screencapture -x "$SHOTS/appkatalog-gui.png" 2>/dev/null || [ -n "${NOSHOT:-}" ] || { NOSHOT=1; note "pictures: screencapture is not allowed over SSH here (Screen Recording): none taken"; }
	pkill -f "$BIN/appkatalog-gui" 2>/dev/null
	sleep 1
	pgrep -f "$BIN/appkatalog-gui" >/dev/null && bad "run appkatalog: its GUI did not end" || ok "run appkatalog: its GUI ended"
else
	bad "run appkatalog: no $BIN/appkatalog-gui"
fi

while IFS='|' read -r id gui tui wui daemon libs; do
	[ -n "$id" ] || continue
	name=${id#*/}
	if [ "$libs" = 1 ]; then
		if [ -e /opt/local/lib/libmpv.2.dylib ] || [ -e /usr/local/lib/libmpv.2.dylib ]; then
			notrun "syslibs $name: libmpv is installed here (MacPorts); taking it away needs sudo: only the found case runs"
		else
			out=$(as "appkatalog install $id" 2>&1)
			echo "$out" | grep -q "port install mpv" && ok "syslibs $name: refused without libmpv: sudo port install mpv" || bad "syslibs $name: $(echo "$out" | tail -n 2 | tr '\n' ' ')"
			continue
		fi
	fi
	check "install $name" as "appkatalog install $id"
	want=$(cat "$ROOT/v1.txt")
	for p in "$daemon" "$tui" "$gui"; do
		p=${p%%,*}; [ -n "$p" ] || continue
		got=$(as "$H/.appkatalog/apps/$id/$want/bin/$p --version" 2>&1 | head -n 1)
		case $got in *"$want"*) ok "version $name: $p --version: $got" ;; *) bad "version $name: $p --version says '$got', want $want" ;; esac
	done
	if out=$(as "$ROOT/ftu-run $id gui" 2>&1); then ok "run $name: Run (Desktop)"; else bad "run $name: Run (Desktop): $(echo "$out" | tail -n 2 | tr '\n' ' ')"; fi
	sleep 8
	upids "$gui" >/dev/null && ok "run $name: $gui is running after 8 s" || bad "run $name: $gui is not running 8 s after Run"
	screencapture -x "$SHOTS/$name-1-gui.png" 2>/dev/null || [ -n "${NOSHOT:-}" ] || { NOSHOT=1; note "pictures: screencapture is not allowed over SSH here (Screen Recording): none taken"; }
	if [ -n "$daemon" ]; then
		i=0; while ! upids "$daemon" >/dev/null && [ $i -lt 20 ]; do sleep 1; i=$((i + 1)); done
		upids "$daemon" >/dev/null && ok "run $name: its daemon $daemon started with the GUI" || bad "run $name: no $daemon with the GUI"
	fi
	if [ "$name" = commander ]; then
		sleep 3
		sources=$(ps -axo command= | grep "$H/.appkatalog/.*/commander-plugins " | grep -v grep | awk '{print $2}' | sort -u | tr '\n' ' ')
		echo "$sources" | grep -qw zip && ok "run commander: its archive and remote sources run ($sources)" || bad "run commander: no commander-plugins sources running ('$sources')"
	fi
	if [ -n "$tui" ]; then
		if out=$(as "$ROOT/ftu-run $id tui" 2>&1); then ok "run $name: Run (Terminal) (a stand-in terminal)"; else bad "run $name: Run (Terminal): $(echo "$out" | tail -n 2 | tr '\n' ' ')"; fi
		sleep 8
		last=$(ls -t "$SHOTS"/terminal-*.txt 2>/dev/null | head -n 1)
		if [ -n "$last" ] && [ "$(wc -c <"$last")" -gt 200 ]; then mv "$last" "$SHOTS/$name-2-tui.txt"; ok "run $name: $tui drew its screen"; else bad "run $name: $tui drew nothing"; fi
	fi
	if [ -n "$wui" ]; then
		notrun "run $name: Run (Web): macOS' open would show the owner's browser"
	fi
	for p in "$gui" "$tui" "$wui"; do [ -z "$p" ] || pkill -f "$ROOT/home/.appkatalog/.*/($(printf %s "$p" | tr , '|'))( |\$)" 2>/dev/null; done
done <"$ROOT/apps.txt"

if [ -n "$LIVE" ]; then
	note "update: the live site holds one version of each app: the update finds nothing newer, $(cat "$ROOT/v2.txt") stays"
else
	rm -rf "$ROOT/site/suite" && cp -R "$ROOT/suite-v2" "$ROOT/site/suite"
fi
check "update: the registry refreshed" as "appkatalog registry refresh"
V2=$(cat "$ROOT/v2.txt")
while IFS='|' read -r id gui tui wui daemon libs; do
	[ -n "$id" ] || continue
	name=${id#*/}
	[ -d "$H/.appkatalog/apps/$id" ] || { notrun "update $name: not installed"; continue; }
	if [ "$name" = secretvault ]; then
		echo 'ftu gate passphrase, not a secret' >"$ROOT/vault-pass"
		check "update secretvault: a vault made before the update" as "secretvault init --passphrase-file $ROOT/vault-pass"
		check "update secretvault: an item stored in it" as "printf ftu-item-42 | secretvault set --passphrase-file $ROOT/vault-pass ftu-item"
	fi
	as "appkatalog update $id" >/dev/null 2>&1
	active=$H/.appkatalog/apps/$id/.appkatalog/active
	i=0; while [ "$(cat "$active" 2>/dev/null)" != "$V2" ] && [ $i -lt 60 ]; do sleep 1; i=$((i + 1)); done
	[ "$(cat "$active" 2>/dev/null)" = "$V2" ] && ok "update $name: $V2 active" || bad "update $name: active $(cat "$active" 2>/dev/null)"
	if [ "$name" = secretvault ]; then
		as "secretvault lock --all" >/dev/null 2>&1; pkill -f "$H/.appkatalog/.*/secretvaultd( |\$)" 2>/dev/null; sleep 2
		got=$(as "secretvault get --passphrase-file $ROOT/vault-pass ftu-item" 2>&1)
		[ "$got" = ftu-item-42 ] && ok "update secretvault: after the update $V2 opens the vault, the item intact" || bad "update secretvault: the item reads '$(echo "$got" | tail -n 2 | tr '\n' ' ' | cut -c1-200)'"
	fi
done <"$ROOT/apps.txt"

while IFS='|' read -r id gui tui wui daemon libs; do
	[ -n "$id" ] || continue
	name=${id#*/}
	[ -d "$H/.appkatalog/apps/$id" ] || { notrun "uninstall $name: not installed"; continue; }
	if [ "$name" = secretvault ]; then
		check "uninstall secretvault: appkatalog remove (its data not asked for: the UIs' default)" as "appkatalog remove $id"
		[ -d "$H/.data/secretvault/vaults/default" ] && ok "uninstall secretvault: the vault stays (~/.data/secretvault/vaults/default)" || bad "uninstall secretvault: the vault was deleted without --data"
		rm -rf "$H/.data/secretvault" "$H/.config/secretvault"
		note "uninstall secretvault: the kept vault removed by the gate (the person kept it)"
	else
		check "uninstall $name: appkatalog remove --data" as "appkatalog remove $id --data"
	fi
	sleep 2
	left=""
	[ ! -e "$H/.appkatalog/apps/$id" ] || left="$left ~/.appkatalog/apps/$id"
	! pgrep -f "$H/.appkatalog/apps/$id/" >/dev/null || left="$left running-processes"
	[ -z "$left" ] && ok "uninstall $name: nothing left" || bad "uninstall $name: left:$left"
done <"$ROOT/apps.txt"

# start at login on, as the GUI's Startup does (ftu-run startup: the same LaunchAgent, in the
# scratch home's Library; not loaded into launchd), and an older build's own one naming another
# folder (2026-12-03): uninstall takes every one starting App Katalog's GUI
check "uninstall appkatalog: start at login turned on (the GUI's Startup)" as "$ROOT/ftu-run startup $BIN/appkatalog-gui"
mkdir -p "$H/Library/LaunchAgents"
cat >"$H/Library/LaunchAgents/net.appkatalog.old-build.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Label</key><string>net.appkatalog.old-build</string>
<key>ProgramArguments</key><array><string>/Applications/An Old Build/appkatalog-gui</string><string>--start-to-tray</string></array></dict></plist>
PLIST
check "uninstall appkatalog: two start-at-login entries before (the Startup's, an older build's)" sh -c "[ \$(grep -l appkatalog-gui '$H/Library/LaunchAgents/'*.plist 2>/dev/null | wc -l) -ge 2 ]"
check "uninstall appkatalog: appkatalog uninstall" as "appkatalog uninstall"
left=$(grep -l appkatalog-gui "$H/Library/LaunchAgents/"*.plist 2>/dev/null | sed "s|^$H|~|" | tr '\n' ' ')
[ -z "$left" ] && ok "uninstall appkatalog: no start at login left (the Startup's LaunchAgent and an older build's)" || bad "uninstall appkatalog: start at login left: $left"
check "uninstall appkatalog: nothing of it left in the home" sh -c "! ls -A '$H' | grep -q 'appkatalog' && [ ! -e '$H/.appkatalog' ] && [ ! -e '$H/.data/appkatalog' ]"
sleep 2
for p in $(mine); do kill "$p" 2>/dev/null; done
sleep 1
if [ "$MODE" = pkg ]; then
	files=$(pkgutil --only-files --files $PKGID 2>/dev/null | sed 's|^|/|' | tr '\n' ' ')
	check "uninstall appkatalog: its files removed (pkgutil's list of $PKGID, with sudo)" asroot sh -c "rm -f $files"
	check "uninstall appkatalog: its receipt forgotten (pkgutil --forget, with sudo)" asroot /usr/sbin/pkgutil --forget $PKGID
	PW=
	left=""
	for f in $files; do [ ! -e "$f" ] || left="$left $f"; done
	pkgutil --pkgs | grep -qx "$PKGID" && left="$left receipt"
	[ -z "$left" ] && ok "uninstall appkatalog: nothing of the .pkg left (files, receipt)" || bad "uninstall appkatalog: left:$left"
	grep -qs appkatalog "$H/.profile" "$H/.zprofile" "$H/.bash_profile" "$H/.zshrc" && bad "uninstall appkatalog: a PATH line left in the scratch home's profile" || ok "uninstall appkatalog: no PATH line left"
fi
base >"$ROOT/after.txt"
new=$(comm -13 "$ROOT/base.txt" "$ROOT/after.txt" | tr '\n' ' ')
[ -z "$new" ] && ok "leftovers: nothing of App Katalog or the apps outside the scratch folder (LaunchAgents, /Applications, /usr/local/bin, Application Support, launchd)" || bad "leftovers outside the scratch folder: $new"
left=$(mine | wc -l | tr -d ' ')
[ "$left" = 0 ] && ok "leftovers: no process left" || bad "leftovers: $left processes left"
put "done"
