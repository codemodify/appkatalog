package service

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
)

// Remote access (spec 4.4: opt-in, TLS, authenticated, off by default):
// the daemon's API on a wss:// listener, each remote client with a token
// of its own (kept as its SHA-256) and a role, view or manage. The daemon
// (daemon/remote.go) runs the listener from RemoteConfig.

// remoteState is state/remote.json (0600).
type remoteState struct {
	On     bool          `json:"on"`
	Listen string        `json:"listen,omitempty"`
	Cert   string        `json:"cert,omitempty"`
	Key    string        `json:"key,omitempty"`
	Tokens []remoteToken `json:"tokens"`
}

type remoteToken struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Digest  string `json:"digest"`
	Created string `json:"created"`
}

func (thisRef *Service) remoteFile() string {
	return filepath.Join(thisRef.layout.State(), "remote.json")
}

func (thisRef *Service) readRemote() remoteState {
	var state remoteState
	if data, err := os.ReadFile(thisRef.remoteFile()); err == nil {
		json.Unmarshal(data, &state)
	}
	return state
}

func (thisRef *Service) writeRemote(state remoteState) error {
	data, err := json.MarshalIndent(state, "", "\t")
	if err != nil {
		return err
	}
	if err := writeFile(thisRef.remoteFile(), data, 0o600); err != nil {
		return err
	}
	if thisRef.options.RemoteChanged != nil {
		thisRef.options.RemoteChanged()
	}
	return nil
}

// RemoteConfig is what the daemon's remote listener needs: off, or its
// address and TLS certificate.
func (thisRef *Service) RemoteConfig() (bool, string, *tls.Config, error) {
	thisRef.remoteLock.Lock()
	defer thisRef.remoteLock.Unlock()
	state := thisRef.readRemote()
	if !state.On {
		return false, "", nil, nil
	}
	certificate, err := tls.LoadX509KeyPair(state.Cert, state.Key)
	if err != nil {
		return false, "", nil, err
	}
	return true, state.Listen, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}, nil
}

// RemoteIdentity is the identity a remote token admits ("remote:manage:
// laptop"), "" for none: compared by SHA-256 in constant time.
func (thisRef *Service) RemoteIdentity(token string) string {
	if token == "" {
		return ""
	}
	thisRef.remoteLock.Lock()
	state := thisRef.readRemote()
	thisRef.remoteLock.Unlock()
	sum := sha256.Sum256([]byte(token))
	given := hex.EncodeToString(sum[:])
	found := ""
	for _, each := range state.Tokens {
		if len(given) == len(each.Digest) {
			var differ byte
			for i := range len(given) {
				differ |= given[i] ^ each.Digest[i]
			}
			if differ == 0 && found == "" {
				found = "remote:" + each.Role + ":" + each.Name
			}
		}
	}
	return found
}

func (thisRef *Service) remoteStatus(state remoteState) akapi.RemoteStatus {
	status := akapi.RemoteStatus{On: state.On, Listen: state.Listen, Tokens: []akapi.RemoteClient{}}
	if state.On {
		if data, err := os.ReadFile(state.Cert); err == nil {
			if block, _ := pem.Decode(data); block != nil {
				sum := sha256.Sum256(block.Bytes)
				status.Fingerprint = "sha256:" + hex.EncodeToString(sum[:])
			}
		}
	}
	for _, each := range state.Tokens {
		status.Tokens = append(status.Tokens, akapi.RemoteClient{Name: each.Name, Role: each.Role, Created: each.Created})
	}
	return status
}

// Remote is remote access's state.
func (thisRef *Service) Remote(context.Context) (akapi.RemoteStatus, error) {
	thisRef.remoteLock.Lock()
	defer thisRef.remoteLock.Unlock()
	return thisRef.remoteStatus(thisRef.readRemote()), nil
}

