package guard

import (
	"sync"
	"time"

	"github.com/somik123/quick-share/backend/internal/config"
)

// Limiter is an in-memory token bucket per key: each key may spend Rate.N units per Rate.Per,
// refilled smoothly. Memory is reclaimed by Prune.
type Limiter struct {
	rate    config.Rate
	mu      sync.Mutex
	buckets map[string]*bucket
	now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func NewLimiter(rate config.Rate, now func() time.Time) *Limiter {
	return &Limiter{rate: rate, buckets: map[string]*bucket{}, now: now}
}

func (l *Limiter) refill(b *bucket, now time.Time) {
	perSec := float64(l.rate.N) / l.rate.Per.Seconds()
	b.tokens = min(float64(l.rate.N), b.tokens+now.Sub(b.last).Seconds()*perSec)
	b.last = now
}

// Allow spends cost units for key and reports whether there were enough.
func (l *Limiter) Allow(key string, cost float64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: float64(l.rate.N), last: now}
		l.buckets[key] = b
	}
	l.refill(b, now)
	if b.tokens < cost {
		return false
	}
	b.tokens -= cost
	return true
}

// Check reports whether cost units are available, without spending them.
func (l *Limiter) Check(key string, cost float64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		return cost <= float64(l.rate.N)
	}
	l.refill(b, l.now())
	return b.tokens >= cost
}

// RetryAfter is how long until one unit is available again for key.
func (l *Limiter) RetryAfter(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		return 0
	}
	l.refill(b, l.now())
	if b.tokens >= 1 {
		return 0
	}
	perSec := float64(l.rate.N) / l.rate.Per.Seconds()
	return time.Duration((1 - b.tokens) / perSec * float64(time.Second))
}

// Reset forgets key (e.g. after a successful login).
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	delete(l.buckets, key)
	l.mu.Unlock()
}

// Prune drops buckets that are full again (they hold no information).
func (l *Limiter) Prune() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, b := range l.buckets {
		l.refill(b, now)
		if b.tokens >= float64(l.rate.N) {
			delete(l.buckets, k)
		}
	}
}

// SetRate changes the allowance. Each key keeps what it has spent, capped at the new maximum.
func (l *Limiter) SetRate(rate config.Rate) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if rate == l.rate {
		return
	}
	now := l.now()
	for _, b := range l.buckets {
		l.refill(b, now)
		b.tokens = min(b.tokens, float64(rate.N))
	}
	l.rate = rate
}
