package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/sign"
	"goframework.io/cliflags"
)

type initFlags struct {
	App       string `flagName:"app" flagDescription:"the app's ID, <publisher>/<name> (default example.com/<the folder's name>)"`
	Platforms string `flagName:"platforms" flagDescription:"the platforms, <goos>/<goarch>, repeated or comma-separated (default the six suite systems on amd64 and arm64)"`
	Dir       string `argName:"dir" flagDefault:"." flagDescription:"the developer's folder"`
}

type checkFlags struct {
	Dir string `argName:"dir" flagDefault:"." flagDescription:"the developer's folder"`
}

type buildFlags struct {
	Version   string `flagName:"version" flagRequired:"true" flagDescription:"the version to build"`
	Channel   string `flagName:"channel" flagDescription:"the channels it is in, repeated or comma-separated (default the app's first)"`
	Seq       int64  `flagName:"seq" flagDescription:"the release sequence number (default: from --registry, else from earlier builds in --out)"`
	Registry  string `flagName:"registry" flagDescription:"a registry folder whose manifest of the app gives the sequence number"`
	Out       string `flagName:"out" flagDescription:"the output folder (default DIR/out)"`
	Platforms string `flagName:"platforms" flagDescription:"the platforms to build, repeated or comma-separated (default the source's)"`
	NoCEF     bool   `flagName:"no-cef" flagDescription:"a fat app shipped slim: CEF's files left out (the folder holding libcef, its locales/); the source requires the CEF runtime there (spec 2.5)"`
	Dir       string `argName:"dir" flagDefault:"." flagDescription:"the developer's folder"`
}

type signFlags struct {
	Key    string `flagName:"key" flagDescription:"the publisher's secret key file"`
	KeyEnv string `flagName:"key-env" flagDescription:"an environment variable holding the secret key file's text"`
	Build  string `argName:"build" flagRequired:"true" flagDescription:"the build folder, out/<version>"`
}

type verifyFlags struct {
	Build string `argName:"build" flagRequired:"true" flagDescription:"the build folder, out/<version>"`
	Key   string `flagName:"key" flagDescription:"a public key <id>:ed25519:<key>, repeated"`
	Proof string `flagName:"proof" flagDescription:"the publisher's proof file, whose keys verify"`
}

type keyNewFlags struct {
	Out       string `flagName:"out" flagDescription:"the secret key file to write, 0600 (default <key id>.key)"`
	Publisher string `flagName:"publisher" flagDescription:"a publisher ID: also print the proof file to publish"`
	Name      string `flagName:"name" flagDescription:"the publisher's display name, in English, for the proof file"`
	URL       string `flagName:"url" flagDescription:"the publisher's home page, for the proof file"`
	Also      string `flagName:"also" flagDescription:"a further place serving the same proof file, a domain or a forge account (github.com/<user>), repeated"`
}

type keyProofFlags struct {
	Proof string `argName:"proof" flagRequired:"true" flagDescription:"the proof file, changed in place"`
	Also  string `flagName:"also" flagDescription:"a further place to list, a domain or a forge account (github.com/<user>), repeated"`
	Drop  string `flagName:"drop" flagDescription:"a listed place to take out, repeated"`
}

type keyPEMFlags struct {
	Key    string `flagName:"key" flagDescription:"a secret key file: its public key"`
	Public string `flagName:"public" flagDescription:"a public key <id>:ed25519:<key>"`
}

type downloadSignFlags struct {
	Key    string `flagName:"key" flagDescription:"the publisher's secret key file"`
	KeyEnv string `flagName:"key-env" flagDescription:"an environment variable holding the secret key file's text"`
	File   string `argName:"file" flagRequired:"true" flagDescription:"the file to sign"`
}

type downloadVerifyFlags struct {
	Key  string `flagName:"key" flagRequired:"true" flagDescription:"the publisher's public key <id>:ed25519:<key>"`
	File string `argName:"file" flagRequired:"true" flagDescription:"the file to verify"`
}

type keyRotateFlags struct {
	Old       string `flagName:"old" flagRequired:"true" flagDescription:"the old secret key file"`
	New       string `flagName:"new" flagRequired:"true" flagDescription:"the new secret key file"`
	Publisher string `flagName:"publisher" flagRequired:"true" flagDescription:"the publisher ID"`
}

type registryInitFlags struct {
	Dir    string `argName:"dir" flagRequired:"true" flagDescription:"the registry folder"`
	ID     string `argName:"id" flagRequired:"true" flagDescription:"the registry's ID, a domain or a slug"`
	URL    string `flagName:"url" flagRequired:"true" flagDescription:"its base URL, https:// or file:// (a folder's path is its file:// URL)"`
	Name   string `flagName:"name" flagDescription:"its name, in English (default the ID)"`
	Home   string `flagName:"home" flagDescription:"its web page, https://"`
	Expiry string `flagName:"expiry" flagDefault:"168h" flagDescription:"how long an index is valid"`
}

type registryKeyringFlags struct {
	Dir      string `argName:"dir" flagRequired:"true" flagDescription:"the registry folder"`
	Root     string `flagName:"root" flagRequired:"true" flagDescription:"the root's secret key file (kept offline)"`
	Index    string `flagName:"index" flagRequired:"true" flagDescription:"an index key <id>:ed25519:<key>, repeated"`
	Approval string `flagName:"approval" flagDescription:"an approval key <id>:ed25519:<key>, repeated"`
	Valid    string `flagName:"valid" flagDefault:"8760h" flagDescription:"how long the keyring is valid"`
}

type registryAddFlags struct {
	Dir   string `argName:"dir" flagRequired:"true" flagDescription:"the registry folder"`
	Build string `argName:"build" flagRequired:"true" flagDescription:"the signed build, out/<version>"`
	Proof string `flagName:"proof" flagDescription:"the publisher's proof file (required the first time)"`
	Host  bool   `flagName:"host" flagDescription:"copy the files into the registry, its URL first"`
}

type registryApproveFlags struct {
	Dir     string `argName:"dir" flagRequired:"true" flagDescription:"the registry folder"`
	Release string `argName:"release" flagRequired:"true" flagDescription:"<app>@<version>"`
	Key     string `flagName:"key" flagDescription:"an approval key's secret key file"`
	KeyEnv  string `flagName:"key-env" flagDescription:"an environment variable holding it"`
}

