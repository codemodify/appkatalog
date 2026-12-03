#!/bin/sh
# ftu-unix.sh ROOT METHOD: the first-time-user gate's part in a Linux or
# FreeBSD VM, run as root by e2e/ftu/gate.py (the VM offline; a snapshot of
# it restored after). ROOT (/var/tmp/ak-ftu) holds:
#   site/            the downloads site: appkatalog's OS packages and
#                    appkatalog.sh at its root, appkatalog.net's directory at
#                    site/registry/, codemodify.net's registry (App Katalog
#                    and the suite's apps, V1) at site/suite/
#   suite-v2/        the suite registry with V2 too (put in site/suite/ for the update)
#   apps.txt         a line per app: id|gui|tui|wui|daemon|syslibs(0/1)
#   suite-root.pub   the suite registry's root key (public)
#   ftu-run          the Run helper (e2e/ftu/fturun) for this platform
#   xwd2png.py       screenshots
# METHOD: package (App Katalog's OS package by root, then its first start)
# or script (cat appkatalog.sh | sh, the way curl | sh runs it).
#
# It prints a line per check, "ok   <step> <app>: <what>", "FAIL <step>
# <app>: <what>: <why>", "note ..." or "notrun <step> <app>: <why>", into
# ROOT/results.txt as it goes (and stdout), screenshots into ROOT/shots/,
# and ends with "done". The exit code is the number of failures.
set -u
ROOT=$1 METHOD=$2
SITE=file://$ROOT/site
SUITE_URL=$SITE/suite
# gate.py --site-url: the live site; ROOT/live.txt holds its URL, the apps' registry's URL and the
# OS package's name: the package and the script are downloaded from it, nothing of it is in ROOT
LIVE=
if [ -f "$ROOT/live.txt" ]; then
	LIVE=1 SITE=$(sed -n 1p "$ROOT/live.txt") SUITE_URL=$(sed -n 2p "$ROOT/live.txt")
fi
OS=$(uname -s)
RESULTS=$ROOT/results.txt
SHOTS=$ROOT/shots
mkdir -p "$SHOTS"
: >"$RESULTS"
FAILS=0
put() { echo "$*" | tee -a "$RESULTS"; }
ok() { put "ok   $*"; }
bad() { put "FAIL $*"; FAILS=$((FAILS + 1)); }
note() { put "note $*"; }
notrun() { put "notrun $*"; }
check() { # what command...
	what=$1; shift
	if out=$("$@" 2>&1); then ok "$what"; else bad "$what: $(printf '%s' "$out" | tail -n 6 | tr '\n' ' ' | cut -c1-600)"; return 1; fi
}

prefix=/usr
[ "$OS" != FreeBSD ] || prefix=/usr/local
CLI=$prefix/bin/appkatalog
U=ak-ftu
# FreeBSD's base system has no sudo (a package) and the VM is offline: root is the user
command -v sudo >/dev/null 2>&1 || U=root
UHOME=/home/$U
[ "$U" != root ] || UHOME=/root
[ "$U" != root ] || note "setup: no sudo in this VM: the person is root"

PM=dpkg
[ "$OS" != FreeBSD ] || PM=pkg
ARCH=0
if grep -qx 'ID=arch' /etc/os-release 2>/dev/null; then PM=pacman; ARCH=1; fi
installed() {
	case $PM in
	pkg) pkg info -e appkatalog ;;
	pacman) pacman -Q appkatalog >/dev/null 2>&1 ;;
	dpkg) dpkg-query -W -f '${Status}' appkatalog 2>/dev/null | grep -q 'ok installed' ;;
	esac
}
# dpkg_waiting args: dpkg, waiting up to 5 minutes while another holds its lock (Debian's
# unattended-upgrades does after a boot; dpkg itself has no lock timeout)
dpkg_waiting() {
	i=0
	while :; do
		out=$(dpkg "$@" 2>&1) && { printf '%s\n' "$out"; return 0; }
		case $out in *"lock"*) [ $i -lt 60 ] || break; sleep 5; i=$((i + 1)) ;; *) break ;; esac
	done
	printf '%s\n' "$out" >&2
	return 1
}
remove_package() {
	case $PM in
	pkg) pkg delete -y appkatalog ;;
	pacman) pacman -R --noconfirm appkatalog ;;
	dpkg) dpkg_waiting -P appkatalog ;;
	esac
}
install_package() {
	case $PM in
	pkg) pkg add -M "$1" ;;
	pacman) pacman -U --noconfirm -dd "$1" ;; # offline: the GUI's libraries are not in this minimal VM
	dpkg) dpkg_waiting -i "$1" ;;
	esac
}

# ---- the person: a fresh user who may sudo, a login session (systemd's user manager) ----
newuser() {
	[ "$U" != root ] || return 0
	if [ "$OS" = FreeBSD ]; then
		pw useradd "$U" -m -s /bin/sh >/dev/null
		mkdir -p /usr/local/etc/sudoers.d && echo "$U ALL=(ALL) NOPASSWD: ALL" >"/usr/local/etc/sudoers.d/$U"
	else
		useradd -m -s /bin/sh "$U"
		echo "$U ALL=(ALL) NOPASSWD: ALL" >"/etc/sudoers.d/$U" && chmod 440 "/etc/sudoers.d/$U"
		loginctl enable-linger "$U"
		uid=$(id -u "$U")
		i=0
		while [ ! -S "/run/user/$uid/bus" ] && [ $i -lt 30 ]; do sleep 1; i=$((i + 1)); done
	fi
}
DISPLAYNUM=61
XDISPLAY=""
STANDIN=$ROOT/standin
as() { # command: as the person, in a login session's environment (its profile read)
	extra="PATH=$STANDIN:/usr/local/bin:/usr/bin:/bin:/usr/local/sbin:/usr/sbin:/sbin LANG=C.UTF-8 FTU_SHOTS=$SHOTS BROWSER=$STANDIN/xdg-open ${XDISPLAY:+DISPLAY=$XDISPLAY} ${TERMINAL_STANDIN:+TERMINAL=$TERMINAL_STANDIN}"
	if [ "$U" = root ]; then
		env -i HOME=/root USER=root LOGNAME=root SHELL=/bin/sh TMPDIR=/tmp $extra sh -c ". /etc/profile >/dev/null 2>&1; [ ! -f ~/.profile ] || . ~/.profile >/dev/null 2>&1; export PATH=$STANDIN:\$PATH; $1"
	elif [ "$OS" = FreeBSD ]; then
		su -l "$U" -c "env $extra sh -c '. ~/.profile >/dev/null 2>&1; export PATH=$STANDIN:\$PATH; $1'"
	else
		uid=$(id -u "$U")
		runuser -u "$U" -- env -i HOME="$UHOME" USER="$U" LOGNAME="$U" SHELL=/bin/sh TMPDIR=/tmp \
			XDG_RUNTIME_DIR="/run/user/$uid" DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$uid/bus" \
			${APPKATALOG_NO_DEPS:+APPKATALOG_NO_DEPS=1} $extra \
			sh -c ". /etc/profile >/dev/null 2>&1; [ ! -f ~/.profile ] || . ~/.profile >/dev/null 2>&1; export PATH=$STANDIN:\$PATH; $1"
	fi
}
modeowner() { # path: its permission bits and owner
	if [ "$OS" = FreeBSD ]; then stat -f '%Lp %Su' "$1"; else stat -c '%a %U' "$1"; fi
}
openpage() { # path: the page webui's open hands the browser with sign-in on (the signed link on no
	# command line): a file of the person's alone, in a folder of theirs alone, sending the browser on
	# to the WUI's signed link on the loopback interface; signed is set to that link
	page=$1 folder=$(dirname "$1")
	if [ -L "$page" ] || [ ! -f "$page" ]; then bad "run $name: Run (Web) opened $page, not a file"; return; fi
	if [ "$(modeowner "$page")" = "600 $U" ] && [ "$(modeowner "$folder")" = "700 $U" ]; then
		ok "run $name: the browser got a page only the person may read ($page: 600, its folder 700, theirs)"
	else bad "run $name: the page the browser got is not the person's alone ($page: $(modeowner "$page"), its folder $(modeowner "$folder"))"; fi
	signed=$(cat "/tmp/ftu-opened-link-$(id -u "$U")" 2>/dev/null)
	rm -f "/tmp/ftu-opened-link-$(id -u "$U")"
	case $signed in
	http://127.0.0.1:*\?* | http://localhost:*\?* | http://\[::1\]:*\?*)
		if grep -q 'name=referrer content=no-referrer' "$page"; then ok "run $name: the page sends the browser on to the WUI's signed link (loopback), without a referrer"
		else bad "run $name: the page sends the browser on with a referrer"; fi ;;
	*) bad "run $name: the page sends the browser to no signed loopback link: $(echo "$signed" | sed -E 's|^([A-Za-z]+://[^/?#]*).*|\1|' | cut -c1-80)"; signed="" ;;
	esac
}
upids() { # pattern: the person's processes whose command line matches
	pgrep -u "$U" -f "$1" 2>/dev/null
}
pattern() { # a,b: a command line running a or b (the program's file, or its shim's command name):
	# its first word, never an argument (gnome-terminal --wait -- .../app-tui is not app-tui running)
	echo "^[^ ]*/($(printf %s "$1" | tr , '|'))( |\$)"
}
named() { # a,b: the person's processes running one of them
	upids "$(pattern "$1")"
}
gone() { # pattern seconds: true once no process of the person matches
	i=0
	while upids "$1" >/dev/null && [ $i -lt "$2" ]; do sleep 1; i=$((i + 1)); done
	! upids "$1" >/dev/null
}

