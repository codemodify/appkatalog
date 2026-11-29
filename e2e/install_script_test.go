package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/sign"
)

// The install script's own tests (scripts/appkatalog.sh; the owner,
// 2026-11-25 and 2026-11-26): the platform and the Linux family found, the
// package that matches, a damaged package and a signature that is not the
// publisher's refused with nothing installed, a non-local http:// refused,
// OpenBSD and NetBSD said and stopped, a good package installed
// (sudo, the package manager, setup, the registry added, the publisher's
// key pinned), a failed setup taking a fresh package out again, and where
// no openssl checks Ed25519 a refusal, or the SHA-256 alone when
// APPKATALOG_ALLOW_UNVERIFIED asks for it (said). The package
// managers and sudo are scripts standing in for them: they log what they
// were asked, and "installing" puts a fake CLI in APPKATALOG_PREFIX/bin.

const fakeCLI = `#!/bin/sh
echo "cli $*" >>"$FAKE_LOG"
case $1 in
--version) echo "appkatalog %s" ;;
setup) [ -z "${FAKE_SETUP_FAILS:-}" ] || exit 3; mkdir -p "$HOME/.appkatalog/bin" ;;
daemon) exit 0 ;;
registry) [ "$2" != list ] || cat "$HOME/registries" 2>/dev/null; [ "$2" != add ] || echo "$3" >>"$HOME/registries" ;;
esac
exit 0
`

// fakeManager stands in for apt-get, dpkg and rpm: install copies the
// fake CLI into the prefix, remove takes it away; -s and -q answer whether
// it is there.
const fakeManager = `#!/bin/sh
echo "$(basename "$0") $*" >>"$FAKE_LOG"
case "$*" in
*-s\ * | *-q\ *) [ -e "$FAKE_PREFIX/bin/$FAKE_NAME" ] ;;
*-r\ * | *-e\ *) rm -f "$FAKE_PREFIX/bin/$FAKE_NAME" ;;
*) mkdir -p "$FAKE_PREFIX/bin" && cp "$FAKE_CLI" "$FAKE_PREFIX/bin/$FAKE_NAME" ;;
esac
`

type installFixture struct {
	t                                 *testing.T
	dir, dl, home, name, prefix, bins string
	publisher                         sign.Secret
	script                            string
}

func newInstallFixture(t *testing.T, version string) *installFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("appkatalog.sh is for Linux, FreeBSD and macOS")
	}
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("no openssl here")
	}
	f := &installFixture{t: t, dir: t.TempDir()}
	f.dl = filepath.Join(f.dir, "dl")
	f.home = filepath.Join(f.dir, "home")
	f.prefix = filepath.Join(f.dir, "prefix")
	f.bins = filepath.Join(f.dir, "fakes")
	for _, folder := range []string{f.dl, f.home, f.bins} {
		must(t, os.MkdirAll(folder, 0o755))
	}
	var err error
	if f.publisher, err = sign.Generate(); err != nil {
		t.Fatal(err)
	}
	root, _ := sign.Generate()
	// the package (its bytes do not matter: the fake managers install the fake CLI)
	f.name = "appkatalog-linux-amd64.deb"
	must(t, os.WriteFile(filepath.Join(f.dl, f.name), []byte("a package "+version), 0o644))
	if _, err := pack.SignDownload(f.publisher, filepath.Join(f.dl, f.name)); err != nil {
		t.Fatal(err)
	}
	must(t, os.WriteFile(filepath.Join(f.dir, "cli"), []byte(fmt.Sprintf(fakeCLI, version)), 0o755))
	for _, manager := range []string{"apt-get", "dpkg", "rpm", "dnf", "pkg", "pacman"} {
		must(t, os.WriteFile(filepath.Join(f.bins, manager), []byte(fakeManager), 0o755))
	}
	must(t, os.WriteFile(filepath.Join(f.bins, "sudo"), []byte("#!/bin/sh\necho \"sudo $*\" >>\"$FAKE_LOG\"\nexec \"$@\"\n"), 0o755))
	// appkatalog.sh as self-release.sh writes it
	template, err := os.ReadFile("../scripts/appkatalog.sh")
	if err != nil {
		t.Fatal(err)
	}
	pem, err := pack.PublicPEM(f.publisher.Public().Key)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	skip := false
	for _, line := range strings.Split(string(template), "\n") {
		switch {
		case strings.HasPrefix(line, "VERSION_DEFAULT="):
			line = "VERSION_DEFAULT='" + version + "'"
		case strings.HasPrefix(line, "BASE_DEFAULT="):
			line = "BASE_DEFAULT='file://" + f.dl + "/'"
		case strings.HasPrefix(line, "REGISTRY_DEFAULT="):
			line = "REGISTRY_DEFAULT='file://" + f.dir + "/registry/'"
		case strings.HasPrefix(line, "REGISTRY_KEY="):
			line = "REGISTRY_KEY='" + root.Public().String() + "'"
		case strings.HasPrefix(line, "PUBLISHER_KEY="):
			line = "PUBLISHER_KEY='" + f.publisher.Public().String() + "'"
		case strings.HasPrefix(line, "PUBLISHER_PEM="):
			line, skip = "PUBLISHER_PEM='"+strings.TrimSpace(pem)+"'", true
			lines = append(lines, line)
			continue
		case skip:
			if strings.HasPrefix(line, "-----END") {
				skip = false
			}
			continue
		}
		lines = append(lines, line)
	}
	f.script = filepath.Join(f.dir, "appkatalog.sh")
	must(t, os.WriteFile(f.script, []byte(strings.Join(lines, "\n")), 0o755))
	must(t, os.WriteFile(filepath.Join(f.dir, "os-release"), []byte("ID=debian\n"), 0o644))
	return f
}