type publishFlags struct {
	Store  string `flagName:"store" flagRequired:"true" flagDescription:"the store's address, https://appkatalog.net"`
	Key    string `flagName:"key" flagDescription:"the publisher's secret key file (the one that signed the build)"`
	KeyEnv string `flagName:"key-env" flagDescription:"an environment variable holding the secret key file's text"`
	Build  string `argName:"build" flagRequired:"true" flagDescription:"the signed build, out/<version>"`
}

type storeStatusFlags struct {
	Store  string `flagName:"store" flagRequired:"true" flagDescription:"the store's address"`
	Key    string `flagName:"key" flagDescription:"the publisher's secret key file"`
	KeyEnv string `flagName:"key-env" flagDescription:"an environment variable holding the secret key file's text"`
	Upload string `argName:"upload" flagRequired:"true" flagDescription:"the upload's ID"`
}

type registrySubmitFlags struct {
	URL   string `argName:"url" flagRequired:"true" flagDescription:"the registry's base URL"`
	Store string `flagName:"store" flagDefault:"https://appkatalog.net/" flagDescription:"the store whose directory lists it"`
}

type registryDirectoryAddFlags struct {
	Dir   string `argName:"dir" flagRequired:"true" flagDescription:"the directory's registry folder"`
	URL   string `argName:"url" flagRequired:"true" flagDescription:"the listed registry's base URL"`
	Proof string `flagName:"proof" flagDescription:"its domain's proof file, where the domain cannot be read"`
	From  string `flagName:"from" flagDescription:"read its index from here (a staged copy) rather than from URL"`
}

type registryDirectoryRemoveFlags struct {
	Dir string `argName:"dir" flagRequired:"true" flagDescription:"the directory's registry folder"`
	ID  string `argName:"id" flagRequired:"true" flagDescription:"the listed registry's ID"`
}

type registryProofFlags struct {
	Dir   string `argName:"dir" flagRequired:"true" flagDescription:"the registry folder"`
	Proof string `flagName:"proof" flagRequired:"true" flagDescription:"its domain's proof file, changed in place"`
	Also  string `flagName:"also" flagDescription:"also list a further place serving the same proof file, a domain or a forge account, repeated"`
}

type storeYankFlags struct {
	Store   string `flagName:"store" flagRequired:"true" flagDescription:"the store's address"`
	Key     string `flagName:"key" flagDescription:"the publisher's secret key file"`
	KeyEnv  string `flagName:"key-env" flagDescription:"an environment variable holding the secret key file's text"`
	Release string `argName:"release" flagRequired:"true" flagDescription:"<app>@<version>"`
	Reason  string `flagName:"reason" flagRequired:"true" flagDescription:"why, in English"`
}

type brandInitFlags struct {
	Dir  string `argName:"dir" flagRequired:"true" flagDescription:"the brand folder"`
	ID   string `argName:"id" flagRequired:"true" flagDescription:"the brand's ID, a slug"`
	Name string `flagName:"name" flagRequired:"true" flagDescription:"the edition's name, in English"`
	Key  string `flagName:"key" flagRequired:"true" flagDescription:"the brand key's public part, <id>:ed25519:<key> (key new makes one)"`
}

type brandSignFlags struct {
	Dir    string `argName:"dir" flagRequired:"true" flagDescription:"the brand folder"`
	Key    string `flagName:"key" flagDescription:"the brand key's secret file"`
	KeyEnv string `flagName:"key-env" flagDescription:"an environment variable holding it"`
}

type brandBuildFlags struct {
	Dir    string `argName:"dir" flagRequired:"true" flagDescription:"the brand folder"`
	Source string `flagName:"source" flagRequired:"true" flagDescription:"appkatalog's source (a released version's)"`
	Out    string `flagName:"out" flagRequired:"true" flagDescription:"where the edition's programs go"`
	NoGUI  bool   `flagName:"no-gui" flagDescription:"skip appkatalog-gui (built by default: desktop-web fat, CEF's runtime goes beside it)"`
}

type brandBakeFlags struct {
	Dir    string `argName:"dir" flagRequired:"true" flagDescription:"the brand folder"`
	Source string `flagName:"source" flagRequired:"true" flagDescription:"appkatalog's source (a released version's)"`
	Into   string `flagName:"into" flagRequired:"true" flagDescription:"where the branded source goes (a new folder)"`
	Out    string `flagName:"out" flagRequired:"true" flagDescription:"where the edition's icons go (OUT/icons)"`
}

type registryTakedownFlags struct {
	Dir     string `argName:"dir" flagRequired:"true" flagDescription:"the registry folder"`
	Release string `argName:"release" flagRequired:"true" flagDescription:"<app>@<version>"`
	Reason  string `flagName:"reason" flagRequired:"true" flagDescription:"why, in English"`
}

type registryRemoveFlags struct {
	Dir     string `argName:"dir" flagRequired:"true" flagDescription:"the registry folder"`
	Release string `argName:"release" flagRequired:"true" flagDescription:"<app>@<version>"`
	Force   bool   `flagName:"force" flagDescription:"remove the only release left in a channel too"`
}

type registryRevokeKeyFlags struct {
	Dir       string `argName:"dir" flagRequired:"true" flagDescription:"the registry folder"`
	Publisher string `argName:"publisher" flagRequired:"true" flagDescription:"the publisher ID"`
	KeyID     string `argName:"key-id" flagRequired:"true" flagDescription:"the key's ID"`
	Since     string `flagName:"since" flagRequired:"true" flagDescription:"compromised since, RFC 3339 (2026-11-01T00:00:00Z)"`
	Reason    string `flagName:"reason" flagRequired:"true" flagDescription:"why, in English"`
}

type registryBuildFlags struct {
	Dir         string `argName:"dir" flagRequired:"true" flagDescription:"the registry folder"`
	IndexKey    string `flagName:"index-key" flagDescription:"an index key's secret key file"`
	IndexKeyEnv string `flagName:"index-key-env" flagDescription:"an environment variable holding it"`
	Expiry      string `flagName:"expiry" flagDescription:"how long the index is valid (default registry.json's)"`
}

type registryCheckFlags struct {
	Registry string `argName:"registry" flagRequired:"true" flagDescription:"the registry: a folder, file:// or https://"`
	Root     string `flagName:"root" flagRequired:"true" flagDescription:"the registry's root key <id>:ed25519:<key>"`
	Files    bool   `flagName:"files" flagDescription:"also fetch every file from each of its URLs and check it"`
	Proof    string `flagName:"proof" flagDescription:"a publisher's proof file, repeated (a folder registry's publishers/ by default, else the keys the index vouches for)"`
}

