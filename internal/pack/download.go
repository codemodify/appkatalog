package pack

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/codemodify/appkatalog/internal/sign"
)

// A download is a file of appkatalog's own on appkatalog.com/dl (spec
// 1.1, the owner 2026-11-25): an archive per platform, an OS package, an
// install script. Beside each, NAME.sha256 ("<hex>  <name>", as sha256sum
// writes it) and NAME.ed25519 (not .sig: pacman reads a package's .sig as
// its OpenPGP signature): the publisher key's Ed25519 signature, standard
// base64 on one line, over the purpose "download" and the canonical
// record {"name": NAME, "sha256": HEX, "size": BYTES} (spec 3.4), which an
// install script rebuilds with printf and checks with openssl.

// DownloadPurpose is the download signature's purpose (spec 3.4).
const DownloadPurpose = "download"

// DownloadRecord is what a download's signature covers.
type DownloadRecord struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// downloadRecordOf is the record of the file at path.
func downloadRecordOf(path string) (DownloadRecord, error) {
	file, err := os.Open(path)
	if err != nil {
		return DownloadRecord{}, err
	}
	defer file.Close()
	digest := sha256.New()
	size, err := io.Copy(digest, file)
	if err != nil {
		return DownloadRecord{}, err
	}
	name := filepath.Base(path)
	if strings.ContainsAny(name, "\"\\\n\r\t ") {
		return DownloadRecord{}, fmt.Errorf("%s: a download's name has no quotes, backslashes or spaces", name)
	}
	return DownloadRecord{Name: name, SHA256: hex.EncodeToString(digest.Sum(nil)), Size: size}, nil
}

// SignatureSuffix is a download's signature file's suffix.
const SignatureSuffix = ".ed25519"

// SignDownload writes path.sha256 and path.ed25519, the file signed by secret.
func SignDownload(secret sign.Secret, path string) (DownloadRecord, error) {
	record, err := downloadRecordOf(path)
	if err != nil {
		return record, err
	}
	signed, err := json.Marshal(record)
	if err != nil {
		return record, err
	}
	signature, err := sign.Sign(secret, DownloadPurpose, signed)
	if err != nil {
		return record, err
	}
	if err := os.WriteFile(path+".sha256", []byte(record.SHA256+"  "+record.Name+"\n"), 0o644); err != nil {
		return record, err
	}
	return record, os.WriteFile(path+SignatureSuffix, []byte(signature.Sig+"\n"), 0o644)
}

// VerifyDownload checks path against path.sha256 and path.ed25519, signed by
// public.
func VerifyDownload(public sign.Public, path string) error {
	record, err := downloadRecordOf(path)
	if err != nil {
		return err
	}
	sum, err := os.ReadFile(path + ".sha256")
	if err != nil {
		return err
	}
	if fields := strings.Fields(string(sum)); len(fields) != 2 || fields[0] != record.SHA256 || fields[1] != record.Name {
		return fmt.Errorf("%s: its SHA-256 is not %s's", record.Name, filepath.Base(path)+".sha256")
	}
	text, err := os.ReadFile(path + SignatureSuffix)
	if err != nil {
		return err
	}
	signed, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := sign.Verify(public, DownloadPurpose, signed, sign.Signature{Key: public.ID, Sig: strings.TrimSpace(string(text))}); err != nil {
		return fmt.Errorf("%s: the signature does not verify with %s: %w", record.Name, public.ID, err)
	}
	return nil
}

// PublicPEM is a public key as openssl reads it (PEM, SubjectPublicKeyInfo).
func PublicPEM(public ed25519.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
}

// downloadMessage is the bytes a download's signature is over (for tests
// and the scripts' documentation).
func downloadMessage(record DownloadRecord) ([]byte, error) {
	signed, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	return sign.Message(DownloadPurpose, signed)
}
