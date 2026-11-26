#!/bin/sh
# vm-unix.sh PHASE A B HERE APP PACKAGE TITLE: the self-release check's part
# in a Linux or FreeBSD VM (e2e/release/check.py pushes an edition's folder
# to HERE, /var/tmp/ak-release/<edition>, and runs it as root, the VM
# offline). Its staging folders: site/ (the downloads site: the packages and
# PACKAGE.sh at its root, the registry at site/registry/: file://HERE/site/),
# site-bad/ (the package one byte changed), site-badsig/ (the package signed
# by another key). A and B are the two versions; APP the edition's own app
# (appkatalog.net/appkatalog, a brand's self_app); PACKAGE its packages' and
# CLI's name (appkatalog, the brand's ID); TITLE its window's title.
#
#   install   a fresh user who may sudo: curl | sh as the owner asked
#             (cat PACKAGE.sh | sh, the files from file://): the package
#             installed through sudo, setup as the user (the service, PATH),
#             the registry, the GUI; a damaged package and another key's
#             signature refused, nothing installed; run again, a repair
#   update    site/ now holds B: a refresh, the daemon updates itself to B
#             into ~/.appkatalog, the package's programs (A) hand off to B
#   remove    the package removed
#
# Each check prints "ok <what>" or "FAIL <what>: <why>"; the exit code is
# the number of failures.
set -u
PHASE=$1 A=$2 B=$3 HERE=$4 APP=$5 PACKAGE=$6 TITLE=$7
SITE=file://$HERE/site
OS=$(uname -s)
FAILS=0
ok() { echo "ok   $*"; }
bad() { echo "FAIL $*"; FAILS=$((FAILS + 1)); }
check() { # what command...
	what=$1; shift
	if out=$("$@" 2>&1); then ok "$what"; else bad "$what: $(printf '%s' "$out" | tail -n 5 | tr '\n' ' ')"; fi
}
prefix=/usr
[ "$OS" != FreeBSD ] || prefix=/usr/local
CLI=$prefix/bin/$PACKAGE
GUI=$prefix/bin/appkatalog-gui # appkatalog's; a brand's beside its programs
[ "$PACKAGE" = appkatalog ] || GUI=$prefix/lib/$PACKAGE/appkatalog-gui

# the user who installs: ak-<package>, who may sudo; root where the VM has no sudo
# (FreeBSD's base system: sudo is a package, and the VM is offline): the
# script then installs without sudo, as it does run as root
U=ak-$PACKAGE # a user of its own per edition: nothing of an earlier edition's session left
if ! command -v sudo >/dev/null 2>&1; then
	U=root
	echo "note no sudo in this VM: the script runs as root (no sudo needed), the user's part as root's"
fi
UHOME=/home/$U
[ "$U" != root ] || UHOME=/root

# the package manager: FreeBSD's pkg, Arch's pacman, else dpkg
PM=dpkg
[ "$OS" != FreeBSD ] || PM=pkg
if grep -qx 'ID=arch' /etc/os-release 2>/dev/null; then
	PM=pacman
	# offline, this minimal Arch has none of the GUI's libraries and can't fetch them
	export APPKATALOG_NO_DEPS=1
	echo "note Arch offline: pacman installs without the GUI's libraries (APPKATALOG_NO_DEPS, -dd)"
fi
installed() {
	case $PM in
	pkg) pkg info -e "$PACKAGE" ;;
	pacman) pacman -Q "$PACKAGE" >/dev/null 2>&1 ;;
	dpkg) dpkg-query -W -f '${Status}' "$PACKAGE" 2>/dev/null | grep -q 'ok installed' ;;
	esac
}
remove_package() {
	case $PM in
	pkg) pkg delete -y "$PACKAGE" ;;
	pacman) pacman -R --noconfirm "$PACKAGE" ;;
	dpkg) dpkg -P "$PACKAGE" ;;
	esac >/dev/null 2>&1
}
install_package() { # file: the package installed directly, as root
	case $PM in
	pkg) pkg add -M "$1" ;;
	pacman) pacman -U --noconfirm -dd "$1" ;; # (offline: the GUI's libraries not in this VM, not fetched)
	dpkg) dpkg -i "$1" ;;
	esac
}

