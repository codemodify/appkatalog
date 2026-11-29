package e2e

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/pack"
	"github.com/codemodify/appkatalog/internal/sign"
)

// placesServer is one HTTPS server for many host names: a throwaway CA's
// certificate names them all, and the client trusts only that CA and
// dials only the server. Each file is served from files by host and path
// (a missing one is a 404); set changes one, nil takes it away.
type placesServer struct {
	lock   sync.Mutex
	files  map[string][]byte
	client *http.Client
}

func newPlacesServer(t *testing.T, hosts ...string) *placesServer {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "appkatalog test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: hosts}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	must(t, err)
	certificate, err := x509.ParseCertificate(der)
	must(t, err)
	server := &placesServer{files: map[string][]byte{}}
	listener := httptest.NewUnstartedServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		server.lock.Lock()
		data, ok := server.files[request.Host+request.URL.Path]
		server.lock.Unlock()
		if !ok {
			http.NotFound(response, request)
			return
		}
		response.Write(data)
	}))
	listener.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key, Leaf: certificate}}}
	listener.StartTLS()
	t.Cleanup(listener.Close)
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	address := listener.Listener.Addr().String()
	server.client = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		}}}
	return server
}

func (thisRef *placesServer) set(location string, data []byte) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	location = strings.TrimPrefix(location, "https://")
	if data == nil {
		delete(thisRef.files, location)
	} else {
		thisRef.files[location] = data
	}
}

// TestProofPlaces: a publisher proven in several places (spec 3.2a, the
// owner 2026-11-29), over local HTTPS servers. The proof file lists four
// further places: a subdomain (the same owner as the proof location:
// counted once), a GitHub account serving the same file (counted), a
// domain serving nothing yet (a 404: named, not counted) and a Codeberg
// account serving another key (named, not counted): gold. The install
// goes on as before; the details never wait for the places; the results
// are kept with the pin in trust.json. A day later the places are read
// again: the domain now serves the file, platinum; the GitHub account
// gone, gold again.
func TestProofPlaces(t *testing.T) {
	id := "example.com/hello"
	server := newPlacesServer(t, "example.com", "docs.example.com", "example.org", "raw.githubusercontent.com", "codeberg.org")
	w := newWorld(t)
	var err error
	w.proof, _, err = pack.ProofAlso(w.proof, []string{"docs.example.com", "github.com/acme", "example.org", "codeberg.org/acme"}, nil)
	must(t, err)
	other, err := sign.Generate()
	must(t, err)
	otherProof, err := pack.ProofFile("example.com", nil, "", []sign.Public{other.Public()}, w.now)
	must(t, err)
	github := "https://raw.githubusercontent.com/acme/wellknown/HEAD/appkatalog.json"
	server.set("https://example.com/.well-known/appkatalog.json", w.proof)
	server.set("https://docs.example.com/.well-known/appkatalog.json", w.proof)
	server.set(github, w.proof)
	server.set("https://codeberg.org/acme/wellknown/raw/branch/HEAD/appkatalog.json", otherProof)

	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1}))
	d := newDaemon(t, server.client)
	d.join(w, false)
	done(t, d.install(akapi.InstallRequest{ID: id}))

	eventually := func(what string, ok func(akapi.Publisher) bool) akapi.Publisher {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for {
			details, err := d.s.App(background, id)
			must(t, err)
			if ok(details.Trust) {
				return details.Trust
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %+v", what, details.Trust)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	checked := func(trust akapi.Publisher) bool {
		for _, place := range trust.Places {
			if place.State == "not checked" {
				return false
			}
		}
		return len(trust.Places) == 4
	}
	trust := eventually("the places checked", checked)
	want := []akapi.Place{
		{Place: "docs.example.com", URL: "https://docs.example.com/.well-known/appkatalog.json", State: "same owner", SameAs: "example.com"},
		{Place: "github.com/acme", URL: github, State: "proven"},
		{Place: "example.org", URL: "https://example.org/.well-known/appkatalog.json", State: "failed", Problem: "proof file missing (HTTP 404)"},
		{Place: "codeberg.org/acme", URL: "https://codeberg.org/acme/wellknown/raw/branch/HEAD/appkatalog.json", State: "failed", Problem: "different key"},
	}
	for i, place := range trust.Places {
		place.Checked = ""
		if place != want[i] {
			t.Errorf("place %d: %+v, not %+v", i, place, want[i])
		}
	}
	if trust.Level != "gold" || trust.Proven != 2 {
		t.Fatalf("the level: %q (%d)", trust.Level, trust.Proven)
	}
	data, err := os.ReadFile(filepath.Join(d.layout.State(), "trust.json"))
	must(t, err)
	if !strings.Contains(string(data), `"different key"`) || !strings.Contains(string(data), `"github.com/acme"`) {
		t.Fatalf("the places not kept in trust.json: %s", data)
	}
	listed, err := d.s.Trust(background)
	must(t, err)
	if len(listed) != 1 || listed[0].Level != "gold" {
		t.Fatalf("trust list: %+v", listed)
	}

	// a day later: read again, in the background
	server.set("https://example.org/.well-known/appkatalog.json", w.proof)
	d.clock.add(25 * time.Hour)
	trust = eventually("platinum", func(trust akapi.Publisher) bool { return trust.Level == "platinum" })
	if trust.Proven != 3 || trust.Places[2].State != "proven" {
		t.Fatalf("platinum: %+v", trust)
	}
	server.set(github, nil)
	d.clock.add(25 * time.Hour)
	trust = eventually("gold again", func(trust akapi.Publisher) bool { return trust.Level == "gold" })
	if trust.Places[1].State != "failed" || trust.Places[1].Problem != "proof file missing (HTTP 404)" {
		t.Fatalf("the GitHub account gone: %+v", trust.Places[1])
	}

	// the proof location itself failing: no level, the places as last seen
	server.set("https://example.com/.well-known/appkatalog.json", nil)
	d.clock.add(25 * time.Hour)
	trust = eventually("no level", func(trust akapi.Publisher) bool { return trust.ProofError != "" })
	if trust.Level != "" || trust.Proven != 0 || len(trust.Places) != 4 {
		t.Fatalf("the proof location failing: %+v", trust)
	}
	// an update installs as before: levels never block
	w.publish(w.release(app{name: "hello", version: "1.1", seq: 2}))
	_, err = d.s.Refresh(background, "")
	must(t, err)
	done(t, d.install(akapi.InstallRequest{ID: id, Version: "1.1"}))
}
