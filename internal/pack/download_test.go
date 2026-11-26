package pack

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/codemodify/appkatalog/internal/sign"
)

// TestDownload: a download signed, its .sha256 and .sig beside it, verified;
// a changed file or a changed signature refused; the message the exact
// bytes an install script writes with printf; openssl (when here) agrees.
func TestDownload(t *testing.T) {
	secret, err := sign.Generate()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	path := filepath.Join(folder, "appkatalog-2026.11.25-linux-amd64.tar.xz")
	if err := os.WriteFile(path, []byte("an archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	record, err := SignDownload(secret, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyDownload(secret.Public(), path); err != nil {
		t.Fatal(err)
	}
	message, err := downloadMessage(record)
	if err != nil {
		t.Fatal(err)
	}
	printf := fmt.Sprintf("appkatalog/download/v1\n{\"name\":\"%s\",\"sha256\":\"%s\",\"size\":%d}", record.Name, record.SHA256, record.Size)
	if string(message) != printf {
		t.Fatalf("the message is %q, the script's %q", message, printf)
	}
	if text, err := PublicPEM(secret.Public().Key); err != nil {
		t.Fatal(err)
	} else if openssl, err := exec.LookPath("openssl"); err == nil {
		pub := filepath.Join(folder, "key.pem")
		msg := filepath.Join(folder, "message")
		sig := filepath.Join(folder, "sig.bin")
		os.WriteFile(pub, []byte(text), 0o644)
		os.WriteFile(msg, message, 0o644)
		decode := exec.Command(openssl, "base64", "-d", "-A", "-in", path+SignatureSuffix, "-out", sig)
		if output, err := decode.CombinedOutput(); err != nil {
			t.Fatalf("openssl base64: %v %s", err, output)
		}
		verify := exec.Command(openssl, "pkeyutl", "-verify", "-pubin", "-inkey", pub, "-rawin", "-in", msg, "-sigfile", sig)
		if output, err := verify.CombinedOutput(); err != nil {
			t.Fatalf("openssl does not verify it: %v %s", err, output)
		}
	}
	other, _ := sign.Generate()
	if VerifyDownload(other.Public(), path) == nil {
		t.Fatal("another key verified it")
	}
	os.WriteFile(path, []byte("another archive"), 0o644)
	if VerifyDownload(secret.Public(), path) == nil {
		t.Fatal("a changed file verified")
	}
}
