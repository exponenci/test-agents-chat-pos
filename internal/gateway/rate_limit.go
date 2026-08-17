package gateway

import (
	"sync"
	"time"
)

type RateLimiter interface {
	Allow(string) bool
}

type TokenBucketLimiter struct {
	mu      sync.Mutex
	rate    float64
	burst   float64
	buckets map[string]bucket
	now     func() time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

func NewTokenBucketLimiter(perSecond float64, burst int) *TokenBucketLimiter {
	if perSecond <= 0 {
		perSecond = 1
	}
	if burst <= 0 {
		burst = 5
	}
	return &TokenBucketLimiter{rate: perSecond, burst: float64(burst), buckets: map[string]bucket{}, now: time.Now}
}

func (l *TokenBucketLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	current, ok := l.buckets[key]
	if !ok {
		current = bucket{tokens: l.burst, at: now}
	}
	current.tokens += now.Sub(current.at).Seconds() * l.rate
	if current.tokens > l.burst {
		current.tokens = l.burst
	}
	current.at = now
	if current.tokens < 1 {
		l.buckets[key] = current
		return false
	}
	current.tokens--
	l.buckets[key] = current
	return true
}