# ---- stand-ins: the browser the WUI's open asks for (xdg-open), a terminal where the VM has none ----
mkdir -p "$STANDIN"
cat >"$STANDIN/xdg-open" <<EOF
#!/bin/sh
# the browser, for the gate: what the WUI opens recorded (an address, or a local page, webui's
# open page with sign-in on), and its page shot by Chromium where there is one
echo "\$1" >>"$ROOT/opened.txt"
n=\$(wc -l <"$ROOT/opened.txt" | tr -d ' ')
link=\$1
case \$1 in
/* | file://*) # the open page: the link it sends the browser on to (its meta refresh), kept for the gate's replay
	link=\$(sed -n 's/.*http-equiv=refresh content="0;url=\([^"]*\)".*/\1/p' "\${1#file://}" | sed 's/&amp;/\&/g' | head -n 1)
	(umask 077; echo "\$link" >/tmp/ftu-opened-link-\$(id -u)) ;;
esac
for b in chromium chromium-browser; do
	if command -v \$b >/dev/null 2>&1; then
		\$b --headless=new --no-sandbox --disable-gpu --no-first-run --user-data-dir=/tmp/ftu-chromium-\$(id -u) \
			--window-size=1366,768 --virtual-time-budget=4000 --screenshot="$SHOTS/browser-\$n.png" "\$1" >/dev/null 2>&1
		exit 0
	fi
done
# no browser: the link fetched as the browser would (curl does not follow a page's meta refresh: the link itself)
curl -fsS -o /dev/null -c /tmp/ftu-cookies-\$(id -u) -b /tmp/ftu-cookies-\$(id -u) -L "\$link" >>"$ROOT/opened.txt" 2>&1 || echo "fetch failed: \$1" >>"$ROOT/opened.txt"
EOF
chmod 755 "$STANDIN/xdg-open"
TERMINAL_STANDIN=""
if ! command -v xterm >/dev/null 2>&1; then
	# no terminal emulator in this VM: a stand-in that runs the program in a pty
	# (script(1)) for 6 s and keeps its screen, said as a note
	cat >"$STANDIN/ftu-terminal" <<EOF
#!/bin/sh
# ftu-terminal -e PROGRAM ARGS: the program in a pseudo-terminal for 6 s, its first screens kept
[ "\$1" = -e ] && shift
n=\$(date +%s)
if [ "\$(uname -s)" = FreeBSD ]; then
	sleep 10 | TERM=xterm-256color script -q -t 0 "$SHOTS/terminal-\$n.txt" "\$@" >/dev/null 2>&1 &
else
	sleep 10 | TERM=xterm-256color script -q -f -c "\$*" "$SHOTS/terminal-\$n.txt" >/dev/null 2>&1 &
fi
p=\$!
sleep 6
kill \$p 2>/dev/null
EOF
	chmod 755 "$STANDIN/ftu-terminal"
	TERMINAL_STANDIN=$STANDIN/ftu-terminal
fi
chmod -R a+rX "$ROOT"
chmod 1777 "$SHOTS"

shot() { # name: the X screen as a PNG
	[ -n "$XDISPLAY" ] && [ $XWIN = 1 ] || return 0
	DISPLAY=$XDISPLAY xwd -root -silent >/tmp/ftu.xwd 2>/dev/null && python3 -I "$ROOT/xwd2png.py" /tmp/ftu.xwd "$SHOTS/$1.png" 2>/dev/null
	rm -f /tmp/ftu.xwd
}
windows() { # the X screen's named top-level windows
	DISPLAY=$XDISPLAY xwininfo -root -tree 2>/dev/null | grep -o '"[^"]*"' | grep -v '"Openbox\|"has no name' | sort -u
}

window_of() { # a,b: the title of a visible window of the person's process running a or b (xdotool), else ""
	for p in $(named "$1"); do
		for w in $(DISPLAY=$XDISPLAY xdotool search --onlyvisible --pid "$p" 2>/dev/null); do
			t=$(DISPLAY=$XDISPLAY xdotool getwindowname "$w" 2>/dev/null)
			echo "${t:-(untitled)}"
			return 0
		done
	done
}

# ---- the baseline: what the system and a fresh person's home hold before ----
scan() { # file
	{
		find / -xdev \( -path /proc -o -path /sys -o -path /dev -o -path /run -o -path /tmp -o -path /var/tmp -o -path /var/log \
			-o -path /var/cache -o -path /var/lib/apt -o -path /var/lib/dpkg -o -path /var/lib/pacman -o -path /var/db/pkg \
			-o -path /var/lib/systemd -o -path /var/db/freebsd-update -o -path "$ROOT" -o -path /root/.cache -o -path /var/mail \
			-o -path /var/spool/mail -o -path /var/db/entropy \) -prune -o -print 2>/dev/null
		crontab -u "$U" -l 2>/dev/null | sed 's/^/crontab: /'
	} | sort >"$1"
}

# other people an earlier round left in this VM (their lingering sessions would
# start their own App Katalog when its package comes): ended for this round
for other in $(ls /home 2>/dev/null); do
	case $other in ak-ftu) ;; ak-*)
		loginctl disable-linger "$other" 2>/dev/null; loginctl terminate-user "$other" 2>/dev/null
		pkill -KILL -u "$other" 2>/dev/null
		note "setup: $other (an earlier round's user) ended for this round" ;;
	esac
done
packages() { # the system's installed packages, "name version" a line (a package upgraded counts as changed)
	case $PM in
	dpkg) dpkg-query -W -f '${Package} ${Version}\n' ;;
	pacman) pacman -Q ;;
	pkg) pkg query '%n %v' ;;
	esac 2>/dev/null | sort
}
package_files() { # name: its files
	case $PM in
	dpkg) dpkg -L "$1" ;;
	pacman) pacman -Qlq "$1" ;;
	pkg) pkg info -l "$1" | sed -n 's/^[[:space:]]*\(\/.*\)/\1/p' ;;
	esac 2>/dev/null
}
if [ "$U" = root ]; then
	# root is the person here (no sudo): an earlier round's App Katalog of root's
	# (a self-updated copy, a branded edition, its crontab line) taken away first
	pkill -f '/root/\.appkatalog/' 2>/dev/null; pkill -x appkatalogd 2>/dev/null
	if crontab -l 2>/dev/null | grep -q appkatalog; then
		crontab -l 2>/dev/null | grep -v appkatalog | crontab - 2>/dev/null
		note "setup: an earlier round's App Katalog of root's taken away (its crontab line, folders)"
	fi
	rm -rf /root/.appkatalog /root/.data/appkatalog /root/.data/appkatalog-gui* /root/.config/appkatalog
