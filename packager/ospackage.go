package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/codemodify/appkatalog/internal/ospkg"
	"goframework.io/cliflags"
)

// os-package (spec 1.1): appkatalog itself as an OS package, from a build
// folder of its programs.

type osPackageFlags struct {
	Format     string `flagName:"format" flagRequired:"true" flagDescription:"deb, rpm or freebsd"`
	Programs   string `flagName:"programs" flagRequired:"true" flagDescription:"the built programs: appkatalogd, appkatalog, appkatalog-shim, appkatalog-tui, appkatalog-wui, and appkatalog-gui with its runtime beside it"`
	Version    string `flagName:"version" flagRequired:"true" flagDescription:"the version"`
	Arch       string `flagName:"arch" flagRequired:"true" flagDescription:"amd64 or arm64"`
	Out        string `flagName:"out" flagRequired:"true" flagDescription:"the folder the package goes in"`
	Icons      string `flagName:"icons" flagDescription:"a brand's icons (brand build's OUT/icons; default appkatalog's mark)"`
	Name       string `flagName:"name" flagDefault:"appkatalog" flagDescription:"the package's name"`
	Maintainer string `flagName:"maintainer" flagDefault:"appkatalog <packages@appkatalog.com>" flagDescription:"the maintainer, Name <email>"`
}

// osPackageCommand is the os-package command, for newCLI.
func osPackageCommand(out io.Writer) *cliflags.Command {
	return &cliflags.Command{Name: "os-package",
		Description: "Pack appkatalog's built programs as an OS package: deb, rpm or a FreeBSD pkg (--format F --programs DIR --version V --arch A --out DIR)",
		Flags:       osPackageFlags{},
		Examples:    []string{name + " os-package --format deb --programs dist/linux-amd64 --version 0.1.0 --arch amd64 --out dist/"},
		Handler: func(invocation *cliflags.Invocation) error {
			return osPackage(out, invocation.Flags.(osPackageFlags))
		}}
}

// packageTime is the packages' files' time: SOURCE_DATE_EPOCH's (the
// reproducible-builds convention), else a fixed one.
func packageTime() (time.Time, error) {
	if text := os.Getenv("SOURCE_DATE_EPOCH"); text != "" {
		seconds, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return time.Time{}, usage("SOURCE_DATE_EPOCH %q: seconds since 1970", text)
		}
		return time.Unix(seconds, 0), nil
	}
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), nil
}

func osPackage(out io.Writer, flags osPackageFlags) error {
	at, err := packageTime()
	if err != nil {
		return err
	}
	p, err := ospkg.Appkatalog(ospkg.AppkatalogOptions{Format: flags.Format, Programs: flags.Programs, Icons: flags.Icons,
		Name: flags.Name, Version: flags.Version, Arch: flags.Arch, Maintainer: flags.Maintainer, Time: at})
	if err != nil {
		return err
	}
	file, err := ospkg.FileName(flags.Format, p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(flags.Out, 0o755); err != nil {
		return err
	}
	target := filepath.Join(flags.Out, file)
	temp, err := os.CreateTemp(flags.Out, "."+file+".*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err := ospkg.Write(temp, flags.Format, p); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Chmod(0o644); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), target); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %s (%d files)\n", target, len(p.Files))
	return nil
}