// run runs appkatalog.sh as a user (sudo the fake one) with env added; its
// output, the log of what the fakes were asked, and whether it succeeded.
func (thisRef *installFixture) run(path string, env ...string) (string, string, bool) {
	log := filepath.Join(thisRef.dir, "fakes.log")
	os.Remove(log)
	command := exec.Command("/bin/sh", thisRef.script)
	command.Env = append([]string{"HOME=" + thisRef.home, "PATH=" + thisRef.bins + ":" + path, "TMPDIR=" + thisRef.dir,
		"APPKATALOG_OS=Linux", "APPKATALOG_ARCH=x86_64", "APPKATALOG_OS_RELEASE=" + filepath.Join(thisRef.dir, "os-release"),
		"APPKATALOG_PREFIX=" + thisRef.prefix, "FAKE_PREFIX=" + thisRef.prefix, "FAKE_NAME=appkatalog",
		"FAKE_CLI=" + filepath.Join(thisRef.dir, "cli"), "FAKE_LOG=" + log}, env...)
	output, err := command.CombinedOutput()
	asked, _ := os.ReadFile(log)
	return string(output), string(asked), err == nil
}

func (thisRef *installFixture) nothingInstalled(output, asked string) {
	thisRef.t.Helper()
	if strings.Contains(asked, " install -y") || strings.Contains(asked, "dpkg -i") {
		thisRef.t.Fatalf("a package manager was asked to install:\n%s\n%s", asked, output)
	}
	if _, err := os.Stat(filepath.Join(thisRef.home, ".appkatalog")); err == nil {
		thisRef.t.Fatalf("~/.appkatalog made by a failed install:\n%s", output)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(thisRef.dir, "appkatalog-install.*")); len(leftovers) > 0 {
		thisRef.t.Fatalf("its temporary folder left: %v", leftovers)
	}
}