fi
newuser
# the person's web browser is the stand-in: webui's open page goes to the https handler (system-open's
# WebPage, R420: the x-scheme-handler/https desktop entry, else $BROWSER), never through xdg-open; its
# entry in the system's folder (XDG_DATA_DIRS' /usr/local/share), so that the person's applications
# folder stays App Katalog's alone (a mimeinfo.cache made for the stand-in would stay after it)
mkdir -p /usr/local/share/applications "$UHOME/.config"
printf '[Desktop Entry]\nType=Application\nName=ftu browser\nExec=%s %%u\nMimeType=x-scheme-handler/http;x-scheme-handler/https;\n' \
	"$STANDIN/xdg-open" >/usr/local/share/applications/ftu-browser.desktop
printf '[Default Applications]\nx-scheme-handler/http=ftu-browser.desktop\nx-scheme-handler/https=ftu-browser.desktop\n' >"$UHOME/.config/mimeapps.list"
[ "$U" = root ] || chown -R "$U" "$UHOME/.config"
packages >"$ROOT/packages-before.txt"
scan "$ROOT/base.txt"
# the CEF the system has before App Katalog (desk's image keeps the framework's development CEF)
find / -xdev \( -path /proc -o -path "$ROOT" \) -prune -o -name libcef.so -print 2>/dev/null >"$ROOT/cefs-before.txt"
[ ! -s "$ROOT/cefs-before.txt" ] || note "cef: the system had CEF before (not App Katalog's, left out of the counts): $(tr '\n' ' ' <"$ROOT/cefs-before.txt")"
echo /nonexistent >>"$ROOT/cefs-before.txt"

# a display where the VM has one (desk: Xvfb, openbox)
XWIN=0
command -v xwininfo >/dev/null 2>&1 && XWIN=1
if command -v Xvfb >/dev/null 2>&1; then
	rm -f /tmp/.X$DISPLAYNUM-lock
	mkdir -p /tmp/.X11-unix && chmod 1777 /tmp/.X11-unix
	as "nohup Xvfb :$DISPLAYNUM -screen 0 1366x768x24 -nolisten tcp >/tmp/ftu-xvfb.log 2>&1 &"
	sleep 2
	XDISPLAY=:$DISPLAYNUM
	if command -v openbox >/dev/null 2>&1; then as "nohup openbox >/tmp/ftu-openbox.log 2>&1 &"; sleep 1; fi
	# as an X session does (Debian's Xsession.d/95dbus_update-activation-env): the display told to the
	# session bus's activations and the user's systemd, or what they start (gnome-terminal-server,
	# Run's Terminal on desk) cannot open it
	if command -v dbus-update-activation-environment >/dev/null 2>&1 && [ "$U" != root ]; then
		as "dbus-update-activation-environment --systemd DISPLAY" >/dev/null 2>&1 &&
			note "display: told to the session bus and the user's systemd (as an X session does)"
	fi
	note "display: Xvfb :$DISPLAYNUM 1366x768$(command -v openbox >/dev/null 2>&1 && echo ', openbox')$([ $XWIN = 1 ] || echo ' (no xwininfo or xwd: windows not listed, no pictures)')"
else
	note "display: none in this VM (no Xvfb): the GUIs' windows are not seen; their programs' start is checked"
fi
[ -z "$TERMINAL_STANDIN" ] || note "terminal: no terminal emulator in this VM: Run's Terminal goes to a stand-in (script(1) in a pty, its screen kept)"

# ---- 1. App Katalog installed the way a person would ----
GET="curl -fsSL"
command -v curl >/dev/null 2>&1 || GET="fetch -q -o -" # FreeBSD's base system
if [ -n "$LIVE" ]; then
	mkdir -p "$ROOT/site"
	for f in $(sed -n 3p "$ROOT/live.txt") appkatalog.sh; do
		check "download $f from $SITE/" sh -c "$GET '$SITE/$f' >'$ROOT/site/$f'"
	done
fi
PKGFILE=$(ls "$ROOT"/site/appkatalog-*-amd64.deb "$ROOT"/site/appkatalog-*-amd64.pkg.tar.zst "$ROOT"/site/appkatalog-freebsd-amd64.pkg 2>/dev/null |
	grep -v '[0-9]\{4\}\.[0-9][0-9]\.' | head -n 1)
[ $ARCH = 0 ] || export APPKATALOG_NO_DEPS=1
if [ "$METHOD" = package ]; then
	if [ -z "$PKGFILE" ]; then bad "install appkatalog: no package in the site"; else
		check "install appkatalog: the OS package as root ($PM: $(basename "$PKGFILE"))" install_package "$PKGFILE"
	fi
	if [ -n "$XDISPLAY" ] && [ $XWIN = 1 ] && [ -x "$prefix/bin/appkatalog-gui" ]; then
		as "nohup appkatalog-gui >/tmp/ftu-akgui.log 2>&1 &"
		i=0
		# the fat GUI's first start fetches its web engine first (spec 2.5: CEF, the shared runtime)
		while ! windows | grep -q 'App Katalog' && [ $i -lt 600 ]; do sleep 1; i=$((i + 1)); done
		if windows | grep -q 'App Katalog'; then ok "install appkatalog: its first start (the GUI from the menu): the window App Katalog after $i s$(grep -q 'getting its web engine' /tmp/ftu-akgui.log 2>/dev/null && echo ', its web engine (CEF) fetched first')"; else
			bad "install appkatalog: its first start: no App Katalog window in 600 s: $(windows | tr '\n' ' ' | cut -c1-200) $(tail -n 5 /tmp/ftu-akgui.log | tr '\n' ' ' | cut -c1-300)"
		fi
		sleep 3
		shot "appkatalog-first-start"
	else
		note "install appkatalog: no GUI here ($( [ -n "$XDISPLAY" ] && echo "no $prefix/bin/appkatalog-gui" || echo "no display")): appkatalog setup run instead, as the package's readme says"
		check "install appkatalog: appkatalog setup (the first run)" as "appkatalog setup"
	fi
elif [ -n "$LIVE" ]; then
	check "install appkatalog: $GET $SITE/appkatalog.sh | sh" as "$GET $SITE/appkatalog.sh | sh"
else
	check "install appkatalog: cat appkatalog.sh | sh (as curl | sh), pointed at the local site" \
		as "cat $ROOT/site/appkatalog.sh | APPKATALOG_BASE=$SITE/ sh"
fi
check "install appkatalog: the package is installed" installed
check "install appkatalog: appkatalog --version" as "appkatalog --version"
check "install appkatalog: the daemon answers (appkatalog daemon status)" as "appkatalog daemon status"
check "install appkatalog: a new login finds the apps' folder on PATH" as "echo \$PATH | tr : '\n' | grep -qx '$UHOME/.appkatalog/bin'"
# a new terminal window (Konsole, GNOME Terminal): a non-login interactive bash, which reads
# ~/.bashrc only (the owner's laptop, 2026-12-03); bash's own, where the system has bash
if [ "$OS" = Linux ] && command -v bash >/dev/null 2>&1; then
	got=$(su "$U" -s /bin/sh -c "cd && env -i HOME=$UHOME USER=$U LOGNAME=$U TERM=dumb PATH=/usr/local/bin:/usr/bin:/bin bash -i -c 'printf \"%s\\n\" \"\$PATH\"'" 2>/dev/null | tail -n 1)
	case ":$got:" in
	*":$UHOME/.appkatalog/bin:"*) ok "install appkatalog: a new terminal (bash -i, not a login: ~/.bashrc) finds the apps' folder on PATH" ;;
	*) bad "install appkatalog: a new terminal (bash -i, not a login) has no ~/.appkatalog/bin on PATH: '$got' (~/.bashrc: $([ -f "$UHOME/.bashrc" ] && echo there || echo none))" ;;
	esac
else
	note "install appkatalog: no bash here: the new-terminal check (bash -i) not run"
fi
if [ "$METHOD" = package ]; then
	# the person adds the suite's registry in Settings (its URL and key, the publisher's page gives them); here by the CLI
	:
fi
# nothing added by hand: the edition's own registry (baked in) lists codemodify.net's in its directory (spec 2.4)
i=0
until as "appkatalog registry list" 2>/dev/null | grep -q "codemodify.net.*listed by" || [ $i -ge 90 ]; do
	[ $((i % 30)) != 15 ] || as "appkatalog registry refresh" >/dev/null 2>&1
	sleep 2; i=$((i + 2))