// RemoteEnable turns remote access on.
func (thisRef *Service) RemoteEnable(_ context.Context, request akapi.RemoteEnableRequest) (akapi.RemoteStatus, error) {
	host, port, err := net.SplitHostPort(request.Listen)
	if err != nil || port == "" {
		return akapi.RemoteStatus{}, fmt.Errorf("--listen %q: host:port", request.Listen)
	}
	thisRef.remoteLock.Lock()
	defer thisRef.remoteLock.Unlock()
	state := thisRef.readRemote()
	state.On, state.Listen = true, request.Listen
	switch {
	case request.Cert != "" || request.Key != "":
		if _, err := tls.LoadX509KeyPair(request.Cert, request.Key); err != nil {
			return akapi.RemoteStatus{}, fmt.Errorf("the certificate: %w", err)
		}
		state.Cert, state.Key = request.Cert, request.Key
	default:
		state.Cert, state.Key = filepath.Join(thisRef.layout.State(), "remote", "cert.pem"), filepath.Join(thisRef.layout.State(), "remote", "key.pem")
		if _, err := tls.LoadX509KeyPair(state.Cert, state.Key); err != nil {
			if err := selfSigned(state.Cert, state.Key, host); err != nil {
				return akapi.RemoteStatus{}, err
			}
		}
	}
	if err := thisRef.writeRemote(state); err != nil {
		return akapi.RemoteStatus{}, err
	}
	return thisRef.remoteStatus(state), nil
}

// RemoteDisable turns remote access off (the tokens stay).
func (thisRef *Service) RemoteDisable(context.Context) (akapi.RemoteStatus, error) {
	thisRef.remoteLock.Lock()
	defer thisRef.remoteLock.Unlock()
	state := thisRef.readRemote()
	state.On = false
	if err := thisRef.writeRemote(state); err != nil {
		return akapi.RemoteStatus{}, err
	}
	return thisRef.remoteStatus(state), nil
}

// RemoteToken makes a remote client's token, shown once.
func (thisRef *Service) RemoteToken(_ context.Context, request akapi.RemoteTokenRequest) (akapi.RemoteToken, error) {
	if err := format.CheckSlug("name", request.Name); err != nil {
		return akapi.RemoteToken{}, err
	}
	if request.Role != "view" && request.Role != "manage" {
		return akapi.RemoteToken{}, fmt.Errorf("--role %q: view or manage", request.Role)
	}
	secret := make([]byte, 32)
	rand.Read(secret)
	token := hex.EncodeToString(secret)
	sum := sha256.Sum256([]byte(token))
	thisRef.remoteLock.Lock()
	defer thisRef.remoteLock.Unlock()
	state := thisRef.readRemote()
	for _, each := range state.Tokens {
		if each.Name == request.Name {
			return akapi.RemoteToken{}, fmt.Errorf("a token named %s exists: revoke it first", request.Name)
		}
	}
	made := remoteToken{Name: request.Name, Role: request.Role, Digest: hex.EncodeToString(sum[:]), Created: thisRef.stamp()}
	state.Tokens = append(state.Tokens, made)
	if err := thisRef.writeRemote(state); err != nil {
		return akapi.RemoteToken{}, err
	}
	return akapi.RemoteToken{RemoteClient: akapi.RemoteClient{Name: made.Name, Role: made.Role, Created: made.Created}, Token: token}, nil
}

// RemoteRevoke forgets a remote client's token.
func (thisRef *Service) RemoteRevoke(_ context.Context, name string) (akapi.RemoteStatus, error) {
	thisRef.remoteLock.Lock()
	defer thisRef.remoteLock.Unlock()
	state := thisRef.readRemote()
	kept := state.Tokens[:0]
	found := false
	for _, each := range state.Tokens {
		if each.Name == name {
			found = true
			continue
		}
		kept = append(kept, each)
	}
	if !found {
		return akapi.RemoteStatus{}, fmt.Errorf("no token named %s", name)
	}
	state.Tokens = kept
	if err := thisRef.writeRemote(state); err != nil {
		return akapi.RemoteStatus{}, err
	}
	return thisRef.remoteStatus(state), nil
}

// selfSigned makes a certificate of the daemon's own (spec 4.4, filled
// in): its SHA-256 is what the other side pins (--fingerprint).
func selfSigned(certFile, keyFile, host string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "appkatalogd"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: []string{"localhost"}}
	if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() {
		template.IPAddresses = []net.IP{ip}
	} else if host != "" && !strings.Contains(host, ":") && net.ParseIP(host) == nil {
		template.DNSNames = append(template.DNSNames, host)
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(certFile), 0o700); err != nil {
		return err
	}
	if err := writeFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return err
	}
	if err := writeFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return errors.Join(err, os.Remove(keyFile))
	}
	return nil
}