newuser() { # name: a fresh user, its home empty, who may sudo (no password)
	if [ "$1" = root ]; then # root's appkatalog taken away instead
		pkill -KILL -x appkatalogd 2>/dev/null; crontab -r 2>/dev/null
		rm -rf /root/.appkatalog
		return
	fi
	if [ "$OS" = FreeBSD ]; then
		pkill -KILL -u "$1" 2>/dev/null; crontab -u "$1" -r 2>/dev/null
		pw userdel "$1" -r 2>/dev/null
		[ ! -e "/home/$1" ] || rm -rf "/home/$1"
		pw useradd "$1" -m -s /bin/sh >/dev/null
		mkdir -p /usr/local/etc/sudoers.d && echo "$1 ALL=(ALL) NOPASSWD: ALL" >"/usr/local/etc/sudoers.d/$1"
	else
		if id "$1" >/dev/null 2>&1; then # its processes (the user manager, the daemon) ended first: userdel -r refuses a user in use
			loginctl disable-linger "$1" 2>/dev/null
			loginctl terminate-user "$1" 2>/dev/null
			pkill -KILL -u "$1" 2>/dev/null
			sleep 1
			userdel -r "$1" 2>/dev/null
		fi
		[ ! -e "/home/$1" ] || rm -rf "/home/$1"
		useradd -m -s /bin/sh "$1"
		echo "$1 ALL=(ALL) NOPASSWD: ALL" >"/etc/sudoers.d/$1" && chmod 440 "/etc/sudoers.d/$1"
		loginctl enable-linger "$1"
		uid=$(id -u "$1")
		i=0
		while [ ! -S "/run/user/$uid/bus" ] && [ $i -lt 30 ]; do sleep 1; i=$((i + 1)); done
	fi
}

as() { # user command: the command as the user, in a login-like environment
	if [ "$1" = root ]; then
		env HOME=/root PATH=/usr/local/bin:/usr/bin:/bin:/usr/local/sbin:/usr/sbin:/sbin sh -c "$2"
	elif [ "$OS" = FreeBSD ]; then
		su -l "$1" -c "$2"
	else
		uid=$(id -u "$1")
		runuser -u "$1" -- env -i HOME="/home/$1" USER="$1" LOGNAME="$1" SHELL=/bin/sh PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin \
			XDG_RUNTIME_DIR="/run/user/$uid" DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$uid/bus" TMPDIR=/tmp \
			${APPKATALOG_NO_DEPS:+APPKATALOG_NO_DEPS=1} sh -c "$2"
	fi
}

phase_install() {
	remove_package
	newuser $U
	H=$UHOME
	check "$PACKAGE.sh: a fresh install (cat $PACKAGE.sh | sh, as curl | sh): the package through sudo, then setup" as $U "cat $HERE/site/$PACKAGE.sh | sh"
	check "the package is installed" installed
	check "the programs run: $CLI --version is $A" as $U "[ \"\$($CLI --version | head -n 1)\" = 'appkatalog $A' ]"
	check "the daemon answers ($PACKAGE daemon status)" as $U "$CLI daemon status"
	if [ "$OS" = FreeBSD ]; then
		check "the user's service: a crontab @reboot line for appkatalogd" sh -c "crontab -u $U -l | grep -q appkatalogd"
	else
		check "the user's service: systemctl --user is-active appkatalogd" as $U "systemctl --user is-active appkatalogd"
	fi
	check "PATH for new sessions: ~/.profile has .appkatalog/bin" sh -c "grep -q '.appkatalog/bin' $H/.profile"
	check "the registry there ($PACKAGE registry list)" as $U "$CLI registry list | grep -q '$SITE/registry/'"
	check "the catalogue knows $APP $A ($PACKAGE info)" as $U "$CLI info $APP | grep -q '$A'"
	check "a new login shell finds $PACKAGE" as $U ". ~/.profile; command -v $PACKAGE"
	if [ "$OS" = Linux ]; then
		# an X server of its own: one an earlier edition's run left, and its lock, gone
		pkill -x Xvfb 2>/dev/null; sleep 1; rm -rf /tmp/.X*-lock /tmp/.X11-unix; mkdir -m 1777 /tmp/.X11-unix
		dn=57; [ "$PACKAGE" = appkatalog ] || dn=58 # a display of its own per edition
		if command -v Xvfb >/dev/null 2>&1 && command -v xwininfo >/dev/null 2>&1 && [ -x "$GUI" ]; then
			check "the GUI starts (fat, on an X server of its own, Xvfb): its window $TITLE" as $U "Xvfb :$dn -screen 0 1366x768x24 -nolisten tcp >/tmp/akxvfb-$dn.log 2>&1 & x=\$!; sleep 2; export DISPLAY=:$dn; $GUI >/tmp/akgui-$dn.log 2>&1 & pid=\$!; i=0; while [ \$i -lt 40 ]; do xwininfo -root -tree | grep -q '$TITLE' && { kill \$pid \$x; exit 0; }; sleep 1; i=\$((i+1)); done; echo windows:; xwininfo -root -tree | grep -o '\"[^\"]*\"' | sort -u | head -n 12; kill \$pid \$x; grep -v 'dbus\|UPower\|portal' /tmp/akgui-$dn.log | tail -n 12; echo Xvfb:; tail -n 5 /tmp/akxvfb-$dn.log; exit 1"
		elif [ ! -x "$GUI" ]; then
			bad "the GUI starts: no $GUI"
		else
			echo "note no Xvfb or xwininfo in this VM: the GUI not started here"
		fi
	else
		check "the GUI's program runs (thin; no display in this VM): appkatalog-gui --version" sh -c "$GUI --version | grep -q '$A'"
	fi
	# refused downloads install nothing: the package taken out first, a fresh user
	remove_package
	for each in bad badsig; do
		newuser akbad
		if as akbad "APPKATALOG_BASE=file://$HERE/site-$each/ sh $HERE/site/$PACKAGE.sh" >/tmp/akbad.log 2>&1; then
			bad "site-$each: installed: $(tail -n 3 /tmp/akbad.log | tr '\n' ' ')"
		elif installed; then
			bad "site-$each: refused, but the package installed"
		elif [ -e /home/akbad/.appkatalog ]; then
			bad "site-$each: refused, but ~/.appkatalog made"
		else
			ok "site-$each refused, nothing installed ($(grep -o 'error: .*' /tmp/akbad.log | head -n 1 | cut -c1-90))"
		fi
	done
	newuser akbad
	pw userdel akbad -r 2>/dev/null || userdel -r akbad 2>/dev/null
	rm -f /etc/sudoers.d/akbad /usr/local/etc/sudoers.d/akbad
	check "run again: the package back, a repair" as $U "sh $HERE/site/$PACKAGE.sh"
	check "after the repair the daemon answers" as $U "$CLI daemon status"
}