done
if as "appkatalog registry list" 2>/dev/null | grep -q "codemodify.net.*listed by"; then
	ok "registry: a fresh App Katalog has codemodify.net's registry through appkatalog.net's directory ($(as "appkatalog registry list" | grep codemodify.net | tr -s ' ' | cut -c1-120))"
else
	bad "registry: codemodify.net's registry not listed through the directory in 90 s: $(as "appkatalog registry list" 2>&1 | tr '\n' ' ' | cut -c1-300)"
	check "registry: the suite registry added by hand instead (as Settings' Add does)" as "appkatalog registry add $SUITE_URL/ --key $(cat "$ROOT/suite-root.pub")"
fi
check "registry: the suite's apps are found (appkatalog search hello world: the merged search)" as "appkatalog list | grep -q codemodify.net/"
# App Katalog's own things are not apps of its list (the owner, 2026-12-03): no appkatalog.net
# entry (App Katalog, its runtime), no built-in registry among the person's; About (self) has its version
n=$(as "appkatalog list" 2>/dev/null | grep -c '^appkatalog\.net/')
[ "$n" = 0 ] && ok "own: appkatalog list shows nothing of appkatalog.net (App Katalog, its runtime)" || bad "own: appkatalog list shows $n appkatalog.net entries: $(as 'appkatalog list' | grep '^appkatalog\.net/' | cut -c1-80 | tr '\n' ' ')"
as "appkatalog registry list" 2>/dev/null | grep -q ' appkatalog\.net ' && bad "own: appkatalog registry list shows appkatalog.net" || ok "own: appkatalog registry list does not show appkatalog.net"
as "appkatalog registry list --all" 2>/dev/null | grep -q 'appkatalog\.net.*built in' && ok "own: registry list --all shows it built in" || bad "own: registry list --all: $(as 'appkatalog registry list --all' 2>&1 | grep appkatalog | cut -c1-120)"
akv=$(as "appkatalog --version" 2>/dev/null | awk '{print $NF}')
selfv=$(as "appkatalog self" 2>/dev/null | sed -n 's/^version *//p')
[ -n "$selfv" ] && [ "$selfv" = "$akv" ] && ok "own: appkatalog self (About) says App Katalog $selfv ($(as 'appkatalog self' | sed -n 's/^update *//p'))" || bad "own: appkatalog self says '$selfv', appkatalog --version '$akv'"

# ---- 1b. the shared CEF (spec 2.5): App Katalog's fat GUI ships without CEF, one CEF on the machine ----
cefs() { # the CEF libraries on the machine, but the gate's own files and those the system had before
	# (desk's image keeps the framework's development CEF: /opt/gfcef, desktop-web-fat.py's run folder)
	find / -xdev \( -path /proc -o -path "$ROOT" \) -prune -o -name libcef.so -print 2>/dev/null | grep -vxF -f "$ROOT/cefs-before.txt"
}
# a runtime is never an app of the list (the owner, 2026-12-03): the CLI's info and self show it
cef_installed() { as "appkatalog info $CEF_APP" 2>/dev/null | grep -Eq '  installed [0-9]'; }
cef_text() { as "appkatalog info $CEF_APP" 2>/dev/null | grep -E '^(latest|runtime) ' | tr -s ' ' | tr '\n' ' ' | cut -c1-200; }
maps_cef() { # pattern: a process of the person matching it maps the shared runtime's libcef.so
	for p in $(upids "$1"); do grep -q "/\.appkatalog/apps/$CEF_APP/[^/]*/libcef\.so" "/proc/$p/maps" 2>/dev/null && return 0; done
	return 1
}
if [ -f "$ROOT/fattest.txt" ] && [ -n "${APPKATALOG_NO_DEPS:-}" ]; then
	# the package installed without its dependencies (Arch here: pacman -dd, this minimal VM has no
	# display and no GUI libraries): CEF's system libraries are not on the system, so App Katalog
	# installs no runtime and a fat app is refused with the command that installs them (spec 2.5)
	FAT_APP=$(sed -n 1p "$ROOT/fattest.txt") CEF_APP=$(sed -n 2p "$ROOT/fattest.txt")
	want="sudo apt install"
	case $PM in pacman) want="sudo pacman -S" ;; pkg) want="sudo pkg install" ;; esac
	if cef_installed; then bad "cef: the CEF runtime installed though its system libraries are missing"
	else ok "cef: no CEF runtime installed: its system libraries are not on this system (the package installed without its dependencies)"; fi
	as "appkatalog registry add file://$ROOT/fattest/ --key $(cat "$ROOT/fattest-root.pub")" >/dev/null 2>&1
	if out=$(as "appkatalog install $FAT_APP" 2>&1); then bad "cef: $FAT_APP installed without CEF's system libraries"
	else
		case $out in
		*"$want "*) ok "cef: $FAT_APP refused, the command that installs CEF's libraries named ($(echo "$out" | grep -o "$want [^.]*" | head -n 1 | cut -c1-120)...)" ;;
		*) bad "cef: $FAT_APP refused without '$want': $(echo "$out" | tail -n 3 | tr '\n' ' ' | cut -c1-500)" ;;
		esac
	fi
	as "appkatalog registry remove fat.test" >/dev/null 2>&1
	notrun "cef: the shared runtime's steps: CEF's system libraries are not on this system (no display, the package's dependencies left out)"
