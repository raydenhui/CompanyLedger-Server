package httpapi

import (
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type rateEntry struct {
	count   int
	resetAt time.Time
}

type rateLimiter struct {
	mu         sync.Mutex
	limit      int
	window     time.Duration
	maxEntries int
	entries    map[string]rateEntry
}

func newRateLimiter(limit int, window time.Duration, maxEntries int) *rateLimiter {
	if limit <= 0 {
		limit = 10
	}
	if window <= 0 {
		window = time.Minute
	}
	if maxEntries <= 0 {
		maxEntries = 4096
	}
	return &rateLimiter{
		limit:      limit,
		window:     window,
		maxEntries: maxEntries,
		entries:    make(map[string]rateEntry),
	}
}

func (rl *rateLimiter) Allow(key string, now time.Time) (bool, int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if e, ok := rl.entries[key]; ok {
		if now.Before(e.resetAt) {
			if e.count >= rl.limit {
				retry := int(math.Ceil(e.resetAt.Sub(now).Seconds()))
				if retry < 1 {
					retry = 1
				}
				return false, retry
			}
			e.count++
			rl.entries[key] = e
			return true, 0
		}
		delete(rl.entries, key)
	}

	if len(rl.entries) >= rl.maxEntries {
		for k, v := range rl.entries {
			if !now.Before(v.resetAt) {
				delete(rl.entries, k)
			}
		}
		if len(rl.entries) >= rl.maxEntries {
			var oldestKey string
			var oldestTime time.Time
			first := true
			for k, v := range rl.entries {
				if first || v.resetAt.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.resetAt
					first = false
				}
			}
			if !first {
				delete(rl.entries, oldestKey)
			}
		}
	}

	rl.entries[key] = rateEntry{
		count:   1,
		resetAt: now.Add(rl.window),
	}
	return true, 0
}

func isTrustedProxyIP(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func extractClientIP(r *http.Request) string {
	remoteHost := strings.TrimSpace(r.RemoteAddr)
	if h, _, err := net.SplitHostPort(remoteHost); err == nil {
		remoteHost = h
	}
	remoteIP := net.ParseIP(remoteHost)
	if isTrustedProxyIP(remoteIP) {
		if cfIP := net.ParseIP(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); cfIP != nil {
			return cfIP.String()
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			first, _, _ := strings.Cut(xff, ",")
			if fwdIP := net.ParseIP(strings.TrimSpace(first)); fwdIP != nil {
				return fwdIP.String()
			}
		}
	}
	if remoteIP != nil {
		return remoteIP.String()
	}
	return remoteHost
}