func TestInstallScriptPlatform(t *testing.T) {
	f := newInstallFixture(t, "2026.11.26")
	for _, each := range []struct{ os, arch, want string }{
		{"Linux", "x86_64", "linux-amd64"}, {"Linux", "aarch64", "linux-arm64"}, {"FreeBSD", "amd64", "freebsd-amd64"},
		{"FreeBSD", "arm64", "freebsd-arm64"}, {"OpenBSD", "amd64", "openbsd-amd64"}, {"NetBSD", "evbarm", "netbsd-arm64"},
		{"Darwin", "arm64", "macos-arm64"}, {"Darwin", "x86_64", "macos-amd64"},
		{"CYGWIN_NT-10.0", "x86_64", ""}, {"Linux", "i686", ""}, {"Linux", "riscv64", ""}} {
		command := exec.Command("/bin/sh", "-c", ". "+f.script+" && platform")
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "APPKATALOG_INSTALL_SOURCED=1", "APPKATALOG_OS=" + each.os, "APPKATALOG_ARCH=" + each.arch}
		output, err := command.CombinedOutput()
		got := strings.TrimSpace(string(output))
		if each.want == "" {
			if err == nil || !strings.Contains(got, "has no") {
				t.Errorf("%s %s: %q, want it refused", each.os, each.arch, got)
			}
		} else if err != nil || got != each.want {
			t.Errorf("%s %s: %q (%v), want %s", each.os, each.arch, got, err, each.want)
		}
	}
}

func TestInstallScriptFamily(t *testing.T) {
	f := newInstallFixture(t, "2026.11.26")
	for _, each := range []struct{ release, want string }{
		{"ID=debian\n", "deb"}, {"ID=ubuntu\nID_LIKE=debian\n", "deb"}, {"ID=linuxmint\nID_LIKE=\"ubuntu debian\"\n", "deb"},
		{"ID=fedora\n", "rpm"}, {"ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n", "rpm"}, {"ID=opensuse-tumbleweed\nID_LIKE=\"opensuse suse\"\n", "rpm"},
		{"ID=arch\n", "pacman"}, {"ID=manjaro\nID_LIKE=arch\n", "pacman"}, {"ID=nixos\n", ""}} {
		release := filepath.Join(f.dir, "release")
		must(t, os.WriteFile(release, []byte(each.release), 0o644))
		command := exec.Command("/bin/sh", "-c", ". "+f.script+" && family")
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "APPKATALOG_INSTALL_SOURCED=1", "APPKATALOG_OS_RELEASE=" + release}
		output, err := command.CombinedOutput()
		got := strings.TrimSpace(string(output))
		if each.want == "" {
			if err == nil || !strings.Contains(got, "APPKATALOG_FORMAT") {
				t.Errorf("%q: %q, want it asked for", each.release, got)
			}
		} else if err != nil || got != each.want {
			t.Errorf("%q: %q (%v), want %s", each.release, got, err, each.want)
		}
	}
}

func TestInstallScriptStopsWhereNoPackage(t *testing.T) {
	f := newInstallFixture(t, "2026.11.26")
	for _, each := range []struct{ os, arch, release, want string }{
		{"OpenBSD", "amd64", "", "openbsd has no appkatalog package yet"},
		{"NetBSD", "amd64", "", "netbsd has no appkatalog package yet"},
	} {
		if each.release != "" {
			must(t, os.WriteFile(filepath.Join(f.dir, "os-release"), []byte(each.release), 0o644))
		}
		output, asked, ok := f.run(os.Getenv("PATH"), "APPKATALOG_OS="+each.os, "APPKATALOG_ARCH="+each.arch)
		if ok || !strings.Contains(output, each.want) {
			t.Errorf("%s: %q, want %q", each.os, output, each.want)
		}
		f.nothingInstalled(output, asked)
	}
}

