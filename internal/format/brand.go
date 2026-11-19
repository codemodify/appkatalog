package format

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/codemodify/appkatalog/internal/sign"
)

// The kinds of a brand's files (spec 8.5).
const (
	KindBrand       = "appkatalog/brand"
	KindBrandConfig = "appkatalog/brand-config"
)

// Brand is a branded edition's build-time file (spec 8.5), baked into
// every program of the edition: what people see (name, logo, colours,
// About, the credit), the brand key, where its signed config is fetched,
// and a first signed config.
type Brand struct {
	Kind      string   `json:"kind"`
	Schema    int      `json:"schema"`
	ID        string   `json:"id"`
	Name      Text     `json:"name"`
	Logo      string   `json:"logo,omitempty"`
	Colours   *Colours `json:"colours,omitempty"`
	About     Text     `json:"about,omitempty"`
	PoweredBy *bool    `json:"powered_by,omitempty"`
	BrandKey  KeyRef   `json:"brand_key"`
	ConfigURL string   `json:"config_url,omitempty"`
	// SelfApp is the edition's own app ID in its brand's registry: what
	// it updates itself from (spec 1.1); "" for no self-update.
	SelfApp string     `json:"self_app,omitempty"`
	Config  *SignedDoc `json:"config,omitempty"`
}

// Colours are a brand's accent, light and dark.
type Colours struct {
	Accent     string `json:"accent,omitempty"`
	AccentDark string `json:"accent_dark,omitempty"`
}

// BrandConfigBody is a brand's signed config.
type BrandConfigBody struct {
	Kind           string          `json:"kind"`
	Brand          string          `json:"brand"`
	Serial         int64           `json:"serial"`
	Issued         string          `json:"issued"`
	Registries     []BrandRegistry `json:"registries"`
	UserRegistries bool            `json:"user_registries"`
	Policy         BrandPolicy     `json:"policy"`
}

// BrandRegistry is a registry a brand adds: locked ones the user can
// neither remove nor turn off.
type BrandRegistry struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	Root    KeyRef `json:"root"`
	Locked  bool   `json:"locked,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

// BrandPolicy is the brand's install policy: the user's settings are made
// at least as strict (spec 3.6).
type BrandPolicy struct {
	Install      string   `json:"install,omitempty"`
	ApprovalKeys []string `json:"approval_keys,omitempty"`
	KeyChange    string   `json:"key_change,omitempty"`
	Vouched      string   `json:"vouched,omitempty"`
	HTTPMirrors  bool     `json:"http_mirrors,omitempty"`
	MaxUnpacked  string   `json:"max_unpacked,omitempty"`
	Yanked       string   `json:"yanked,omitempty"`
}

var colour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// CheckBrand checks a brand file (its config is ParseBrandConfig's).
func CheckBrand(brand Brand) error {
	if brand.Kind != KindBrand || brand.Schema != Schema {
		return invalid("brand.kind", "%q schema %d, not %q", brand.Kind, brand.Schema, KindBrand)
	}
	if err := CheckSlug("brand.id", brand.ID); err != nil {
		return err
	}
	if err := CheckText("brand.name", brand.Name, 64, true); err != nil {
		return err
	}
	if err := CheckText("brand.about", brand.About, 2000, false); err != nil {
		return err
	}
	if brand.Colours != nil {
		for field, value := range map[string]string{"accent": brand.Colours.Accent, "accent_dark": brand.Colours.AccentDark} {
			if value != "" && !colour.MatchString(value) {
				return invalid("brand.colours."+field, "%q: #rrggbb", value)
			}
		}
	}
	if _, err := sign.ParseIDPublic(brand.BrandKey.ID + ":" + brand.BrandKey.Public); err != nil {
		return invalid("brand.brand_key", "%v", err)
	}
	if brand.ConfigURL != "" && !strings.HasPrefix(brand.ConfigURL, "https://") && !strings.HasPrefix(brand.ConfigURL, "file://") {
		return invalid("brand.config_url", "%q: https:// (file:// for tests)", brand.ConfigURL)
	}
	if brand.SelfApp != "" {
		if err := CheckAppID(brand.SelfApp); err != nil {
			return invalid("brand.self_app", "%v", err)
		}
	}
	return nil
}

// ParseBrandConfig verifies a brand's signed config with the brand key
// and checks it.
func ParseBrandConfig(doc SignedDoc, brand Brand) (BrandConfigBody, error) {
	var body BrandConfigBody
	key, err := sign.ParseIDPublic(brand.BrandKey.ID + ":" + brand.BrandKey.Public)
	if err != nil {
		return body, err
	}
	if doc.Signature.Key != key.ID {
		return body, fmt.Errorf("%w: the brand config is signed by %s, not the brand key %s", sign.ErrSignature, doc.Signature.Key, key.ID)
	}
	if err := sign.Verify(key, sign.BrandConfig, doc.Signed, doc.Signature); err != nil {
		return body, err
	}
	if err := signedMember("brand.config.signed", doc.Signed, &body); err != nil {
		return body, err
	}
	if body.Kind != KindBrandConfig || body.Brand != brand.ID {
		return body, invalid("brand.config", "%q for %q, not %q's", body.Kind, body.Brand, brand.ID)
	}
	if body.Serial < 1 {
		return body, invalid("brand.config.serial", "%d", body.Serial)
	}
	for i, registry := range body.Registries {
		field := fmt.Sprintf("brand.config.registries[%d]", i)
		if err := CheckRegistryID(field+".id", registry.ID); err != nil {
			return body, err
		}
		if !strings.HasPrefix(registry.URL, "https://") && !strings.HasPrefix(registry.URL, "file://") {
			return body, invalid(field+".url", "%q: https://", registry.URL)
		}
		if _, err := sign.ParseIDPublic(registry.Root.ID + ":" + registry.Root.Public); err != nil {
			return body, invalid(field+".root", "%v", err)
		}
	}
	policy := body.Policy
	for field, check := range map[string]bool{
		"install":    policy.Install == "" || policy.Install == "signed" || policy.Install == "approved",
		"key_change": policy.KeyChange == "" || policy.KeyChange == "ask" || policy.KeyChange == "refuse",
		"vouched":    policy.Vouched == "" || policy.Vouched == "fallback" || policy.Vouched == "off",
		"yanked":     policy.Yanked == "" || policy.Yanked == "allow-explicit" || policy.Yanked == "refuse",
	} {
		if !check {
			return body, invalid("brand.config.policy."+field, "not a value it takes")
		}
	}
	if policy.MaxUnpacked != "" {
		if _, err := MegaBytes(policy.MaxUnpacked); err != nil {
			return body, invalid("brand.config.policy.max_unpacked", "%v", err)
		}
	}
	return body, nil
}

// MegaBytes reads a size ("16GB", "16000MB", "16GiB") as MB.
func MegaBytes(text string) (int64, error) {
	units := []struct {
		suffix string
		bytes  float64
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"GB", 1e9}, {"MB", 1e6}}
	for _, unit := range units {
		if number, ok := strings.CutSuffix(strings.TrimSpace(text), unit.suffix); ok {
			value, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
			if err != nil || value <= 0 {
				return 0, fmt.Errorf("%q: a size, 16GB", text)
			}
			return int64(value*unit.bytes/1e6 + 0.5), nil
		}
	}
	return 0, fmt.Errorf("%q: a size with its unit, 16GB", text)
}
