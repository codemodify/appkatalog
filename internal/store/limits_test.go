package store

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestLimits: each key its own bucket; an address over its burst gets 429
// with Retry-After, another address goes on; idle buckets are dropped.
func TestLimits(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	limits := newKeyedLimiter(0.001, 3, func() time.Time { return now })
	for range 3 {
		if !limits.Allow("a") {
			t.Fatal("within the burst")
		}
	}
	if limits.Allow("a") || !limits.Allow("b") {
		t.Fatal("a's bucket is a's alone")
	}
	now = now.Add(idle + time.Minute)
	limits.Allow("c")
	if _, kept := limits.buckets["a"]; kept {
		t.Fatal("an idle bucket kept")
	}

	handler := perAddress(newKeyedLimiter(0.001, 2, nil), 5*time.Second)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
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
}