func TestInstallScriptRefusesBadDownloads(t *testing.T) {
	f := newInstallFixture(t, "2026.11.26")
	file := filepath.Join(f.dl, f.name)
	good, _ := os.ReadFile(file)

	// a damaged package: its SHA-256 is not the .sha256's
	must(t, os.WriteFile(file, append(append([]byte{}, good...), 0), 0o644))
	output, asked, ok := f.run(os.Getenv("PATH"))
	if ok || !strings.Contains(output, "SHA-256") {
		t.Fatalf("a damaged package installed:\n%s", output)
	}
	f.nothingInstalled(output, asked)

	// signed by another key (its .sha256 and .ed25519 consistent): refused
	must(t, os.WriteFile(file, good, 0o644))
	other, _ := sign.Generate()
	if _, err := pack.SignDownload(other, file); err != nil {
		t.Fatal(err)
	}
	output, asked, ok = f.run(os.Getenv("PATH"))
	if ok || !strings.Contains(output, "signature is not appkatalog's") {
		t.Fatalf("a package another key signed installed:\n%s", output)
	}
	f.nothingInstalled(output, asked)

	// a signature that is not base64, or missing
	must(t, os.WriteFile(file+pack.SignatureSuffix, []byte("not a signature!\n"), 0o644))
	output, asked, ok = f.run(os.Getenv("PATH"))
	if ok {
		t.Fatalf("a broken signature installed:\n%s", output)
	}
	f.nothingInstalled(output, asked)
	must(t, os.Remove(file+pack.SignatureSuffix))
	output, asked, ok = f.run(os.Getenv("PATH"))
	if ok {
		t.Fatalf("no signature, installed:\n%s", output)
	}
	f.nothingInstalled(output, asked)

	// plain http:// to another machine is not fetched
	output, asked, ok = f.run(os.Getenv("PATH"), "APPKATALOG_BASE=http://example.com/")
	if ok || !strings.Contains(output, "only https://") {
		t.Fatalf("http:// fetched:\n%s", output)
	}
	f.nothingInstalled(output, asked)
}

func TestInstallScriptInstalls(t *testing.T) {
	f := newInstallFixture(t, "2026.11.26")
	output, asked, ok := f.run(os.Getenv("PATH"))
	if !ok || !strings.Contains(output, "SHA-256 and signature checked") || !strings.Contains(output, "is installed") ||
		!strings.Contains(output, "sudo") {
		t.Fatalf("not installed:\n%s", output)
	}
	for _, want := range []string{"sudo apt-get -o DPkg::Lock::Timeout=300 install", "apt-get -o DPkg::Lock::Timeout=300 install -y --reinstall --allow-downgrades /", "cli setup", "cli daemon status",
		"cli registry add file://", "cli trust accept codemodify.net " + f.publisher.Public().ID} {
		if !strings.Contains(asked, want) {
			t.Errorf("%q not asked:\n%s", want, asked)
		}
	}
	// again: a repair, the registry not added twice
	if _, _, ok := f.run(os.Getenv("PATH")); !ok {
		t.Fatal("not reinstalled")
	}
	registries, _ := os.ReadFile(filepath.Join(f.home, "registries"))
	if strings.Count(string(registries), "file://") != 1 {
		t.Fatalf("the registry added twice: %s", registries)
	}
	// without apt-get: dpkg
	must(t, os.Remove(filepath.Join(f.bins, "apt-get")))
	if _, asked, ok := f.run(os.Getenv("PATH")); !ok || !strings.Contains(asked, "dpkg -i") {
		t.Fatalf("not installed with dpkg:\n%s", asked)
	}
	// an rpm family: dnf with the .rpm
	f.name = "appkatalog-linux-amd64.rpm"
	must(t, os.WriteFile(filepath.Join(f.dl, f.name), []byte("an rpm"), 0o644))
	if _, err := pack.SignDownload(f.publisher, filepath.Join(f.dl, f.name)); err != nil {
		t.Fatal(err)
	}
	must(t, os.WriteFile(filepath.Join(f.dir, "os-release"), []byte("ID=fedora\n"), 0o644))
	if output, asked, ok := f.run(os.Getenv("PATH")); !ok || !strings.Contains(asked, "dnf install -y") || !strings.Contains(asked, ".rpm") {
		t.Fatalf("not installed with dnf:\n%s\n%s", asked, output)
	}
	// Arch: pacman -U with the .pkg.tar.zst
	f.name = "appkatalog-linux-amd64.pkg.tar.zst"
	must(t, os.WriteFile(filepath.Join(f.dl, f.name), []byte("an arch package"), 0o644))
	if _, err := pack.SignDownload(f.publisher, filepath.Join(f.dl, f.name)); err != nil {
		t.Fatal(err)
	}
	must(t, os.WriteFile(filepath.Join(f.dir, "os-release"), []byte("ID=arch\n"), 0o644))
	if output, asked, ok := f.run(os.Getenv("PATH")); !ok || !strings.Contains(asked, "pacman -U --noconfirm") || !strings.Contains(asked, ".pkg.tar.zst") {
		t.Fatalf("not installed with pacman:\n%s\n%s", asked, output)
	}
}