elif [ -f "$ROOT/fattest.txt" ]; then
	FAT_APP=$(sed -n 1p "$ROOT/fattest.txt") CEF_APP=$(sed -n 2p "$ROOT/fattest.txt")
	CEFPLACE=$UHOME/.local/lib/desktop-web/cef
	i=0
	until cef_installed || [ $i -ge 600 ]; do sleep 5; i=$((i + 5)); done
	if cef_installed; then
		ok "cef: the CEF runtime installed for App Katalog's GUI, nothing by hand ($(cef_text))"
		as "appkatalog list" 2>/dev/null | grep -q "^$CEF_APP " && bad "cef: the runtime is listed as an app" || ok "cef: the runtime is not listed as an app (appkatalog list)"
		as "appkatalog self" 2>/dev/null | grep -q "^runtime .*used by App Katalog" && ok "cef: About shows it ($(as "appkatalog self" | grep '^runtime' | tr -s ' ' | cut -c1-120))" || bad "cef: appkatalog self shows no runtime: $(as 'appkatalog self' 2>&1 | tr '\n' ' ' | cut -c1-200)"
	else
		bad "cef: no CEF runtime ($CEF_APP) installed in 10 minutes: $(cef_text)"
	fi
	api=$(ls "$CEFPLACE" 2>/dev/null | head -n 1)
	target=$(readlink "$CEFPLACE/$api" 2>/dev/null)
	case $target in
	"$UHOME/.appkatalog/apps/$CEF_APP/"*) ok "cef: shown where fat apps look, ~/.local/lib/desktop-web/cef/$api -> ${target#$UHOME/}" ;;
	*) bad "cef: ~/.local/lib/desktop-web/cef/${api:-?} is '${target:-nothing}', not the runtime's folder" ;;
	esac
	n=$(cefs | wc -l | tr -d ' ')
	if [ "$n" = 1 ] && cefs | grep -q "^$UHOME/.appkatalog/apps/$CEF_APP/"; then ok "cef: one libcef.so on the machine, the runtime's (App Katalog's package carries none)"
	else bad "cef: $n libcef.so on the machine: $(cefs | sed "s|^$UHOME|~|" | tr '\n' ' ' | cut -c1-300)"; fi
	if [ -n "$XDISPLAY" ] && [ $XWIN = 1 ]; then
		if ! windows | grep -q 'App Katalog'; then
			as "nohup appkatalog-gui >/tmp/ftu-akgui.log 2>&1 &"
			i=0
			while ! windows | grep -q 'App Katalog' && [ $i -lt 120 ]; do sleep 1; i=$((i + 1)); done
		fi
		i=0
		while ! maps_cef appkatalog-gui && [ $i -lt 30 ]; do sleep 1; i=$((i + 1)); done
		if windows | grep -q 'App Katalog' && maps_cef appkatalog-gui; then ok "cef: App Katalog's GUI runs on the shared CEF (its window; libcef.so mapped from ~/.appkatalog/apps/$CEF_APP/)"
		else bad "cef: App Katalog's GUI does not run on the shared CEF: windows $(windows | tr '\n' ' ' | cut -c1-120), $(tail -n 4 /tmp/ftu-akgui.log 2>/dev/null | tr '\n' ' ' | cut -c1-300)"; fi
	else
		notrun "cef: App Katalog's GUI on the shared CEF: no display in this VM"
	fi
	check "cef: the second fat app's registry added (fat.test, the gate's own)" as "appkatalog registry add file://$ROOT/fattest/ --key $(cat "$ROOT/fattest-root.pub")"
	jobs_before=$(cef_installed && echo 1 || echo 0)
	check "cef: $FAT_APP installed (a fat app shipped without CEF, needing it)" as "appkatalog install $FAT_APP"
	n=$(cefs | wc -l | tr -d ' ')
	if [ "$n" = 1 ] && [ "$jobs_before" = 1 ]; then ok "cef: $FAT_APP reuses it, no second copy (one libcef.so on the machine)"
	else bad "cef: after $FAT_APP, $n libcef.so on the machine: $(cefs | sed "s|^$UHOME|~|" | tr '\n' ' ' | cut -c1-300)"; fi
	if as "appkatalog info $FAT_APP" 2>/dev/null | grep -q "^needs .*CEF"; then ok "cef: $FAT_APP's details say what it needs ($(as "appkatalog info $FAT_APP" | grep '^needs' | cut -c1-120))"
	else bad "cef: appkatalog info $FAT_APP says nothing of CEF"; fi
	if [ -n "$XDISPLAY" ] && [ $XWIN = 1 ]; then
		as "$ROOT/ftu-run $FAT_APP gui" >/dev/null 2>&1
		i=0
		while ! { windows | grep -q 'Fat Hello' && maps_cef fat-hello; } && [ $i -lt 60 ]; do sleep 1; i=$((i + 1)); done
		if windows | grep -q 'Fat Hello' && maps_cef fat-hello; then ok "cef: $FAT_APP's window shows, on the same CEF (libcef.so mapped from ~/.appkatalog/apps/$CEF_APP/)"
		else bad "cef: $FAT_APP: window $(windows | grep -c 'Fat Hello'), its CEF $(maps_cef fat-hello && echo shared || echo 'not the shared one')"; fi
		shot "cef-fat-hello"
		pkill -u "$U" -f fat-hello 2>/dev/null
		sleep 2
	else
		notrun "cef: $FAT_APP's window: no display in this VM"
	fi
	check "cef: $FAT_APP removed (with its data: its desktop-web profile)" as "appkatalog remove $FAT_APP --data"
	if as "appkatalog info $CEF_APP" 2>/dev/null | grep -q "^runtime .*needed by App Katalog" && [ -n "$(cefs)" ]; then
		ok "cef: the runtime stays, App Katalog's GUI needs it ($(cef_text))"
	else bad "cef: the runtime after $FAT_APP's removal: $(cef_text)"; fi
	if out=$(as "appkatalog remove $CEF_APP" 2>&1); then bad "cef: removing the runtime App Katalog's GUI needs was not refused"
	else ok "cef: removing it by hand is refused ($(echo "$out" | tail -n 1 | cut -c1-160))"; fi
	as "appkatalog registry remove fat.test" >/dev/null 2>&1
else
	note "cef: no fat GUI on this system (thin): the shared CEF is Linux amd64's"
fi