phase_update() {
	active=$UHOME/.appkatalog/apps/$APP/.appkatalog/active
	check "a refresh sees $B ($PACKAGE registry refresh)" as $U "$CLI registry refresh"
	i=0
	while [ "$(cat "$active" 2>/dev/null)" != "$B" ] && [ $i -lt 240 ]; do sleep 2; i=$((i + 2)); done
	if [ "$(cat "$active" 2>/dev/null)" = "$B" ]; then ok "the daemon installed $B itself (~/.appkatalog/apps/$APP, active $B)"; else
		bad "no self-update to $B in 240 s (active: $(cat "$active" 2>/dev/null))"
		echo "note the edition's own app: $(as $U "$CLI info $APP" 2>&1 | tr '\n' ' ' | cut -c1-400)"
		echo "note jobs: $(as $U "$CLI jobs" 2>&1 | tr '\n' ' ' | cut -c1-300)"
		echo "note the daemon's log: $(as $U "journalctl --user -u appkatalogd --no-pager -n 15" 2>&1 | tr '\n' ' ' | cut -c1-1200)"
	fi
	i=0
	until as $U "$CLI daemon status" >/dev/null 2>&1 || [ $i -ge 30 ]; do sleep 1; i=$((i + 1)); done
	check "the package's ($A) CLI hands off: $CLI --version says $B" as $U "[ \"\$($CLI --version | head -n 1)\" = 'appkatalog $B' ]"
	if [ "$OS" = Linux ]; then
		check "the running daemon is $B's (its program in ~/.appkatalog/apps/$APP/$B)" sh -c "for pid in \$(pgrep -u $U -x appkatalogd); do readlink /proc/\$pid/exe; done | grep -q '/apps/$APP/$B/'"
	else
		check "the daemon answers after updating itself" as $U "$CLI daemon status"
	fi
}

phase_remove() {
	check "the package removed ($PM)" remove_package
	# (the VM's disk is small: pacman's copy of the package in its cache goes)
	[ "$PM" != pacman ] || rm -f /var/cache/pacman/pkg/"$PACKAGE"-*
	check "nothing left: no $CLI" sh -c "[ ! -e $CLI ]"
	# the package installed directly (not through the script), run, removed
	file=$(ls "$HERE"/site-a/"$PACKAGE"-*-amd64.* 2>/dev/null | grep -v '\.sha256$\|\.ed25519$' | head -n 1)
	if [ -z "$file" ]; then bad "no package in site-a"; return; fi
	check "the package installed directly ($PM: $(basename "$file"))" install_package "$file"
	check "its $CLI runs (as root: no newer copy of root's)" sh -c "$CLI --version | grep -q appkatalog"
	check "removed again ($PM)" remove_package
	[ "$PM" != pacman ] || rm -f /var/cache/pacman/pkg/"$PACKAGE"-*
	check "nothing left again: no $CLI" sh -c "[ ! -e $CLI ]"
}

case $PHASE in
install) phase_install ;;
update) phase_update ;;
remove) phase_remove ;;
*) echo "vm-unix.sh install|update|remove A B HERE APP PACKAGE TITLE"; exit 2 ;;
esac
exit $FAILS