func TestInstallScriptTakesBackAFailedSetup(t *testing.T) {
	f := newInstallFixture(t, "2026.11.26")
	output, asked, ok := f.run(os.Getenv("PATH"), "FAKE_SETUP_FAILS=1")
	if ok || !strings.Contains(output, "taking the package out again") || !strings.Contains(asked, "dpkg -r appkatalog") {
		t.Fatalf("a failed setup went on, or the package stayed:\n%s\n%s", output, asked)
	}
	if _, err := os.Stat(filepath.Join(f.prefix, "bin", "appkatalog")); err == nil {
		t.Fatal("the package's CLI is still there")
	}
}

func TestInstallScriptWithoutOpenSSL(t *testing.T) {
	f := newInstallFixture(t, "2026.11.26")
	// a PATH with the tools it uses, but no openssl
	tools := filepath.Join(f.dir, "tools")
	must(t, os.MkdirAll(tools, 0o755))
	for _, tool := range []string{"sh", "cp", "mkdir", "rm", "mv", "mktemp", "sha256sum", "cut", "tr", "wc", "sed", "head",
		"grep", "chmod", "uname", "id", "sleep", "cat", "dirname", "basename"} {
		if path, err := exec.LookPath(tool); err == nil {
			must(t, os.Symlink(path, filepath.Join(tools, tool)))
		}
	}
	// refused by default, nothing installed
	output, asked, ok := f.run(tools)
	if ok || !strings.Contains(output, "can't be checked: not installed") {
		t.Fatalf("without openssl, installed by default:\n%s", output)
	}
	f.nothingInstalled(output, asked)
	// installed when asked for, said
	output, _, ok = f.run(tools, "APPKATALOG_ALLOW_UNVERIFIED=1")
	if !ok || !strings.Contains(output, "only the SHA-256") {
		t.Fatalf("without openssl, APPKATALOG_ALLOW_UNVERIFIED=1:\n%s", output)
	}
	// and a damaged package is still refused
	f2 := newInstallFixture(t, "2026.11.26")
	file := filepath.Join(f2.dl, f2.name)
	data, _ := os.ReadFile(file)
	must(t, os.WriteFile(file, append(data, 1), 0o644))
	output, asked, ok = f2.run(tools, "APPKATALOG_ALLOW_UNVERIFIED=1")
	if ok {
		t.Fatalf("a damaged package installed without openssl:\n%s", output)
	}
	f2.nothingInstalled(output, asked)
}

// fakePkgutil stands in for macOS's pkgutil: --check-signature, where
// FAKE_PKGUTIL says how the package's signature looks (signed, or none);
// installer's receipt (--pkg-info, --files, --forget) is the fake CLI in
// the prefix, its file listed relative to / as pkgutil lists them.
const fakePkgutil = `#!/bin/sh
echo "pkgutil $*" >>"$FAKE_LOG"
case $1 in
--pkg-info) [ -e "$FAKE_PREFIX/bin/$FAKE_NAME" ]; exit ;;
--only-files) [ ! -e "$FAKE_PREFIX/bin/$FAKE_NAME" ] || echo "${FAKE_PREFIX#/}/bin/$FAKE_NAME"; exit 0 ;;
--forget) exit 0 ;;
esac
case $FAKE_PKGUTIL in
signed)
	echo "Package \"$2\":"
	echo "   Status: signed by a developer certificate issued by Apple for distribution"
	echo "   Certificate Chain:"
	echo "    1. Developer ID Installer: Example Ltd (ABCDE12345)"
	exit 0 ;;
*)
	echo "Package \"$2\":"
	echo "   Status: no signature"
	exit 1 ;;
esac
`