type releaseFlags struct {
	Version     string `flagName:"version" flagRequired:"true" flagDescription:"the version to release"`
	Channel     string `flagName:"channel" flagDescription:"the channels it is in, repeated or comma-separated (default the app's first)"`
	Seq         int64  `flagName:"seq" flagDescription:"the release sequence number"`
	Out         string `flagName:"out" flagDescription:"the output folder (default DIR/out)"`
	Platforms   string `flagName:"platforms" flagDescription:"the platforms to build (default the source's)"`
	Key         string `flagName:"key" flagDescription:"the publisher's secret key file"`
	KeyEnv      string `flagName:"key-env" flagDescription:"an environment variable holding it (a CI secret)"`
	To          string `flagName:"to" flagDescription:"a registry folder to add the release to and build (self-hosting)"`
	Proof       string `flagName:"proof" flagDescription:"with --to: the publisher's proof file (required the first time)"`
	IndexKey    string `flagName:"index-key" flagDescription:"with --to: an index key's secret key file"`
	IndexKeyEnv string `flagName:"index-key-env" flagDescription:"with --to: an environment variable holding it"`
	Store       string `flagName:"store" flagDescription:"a store's URL (not yet: milestone 3)"`
	Dir         string `argName:"dir" flagDefault:"." flagDescription:"the developer's folder"`
}

// lists are the flags each command takes repeated, by its path: the
// pass in main.go joins their values, a line apart (cliflags' flags are
// scalar, a repeated one its last value).
var lists = map[string][]string{
	"init":             {"platforms"},
	"build":            {"channel", "platforms"},
	"verify":           {"key"},
	"registry keyring": {"index", "approval"},
	"registry check":   {"proof"},
	"registry proof":   {"also"},
	"key new":          {"also"},
	"key proof":        {"also", "drop"},
	"release":          {"channel", "platforms"},
}

// parents are the commands that only hold others.
var parents = map[string]bool{"key": true, "registry": true, "store": true, "brand": true, "runtime": true}

type runtimeCEFFlags struct {
	CEF       string `flagName:"cef" flagRequired:"true" flagDescription:"CEF's Release files (resources beside libcef), fat-native's wrapper and cwv_helper built against them, LICENSE.txt and CREDITS.html"`
	API       int    `flagName:"api" flagRequired:"true" flagDescription:"the wrapper's API version (cwv_api_version): the link desktop-web/cef/<API>"`
	App       string `flagName:"app" flagDefault:"appkatalog.net/cef" flagDescription:"the runtime's ID"`
	Publisher string `flagName:"publisher" flagDescription:"the publisher's name (default its ID)"`
	Platform  string `flagName:"platform" flagDefault:"linux/amd64" flagDescription:"the platform the files are for"`
	NoStrip   bool   `flagName:"no-strip" flagDescription:"keep the libraries' debug information"`
	Out       string `argName:"out" flagRequired:"true" flagDescription:"the source folder to make (empty or new)"`
}

