package store

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	httpserver "goframework.io/networking-http-server"
)

// TestLimits: each publisher its own bucket; an address over its burst
// gets 429 with Retry-After, another address goes on, and the first again
// once its bucket refills.
func TestLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		publishers := perPublisher(Config{PublisherRate: 0.001, PublisherBurst: 3})
		for range 3 {
			if !publishers.Allow("a") {
				t.Fatal("within the burst")
			}
		}
		if publishers.Allow("a") || !publishers.Allow("b") {
			t.Fatal("a's bucket is a's alone")
		}

		handler := httpserver.RateLimitBy(perAddress(Config{AddressRate: 1, AddressBurst: 2}), nil, 5*time.Second)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
		ask := func(address string) *httptest.ResponseRecorder {
			request := httptest.NewRequest("GET", "/", nil)
			request.RemoteAddr = address + ":1234"
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			return recorder
		}
		ask("192.0.2.1")
		ask("192.0.2.1")
		if refused := ask("192.0.2.1"); refused.Code != http.StatusTooManyRequests || refused.Header().Get("Retry-After") != "5" {
			t.Fatalf("over the limit: %d %q", refused.Code, refused.Header().Get("Retry-After"))
		}
		if ask("192.0.2.2").Code != http.StatusOK {
			t.Fatal("another address refused")
		}
		time.Sleep(time.Second)
		if ask("192.0.2.1").Code != http.StatusOK {
			t.Fatal("refused after its bucket refilled")
		}
	})
}