// TestInstallScriptMacOS: on macOS (the owner, 2026-11-26) Homebrew's
// OpenSSL checks the Ed25519 signature when it is there; without it,
// macOS's own check of the package's signature (pkgutil): passed, refused
// when it fails or is missing or names another Developer ID team, and
// APPKATALOG_ALLOW_UNVERIFIED the override. pkgutil and installer are
// fakes: no Mac needed.
func TestInstallScriptMacOS(t *testing.T) {
	f := newInstallFixture(t, "2026.11.26")
	f.name = "appkatalog-macos-amd64.pkg"
	must(t, os.WriteFile(filepath.Join(f.dl, f.name), []byte("a macOS package"), 0o644))
	if _, err := pack.SignDownload(f.publisher, filepath.Join(f.dl, f.name)); err != nil {
		t.Fatal(err)
	}
	must(t, os.WriteFile(filepath.Join(f.bins, "installer"), []byte(fakeManager), 0o755))
	// a PATH with the tools it uses, but no openssl (macOS's LibreSSL can't: as none)
	tools := filepath.Join(f.dir, "tools")
	must(t, os.MkdirAll(tools, 0o755))
	for _, tool := range []string{"sh", "cp", "mkdir", "rm", "mv", "mktemp", "sha256sum", "cut", "tr", "wc", "sed", "head",
		"grep", "chmod", "uname", "id", "sleep", "cat", "dirname", "basename"} {
		if path, err := exec.LookPath(tool); err == nil {
			must(t, os.Symlink(path, filepath.Join(tools, tool)))
		}
	}
	mac := []string{"APPKATALOG_OS=Darwin", "APPKATALOG_ARCH=x86_64", "APPKATALOG_OPENSSL_CANDIDATES=/nonexistent/openssl"}
	withPkgutil := func(how string) []string {
		must(t, os.WriteFile(filepath.Join(f.bins, "pkgutil"), []byte(fakePkgutil), 0o755))
		return append(append([]string{}, mac...), "FAKE_PKGUTIL="+how)
	}

	// Homebrew's OpenSSL (a candidate path) checks the Ed25519 signature; pkgutil's check not asked
	openssl, err := exec.LookPath("openssl")
	if err != nil {
		t.Fatal(err)
	}
	env := append(withPkgutil("signed"), "APPKATALOG_OPENSSL_CANDIDATES=/nonexistent/openssl "+openssl)
	output, asked, ok := f.run(tools, env...)
	if !ok || !strings.Contains(output, "SHA-256 and signature checked") || strings.Contains(asked, "pkgutil --check-signature") ||
		!strings.Contains(asked, "installer -pkg") {
		t.Fatalf("with Homebrew's OpenSSL:\n%s\n%s", output, asked)
	}

	// no openssl: pkgutil's check passes
	output, asked, ok = f.run(tools, withPkgutil("signed")...)
	if !ok || !strings.Contains(output, "macOS's own check of the package's signature") || !strings.Contains(asked, "pkgutil --check-signature") {
		t.Fatalf("pkgutil signed:\n%s\n%s", output, asked)
	}

	// pkgutil's check fails: refused, nothing installed (the earlier installs taken away first)
	reset := func() {
		must(t, os.RemoveAll(filepath.Join(f.home, ".appkatalog")))
		must(t, os.RemoveAll(f.prefix))
	}
	reset()
	output, asked, ok = f.run(tools, withPkgutil("none")...)
	if ok || !strings.Contains(output, "macOS's check of the package's signature failed") {
		t.Fatalf("pkgutil not signed:\n%s", output)
	}
	f.nothingInstalled(output, asked)

	// the release names another Developer ID team: refused
	team := strings.ReplaceAll(string(must2(os.ReadFile(f.script))), "MAC_TEAM=''", "MAC_TEAM='ZZZZZ99999'")
	must(t, os.WriteFile(f.script, []byte(team), 0o755))
	reset()
	output, asked, ok = f.run(tools, withPkgutil("signed")...)
	if ok || !strings.Contains(output, "not signed by the Developer ID team ZZZZZ99999") {
		t.Fatalf("another team:\n%s", output)
	}
	f.nothingInstalled(output, asked)
	// its own team: passed
	ours := strings.ReplaceAll(team, "MAC_TEAM='ZZZZZ99999'", "MAC_TEAM='ABCDE12345'")
	must(t, os.WriteFile(f.script, []byte(ours), 0o755))
	if output, asked, ok := f.run(tools, withPkgutil("signed")...); !ok || !strings.Contains(output, "the Developer ID team ABCDE12345") {
		t.Fatalf("its own team:\n%s\n%s", output, asked)
	}

	// no pkgutil at all: refused; APPKATALOG_ALLOW_UNVERIFIED the override
	must(t, os.Remove(filepath.Join(f.bins, "pkgutil")))
	reset()
	output, asked, ok = f.run(tools, mac...)
	if ok || !strings.Contains(output, "no pkgutil") {
		t.Fatalf("no pkgutil:\n%s", output)
	}
	f.nothingInstalled(output, asked)
	if output, _, ok := f.run(tools, append(append([]string{}, mac...), "APPKATALOG_ALLOW_UNVERIFIED=1")...); !ok || !strings.Contains(output, "only the SHA-256") {
		t.Fatalf("no pkgutil, APPKATALOG_ALLOW_UNVERIFIED=1:\n%s", output)
	}
}