// newCLI is the command tree; handlers write to out.
func newCLI(out io.Writer) (*cliflags.Command, error) {
	ctx := context.Background()
	command := func(name, description string, flags any, handler func(any) error, examples ...string) *cliflags.Command {
		return &cliflags.Command{Name: name, Description: description, Flags: flags, Examples: examples,
			Handler: func(invocation *cliflags.Invocation) error { return handler(invocation.Flags) }}
	}
	key := &cliflags.Command{Name: "key", Description: "Make a key pair; write a rotation statement"}
	if err := key.AddCommand(
		command("new", "Make an Ed25519 key pair: the secret key file (0600), the public key printed, and with --publisher the proof file to publish",
			keyNewFlags{}, func(flags any) error { return keyNew(out, flags.(keyNewFlags)) },
			name+" key new --out publisher.key --publisher example.com --name Example --also github.com/example"),
		command("proof", "List or take out the further places serving a proof file (each proves the publisher once more: gold, platinum), and print every location to publish it at (FILE [--also PLACE] [--drop PLACE])",
			keyProofFlags{}, func(flags any) error { return keyProof(out, flags.(keyProofFlags)) },
			name+" key proof appkatalog.json --also example.org --also codeberg.org/example --also github.com/example/tool"),
		command("pem", "Print a public key as PEM (SubjectPublicKeyInfo), as openssl reads it: the key an install script pins (--key FILE | --public KEY)",
			keyPEMFlags{}, func(flags any) error { return keyPEM(out, flags.(keyPEMFlags)) },
			name+" key pem --key appkatalog.key"),
		command("rotate", "Print the rotation statement from the old key to the new one, signed by the old, for the proof file's rotations",
			keyRotateFlags{}, func(flags any) error { return keyRotate(out, flags.(keyRotateFlags)) },
			name+" key rotate --old old.key --new new.key --publisher example.com"),
	); err != nil {
		return nil, err
	}
	reg := &cliflags.Command{Name: "registry", Description: "Keep a company's own static registry folder"}
	if err := reg.AddCommand(
		command("init", "Make a registry folder: registry.json (DIR ID --url URL)",
			registryInitFlags{}, func(flags any) error { return registryInit(out, flags.(registryInitFlags)) },
			name+" registry init site/ apps.example.com --url https://apps.example.com/"),
		command("keyring", "Write keyring.json: the index and approval keys, signed by the root key (DIR --root FILE --index KEY)",
			registryKeyringFlags{}, func(flags any) error { return registryKeyring(out, flags.(registryKeyringFlags)) },
			name+" registry keyring site/ --root root.key --index a72c20d297acd430:ed25519:... --approval 9d01798378d0f311:ed25519:..."),
		command("add", "Add a signed build to the registry (DIR OUT/VERSION)",
			registryAddFlags{}, func(flags any) error { return registryAdd(out, flags.(registryAddFlags)) },
			name+" registry add site/ out/1.2.0 --proof appkatalog.json --host"),
		command("approve", "Approve a version with an approval key (DIR APP@VERSION)",
			registryApproveFlags{}, func(flags any) error { return registryApprove(out, flags.(registryApproveFlags)) },
			name+" registry approve site/ example.com/hello@1.2.0 --key approval.key"),
		command("yank", "Hide a version from new installs (DIR APP@VERSION --reason TEXT)",
			registryTakedownFlags{}, func(flags any) error { return registryTakedown(out, flags.(registryTakedownFlags), false) },
			name+" registry yank site/ example.com/hello@1.2.0 --reason \"Crashes on start\""),
		command("revoke", "Mark a version dangerous: clients warn and offer its removal (DIR APP@VERSION --reason TEXT)",
			registryTakedownFlags{}, func(flags any) error { return registryTakedown(out, flags.(registryTakedownFlags), true) },
			name+" registry revoke site/ example.com/hello@1.2.0 --reason \"Uploads files\""),
		command("remove", "Drop a version from the registry: its manifest entry and its hosted files; not a yank (DIR APP@VERSION)",
			registryRemoveFlags{}, func(flags any) error { return registryRemove(out, flags.(registryRemoveFlags)) },
			name+" registry remove site/ example.com/hello@1.2.0"),
		command("revoke-key", "Mark a publisher's key compromised since a time (DIR PUBLISHER KEYID --since TIME --reason TEXT)",
			registryRevokeKeyFlags{}, func(flags any) error { return registryRevokeKey(out, flags.(registryRevokeKeyFlags)) },
			name+" registry revoke-key site/ example.com 5be1c0de44a1f2e9 --since 2026-10-30T00:00:00Z --reason \"Stolen\""),
		command("build", "Write and sign the index, the listing and the hash-named manifests; run again before the index expires (DIR)",
			registryBuildFlags{}, func(flags any) error { return registryBuild(out, flags.(registryBuildFlags)) },
			name+" registry build site/ --index-key-env AK_INDEX_KEY"),
		command("submit", "Ask a store to list your registry in its directory: checked by its keys and its domain's proof file (URL [--store URL])",
			registrySubmitFlags{}, func(flags any) error { return registrySubmit(ctx, out, flags.(registrySubmitFlags)) },
			name+" registry submit https://example.com/appkatalog/"),
		command("directory-add", "List a registry in this registry's directory, checked by its keys and domain (DIR URL [--proof FILE])",
			registryDirectoryAddFlags{}, func(flags any) error { return registryDirectoryAdd(ctx, out, flags.(registryDirectoryAddFlags)) },
			name+" registry directory-add site/ https://example.com/appkatalog/"),
		command("directory-remove", "Take a registry out of this registry's directory (DIR ID)",
			registryDirectoryRemoveFlags{}, func(flags any) error {
				f := flags.(registryDirectoryRemoveFlags)
				if err := pack.UnlistRegistry(f.Dir, f.ID); err != nil {
					return err
				}
				fmt.Fprintf(out, "%s is out of the directory; registry build signs it out\n", f.ID)
				return nil
			},
			name+" registry directory-remove site/ example.com"),
		command("proof", "Name this registry (its URL and root key) in its domain's proof file, for directories (DIR --proof FILE)",
			registryProofFlags{}, func(flags any) error {
				f := flags.(registryProofFlags)
				if err := pack.ProofAddRegistry(f.Dir, f.Proof); err != nil {
					return err
				}
				fmt.Fprintf(out, "%s names the registry now\n", f.Proof)
				return editProofPlaces(out, f.Proof, splitList(f.Also, false), nil)
			},
			name+" registry proof site/ --proof appkatalog.json"),
		command("check", "Check a registry as a client would (DIR_OR_URL --root KEY)",
			registryCheckFlags{}, func(flags any) error { return registryCheck(out, flags.(registryCheckFlags)) },
			name+" registry check https://apps.example.com/ --root fcc7561dba53cb9e:ed25519:... --files"),
	); err != nil {
		return nil, err
	}
	storeGroup := &cliflags.Command{Name: "store", Description: "A store's uploads: their state, a version withdrawn"}
	if err := storeGroup.AddCommand(
		command("status", "An upload's state at the store: live, waiting for a curator, or rejected and why (ID --store URL --key FILE)",
			storeStatusFlags{}, func(flags any) error { return storeStatus(ctx, out, flags.(storeStatusFlags)) },
			name+" store status 12 --store https://appkatalog.net --key-env AK_KEY"),
		command("yank", "Withdraw a version of yours from new installs at the store (APP@VERSION --reason TEXT --store URL --key FILE)",
			storeYankFlags{}, func(flags any) error { return storeYank(ctx, out, flags.(storeYankFlags)) },
			name+" store yank example.com/hello@1.2.0 --reason \"Crashes on start\" --store https://appkatalog.net --key-env AK_KEY"),
	); err != nil {
		return nil, err
	}
	brandGroup := &cliflags.Command{Name: "brand", Description: "A branded appkatalog edition: its name, logo, colours, registries and policy"}
	if err := brandGroup.AddCommand(
		command("init", "Write a starter brand folder: brand.json and config.json (DIR ID --name NAME --key KEY)",
			brandInitFlags{}, func(flags any) error { return brandInit(out, flags.(brandInitFlags)) },
			name+" brand init acme/ acme-apps --name \"ACME Apps\" --key 5f20929b9c0fa417:ed25519:..."),
		command("sign-config", "Sign config.json (the registries, users' registries, the policy) with the brand key into config.signed.json (DIR --key FILE)",
			brandSignFlags{}, func(flags any) error { return brandSign(out, flags.(brandSignFlags)) },
			name+" brand sign-config acme/ --key-env AK_BRAND_KEY"),
		command("build", "Build the edition: appkatalog's source with the brand baked in (DIR --source SRC --out OUT)",
			brandBuildFlags{}, func(flags any) error { return brandBuild(ctx, out, flags.(brandBuildFlags)) },
			name+" brand build acme/ --source appkatalog-0.1.0/ --out dist/"),
		command("bake", "Make a branded edition's source: appkatalog's copied with the brand baked in, the icons in OUT/icons (the release pipeline then builds it for each platform)",
			brandBakeFlags{}, func(flags any) error {
				f := flags.(brandBakeFlags)
				if err := pack.BrandBake(f.Dir, f.Source, f.Into, f.Out); err != nil {
					return err
				}
				fmt.Fprintf(out, "baked %s into %s\n", f.Dir, f.Into)
				return nil
			},
			name+" brand bake acme --source . --into /tmp/acme-src --out /tmp/acme"),
	); err != nil {
		return nil, err
	}
	root := &cliflags.Command{Name: name, Description: "Package apps for appkatalog and keep a static registry"}
	if err := root.AddGroup("Release",
		command("init", "Write a starter appkatalog-app.json and the dist/<os>-<arch>/ folders ([DIR])",
			initFlags{}, func(flags any) error { return initApp(out, flags.(initFlags)) },
			name+" init --app example.com/hello"),
		command("check", "Check appkatalog-app.json and the dist folders as the store will ([DIR])",
			checkFlags{}, func(flags any) error { return checkApp(out, flags.(checkFlags)) }),
		command("build", "Build out/<version>/: the archives, the pictures, release.json, app.json, urls.json ([DIR])",
			buildFlags{}, func(flags any) error { return buildApp(ctx, out, flags.(buildFlags)) },
			name+" build --version 1.2.0 --channel beta"),
		command("sign", "Sign a build's release and app records (OUT/VERSION --key FILE | --key-env NAME)",
			signFlags{}, func(flags any) error { return signBuild(out, flags.(signFlags)) },
			name+" sign out/1.2.0 --key-env AK_KEY"),
		command("download-sign", "Sign a download of appkatalog's own (an archive, a package, an install script): FILE.sha256 and FILE.ed25519 beside it (FILE --key FILE | --key-env NAME)",
			downloadSignFlags{}, func(flags any) error { return downloadSign(out, flags.(downloadSignFlags)) },
			name+" download-sign dl/appkatalog-2026.11.25-linux-amd64.tar.xz --key appkatalog.key"),
		command("download-verify", "Verify a download against FILE.sha256 and FILE.ed25519 (FILE --key ID:ed25519:KEY)",
			downloadVerifyFlags{}, func(flags any) error { return downloadVerify(out, flags.(downloadVerifyFlags)) },
			name+" download-verify appkatalog-2026.11.25-linux-amd64.tar.xz --key KEY"),
		command("verify", "Verify a build's signatures and every file's checksum (OUT/VERSION --key KEY | --proof FILE)",
			verifyFlags{}, func(flags any) error { return verifyBuild(out, flags.(verifyFlags)) },
			name+" verify out/1.2.0 --proof appkatalog.json"),
		command("publish", "Upload a signed build to a store (appkatalog-registry): the signature is the login; a new publisher's first publish waits for a curator (OUT/VERSION --store URL --key FILE)",
			publishFlags{}, func(flags any) error { return publish(ctx, out, flags.(publishFlags)) },
			name+" publish out/1.2.0 --store https://appkatalog.net --key-env AK_KEY"),
		command("release", "Check, build, sign and, with --to, add to a self-hosted registry and build it, in one step ([DIR])",
			releaseFlags{}, func(flags any) error { return releaseApp(ctx, out, flags.(releaseFlags)) },
			name+" release --version 1.2.0 --key-env AK_KEY --to site/ --index-key-env AK_INDEX_KEY"),
	); err != nil {
		return nil, err
	}
	runtimeGroup := &cliflags.Command{Name: "runtime", Description: "Make a runtime's source folder (spec 2.5): what apps need and nobody runs"}
	if err := runtimeGroup.AddCommand(
		command("cef", "Make the CEF runtime's source folder: CEF and fat-native's wrapper, stripped, RUNPATH $ORIGIN, its licences; then build, sign and add it as any app (OUT --cef DIR --api N)",
			runtimeCEFFlags{}, func(flags any) error {
				f := flags.(runtimeCEFFlags)
				if err := pack.CEFRuntime(pack.CEFRuntimeOptions{CEF: f.CEF, Out: f.Out, App: f.App, Publisher: f.Publisher, API: f.API, Platform: f.Platform, NoStrip: f.NoStrip}); err != nil {
					return err
				}
				fmt.Fprintf(out, "%s: the runtime %s (link desktop-web/cef/%d), next: %s build --version <CEF's version> %s\n", f.Out, f.App, f.API, name, f.Out)
				return nil
			},
			name+" runtime cef cef-src --cef /opt/gfcef/run --api 6 && "+name+" build --version 156.0.28 cef-src"),
	); err != nil {
		return nil, err
	}
	if err := root.AddGroup("Keys and registries", key, reg, storeGroup, brandGroup, runtimeGroup); err != nil {
		return nil, err
	}
	if err := root.AddGroup("appkatalog itself", osPackageCommand(out)); err != nil {
		return nil, err
	}
	return root, nil
}

