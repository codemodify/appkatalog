package sign

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// examples is the spec's example registry (docs/registry-examples), whose
// signatures were made over the bytes this package signs.
const examples = "../../docs/registry-examples"

func readJSON(t *testing.T, name string, into any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(examples, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		t.Fatal(err)
	}
}

type signedDoc struct {
	Signed    json.RawMessage `json:"signed"`
	Signature Signature       `json:"signature"`
}

func TestTheExamplesVerify(t *testing.T) {
	var proof struct {
		Keys []struct{ ID, Public string } `json:"keys"`
	}
	readJSON(t, "proofs/codemodify.net/.well-known/appkatalog.json", &proof)
	keys := map[string]Public{}
	for _, key := range proof.Keys {
		public, err := ParsePublic(key.Public)
		if err != nil {
			t.Fatal(err)
		}
		if KeyID(public) != key.ID {
			t.Fatalf("key %s: its ID is %s", key.ID, KeyID(public))
		}
		keys[key.ID] = Public{ID: key.ID, Key: public}
	}
	var manifest struct {
		App      signedDoc `json:"app"`
		Versions []struct {
			Release   json.RawMessage `json:"release"`
			Signature Signature       `json:"signature"`
			Approvals []signedDoc     `json:"approvals"`
		} `json:"versions"`
	}
	readJSON(t, "apps/codemodify.net/commander.json", &manifest)
	if err := Verify(keys[manifest.App.Signature.Key], App, manifest.App.Signed, manifest.App.Signature); err != nil {
		t.Errorf("the app record: %v", err)
	}
	for _, version := range manifest.Versions {
		if err := Verify(keys[version.Signature.Key], Release, version.Release, version.Signature); err != nil {
			t.Errorf("a release: %v", err)
		}
		// replayed for another purpose, it fails
		if err := Verify(keys[version.Signature.Key], App, version.Release, version.Signature); !errors.Is(err, ErrSignature) {
			t.Errorf("a release's signature taken as an app record's: %v", err)
		}
	}
	// the index's chain: the keyring by the root, the index by an index key
	var index struct {
		Signed  json.RawMessage `json:"signed"`
		Keyring struct {
			Signed     json.RawMessage `json:"signed"`
			Signatures []Signature     `json:"signatures"`
		} `json:"keyring"`
		Signatures []Signature `json:"signatures"`
	}
	readJSON(t, "index.json", &index)
	var ring struct {
		Root     struct{ ID, Public string }   `json:"root"`
		Index    []struct{ ID, Public string } `json:"index"`
		Approval []struct{ ID, Public string } `json:"approval"`
	}
	if err := json.Unmarshal(index.Keyring.Signed, &ring); err != nil {
		t.Fatal(err)
	}
	root, err := ParseIDPublic(ring.Root.ID + ":" + ring.Root.Public)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(root, RegistryKeys, index.Keyring.Signed, index.Keyring.Signatures[0]); err != nil {
		t.Errorf("the keyring: %v", err)
	}
	indexKey, err := ParseIDPublic(ring.Index[0].ID + ":" + ring.Index[0].Public)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(indexKey, Index, index.Signed, index.Signatures[0]); err != nil {
		t.Errorf("the index: %v", err)
	}
	approvalKey, err := ParseIDPublic(ring.Approval[0].ID + ":" + ring.Approval[0].Public)
	if err != nil {
		t.Fatal(err)
	}
	approval := manifest.Versions[0].Approvals[0]
	if err := Verify(approvalKey, Approval, approval.Signed, approval.Signature); err != nil {
		t.Errorf("the approval: %v", err)
	}
	var approved struct {
		ReleaseSHA256 string `json:"release_sha256"`
	}
	json.Unmarshal(approval.Signed, &approved)
	if digest, _ := Digest(manifest.Versions[0].Release); digest != approved.ReleaseSHA256 {
		t.Errorf("the approval covers %s, the release's canonical bytes are %s", approved.ReleaseSHA256, digest)
	}
}

func TestSignVerifyAndTamper(t *testing.T) {
	secret, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	signed := []byte(`{"b": 1, "a": "x"}`)
	signature, err := Sign(secret, Release, signed)
	if err != nil {
		t.Fatal(err)
	}
	// the same value spelled another way verifies: canonical bytes
	if err := Verify(secret.Public(), Release, []byte(`{"a":"x","b":1}`), signature); err != nil {
		t.Fatal(err)
	}
	if err := Verify(secret.Public(), Release, []byte(`{"a":"y","b":1}`), signature); !errors.Is(err, ErrSignature) {
		t.Fatalf("a changed value: %v", err)
	}
	other, _ := Generate()
	if err := Verify(Public{ID: secret.ID, Key: other.Public().Key}, Release, signed, signature); !errors.Is(err, ErrSignature) {
		t.Fatalf("another key: %v", err)
	}
}

func TestKeyFiles(t *testing.T) {
	secret, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "key")
	if err := WriteSecretFile(path, secret); err != nil {
		t.Fatal(err)
	}
	if err := WriteSecretFile(path, secret); err == nil {
		t.Fatal("a key file written over")
	}
	read, err := ReadSecretFile(path)
	if err != nil || read.ID != secret.ID || !read.Key.Equal(secret.Key) {
		t.Fatalf("read back: %v", err)
	}
	if runtime.GOOS != "windows" {
		os.Chmod(path, 0o644)
		if _, err := ReadSecretFile(path); !errors.Is(err, ErrKeyFileMode) {
			t.Fatalf("a readable key file: %v", err)
		}
	}
	t.Setenv("AK_TEST_KEY", string(FormatSecret(secret)))
	if read, err := ReadSecretEnv("AK_TEST_KEY"); err != nil || read.ID != secret.ID {
		t.Fatalf("from the environment: %v", err)
	}
	public, err := ParseIDPublic(secret.Public().String())
	if err != nil || !public.Key.Equal(secret.Public().Key) {
		t.Fatalf("the public key's text: %v", err)
	}
	if _, err := ParseIDPublic("0000000000000000:" + FormatPublic(secret.Public().Key)); !errors.Is(err, ErrKey) {
		t.Fatalf("a wrong ID: %v", err)
	}
}

func FuzzParseSecret(f *testing.F) {
	secret, _ := Generate()
	f.Add(FormatSecret(secret))
	f.Add([]byte("appkatalog secret key v1\nid x\ned25519 y\n"))
	f.Fuzz(func(t *testing.T, text []byte) {
		if parsed, err := ParseSecret(text); err == nil {
			if KeyID(parsed.Public().Key) != parsed.ID {
				t.Fatal("a key read with an ID not its own")
			}
		}
	})
}

func FuzzParsePublic(f *testing.F) {
	f.Add("ed25519:3OQwZH90tBpAzm8VFj3p7wnpaj_0VZEkECXBLjvbGM8")
	f.Fuzz(func(t *testing.T, text string) {
		if key, err := ParsePublic(text); err == nil && FormatPublic(key) != text {
			t.Fatalf("%q read, written %q", text, FormatPublic(key))
		}
	})
}
