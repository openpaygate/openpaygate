package middleware

import (
	"hash/fnv"
	"net/http"
	"sync"
	"time"

	"github.com/openpaygate/openpaygate/pkg/api/httputil"
)

const (
	limiterShards     = 32
	maxBucketsPerShard = 512 // 16,384 total tracked IPs cap (prevents OOM DoS)
)

type bucket struct {
	tokens     float64
	lastRefill time.Time
}

type limiterShard struct {
	mu          sync.Mutex
	buckets     map[string]*bucket
	lastCleanup time.Time
}

// RateLimiter implements a sharded, bounded-memory per-key token bucket rate limiter.
type RateLimiter struct {
	shards     [limiterShards]limiterShard
	ratePerSec float64
	burst      float64
}

func NewRateLimiter(reqPerMinute int) *RateLimiter {
	if reqPerMinute <= 0 {
		reqPerMinute = 60
	}
	now := time.Now()
	rl := &RateLimiter{
		ratePerSec: float64(reqPerMinute) / 60.0,
		burst:      float64(reqPerMinute),
	}
	for i := range rl.shards {
		rl.shards[i] = limiterShard{
			buckets:     make(map[string]*bucket, 32),
			lastCleanup: now,
		}
	}
	return rl
}

func shardIndex(key string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return h.Sum32() % limiterShards
}

func (rl *RateLimiter) Allow(key string) bool {
	now := time.Now()
	s := &rl.shards[shardIndex(key)]
	s.mu.Lock()
	defer s.mu.Unlock()

	if now.Sub(s.lastCleanup) > 5*time.Minute {
		for k, b := range s.buckets {
			if now.Sub(b.lastRefill) > 10*time.Minute {
				delete(s.buckets, k)
			}
		}
		s.lastCleanup = now
	}

	b, ok := s.buckets[key]
	if !ok {
		if len(s.buckets) >= maxBucketsPerShard {
			// Evict stale or oldest entry to bound memory strictly.
			var oldestKey string
			var oldestTime time.Time
			for k, v := range s.buckets {
				if oldestKey == "" || v.lastRefill.Before(oldestTime) {
					oldestKey, oldestTime = k, v.lastRefill
				}
			}
			if oldestKey != "" {
				delete(s.buckets, oldestKey)
			}
		}
		s.buckets[key] = &bucket{tokens: rl.burst - 1, lastRefill: now}
		return true
	}

	elapsed := now.Sub(b.lastRefill).Seconds()
	b.tokens = min(b.tokens+elapsed*rl.ratePerSec, rl.burst)
	b.lastRefill = now

	if b.tokens < 1 {
		return false
	}
	b.tokens -= 1
	return true
}

func RateLimitByIP(reqPerMinute int) func(http.Handler) http.Handler {
	limiter := NewRateLimiter(reqPerMinute)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := ExtractHostIP(r.RemoteAddr)
			if !limiter.Allow(ip) {
				httputil.WriteErr(w, http.StatusTooManyRequests, "rate limit exceeded")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
