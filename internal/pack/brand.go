package pack

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/icons"
	"github.com/codemodify/appkatalog/internal/sign"
	icns "goframework.io/codecs-image-icns"
	ico "goframework.io/codecs-image-ico"
)

// Brands (spec 8.5): appkatalog-packager brand init, sign-config and
// build. A brand folder holds brand.json (the build-time file: id, name,
// logo, colours, about, powered_by, the brand key's public part,
// config_url), the logo it names (SVG or PNG) and config.json (the policy
// part, signed by sign-config into config.signed.json).

// BrandFiles are a brand folder's files.
const (
	BrandFile        = "brand.json"
	BrandConfigFile  = "config.json"
	BrandSignedFile  = "config.signed.json"
	BrandEditionPath = "internal/brand/edition"
)

// BrandInit writes a starter brand folder: brand.json and config.json for
// the brand id, its key's public part given.
func BrandInit(dir, id string, name format.Text, key sign.Public) error {
	if err := format.CheckSlug("--id", id); err != nil {
		return err
	}
	for _, file := range []string{BrandFile, BrandConfigFile} {
		if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
			return fmt.Errorf("%s exists: not written over", filepath.Join(dir, file))
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	powered := true
	brand := format.Brand{Kind: format.KindBrand, Schema: format.Schema, ID: id, Name: name,
		Colours: &format.Colours{Accent: "#2980b9", AccentDark: "#3daee9"}, About: format.Text{"en": "Apps your organisation approves."},
		PoweredBy: &powered, BrandKey: format.KeyRef{ID: key.ID, Public: sign.FormatPublic(key.Key)}}
	data, err := json.MarshalIndent(brand, "", "\t")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, BrandFile), append(data, '\n'), 0o644); err != nil {
		return err
	}
	config := format.BrandConfigBody{Kind: format.KindBrandConfig, Brand: id, Serial: 1, Issued: stamp(time.Now()),
		Registries: []format.BrandRegistry{}, UserRegistries: true, Policy: format.BrandPolicy{Install: "signed"}}
	data, err = json.MarshalIndent(config, "", "\t")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, BrandConfigFile), append(data, '\n'), 0o644)
}

// readBrand reads and checks a brand folder's brand.json.
func readBrand(dir string) (format.Brand, error) {
	var brand format.Brand
	data, err := os.ReadFile(filepath.Join(dir, BrandFile))
	if err != nil {
		return brand, err
	}
	if err := format.Decode(BrandFile, data, &brand); err != nil {
		return brand, err
	}
	return brand, format.CheckBrand(brand)
}

// BrandSignConfig signs a brand folder's config.json with the brand key
// (purpose brand-config) into config.signed.json, its serial and issued
// time as given (the serial must grow at each new config).
func BrandSignConfig(dir string, key sign.Secret) (format.SignedDoc, error) {
	brand, err := readBrand(dir)
	if err != nil {
		return format.SignedDoc{}, err
	}
	if brand.BrandKey.ID != key.ID {
		return format.SignedDoc{}, fmt.Errorf("the key %s is not the brand key %s", key.ID, brand.BrandKey.ID)
	}
	data, err := os.ReadFile(filepath.Join(dir, BrandConfigFile))
	if err != nil {
		return format.SignedDoc{}, err
	}
	var body format.BrandConfigBody
	if err := format.Decode(BrandConfigFile, data, &body); err != nil {
		return format.SignedDoc{}, err
	}
	body.Kind, body.Brand = format.KindBrandConfig, brand.ID
	signed, signature, err := sign.SignValue(key, sign.BrandConfig, body)
	if err != nil {
		return format.SignedDoc{}, err
	}
	doc := format.SignedDoc{Signed: signed, Signature: signature}
	if _, err := format.ParseBrandConfig(doc, brand); err != nil {
		return doc, err
	}
	out, err := json.MarshalIndent(doc, "", "\t")
	if err != nil {
		return doc, err
	}
	return doc, os.WriteFile(filepath.Join(dir, BrandSignedFile), append(out, '\n'), 0o644)
}

// BrandProgram is a program a branded build makes.
type BrandProgram struct {
	Name, Package, Tags string
}

// BrandPrograms are a branded edition's programs but the GUI, which the
// packager adds unless --no-gui (desktop-web fat: CEF's runtime goes
// beside it).
var BrandPrograms = []BrandProgram{{"appkatalogd", "./daemon", ""}, {"appkatalog", "./cli", ""}, {"appkatalog-shim", "./shim", ""},
	{"appkatalog-tui", "./tui", ""}, {"appkatalog-wui", "./wui", ""}, {"appkatalog-packager", "./packager", ""}}

// BrandBuildOptions are BrandBuild's.
type BrandBuildOptions struct {
	// Brand is the brand folder; Source appkatalog's source (a released
	// version's); Out where the programs go.
	Brand, Source, Out string
	// Programs are the programs to build (default BrandPrograms).
	Programs []BrandProgram
	// Env is the Go toolchain's environment (GOOS, GOARCH, GOFLAGS...),
	// added to this process's.
	Env []string
}

