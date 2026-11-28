package pack

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/sign"
	httpclient "goframework.io/networking-http-client"
)

// ListOptions say how a registry is checked before a directory lists it
// (spec 2.4).
type ListOptions struct {
	// Proof is the registry's domain's proof file, given where the domain
	// cannot be read (an air-gapped directory, tests); nil reads it at
	// https://<id>/.well-known/appkatalog.json.
	Proof []byte
	// Proofs are proof files by domain, as Proof (a store's operator's).
	Proofs map[string][]byte
	// From reads the registry's index from another place than url (a
	// staged copy, before the registry is at url: a test site, a release
	// staged for the owner's upload); "" reads it at url.
	From string
	// HTTP reads the index and the proof file; nil is
	// networking-http-client's with timeouts.
	HTTP *http.Client
	// Now is the time to judge the index's expiry and stamp the check by.
	Now time.Time
}

// CheckListing checks a registry for a directory (spec 2.4, "checked by
// keys and domain"): its index at url, whose chain of trust holds under
// its own root; its ID a domain; that domain's proof file naming it, with
// that root and that URL. It returns the directory's entry.
func CheckListing(ctx context.Context, url string, options ListOptions) (format.DirectoryEntry, error) {
	now := nowOr(options.Now)
	listed, err := registry.Open(url, options.HTTP)
	if err != nil {
		return format.DirectoryEntry{}, err
	}
	base := listed.Base().String()
	fetcher := listed
	if options.From != "" {
		if fetcher, err = registry.Open(options.From, options.HTTP); err != nil {
			return format.DirectoryEntry{}, err
		}
	}
	fetch, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	data, err := fetcher.Fetch(fetch, IndexFile, format.MaxIndex)
	if err != nil {
		return format.DirectoryEntry{}, fmt.Errorf("the registry's index at %s: %w", base, err)
	}
	verified, err := registry.VerifyIndex(data, registry.Expect{Now: now})
	if err != nil {
		return format.DirectoryEntry{}, fmt.Errorf("the registry at %s: %w", base, err)
	}
	id := verified.Body.Registry.ID
	location, err := format.ProofURL(id)
	if err != nil || strings.Contains(id, "/") {
		return format.DirectoryEntry{}, refuse("registry", "%s: a listed registry's ID is its domain (spec 2.4)", id)
	}
	proofData := options.Proof
	if proofData == nil {
		proofData = options.Proofs[id]
	}
	if proofData == nil {
		if proofData, _, err = httpclient.Get(fetch, options.HTTP, location, format.MaxProof); err != nil {
			return format.DirectoryEntry{}, fmt.Errorf("the domain's proof file at %s: %w", location, err)
		}
	}
	proof, err := format.ParseProof(proofData, id)
	if err != nil {
		return format.DirectoryEntry{}, fmt.Errorf("the domain's proof file (%s): %w", location, err)
	}
	root := verified.Root.String()
	for _, owned := range proof.Registries {
		if owned.ID != id {
			continue
		}
		named, err := sign.ParseIDPublic(owned.Root)
		if err != nil || named.String() != root {
			return format.DirectoryEntry{}, refuse("registry", "%s's proof file names the root key %s, the registry at %s is signed under %s", id, owned.Root, base, root)
		}
		if strings.TrimSuffix(owned.URL, "/")+"/" != base {
			return format.DirectoryEntry{}, refuse("registry", "%s's proof file names it at %s, not at %s", id, owned.URL, base)
		}
		return format.DirectoryEntry{ID: id, Name: verified.Body.Registry.Name, URL: base, Root: root, Checked: stamp(now)}, nil
	}
	return format.DirectoryEntry{}, refuse("registry", "%s's proof file (%s) names no registry %s: its owner adds it (appkatalog-packager registry proof)", id, location, id)
}

// ListRegistry checks the registry at url (CheckListing) and lists it in
// the directory dir, in place of an earlier entry of the same ID; the
// next index (registry build) signs it in.
func ListRegistry(ctx context.Context, dir, url string, options ListOptions) (format.DirectoryEntry, error) {
	entry, err := CheckListing(ctx, url, options)
	if err != nil {
		return entry, err
	}
	registryFolder, err := openFolder(ctx, dir)
	if err != nil {
		return entry, err
	}
	defer registryFolder.Close()
	if entry.ID == registryFolder.source.ID {
		return entry, refuse("registry", "%s is this directory itself", entry.ID)
	}
	registryFolder.source.Directory = slices.DeleteFunc(registryFolder.source.Directory, func(e format.DirectoryEntry) bool { return e.ID == entry.ID })
	registryFolder.source.Directory = append(registryFolder.source.Directory, entry)
	slices.SortFunc(registryFolder.source.Directory, func(a, b format.DirectoryEntry) int { return strings.Compare(a.ID, b.ID) })
	return entry, registryFolder.saveSource()
}

// UnlistRegistry takes a registry out of the directory dir.
func UnlistRegistry(dir, id string) error {
	registryFolder, err := openFolder(context.Background(), dir)
	if err != nil {
		return err
	}
	defer registryFolder.Close()
	before := len(registryFolder.source.Directory)
	registryFolder.source.Directory = slices.DeleteFunc(registryFolder.source.Directory, func(e format.DirectoryEntry) bool { return e.ID == id })
	if len(registryFolder.source.Directory) == before {
		return fmt.Errorf("the directory lists no %s", id)
	}
	return registryFolder.saveSource()
}

// ProofAddRegistry names the registry dir in its publisher's proof file
// (spec 2.4): its ID, URL and root key, in place of an earlier entry; the
// proof file is then published at its domain as before.
func ProofAddRegistry(dir, proofFile string) error {
	registryFolder, err := openFolder(context.Background(), dir)
	if err != nil {
		return err
	}
	defer registryFolder.Close()
	_, keyring, err := registryFolder.keyring()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(proofFile)
	if err != nil {
		return err
	}
	id := registryFolder.source.ID
	proof, err := format.ParseProof(data, id)
	if err != nil {
		return fmt.Errorf("%s: %w (a registry is named in its own domain's proof file: the publisher %s's)", proofFile, err, id)
	}
	entry := format.ProofRegistry{ID: id, URL: registryFolder.source.URL, Root: keyring.Root.ID + ":" + keyring.Root.Public}
	proof.Registries = slices.DeleteFunc(proof.Registries, func(r format.ProofRegistry) bool { return r.ID == id })
	proof.Registries = append(proof.Registries, entry)
	out, err := format.Encode(proof)
	if err != nil {
		return err
	}
	return os.WriteFile(proofFile, out, 0o644)
}
