// Package sign is how appkatalog signs and verifies (spec 3.4): Ed25519
// over "appkatalog/<purpose>/v1\n" followed by the canonical bytes (RFC
// 8785) of the signed member, stored as {"key": "<key id>", "sig": "<64
// bytes, standard base64>"}; key files (spec 8.2) and key IDs (spec 3.2).
//
// The framework judged a signing format app-only (goframework R306, the
// boundary test: appkatalog is its one user); the primitives are the
// standard library's.
package sign

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"strings"
)

// The purposes a signature is made for (spec 3.4): a signature for one
// is never accepted as another.
const (
	App          = "app"
	Release      = "release"
	Approval     = "approval"
	Index        = "index"
	RegistryKeys = "registry-keys"
	Rotation     = "rotation"
	BrandConfig  = "brand-config"
	FleetPolicy  = "fleet-policy"
	Upload       = "upload"
)

var (
	// ErrSignature is a signature that does not verify.
	ErrSignature = errors.New("the signature does not verify")
	// ErrKey is a key that does not parse, or a key file that is not one.
	ErrKey = errors.New("not an appkatalog key")
	// ErrKeyFileMode is a secret key file group or others may read.
	ErrKeyFileMode = errors.New("the key file may be read by others than its owner (chmod 600)")
)

// Signature is a signature as stored.
type Signature struct {
	Key string `json:"key"`
	Sig string `json:"sig"`
}

// Public is a public key: its ID and its 32 bytes.
type Public struct {
	ID  string
	Key ed25519.PublicKey
}

// KeyID is a key's ID: the first 16 hex digits of the SHA-256 of its 32
// raw bytes.
func KeyID(public ed25519.PublicKey) string {
	sum := sha256.Sum256(public)
	return hex.EncodeToString(sum[:8])
}

// FormatPublic is a public key as the files write it: "ed25519:" and its
// 32 bytes in unpadded base64url.
func FormatPublic(public ed25519.PublicKey) string {
	return "ed25519:" + base64.RawURLEncoding.EncodeToString(public)
}

// ParsePublic reads a public key as the files write it.
func ParsePublic(text string) (ed25519.PublicKey, error) {
	rest, ok := strings.CutPrefix(text, "ed25519:")
	if !ok {
		return nil, fmt.Errorf("%w: a public key starts with ed25519:", ErrKey)
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(rest)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: a public key is 32 bytes in unpadded base64url", ErrKey)
	}
	return ed25519.PublicKey(raw), nil
}

// ParseIDPublic reads "<id>:ed25519:<key>", the form a key is given on a
// command line (spec 3.5, 7): the ID must be the key's.
func ParseIDPublic(text string) (Public, error) {
	id, rest, ok := strings.Cut(text, ":")
	if !ok {
		return Public{}, fmt.Errorf("%w: a key is given as <id>:ed25519:<key>", ErrKey)
	}
	key, err := ParsePublic(rest)
	if err != nil {
		return Public{}, err
	}
	if KeyID(key) != id {
		return Public{}, fmt.Errorf("%w: the ID %s is not the key's (%s)", ErrKey, id, KeyID(key))
	}
	return Public{ID: id, Key: key}, nil
}

// String is "<id>:ed25519:<key>".
func (thisRef Public) String() string { return thisRef.ID + ":" + FormatPublic(thisRef.Key) }

// Canonical is the canonical form (RFC 8785) of a JSON value.
func Canonical(value []byte) ([]byte, error) {
	canonical := jsontext.Value(bytes.Clone(value))
	if err := canonical.Canonicalize(); err != nil {
		return nil, err
	}
	return canonical, nil
}

// Message is what is signed for purpose over the JSON value signed.
func Message(purpose string, signed []byte) ([]byte, error) {
	canonical, err := Canonical(signed)
	if err != nil {
		return nil, err
	}
	return append([]byte("appkatalog/"+purpose+"/v1\n"), canonical...), nil
}

// Sign signs the JSON value signed for purpose.
func Sign(secret Secret, purpose string, signed []byte) (Signature, error) {
	message, err := Message(purpose, signed)
	if err != nil {
		return Signature{}, err
	}
	return Signature{Key: secret.ID, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(secret.Key, message))}, nil
}

