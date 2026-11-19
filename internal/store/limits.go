package store

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	httpserver "goframework.io/networking-http-server"
	"goframework.io/resilience"
)

// Rate limits (the owner, 2026-11-19): per address on the whole API, per
// publisher on what a publisher signs. resilience's Limiter is one bucket;
// keyedLimiter keeps one per key, dropping the ones idle for ten minutes
// (goframework R337 asks for this shape in the framework).
type keyedLimiter struct {
	rate  float64
	burst int
	now   func() time.Time

	lock    sync.Mutex
	buckets map[string]*bucket
	swept   time.Time
}

type bucket struct {
	limiter *resilience.Limiter
	used    time.Time
}

// idle is how long a key's bucket is kept unused.
const idle = 10 * time.Minute

func newKeyedLimiter(rate float64, burst int, now func() time.Time) *keyedLimiter {
	if now == nil {
		now = time.Now
	}
	return &keyedLimiter{rate: rate, burst: burst, now: now, buckets: map[string]*bucket{}}
}

// Allow is whether key may go now.
func (thisRef *keyedLimiter) Allow(key string) bool {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	now := thisRef.now()
	if now.Sub(thisRef.swept) > idle {
		for name, each := range thisRef.buckets {
			if now.Sub(each.used) > idle {
				delete(thisRef.buckets, name)
			}
		}
		thisRef.swept = now
	}
	each := thisRef.buckets[key]
	if each == nil {
		each = &bucket{limiter: resilience.NewLimiter(thisRef.rate, thisRef.burst)}
		thisRef.buckets[key] = each
	}
	each.used = now
	return each.limiter.Allow()
}

// perAddress answers 429, with Retry-After, to an address over its limit.
func perAddress(limits *keyedLimiter, retryAfter time.Duration) httpserver.Middleware {
	after := strconv.Itoa(int(max(retryAfter/time.Second, 1)))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !limits.Allow(httpserver.ClientOf(r).String()) {
				w.Header().Set("Retry-After", after)
				http.Error(w, "too many requests from this address: wait and try again", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