// secretFrom reads a secret key from a file or an environment variable:
// exactly one of them.
func secretFrom(file, env, fileFlag, envFlag string) (sign.Secret, error) {
	switch {
	case file != "" && env != "":
		return sign.Secret{}, usage("--%s and --%s: one of them", fileFlag, envFlag)
	case file != "":
		return sign.ReadSecretFile(file)
	case env != "":
		return sign.ReadSecretEnv(env)
	}
	return sign.Secret{}, usage("missing --%s FILE or --%s NAME", fileFlag, envFlag)
}

func required(value, flag string) error {
	if value == "" {
		return usage("missing %s", flag)
	}
	return nil
}

func duration(value, flag string) (time.Duration, error) {
	if value == "" {
		return 0, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return 0, usage("%s %q: a duration such as 168h", flag, value)
	}
	return parsed, nil
}

func publicKeys(value, flag string) ([]sign.Public, error) {
	var keys []sign.Public
	for _, text := range splitList(value, true) {
		key, err := sign.ParseIDPublic(text)
		if err != nil {
			return nil, usage("%s: %v", flag, err)
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// proofKeys are a proof file's keys, read for the publisher it names.
func proofKeys(path string) (string, []byte, []sign.Public, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, nil, err
	}
	var head struct {
		Publisher string `json:"publisher"`
	}
	if err := format.Decode(path, data, &head); err != nil {
		return "", nil, nil, err
	}
	proof, err := format.ParseProof(data, head.Publisher)
	if err != nil {
		return "", nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	var keys []sign.Public
	for _, key := range proof.Keys {
		public, err := sign.ParseIDPublic(key.ID + ":" + key.Public)
		if err != nil {
			return "", nil, nil, err
		}
		keys = append(keys, public)
	}
	return proof.Publisher, data, keys, nil
}

// appVersion splits <app>@<version>.
func appVersion(value string) (string, string, error) {
	cut := strings.LastIndexByte(value, '@')
	if cut < 1 || cut == len(value)-1 {
		return "", "", usage("%q: <app>@<version>", value)
	}
	return value[:cut], value[cut+1:], nil
}

func initApp(out io.Writer, flags initFlags) error {
	platforms := splitList(flags.Platforms, true)
	if err := pack.Init(flags.Dir, flags.App, platforms); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %s and the dist folders; fill dist/<os>-<arch>/ and edit the file, then: %s check\n", filepath.Join(flags.Dir, pack.SourceFile), name)
	return nil
}

func checkApp(out io.Writer, flags checkFlags) error {
	if err := pack.Check(flags.Dir); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: ok\n", filepath.Join(flags.Dir, pack.SourceFile))
	return nil
}

func buildOptions(dir, version, channel, platforms, out, registryDir string, seq int64) pack.BuildOptions {
	return pack.BuildOptions{Dir: dir, Version: version, Channels: splitList(channel, true), Seq: seq,
		Registry: registryDir, Out: out, Platforms: splitList(platforms, true)}
}

func buildApp(ctx context.Context, out io.Writer, flags buildFlags) error {
	options := buildOptions(flags.Dir, flags.Version, flags.Channel, flags.Platforms, flags.Out, flags.Registry, flags.Seq)
	options.NoCEF = flags.NoCEF
	built, err := pack.Build(ctx, options)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "built %s %s (seq %d, %s) in %s\n", built.Release.App, built.Release.Version, built.Release.Seq, strings.Join(built.Release.Channels, ", "), built.Dir)
	return nil
}

func signBuild(out io.Writer, flags signFlags) error {
	if err := required(flags.Build, "OUT/VERSION"); err != nil {
		return err
	}
	secret, err := secretFrom(flags.Key, flags.KeyEnv, "key", "key-env")
	if err != nil {
		return err
	}
	if err := pack.Sign(flags.Build, secret); err != nil {
		return err
	}
	fmt.Fprintf(out, "signed %s with %s\n", flags.Build, secret.ID)
	return nil
}

func verifyBuild(out io.Writer, flags verifyFlags) error {
	if err := required(flags.Build, "OUT/VERSION"); err != nil {
		return err
	}
	keys, err := publicKeys(flags.Key, "--key")
	if err != nil {
		return err
	}
	if flags.Proof != "" {
		_, _, proofKeys, err := proofKeys(flags.Proof)
		if err != nil {
			return err
		}
		keys = append(keys, proofKeys...)
	}
	if len(keys) == 0 {
		return usage("missing --key ID:ed25519:KEY or --proof FILE")
	}
	if err := pack.Verify(flags.Build, keys); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: the signatures and every file verify\n", flags.Build)
	return nil
}

func keyPEM(out io.Writer, flags keyPEMFlags) error {
	var public sign.Public
	switch {
	case flags.Key != "" && flags.Public != "":
		return usage("--key and --public: one of them")
	case flags.Key != "":
		secret, err := sign.ReadSecretFile(flags.Key)
		if err != nil {
			return err
		}
		public = secret.Public()
	case flags.Public != "":
		parsed, err := sign.ParseIDPublic(flags.Public)
		if err != nil {
			return err
		}
		public = parsed
	default:
		return usage("missing --key FILE or --public KEY")
	}
	text, err := pack.PublicPEM(public.Key)
	if err != nil {
		return err
	}
	fmt.Fprint(out, text)
	return nil
}

func downloadSign(out io.Writer, flags downloadSignFlags) error {
	secret, err := secretFrom(flags.Key, flags.KeyEnv, "key", "key-env")
	if err != nil {
		return err
	}
	record, err := pack.SignDownload(secret, flags.File)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: %s.sha256 and %s.ed25519 (sha256 %s, %d bytes)\n", flags.File, record.Name, record.Name, record.SHA256, record.Size)
	return nil
}

func downloadVerify(out io.Writer, flags downloadVerifyFlags) error {
	public, err := sign.ParseIDPublic(flags.Key)
	if err != nil {
		return err
	}
	if err := pack.VerifyDownload(public, flags.File); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: the SHA-256 and the signature verify\n", flags.File)
	return nil
}

func keyNew(out io.Writer, flags keyNewFlags) error {
	secret, err := sign.Generate()
	if err != nil {
		return err
	}
	path := flags.Out
	if path == "" {
		path = secret.ID + ".key"
	}
	var proof []byte
	if flags.Publisher != "" {
		var text format.Text
		if flags.Name != "" {
			text = format.Text{"en": flags.Name}
		}
		if proof, err = pack.ProofFile(flags.Publisher, text, flags.URL, []sign.Public{secret.Public()}, time.Now()); err != nil {
			return err
		}
	}
	var parsed format.Proof
	if proof != nil {
		if proof, parsed, err = pack.ProofAlso(proof, splitList(flags.Also, false), nil); err != nil {
			return err
		}
	} else if flags.Also != "" {
		return usage("--also needs --publisher")
	}
	if err := sign.WriteSecretFile(path, secret); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s\n", secret.Public())
	if proof != nil {
		fmt.Fprintf(out, "# the proof file, to publish %s\n%s", publishAt(parsed), proof)
	}
	return nil
}

// keyProof lists or takes out a proof file's further places and prints
// where to publish it.
func keyProof(out io.Writer, flags keyProofFlags) error {
	return editProofPlaces(out, flags.Proof, splitList(flags.Also, false), splitList(flags.Drop, false))
}

// editProofPlaces changes a proof file's further places in place (none:
// unchanged) and prints every location to publish it at.
func editProofPlaces(out io.Writer, path string, add, drop []string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	changed, proof, err := pack.ProofAlso(data, add, drop)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if len(add)+len(drop) > 0 {
		if err := os.WriteFile(path, changed, 0o644); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "# publish %s %s\n", path, publishAt(proof))
	return nil
}

// publishAt says where a proof file goes: the same file at its proof
// location and at each further place, and what the places add.
func publishAt(proof format.Proof) string {
	var text strings.Builder
	text.WriteString("unchanged at each of these locations:\n")
	for i, location := range pack.ProofLocations(proof) {
		what := "the proof location"
		if i > 0 {
			what = "a further place"
		}
		if _, path, forge := strings.Cut(location[0], "/"); forge {
			if strings.Count(path, "/") == 1 && strings.Contains(location[1], "/HEAD/wellknown/") || strings.Contains(location[1], "/branch/HEAD/wellknown/") {
				what += ", the file wellknown/appkatalog.json in its repository " + path + ", default branch"
			} else {
				what += ", the file appkatalog.json in its repository " + path + "/wellknown, default branch"
			}
		}
		fmt.Fprintf(&text, "#   %s  (%s: %s)\n", location[1], location[0], what)
	}
	text.WriteString("# each place serving these keys for another owner raises the level: 1 owner green, 2 gold, 3 or more platinum (subdomains of one domain count once, so does each forge account)")
	return text.String()
}

func keyRotate(out io.Writer, flags keyRotateFlags) error {
	old, err := sign.ReadSecretFile(flags.Old)
	if err != nil {
		return err
	}
	next, err := sign.ReadSecretFile(flags.New)
	if err != nil {
		return err
	}
	doc, err := pack.Rotation(flags.Publisher, old, next, time.Now())
	if err != nil {
		return err
	}
	data, err := format.Encode(doc)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}

func registryInit(out io.Writer, flags registryInitFlags) error {
	if err := required(flags.Dir, "DIR"); err != nil {
		return err
	}
	expiry, err := duration(flags.Expiry, "--expiry")
	if err != nil {
		return err
	}
	location := flags.URL
	if !strings.Contains(location, "://") {
		if location, err = registry.FileURL(location); err != nil {
			return err
		}
	}
	var text format.Text
	if flags.Name != "" {
		text = format.Text{"en": flags.Name}
	}
	if err := pack.InitRegistry(flags.Dir, pack.RegistryInfo{ID: flags.ID, Name: text, URL: location, Home: flags.Home, Expiry: expiry}); err != nil {
		return err
	}
	fmt.Fprintf(out, "made the registry %s in %s; next: %s registry keyring\n", flags.ID, flags.Dir, name)
	return nil
}

func registryKeyring(out io.Writer, flags registryKeyringFlags) error {
	if err := required(flags.Dir, "DIR"); err != nil {
		return err
	}
	root, err := sign.ReadSecretFile(flags.Root)
	if err != nil {
		return err
	}
	index, err := publicKeys(flags.Index, "--index")
	if err != nil {
		return err
	}
	approval, err := publicKeys(flags.Approval, "--approval")
	if err != nil {
		return err
	}
	valid, err := duration(flags.Valid, "--valid")
	if err != nil {
		return err
	}
	if err := pack.Keyring(flags.Dir, root, index, approval, time.Now(), valid); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %s; users add the registry with its root key %s\n", filepath.Join(flags.Dir, pack.KeyringFile), root.Public())
	return nil
}

func registryAdd(out io.Writer, flags registryAddFlags) error {
	if err := required(flags.Dir, "DIR"); err != nil {
		return err
	}
	if err := required(flags.Build, "OUT/VERSION"); err != nil {
		return err
	}
	var proof []byte
	if flags.Proof != "" {
		var err error
		if proof, err = os.ReadFile(flags.Proof); err != nil {
			return err
		}
	}
	if err := pack.Add(flags.Dir, flags.Build, pack.AddOptions{Proof: proof, Host: flags.Host}); err != nil {
		return err
	}
	fmt.Fprintf(out, "added %s to %s; publish it with: %s registry build\n", flags.Build, flags.Dir, name)
	return nil
}

func registryApprove(out io.Writer, flags registryApproveFlags) error {
	if err := required(flags.Dir, "DIR"); err != nil {
		return err
	}
	app, version, err := appVersion(flags.Release)
	if err != nil {
		return err
	}
	secret, err := secretFrom(flags.Key, flags.KeyEnv, "key", "key-env")
	if err != nil {
		return err
	}
	if err := pack.Approve(flags.Dir, app, version, secret, time.Now()); err != nil {
		return err
	}
	fmt.Fprintf(out, "approved %s@%s with %s\n", app, version, secret.ID)
	return nil
}

func registryTakedown(out io.Writer, flags registryTakedownFlags, revoke bool) error {
	if err := required(flags.Dir, "DIR"); err != nil {
		return err
	}
	app, version, err := appVersion(flags.Release)
	if err != nil {
		return err
	}
	reason := format.Text{"en": flags.Reason}
	what := "yanked"
	if revoke {
		what = "revoked"
		err = pack.RevokeVersion(flags.Dir, app, version, reason, time.Now())
	} else {
		err = pack.Yank(flags.Dir, app, version, reason, time.Now())
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s %s@%s; the next registry build publishes it\n", what, app, version)
	return nil
}

func registryRemove(out io.Writer, flags registryRemoveFlags) error {
	if err := required(flags.Dir, "DIR"); err != nil {
		return err
	}
	app, version, err := appVersion(flags.Release)
	if err != nil {
		return err
	}
	removed, err := pack.RemoveVersion(flags.Dir, app, version, pack.RemoveOptions{Force: flags.Force})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "removed %s@%s (%d hosted files)", app, removed.Version, len(removed.Files))
	if removed.AppGone {
		fmt.Fprintf(out, "; it was the app's last release: %s is no longer listed", app)
	}
	fmt.Fprintln(out, "; the next registry build publishes it")
	return nil
}

func registryRevokeKey(out io.Writer, flags registryRevokeKeyFlags) error {
	for _, each := range []struct{ value, flag string }{{flags.Dir, "DIR"}, {flags.Publisher, "PUBLISHER"}, {flags.KeyID, "KEYID"}} {
		if err := required(each.value, each.flag); err != nil {
			return err
		}
	}
	since, err := format.ParseTime("--since", flags.Since)
	if err != nil {
		return usage("%v", err)
	}
	if err := pack.RevokeKey(flags.Dir, flags.Publisher, flags.KeyID, since, format.Text{"en": flags.Reason}); err != nil {
		return err
	}
	fmt.Fprintf(out, "revoked %s's key %s; the next registry build publishes it\n", flags.Publisher, flags.KeyID)
	return nil
}

func registryBuild(out io.Writer, flags registryBuildFlags) error {
	if err := required(flags.Dir, "DIR"); err != nil {
		return err
	}
	secret, err := secretFrom(flags.IndexKey, flags.IndexKeyEnv, "index-key", "index-key-env")
	if err != nil {
		return err
	}
	expiry, err := duration(flags.Expiry, "--expiry")
	if err != nil {
		return err
	}
	if err := pack.BuildIndex(flags.Dir, secret, pack.IndexOptions{Expiry: expiry}); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %s\n", filepath.Join(flags.Dir, pack.IndexFile))
	return nil
}

func registryCheck(out io.Writer, flags registryCheckFlags) error {
	if err := required(flags.Registry, "DIR_OR_URL"); err != nil {
		return err
	}
	root, err := sign.ParseIDPublic(flags.Root)
	if err != nil {
		return usage("--root: %v", err)
	}
	options := pack.CheckOptions{Root: root, Files: flags.Files}
	for _, path := range splitList(flags.Proof, false) {
		publisher, data, _, err := proofKeys(path)
		if err != nil {
			return err
		}
		if options.Proofs == nil {
			options.Proofs = map[string][]byte{}
		}
		options.Proofs[publisher] = data
	}
	if err := pack.CheckRegistry(context.Background(), flags.Registry, options); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: ok\n", flags.Registry)
	return nil
}

func releaseApp(ctx context.Context, out io.Writer, flags releaseFlags) error {
	if flags.Store != "" {
		return usage("--store: not yet (publishing to a store comes with milestone 3); use --to DIR to self-host")
	}
	secret, err := secretFrom(flags.Key, flags.KeyEnv, "key", "key-env")
	if err != nil {
		return err
	}
	var indexKey sign.Secret
	var proof []byte
	if flags.To != "" {
		if indexKey, err = secretFrom(flags.IndexKey, flags.IndexKeyEnv, "index-key", "index-key-env"); err != nil {
			return err
		}
		if flags.Proof != "" {
			if proof, err = os.ReadFile(flags.Proof); err != nil {
				return err
			}
		}
	}
	if err := pack.Check(flags.Dir); err != nil {
		return err
	}
	registryDir := ""
	if flags.To != "" && flags.Seq == 0 {
		registryDir = flags.To
	}
	built, err := pack.Build(ctx, buildOptions(flags.Dir, flags.Version, flags.Channel, flags.Platforms, flags.Out, registryDir, flags.Seq))
	if err != nil {
		return err
	}
	if err := pack.Sign(built.Dir, secret); err != nil {
		return err
	}
	fmt.Fprintf(out, "built and signed %s %s (seq %d) in %s\n", built.Release.App, built.Release.Version, built.Release.Seq, built.Dir)
	if flags.To == "" {
		return nil
	}
	if err := pack.Add(flags.To, built.Dir, pack.AddOptions{Proof: proof, Host: true}); err != nil {
		return err
	}
	if err := pack.BuildIndex(flags.To, indexKey, pack.IndexOptions{}); err != nil {
		return err
	}
	fmt.Fprintf(out, "added it to %s and wrote its index\n", flags.To)
	return nil
}

func publish(ctx context.Context, out io.Writer, flags publishFlags) error {
	if err := required(flags.Build, "OUT/VERSION"); err != nil {
		return err
	}
	secret, err := secretFrom(flags.Key, flags.KeyEnv, "key", "key-env")
	if err != nil {
		return err
	}
	state, err := pack.Store{Base: flags.Store, Key: secret}.Publish(ctx, flags.Build)
	if err != nil {
		return err
	}
	printUpload(out, state)
	if state.State == "rejected" {
		return fmt.Errorf("the store rejected it: %s", state.Reason)
	}
	return nil
}

func storeStatus(ctx context.Context, out io.Writer, flags storeStatusFlags) error {
	if err := required(flags.Upload, "ID"); err != nil {
		return err
	}
	secret, err := secretFrom(flags.Key, flags.KeyEnv, "key", "key-env")
	if err != nil {
		return err
	}
	state, err := pack.Store{Base: flags.Store, Key: secret}.Status(ctx, flags.Upload)
	if err != nil {
		return err
	}
	printUpload(out, state)
	return nil
}

func storeYank(ctx context.Context, out io.Writer, flags storeYankFlags) error {
	app, version, err := appVersion(flags.Release)
	if err != nil {
		return err
	}
	secret, err := secretFrom(flags.Key, flags.KeyEnv, "key", "key-env")
	if err != nil {
		return err
	}
	if err := (pack.Store{Base: flags.Store, Key: secret}).Yank(ctx, pack.StoreYankRequest{App: app, Version: version, Reason: format.Text{"en": flags.Reason}}); err != nil {
		return err
	}
	fmt.Fprintf(out, "yanked %s@%s at the store; its next index says so\n", app, version)
	return nil
}

func printUpload(out io.Writer, state pack.UploadState) {
	fmt.Fprintf(out, "upload %s: %s %s by %s: %s", state.ID, state.App, state.Version, state.Publisher, state.State)
	switch state.State {
	case "waiting":
		fmt.Fprint(out, " (a new publisher: a curator lets you in)")
	case "rejected":
		fmt.Fprintf(out, " (%s)", state.Reason)
	}
	fmt.Fprintln(out)
	for _, check := range state.Checks {
		mark := "ok  "
		if !check.OK {
			mark = "FAIL"
		}
		fmt.Fprintf(out, "  %s %s: %s\n", mark, check.Name, check.Text)
	}
}

func brandInit(out io.Writer, flags brandInitFlags) error {
	if err := required(flags.Dir, "DIR"); err != nil {
		return err
	}
	key, err := sign.ParseIDPublic(flags.Key)
	if err != nil {
		return err
	}
	if err := pack.BrandInit(flags.Dir, flags.ID, format.Text{"en": flags.Name}, key); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %s and %s in %s: fill them in (logo, colours, about, registries, policy), then brand sign-config\n", pack.BrandFile, pack.BrandConfigFile, flags.Dir)
	return nil
}

func brandSign(out io.Writer, flags brandSignFlags) error {
	if err := required(flags.Dir, "DIR"); err != nil {
		return err
	}
	secret, err := secretFrom(flags.Key, flags.KeyEnv, "key", "key-env")
	if err != nil {
		return err
	}
	if _, err := pack.BrandSignConfig(flags.Dir, secret); err != nil {
		return err
	}
	fmt.Fprintf(out, "signed %s: publish it at the brand's config_url too (newer serials replace older ones on every machine)\n", pack.BrandSignedFile)
	return nil
}

func brandBuild(ctx context.Context, out io.Writer, flags brandBuildFlags) error {
	if err := required(flags.Dir, "DIR"); err != nil {
		return err
	}
	programs := append([]pack.BrandProgram(nil), pack.BrandPrograms...)
	if !flags.NoGUI {
		programs = append(programs, pack.BrandProgram{Name: "appkatalog-gui", Package: "./gui", Tags: "fat"})
	}
	if err := pack.BrandBuild(ctx, pack.BrandBuildOptions{Brand: flags.Dir, Source: flags.Source, Out: flags.Out, Programs: programs}); err != nil {
		return err
	}
	fmt.Fprintf(out, "built the edition into %s\n", flags.Out)
	return nil
}

func registrySubmit(ctx context.Context, out io.Writer, flags registrySubmitFlags) error {
	entry, err := (pack.Store{Base: flags.Store}).Submit(ctx, flags.URL)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "listed: %s (%s), root %s; the directory's next index carries it\n", entry.ID, entry.URL, entry.Root)
	return nil
}

func registryDirectoryAdd(ctx context.Context, out io.Writer, flags registryDirectoryAddFlags) error {
	options := pack.ListOptions{From: flags.From}
	if flags.Proof != "" {
		data, err := os.ReadFile(flags.Proof)
		if err != nil {
			return err
		}
		options.Proof = data
	}
	entry, err := pack.ListRegistry(ctx, flags.Dir, flags.URL, options)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "listed %s (%s), root %s; registry build signs it in\n", entry.ID, entry.URL, entry.Root)
	return nil
}