// SignValue signs a value, marshalled as JSON first.
func SignValue(secret Secret, purpose string, value any) (json.RawMessage, Signature, error) {
	signed, err := json.Marshal(value)
	if err != nil {
		return nil, Signature{}, err
	}
	signature, err := Sign(secret, purpose, signed)
	return signed, signature, err
}

// Verify checks that signature is public's over the JSON value signed for
// purpose; the signature must name public's ID.
func Verify(public Public, purpose string, signed []byte, signature Signature) error {
	if signature.Key != public.ID {
		return fmt.Errorf("%w: signed by %s, not %s", ErrSignature, signature.Key, public.ID)
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(signature.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("%w: not 64 bytes of standard base64", ErrSignature)
	}
	message, err := Message(purpose, signed)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSignature, err)
	}
	if !ed25519.Verify(public.Key, message, sig) {
		return ErrSignature
	}
	return nil
}

// Digest is the SHA-256 of a JSON value's canonical bytes, in lowercase
// hex: an approval's release_sha256 (spec 3.5).
func Digest(signed []byte) (string, error) {
	canonical, err := Canonical(signed)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// Secret is a secret key.
type Secret struct {
	ID  string
	Key ed25519.PrivateKey
}

// Public is the secret key's public key.
func (thisRef Secret) Public() Public {
	return Public{ID: thisRef.ID, Key: thisRef.Key.Public().(ed25519.PublicKey)}
}

// Generate makes a new key pair.
func Generate() (Secret, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Secret{}, err
	}
	return Secret{ID: KeyID(public), Key: private}, nil
}

const secretHeader = "appkatalog secret key v1"

// FormatSecret is a key file's text (spec 8.2).
func FormatSecret(secret Secret) []byte {
	return []byte(secretHeader + "\nid " + secret.ID + "\ned25519 " + base64.StdEncoding.EncodeToString(secret.Key) + "\n")
}

// ParseSecret reads a key file's text.
func ParseSecret(text []byte) (Secret, error) {
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n"), "\n")
	if len(lines) != 3 || lines[0] != secretHeader {
		return Secret{}, fmt.Errorf("%w: a key file holds three lines, the first %q", ErrKey, secretHeader)
	}
	id, ok := strings.CutPrefix(lines[1], "id ")
	if !ok {
		return Secret{}, fmt.Errorf("%w: the second line is id <key id>", ErrKey)
	}
	encoded, ok := strings.CutPrefix(lines[2], "ed25519 ")
	if !ok {
		return Secret{}, fmt.Errorf("%w: the third line is ed25519 <key>", ErrKey)
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return Secret{}, fmt.Errorf("%w: the key is 64 bytes of standard base64", ErrKey)
	}
	key := ed25519.PrivateKey(raw)
	// the seed's public key must be the one written after it
	if !bytes.Equal(ed25519.NewKeyFromSeed(key.Seed()), key) {
		return Secret{}, fmt.Errorf("%w: the key's two halves do not match", ErrKey)
	}
	if KeyID(key.Public().(ed25519.PublicKey)) != id {
		return Secret{}, fmt.Errorf("%w: the ID %s is not the key's", ErrKey, id)
	}
	return Secret{ID: id, Key: key}, nil
}

// ReadSecretFile reads a key file, refused on POSIX when group or others
// may read it.
func ReadSecretFile(path string) (Secret, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Secret{}, err
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return Secret{}, fmt.Errorf("%s: %w", path, ErrKeyFileMode)
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return Secret{}, err
	}
	secret, err := ParseSecret(text)
	if err != nil {
		return Secret{}, fmt.Errorf("%s: %w", path, err)
	}
	return secret, nil
}

// ReadSecretEnv reads a key file's text from an environment variable (a CI
// secret: the key never touches the disk).
func ReadSecretEnv(name string) (Secret, error) {
	text, ok := os.LookupEnv(name)
	if !ok || text == "" {
		return Secret{}, fmt.Errorf("the environment variable %s is not set", name)
	}
	secret, err := ParseSecret([]byte(text))
	if err != nil {
		return Secret{}, fmt.Errorf("$%s: %w", name, err)
	}
	return secret, nil
}

// WriteSecretFile writes a new key file, 0600; never over an existing file.
func WriteSecretFile(path string, secret Secret) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s: a file is there already; a key is never written over", path)
		}
		return err
	}
	if _, err := file.Write(FormatSecret(secret)); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