# ---- 2. each app: install, Run (GUI and daemon), Terminal, Browser, system libraries ----
version_step() { # id program...: each program installed says the version installed (v1.txt) to --version
	vid=$1; shift
	want=$(cat "$ROOT/v1.txt"); vdir=$UHOME/.appkatalog/apps/$vid/$want/bin
	for p in "$@"; do
		p=${p%%,*}; [ -n "$p" ] || continue
		got=$(as "$vdir/$p --version" 2>&1 | head -n 1)
		case $got in *"$want"*) ok "version ${vid#*/}: $p --version: $got" ;; *) bad "version ${vid#*/}: $p --version says '$got', want $want" ;; esac
	done
}
app_step() { # id gui tui wui daemon libs
	id=$1 gui=$2 tui=$3 wui=$4 daemon=$5 libs=$6
	name=${id#*/}
	if [ "$libs" = 1 ]; then
		libs_step "$id" || return
	else
		check "install $name" as "appkatalog install $id"
	fi
	[ -d "$UHOME/.appkatalog/apps/$id" ] || { bad "install $name: no ~/.appkatalog/apps/$id"; return; }
	version_step "$id" "$daemon" "$tui" "$gui"
	# Run: the GUI, and its daemon with it
	if out=$(as "$ROOT/ftu-run $id gui" 2>&1); then
		ok "run $name: Run (Desktop) starts $gui ($(echo "$out" | head -n 1))"
	else
		bad "run $name: Run (Desktop): $(echo "$out" | tail -n 3 | tr '\n' ' ')"
	fi
	i=0
	while ! named "$gui" >/dev/null && [ $i -lt 10 ]; do sleep 1; i=$((i + 1)); done
	sleep 6
	if named "$gui" >/dev/null; then ok "run $name: $gui is running after 6 s"
	elif [ -z "$XDISPLAY" ]; then notrun "run $name: $gui ended: no display in this VM (a GUI needs one)"
	else bad "run $name: $gui is not running 6 s after Run"; fi
	if [ -n "$XDISPLAY" ] && [ $XWIN = 1 ]; then
		i=0 title=""
		while [ -z "$title" ] && [ $i -lt 20 ]; do title=$(window_of "$gui"); [ -n "$title" ] || sleep 1; i=$((i + 1)); done
		if [ -n "$title" ]; then ok "run $name: its window shows ($title)"; else bad "run $name: no window of $gui in 20 s"; fi
		shot "$name-1-gui"
	fi
	if [ -n "$daemon" ]; then
		i=0
		while ! named "$daemon" >/dev/null && [ $i -lt 20 ]; do sleep 1; i=$((i + 1)); done
		if named "$daemon" >/dev/null; then ok "run $name: its daemon $daemon started with the GUI"
		elif [ -z "$XDISPLAY" ]; then notrun "run $name: its daemon with the GUI: no display, no GUI here (the Terminal and Browser entries start it below)"
		else bad "run $name: no $daemon running with the GUI"; fi
	fi
	if [ "$name" = commander ]; then
		i=0
		while ! upids "/commander-plugins( |\$)" >/dev/null && [ $i -lt 15 ]; do sleep 1; i=$((i + 1)); done
		# ps, not pgrep -a: FreeBSD's -a adds ancestors, it prints no arguments
		sources=$(ps -U "$U" -o args= 2>/dev/null | grep -E "/commander-plugins( |\$)" | awk '{print $2}' | sort -u | tr '\n' ' ')
		if echo "$sources" | grep -qw zip; then ok "run commander: its archive and remote sources run (commander-plugins by name: $sources)"
		else bad "run commander: no commander-plugins sources running (seen: '$sources')"; fi
	fi
	# Run's Terminal
	if [ -n "$tui" ]; then
		if out=$(as "$ROOT/ftu-run $id tui" 2>&1); then ok "run $name: Run (Terminal) opens $tui in a terminal ($(echo "$out" | sed -n 2p))"; else
			bad "run $name: Run (Terminal): $(echo "$out" | tail -n 3 | tr '\n' ' ')"
		fi
		i=0
		while ! named "$tui" >/dev/null && [ $i -lt 10 ]; do sleep 1; i=$((i + 1)); done
		if [ -n "$TERMINAL_STANDIN" ]; then
			sleep 7
			last=$(ls -t "$SHOTS"/terminal-*.txt 2>/dev/null | head -n 1)
			if [ -n "$last" ] && [ "$(wc -c <"$last")" -gt 200 ]; then
				mv "$last" "$SHOTS/$name-2-tui.txt"
				ok "run $name: $tui drew its screen in the terminal ($(wc -c <"$SHOTS/$name-2-tui.txt" | tr -d ' ') bytes)"
			else
				bad "run $name: $tui drew nothing in the terminal in 6 s"
			fi
		else
			sleep 4
			# (the TUI itself, by its command line's first word: on desk, gnome-terminal's waiting client
			# names it too; handover, "The desk TUI flake")
			if named "$tui" >/dev/null; then ok "run $name: $tui is running in its terminal"; else
				bad "run $name: $tui is not running 4 s after Run (Terminal)"
			fi
			shot "$name-2-tui"
		fi
	fi
	# Run's Browser
	if [ -n "$wui" ]; then
		: >"$ROOT/opened.txt"; chmod 666 "$ROOT/opened.txt"; rm -f "$SHOTS"/browser-*.png
		if out=$(as "$ROOT/ftu-run $id wui" 2>&1); then ok "run $name: Run (Web) ($(echo "$out" | sed -n 2p))"; else
			bad "run $name: Run (Web): $(echo "$out" | tail -n 3 | tr '\n' ' ' | cut -c1-400)"
		fi
		i=0
		while [ ! -s "$ROOT/opened.txt" ] && [ $i -lt 15 ]; do sleep 1; i=$((i + 1)); done
		link=$(head -n 1 "$ROOT/opened.txt" 2>/dev/null)
		signed=""
		case $link in
		http://127.0.0.1:* | http://localhost:* | http://\[::1\]:*) ok "run $name: the browser got the WUI's address (loopback)" ;;
		/* | file://*) openpage "${link#file://}" ;;
		"") bad "run $name: Run (Web) opened no link in 15 s" ;;
		*) bad "run $name: Run (Web) opened an unexpected link (not loopback): $(echo "$link" | sed -E 's|^([A-Za-z]+://[^/?#]*).*|\1|' | cut -c1-80) (its scheme and host)" ;;
		esac
		i=0
		while [ ! -f "$SHOTS/browser-1.png" ] && command -v chromium >/dev/null 2>&1 && [ $i -lt 40 ]; do sleep 1; i=$((i + 1)); done
		sleep 1
		if [ -f "$SHOTS/browser-1.png" ]; then
			mv "$SHOTS/browser-1.png" "$SHOTS/$name-3-wui.png"
			size=$(wc -c <"$SHOTS/$name-3-wui.png" | tr -d ' ')
			if [ "$size" -gt 8000 ]; then ok "run $name: the page shows in Chromium (screenshot $size bytes)"; else bad "run $name: the page is blank in Chromium ($size bytes)"; fi
		elif grep -q 'fetch failed' "$ROOT/opened.txt"; then bad "run $name: the WUI's page did not answer the link"
		else note "run $name: no browser in this VM: the link answered (curl)"; fi
		if [ -n "$signed" ]; then
			# the browser took the signed link: good once, a second use is refused
			code=$(curl -s -o /dev/null -w '%{http_code}' "$signed" 2>/dev/null)
			case $code in
			401 | 403) ok "run $name: the browser signed in with the link, and only once: the link used again is refused (HTTP $code)" ;;
			*) bad "run $name: the signed link used again answers HTTP $code: the browser never signed in with it" ;;
			esac
			# every command line, the link's query looked for in the shell (a grep given it would be one)
			args=$(ps -ax -o args= 2>/dev/null)
			case $args in
			*"${signed#*\?}"*) bad "run $name: the signed link is on a command line" ;;
			*) ok "run $name: the signed link is on no command line" ;;
			esac
		fi
		if named "$wui" >/dev/null; then ok "run $name: $wui is serving"; else bad "run $name: $wui is not running after Run (Web)"; fi
	fi
	# the person closes the app's windows (the UIs; the daemon stays as it would)
	for p in "$gui" "$tui" "$wui"; do [ -z "$p" ] || pkill -u "$U" -f "$(pattern "$p")" 2>/dev/null; done
	sleep 1
}

libs_step() { # id: media-player-video's libmpv: refused without it with the command, then passes once installed
	id=$1 name=${1#*/}
	have=0
	lib=""
	for f in /usr/lib/x86_64-linux-gnu/libmpv.so.2 /usr/lib/libmpv.so.2 /usr/local/lib/libmpv.so.2; do [ -e "$f" ] && have=1 && lib=$f; done
	if [ $have = 1 ]; then
		# a system without libmpv: the library's package taken away (it comes back from the package cache)
		case $PM in
		dpkg) dpkg_waiting --remove --force-depends libmpv2 >/dev/null 2>&1 ;;
		pacman) pacman -Rdd --noconfirm mpv >/dev/null 2>&1 ;;
		pkg) pkg delete -fy mpv >/dev/null 2>&1 ;;
		esac
		[ ! -e "$lib" ] || { bad "syslibs $name: could not take libmpv away for the check"; }
	fi
	out=$(as "appkatalog install $id" 2>&1)
	code=$?
	case $PM in dpkg) want="sudo apt install libmpv2" ;; pacman) want="sudo pacman -S mpv" ;; pkg) want="pkg install mpv" ;; esac
	if [ $code -ne 0 ] && echo "$out" | grep -q "$want"; then
		ok "syslibs $name: without libmpv the install is refused and says: $(echo "$out" | grep -o "[^:]*$want[^.]*" | head -n 1 | cut -c1-160)"
	else
		bad "syslibs $name: without libmpv: exit $code, want a refusal naming '$want': $(echo "$out" | tail -n 3 | tr '\n' ' ' | cut -c1-400)"
	fi
	# the person runs the command it gave (from the package cache: the VM is offline)
	case $PM in
	dpkg) as "sudo apt-get -o DPkg::Lock::Timeout=300 install -y -q --no-download libmpv2" >/tmp/ftu-libmpv.log 2>&1 || as "sudo apt install -y libmpv2" >>/tmp/ftu-libmpv.log 2>&1 ;;
	pacman) as "sudo pacman -S --noconfirm mpv" >/tmp/ftu-libmpv.log 2>&1 ;;
	pkg) pkg install -y -U mpv >/tmp/ftu-libmpv.log 2>&1 ;;
	esac
	if [ -e /usr/lib/x86_64-linux-gnu/libmpv.so.2 ] || [ -e /usr/lib/libmpv.so.2 ] || [ -e /usr/local/lib/libmpv.so.2 ]; then
		ok "syslibs $name: the command App Katalog gave installed libmpv"
	else
		notrun "syslibs $name: the library could not be installed offline (no cached package): $(tail -n 2 /tmp/ftu-libmpv.log | tr '\n' ' ' | cut -c1-200)"
		return 1
	fi
	check "syslibs $name: Retry: the install passes now" as "appkatalog install $id"
}

while IFS='|' read -r id gui tui wui daemon libs; do
	[ -n "$id" ] || continue
	app_step "$id" "$gui" "$tui" "$wui" "$daemon" "$libs"
done <"$ROOT/apps.txt"

# ---- 3. update every app to V2 ----
if [ -n "$LIVE" ]; then
	note "update: the live site holds one version of each app: the update finds nothing newer, $(cat "$ROOT/v2.txt") stays"
else
	rm -rf "$ROOT/site/suite" && cp -R "$ROOT/suite-v2" "$ROOT/site/suite" && chmod -R a+rX "$ROOT/site/suite"