func must2(data []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return data
}

// TestInstallScriptMacOSTakesBackAFailedSetup: on macOS a failed setup
// takes a package it installed out again, as on the other systems
// (installer removes nothing: the receipt's files, then pkgutil --forget),
// and leaves one that was installed before (found by its receipt). Found on
// a Mac, 2026-11-26: the macOS package stayed while the script said it was
// taken out.
func TestInstallScriptMacOSTakesBackAFailedSetup(t *testing.T) {
	f := newInstallFixture(t, "2026.11.26")
	f.name = "appkatalog-macos-amd64.pkg"
	must(t, os.WriteFile(filepath.Join(f.dl, f.name), []byte("a macOS package"), 0o644))
	if _, err := pack.SignDownload(f.publisher, filepath.Join(f.dl, f.name)); err != nil {
		t.Fatal(err)
	}
	must(t, os.WriteFile(filepath.Join(f.bins, "installer"), []byte(fakeManager), 0o755))
	must(t, os.WriteFile(filepath.Join(f.bins, "pkgutil"), []byte(fakePkgutil), 0o755))
	openssl, err := exec.LookPath("openssl")
	if err != nil {
		t.Fatal(err)
	}
	mac := []string{"APPKATALOG_OS=Darwin", "APPKATALOG_ARCH=x86_64", "APPKATALOG_OPENSSL_CANDIDATES=" + openssl, "FAKE_SETUP_FAILS=1"}
	cli := filepath.Join(f.prefix, "bin", "appkatalog")
	output, asked, ok := f.run(os.Getenv("PATH"), mac...)
	if ok || !strings.Contains(output, "taking the package out again") || !strings.Contains(asked, "pkgutil --forget net.appkatalog.pkg.appkatalog") {
		t.Fatalf("a failed setup went on, or the package stayed:\n%s\n%s", output, asked)
	}
	if _, err := os.Stat(cli); err == nil {
		t.Fatal("the package's CLI is still there")
	}
	// installed before: a failed setup leaves it
	must(t, os.MkdirAll(filepath.Dir(cli), 0o755))
	must(t, os.WriteFile(cli, must2(os.ReadFile(filepath.Join(f.dir, "cli"))), 0o755))
	output, asked, ok = f.run(os.Getenv("PATH"), mac...)
	if ok || strings.Contains(asked, "--forget") {
		t.Fatalf("a package installed before was taken out:\n%s\n%s", output, asked)
	}
	if _, err := os.Stat(cli); err != nil {
		t.Fatal("the package installed before is gone")
	}
}
