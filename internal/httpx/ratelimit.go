package httpx

import (
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/Abraxas-365/seaport/internal/errx"
	"github.com/gofiber/fiber/v3"
	"golang.org/x/time/rate"
)

// RateLimit is a token bucket per caller (organization + role + subject +
// credential, so two crew tokens never share one; agents sharing a token
// do): perSecond requests per second with bursts of burst. It runs after
// the Authenticator (it needs the Principal), so unauthenticated requests
// are refused before they cost a bucket.
type RateLimit struct {
	perSecond rate.Limit
	burst     int
	now       func() time.Time

	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time
}

type bucket struct {
	lim  *rate.Limiter
	seen time.Time
}

// NewRateLimit returns nil (no limit) when perSecond ≤ 0; burst below
// perSecond is raised to it.
func NewRateLimit(perSecond, burst int) *RateLimit {
	if perSecond <= 0 {
		return nil
	}
	return &RateLimit{perSecond: rate.Limit(perSecond), burst: max(burst, perSecond), now: time.Now,
		buckets: map[string]*bucket{}}
}

// NewRateLimitEvery is a slow bucket: one token every interval (a rate
// below one a second), bursts of burst (at least 1). nil when interval ≤ 0.
func NewRateLimitEvery(interval time.Duration, burst int) *RateLimit {
	if interval <= 0 {
		return nil
	}
	return &RateLimit{perSecond: rate.Every(interval), burst: max(burst, 1), now: time.Now,
		buckets: map[string]*bucket{}}
}

// Middleware refuses a caller over its rate with 429 + Retry-After. A nil
// RateLimit passes everything through.
func (l *RateLimit) Middleware() fiber.Handler {
	if l == nil {
		return func(c fiber.Ctx) error { return c.Next() }
	}
	return func(c fiber.Ctx) error {
		p, ok := PrincipalFrom(c.Context())
		if !ok {
			return c.Next()
		}
		key := p.Organization.String() + "\x00" + string(p.Role) + "\x00" + p.Subject + "\x00" + p.Credential
		if wait := l.take(key); wait > 0 {
			s := int(math.Ceil(wait.Seconds()))
			return errx.TooManyRequests("too many requests; retry in "+strconv.Itoa(s)+"s").
				WithDetail("retry_after_seconds", s)
		}
		return c.Next()
	}
}

// Take spends one token of key's bucket for a caller that isn't a
// Principal (a public route keyed by something of its own): it returns how
// long until one is available, 0 when spent. A nil RateLimit never waits.
func (l *RateLimit) Take(key string) time.Duration {
	if l == nil {
		return 0
	}
	return l.take(key)
}

// take spends one token of key's bucket, or returns how long until one is
// available (nothing spent).
func (l *RateLimit) take(key string) time.Duration {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{lim: rate.NewLimiter(l.perSecond, l.burst)}
		l.buckets[key] = b
	}
	b.seen = now
	res := b.lim.ReserveN(now, 1)
	if wait := res.DelayFrom(now); wait > 0 {
		res.CancelAt(now)
		return wait
	}
	return 0
}

// sweep drops buckets idle long enough to have refilled (a fresh bucket is
// the same), at most once a minute, so the map holds only recent callers.
func (l *RateLimit) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < time.Minute {
		return
	}
	l.lastSweep = now
	full := time.Duration(float64(l.burst)/float64(l.perSecond)*float64(time.Second)) + time.Second
	for k, b := range l.buckets {
		if now.Sub(b.seen) > full {
			delete(l.buckets, k)
		}
	}
}