fi
check "update: the registry refreshed (V2 published)" as "appkatalog registry refresh"
V2=$(cat "$ROOT/v2.txt")
while IFS='|' read -r id gui tui wui daemon libs; do
	[ -n "$id" ] || continue
	name=${id#*/}
	[ -d "$UHOME/.appkatalog/apps/$id" ] || { notrun "update $name: not installed"; continue; }
	if [ "$name" = secretvault ]; then
		# the person's vault, with an item, before the update (the owner's first real user)
		echo 'ftu gate passphrase, not a secret' >"$ROOT/vault-pass" && chmod 644 "$ROOT/vault-pass"
		check "update secretvault: a vault made before the update (secretvault init)" as "secretvault init --passphrase-file $ROOT/vault-pass"
		check "update secretvault: an item stored in it" as "printf ftu-item-42 | secretvault set --passphrase-file $ROOT/vault-pass ftu-item"
	fi
	out=$(as "appkatalog update $id" 2>&1) || true
	i=0
	active=$UHOME/.appkatalog/apps/$id/.appkatalog/active
	while [ "$(cat "$active" 2>/dev/null)" != "$V2" ] && [ $i -lt 60 ]; do sleep 1; i=$((i + 1)); done
	if [ "$(cat "$active" 2>/dev/null)" = "$V2" ]; then ok "update $name: $V2 active"; else
		bad "update $name: active $(cat "$active" 2>/dev/null), want $V2: $(echo "$out" | tail -n 3 | tr '\n' ' ' | cut -c1-300)"
	fi
	if [ "$name" = secretvault ]; then
		# the old daemon ended, so the new version's opens the vault
		as "secretvault lock --all" >/dev/null 2>&1; pkill -u "$U" -f "$(pattern "$daemon")" 2>/dev/null; sleep 2
		got=$(as "secretvault get --passphrase-file $ROOT/vault-pass ftu-item" 2>&1)
		if [ "$got" = ftu-item-42 ]; then ok "update secretvault: after the update $V2 opens the vault, the item intact"
		else bad "update secretvault: after the update the item reads '$(echo "$got" | tail -n 2 | tr '\n' ' ' | cut -c1-200)'"; fi
		named "$daemon" | head -n 1 | while read -r p; do
			[ -e "/proc/$p/cmdline" ] && note "update secretvault: its daemon now runs from $(tr '\0' ' ' </proc/$p/cmdline | cut -d' ' -f1 | sed "s|$UHOME|~|")"
		done
	fi
	if out=$(as "$ROOT/ftu-run $id gui" 2>&1); then
		sleep 4
		if upids "/apps/$id/$V2/.*$gui" >/dev/null || named "$gui" >/dev/null; then ok "update $name: Run starts $V2's $gui"
		elif [ -z "$XDISPLAY" ]; then notrun "update $name: $V2's GUI: no display in this VM"
		else bad "update $name: $gui not running after Run"; fi
	else
		bad "update $name: Run after the update: $(echo "$out" | tail -n 2 | tr '\n' ' ')"
	fi
	pkill -u "$U" -f "$(pattern "$gui")" 2>/dev/null
done <"$ROOT/apps.txt"
shot "update-done"

# ---- 4. uninstall every app: nothing of it left ----
while IFS='|' read -r id gui tui wui daemon libs; do
	[ -n "$id" ] || continue
	name=${id#*/}
	[ -d "$UHOME/.appkatalog/apps/$id" ] || { notrun "uninstall $name: not installed"; continue; }
	mkdir -p "$ROOT/logs/$name" && cp "$UHOME/.data/$name/"*.log "$UHOME/.data/$name/"*.out "$ROOT/logs/$name/" 2>/dev/null
	if [ "$name" = secretvault ]; then
		# as the UIs' Remove offers it: "Also delete its data" off; the CLI asks nothing
		check "uninstall secretvault: appkatalog remove (its data not asked for: the UIs' default)" as "appkatalog remove $id"
		vault=$(ls -d "$UHOME/.data/secretvault/vaults/default" 2>/dev/null)
		[ ! -e "$UHOME/.appkatalog/apps/$id" ] && ok "uninstall secretvault: its programs are gone" || bad "uninstall secretvault: its programs stay"
		if [ -n "$vault" ]; then ok "uninstall secretvault: the vault stays (~/.data/secretvault/vaults/default; ~/.config/secretvault $( [ -d "$UHOME/.config/secretvault" ] && echo stays || echo gone))"
		else bad "uninstall secretvault: the vault was deleted without --data"; fi
		# the person's kept vault taken away by hand, so that the leftovers below are App Katalog's alone
		rm -rf "$UHOME/.data/secretvault" "$UHOME/.config/secretvault"
		note "uninstall secretvault: the kept vault and settings removed by the gate (the person's choice to keep them)"
	else
		check "uninstall $name: appkatalog remove --data (the UI's Delete, its data too)" as "appkatalog remove $id --data"
	fi
	left=""
	[ ! -e "$UHOME/.appkatalog/apps/$id" ] || left="$left ~/.appkatalog/apps/$id"
	for c in $(ls "$UHOME/.appkatalog/bin" 2>/dev/null); do
		case $c in "$name"* | "${gui}" | "${tui}" | "${wui}" | "${daemon}") left="$left ~/.appkatalog/bin/$c" ;; esac
	done
	for f in $(find "$UHOME/.local/share/applications" "$UHOME/.config/autostart" "$UHOME/.config/systemd/user" "$UHOME/.local/share/icons" \
		"$UHOME/.config/$name" "$UHOME/.data/$name" "$UHOME/.local/share/$name" "$UHOME/.cache/$name" -name "*$name*" 2>/dev/null); do
		left="$left ${f#$UHOME/}"
	done
	grep -l "$name" "$UHOME/.config/mimeapps.list" "$UHOME/.local/share/applications/mimeapps.list" >/dev/null 2>&1 && left="$left mimeapps.list($name)"
	crontab -u "$U" -l 2>/dev/null | grep -q "$name" && left="$left crontab($name)"
	sleep 2
	if upids "/apps/$id/" >/dev/null; then left="$left running:$(upids "/apps/$id/" | wc -l | tr -d ' ')-process(es)-from-the-removed-app"; fi
	if [ -z "$left" ]; then ok "uninstall $name: nothing left (folder, shims, menu entries, icons, autostart, services, data, processes)"; else
		bad "uninstall $name: left:$left"
	fi
done <"$ROOT/apps.txt"

# the two publishers, once their apps were installed (a level is worked out at a publisher's first install;
# the owner, 2026-12-03): App Katalog and CEF are appkatalog.net's (its proof at
# appkatalog.net, a further place to come: green, gold once served), the suite codemodify.net's (gold)
if [ -n "$LIVE" ]; then
	for pair in "appkatalog.net/appkatalog green|gold|platinum" "codemodify.net/secretvault gold|platinum"; do
		id=${pair%% *} want=${pair#* }
		level=$(as "appkatalog info $id" 2>/dev/null | sed -n 's/^level *//p' | head -n 1)
		publisher=$(as "appkatalog info $id" 2>/dev/null | sed -n 's/^publisher *//p' | head -n 1)
		if printf '%s' "$level" | grep -Eq "^($want)"; then ok "publishers: $id: publisher ${publisher:-?}, level $level"
		elif [ "${id%%/*}" = appkatalog.net ] && case $publisher in *first-install*) true ;; *) false ;; esac; then note "publishers: $id: no level: nothing of appkatalog.net installed here (its key pinned at a first install: the CEF runtime on Linux amd64)"
		else bad "publishers: $id: level '$level' (want $want), publisher '${publisher:-?}'"; fi
	done
fi

# ---- 5. uninstall App Katalog: nothing of it left ----
mkdir -p "$ROOT/logs/appkatalog" && cp -R "$UHOME/.data/appkatalog/logs" "$ROOT/logs/appkatalog/" 2>/dev/null; cp /tmp/ftu-*.log "$ROOT/logs/" 2>/dev/null
pkill -u "$U" -f appkatalog-gui 2>/dev/null
sleep 1
# start at login on, as the GUI's Startup does (ftu-run startup: the same entry), and an older
# build's own entry without the framework's marker, naming another folder (the owner's laptop,
# 2026-12-03): uninstall takes every entry starting App Katalog's GUI
akgui=$(as "command -v appkatalog-gui" 2>/dev/null | tail -n 1)
check "uninstall appkatalog: start at login turned on (the GUI's Startup)" as "$ROOT/ftu-run startup ${akgui:-/usr/bin/appkatalog-gui}"
mkdir -p "$UHOME/.config/autostart"
printf '[Desktop Entry]\nType=Application\nName=App Katalog\nExec=/opt/an-old-build/appkatalog-gui --start-to-tray\n' >"$UHOME/.config/autostart/appkatalog-old-build.desktop"
chown -R "$U" "$UHOME/.config/autostart"
check "uninstall appkatalog: two start-at-login entries before (the Startup's, an older build's)" sh -c "[ \$(grep -l appkatalog-gui '$UHOME/.config/autostart/'*.desktop 2>/dev/null | wc -l) -ge 2 ]"
check "uninstall appkatalog: appkatalog uninstall (the person's part: apps, service, PATH, folders)" as "appkatalog uninstall" ||
	note "uninstall appkatalog: the CLI that ran: $(as 'command -v appkatalog; appkatalog --version; ls -l $(command -v appkatalog)' 2>&1 | tr '\n' ' ' | cut -c1-300); the edition's copies: $(ls -d $UHOME/.appkatalog/apps/*/* 2>/dev/null | tr '\n' ' ' | cut -c1-200)"