// BrandBuild builds a branded edition (spec 8.5): appkatalog's source
// copied, the brand baked in (internal/brand/edition: brand.json with its
// signed config, logo.png made from the brand's logo), every program
// built with the Go toolchain, and the logo's icon files in Out/icons
// (writeIcons). Program names stay appkatalog's (the
// owner's answer 10).
func BrandBuild(ctx context.Context, options BrandBuildOptions) error {
	work, err := os.MkdirTemp("", "appkatalog-brand-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	source := filepath.Join(work, "src")
	if err := BrandBake(options.Brand, options.Source, source, options.Out); err != nil {
		return err
	}
	out, err := filepath.Abs(options.Out)
	if err != nil {
		return err
	}
	programs := options.Programs
	if programs == nil {
		programs = BrandPrograms
	}
	for _, program := range programs {
		args := []string{"build", "-trimpath"}
		if program.Tags != "" {
			args = append(args, "-tags", program.Tags)
		}
		args = append(args, "-o", filepath.Join(out, program.Name), program.Package)
		command := exec.CommandContext(ctx, "go", args...)
		command.Dir, command.Env = source, append(os.Environ(), options.Env...)
		if output, err := command.CombinedOutput(); err != nil {
			return fmt.Errorf("go build %s: %v\n%s", program.Package, err, output)
		}
	}
	return nil
}

// BrandBake is a branded edition's source (spec 8.5): appkatalog's source
// (from) copied into to, the brand (its folder) baked in
// (internal/brand/edition: brand.json with its signed config, logo.png
// made from the brand's logo), and the logo's icon files in out/icons
// (writeIcons). Every program built from to is the brand's edition (the
// release pipeline builds them for each platform, scripts/self-release.sh).
func BrandBake(brandFolder, from, to, out string) error {
	options := struct{ Brand, Source, Out string }{brandFolder, from, out}
	brand, err := readBrand(options.Brand)
	if err != nil {
		return err
	}
	signedData, err := os.ReadFile(filepath.Join(options.Brand, BrandSignedFile))
	if err != nil {
		return fmt.Errorf("no signed config (appkatalog-packager brand sign-config): %w", err)
	}
	var doc format.SignedDoc
	if err := format.Decode(BrandSignedFile, signedData, &doc); err != nil {
		return err
	}
	if _, err := format.ParseBrandConfig(doc, brand); err != nil {
		return err
	}
	brand.Config = &doc
	var logo, large []byte
	if brand.Logo != "" {
		data, err := os.ReadFile(filepath.Join(options.Brand, filepath.FromSlash(brand.Logo)))
		if err != nil {
			return fmt.Errorf("the logo: %w", err)
		}
		if isSVG(data) {
			if logo, err = rasterise(data); err != nil {
				return fmt.Errorf("the logo: %w", err)
			}
			if large, err = rasteriseAt(data, 1024); err != nil {
				return fmt.Errorf("the logo: %w", err)
			}
		} else if _, err := png.Decode(bytes.NewReader(data)); err == nil {
			logo, large = data, data
		} else {
			return fmt.Errorf("the logo %s: SVG or PNG", brand.Logo)
		}
	}
	if _, err := os.Stat(filepath.Join(options.Source, "internal", "brand", "brand.go")); err != nil {
		return fmt.Errorf("%s is not appkatalog's source: %w", options.Source, err)
	}
	source := to
	if err := copyTree(options.Source, source); err != nil {
		return err
	}
	edition := filepath.Join(source, filepath.FromSlash(BrandEditionPath))
	brand.Logo = ""
	baked, err := json.MarshalIndent(brand, "", "\t")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(edition, "brand.json"), baked, 0o644); err != nil {
		return err
	}
	if logo != nil {
		if err := os.WriteFile(filepath.Join(edition, "logo.png"), logo, 0o644); err != nil {
			return err
		}
	}
	out, err = filepath.Abs(options.Out)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if large != nil {
		if err := writeIcons(large, filepath.Join(out, "icons")); err != nil {
			return fmt.Errorf("the icons: %w", err)
		}
	}
	return nil
}

// copyTree copies appkatalog's source: everything but .git and the
// builds' folders, links skipped.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(from, path)
		name := entry.Name()
		if entry.IsDir() && relative != "." && (name == ".git" || name == "node_modules" || name == "out" || strings.HasPrefix(name, "pretry-")) {
			return filepath.SkipDir
		}
		target := filepath.Join(to, relative)
		switch {
		case entry.IsDir():
			return os.MkdirAll(target, 0o755)
		case entry.Type().IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			info, _ := entry.Info()
			return os.WriteFile(target, data, info.Mode().Perm()|0o200)
		}
		return nil
	})
}

// writeIcons writes the edition's icon files from its logo (a PNG, 1024
// pixels for an SVG logo) into folder: appkatalog.ico (Windows),
// appkatalog.icns (macOS) and hicolor/<n>x<n>/apps/appkatalog.png (the
// freedesktop theme's sizes, for the OS packages' menu entry).
func writeIcons(logo []byte, folder string) error {
	picture, err := png.Decode(bytes.NewReader(logo))
	if err != nil {
		return err
	}
	pngs, err := icons.Render(picture, icons.Sizes)
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	for name, encode := range map[string]struct {
		sizes  []int
		encode func(io.Writer, []image.Image) error
	}{"appkatalog.ico": {icons.ICOSizes, ico.Encode}, "appkatalog.icns": {icons.ICNSSizes, icns.Encode}} {
		images, err := icons.Images(pngs, encode.sizes)
		if err != nil {
			return err
		}
		var out bytes.Buffer
		if err := encode.encode(&out, images); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		files[name] = out.Bytes()
	}
	for _, size := range icons.Freedesktop {
		files[filepath.Join("hicolor", fmt.Sprintf("%dx%d", size, size), "apps", "appkatalog.png")] = pngs[size]
	}
	for name, data := range files {
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