left=$(grep -l appkatalog-gui "$UHOME/.config/autostart/"*.desktop 2>/dev/null | sed "s|^$UHOME|~|" | tr '\n' ' ')
[ -z "$left" ] && ok "uninstall appkatalog: no start at login left (the Startup's entry and an older build's)" || bad "uninstall appkatalog: start at login left: $left"
check "uninstall appkatalog: the OS package removed ($PM$([ "$METHOD" = script ] && echo '; the script installed it'))" remove_package
if [ -f "$ROOT/fattest.txt" ]; then
	if [ ! -e "$UHOME/.local/lib/desktop-web" ] && [ -z "$(cefs)" ]; then ok "uninstall appkatalog: the CEF runtime gone with the last app needing it, App Katalog (no libcef.so, no ~/.local/lib/desktop-web)"
	else bad "uninstall appkatalog: the CEF runtime left: $(cefs | sed "s|^$UHOME|~|" | tr '\n' ' ') $(ls -d "$UHOME/.local/lib/desktop-web" 2>/dev/null)"; fi
fi
sleep 2
for p in Xvfb openbox; do pkill -u "$U" -x $p 2>/dev/null; done
sleep 1
scan "$ROOT/after.txt"
# the round's own traces (the browser stand-in's Chromium, the session's
# caches, the terminal's own: gnome-terminal's server lists itself in ~/.config/xdg-terminals.list
# when it starts) are not App Katalog's; the desktop's standard folders left empty
# (~/.local/share/applications, the icon theme's) are said as a note
# the system packages the person installed on App Katalog's word (libmpv's) are theirs, not App Katalog's
packages | comm -13 "$ROOT/packages-before.txt" - >"$ROOT/packages-new.txt"
[ ! -s "$ROOT/packages-new.txt" ] || note "uninstall appkatalog: system packages the person installed or upgraded during the round (kept, theirs; Arch's libmpv a partial upgrade): $(cut -d' ' -f1 "$ROOT/packages-new.txt" | tr '\n' ' ' | cut -c1-200)"
while read -r p v; do package_files "$p"; done <"$ROOT/packages-new.txt" | sed 's|/$||' | sort -u >"$ROOT/packages-new-files.txt"
comm -13 "$ROOT/base.txt" "$ROOT/after.txt" | comm -23 - "$ROOT/packages-new-files.txt" | grep -v "^/usr/lib/python3/dist-packages/.*__pycache__\|\.pyc$" | grep -v "^$UHOME/\.cache\|^$UHOME/\.lesshst\|^$UHOME/\.local/state\|^$UHOME/\.Xauthority\|^/etc/sudoers.d/$U\|^$UHOME/\.config/chromium\|^$UHOME/\.config/pulse\|^$UHOME/\.pki\|^$UHOME/\.local/share/pki\|^$UHOME/\.config/xdg-terminals\.list$" >"$ROOT/left-all.txt"
# the person's NSS certificate database (~/.local/share/pki/nssdb, Chromium's and CEF's since they keep it
# under XDG_DATA_HOME; ~/.pki/nssdb before): one store for every NSS program of the person, certificates
# they import in it; never App Katalog's to delete, whoever made it first: said when made in the round
comm -13 "$ROOT/base.txt" "$ROOT/after.txt" | grep -q "^$UHOME/\.local/share/pki/nssdb/" &&
	note "uninstall appkatalog: the person's NSS certificate database (~/.local/share/pki/nssdb) made in the round (CEF, Chromium) stays: shared by every NSS program, not App Katalog's"
# what the packages the person installed wrote by their install hooks, outside any home (owned by no
# package: shared-mime-info's database, fontconfig's links, desktop-file-utils' system caches,
# ldconfig's links): the person's install, not App Katalog's; said as a note
if [ -s "$ROOT/packages-new.txt" ]; then
	hooks="^/usr/share/mime/\|^/usr/local/share/mime/\|^/etc/fonts/conf\.d/\|^/usr\(/local\)\?/share/applications/\(mimeinfo\|intent\)\.cache$\|^/usr/lib/lib[^/]*\.so[.0-9]*$"
	n=$(grep -c "$hooks" "$ROOT/left-all.txt")
	[ "$n" = 0 ] || note "uninstall appkatalog: $n paths the person's system packages' install hooks wrote (system MIME database, fontconfig, desktop caches), theirs"
	grep -v "$hooks" "$ROOT/left-all.txt" >"$ROOT/left-hooks.txt"; mv "$ROOT/left-hooks.txt" "$ROOT/left-all.txt"
fi
: >"$ROOT/left.txt"
: >"$ROOT/left-empty.txt"
while IFS= read -r path; do
	# a folder is said by what is in it (its files are listed themselves), or as an empty one
	if [ -d "$path" ] && [ ! -L "$path" ]; then
		[ -n "$(find "$path" ! -type d 2>/dev/null | head -n 1)" ] || echo "$path" >>"$ROOT/left-empty.txt"
	else echo "$path" >>"$ROOT/left.txt"; fi
done <"$ROOT/left-all.txt"
[ ! -s "$ROOT/left-empty.txt" ] || note "uninstall appkatalog: empty folders left ($(wc -l <"$ROOT/left-empty.txt" | tr -d ' ')): $(head -n 12 "$ROOT/left-empty.txt" | sed "s|^$UHOME|~|" | tr '\n' ' ')"
if grep -q "^$UHOME/\.local/share/mime" "$ROOT/left.txt"; then
	bad "uninstall appkatalog: the person's generated MIME database is left (~/.local/share/mime, $(grep -c "^$UHOME/\.local/share/mime" "$ROOT/left.txt") paths: goframework R412, system-desktop-entries)"
	grep -v "^$UHOME/\.local/share/mime" "$ROOT/left.txt" >"$ROOT/left-rest.txt"; mv "$ROOT/left-rest.txt" "$ROOT/left.txt"
fi
if [ -s "$ROOT/left.txt" ]; then
	bad "uninstall appkatalog: left behind ($(wc -l <"$ROOT/left.txt" | tr -d ' ') paths): $(head -n 25 "$ROOT/left.txt" | sed "s|^$UHOME|~|" | tr '\n' ' ')"
else
	ok "uninstall appkatalog: no file left (the system and the person's home as before)"
fi
if [ "$OS" = Linux ] && [ "$U" != root ]; then
	units=$(as "systemctl --user list-unit-files --no-legend 2>/dev/null" | grep -i 'appkatalog\|codemodify\|office-\|media-player\|comms-\|commander\|secretvault' | tr '\n' ' ')
	[ -z "$units" ] && ok "uninstall appkatalog: no user service left" || bad "uninstall appkatalog: user services left: $units"
fi
procs=$(pgrep -u "$U" -fl 'appkatalog|\.appkatalog' 2>/dev/null | cut -c1-80 | tr '\n' ' ')
[ -z "$procs" ] && ok "uninstall appkatalog: no process of it left" || bad "uninstall appkatalog: processes left: $procs"
grep -q 'appkatalog' "$UHOME/.profile" "$UHOME/.bashrc" "$UHOME/.zshrc" "$UHOME/.config/environment.d/"* 2>/dev/null &&
	bad "uninstall appkatalog: PATH change left in the person's shell profile ($(grep -l appkatalog "$UHOME/.profile" "$UHOME/.bashrc" "$UHOME/.config/environment.d/"* 2>/dev/null | sed "s|^$UHOME|~|" | tr '\n' ' '))" ||
	ok "uninstall appkatalog: no PATH change left in the person's shell profile"
crontab -u "$U" -l 2>/dev/null | grep -q appkatalog && bad "uninstall appkatalog: crontab line left" || true
put "done"
exit $FAILS
