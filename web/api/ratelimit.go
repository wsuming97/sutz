package api

import (
	"sync"
	"time"
)

type authAttemptWindow struct {
	failures  int
	windowEnd time.Time
	lockedTo  time.Time
}

// AuthRateLimiter provides bounded sliding-window rate limiting per IP and per IP+username.
type AuthRateLimiter struct {
	mu          sync.Mutex
	buckets     map[string]*authAttemptWindow
	maxFailures int
	window      time.Duration
	lockout     time.Duration
}

func NewAuthRateLimiter(maxFailures int, window, lockout time.Duration) *AuthRateLimiter {
	return &AuthRateLimiter{
		buckets:     make(map[string]*authAttemptWindow),
		maxFailures: maxFailures,
		window:      window,
		lockout:     lockout,
	}
}

func (l *AuthRateLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	b, ok := l.buckets[key]
	if !ok {
		return true
	}
	if now.Before(b.lockedTo) {
		return false
	}
	if now.After(b.windowEnd) {
		delete(l.buckets, key)
		return true
	}
	return b.failures < l.maxFailures
}

func (l *AuthRateLimiter) RecordFailure(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	b, ok := l.buckets[key]
	if !ok || now.After(b.windowEnd) {
		b = &authAttemptWindow{
			failures:  0,
			windowEnd: now.Add(l.window),
		}
		l.buckets[key] = b
	}
	b.failures++
	if b.failures >= l.maxFailures {
		b.lockedTo = now.Add(l.lockout)
	}
}

func (l *AuthRateLimiter) Reset(key string) {
	l.mu.Lock()
	delete(l.buckets, key)
	l.mu.Unlock()
}

func (l *AuthRateLimiter) pruneLocked(now time.Time) {
	if len(l.buckets) <= 512 {
		return
	}
	for k, b := range l.buckets {
		if now.After(b.windowEnd) && now.After(b.lockedTo) {
			delete(l.buckets, k)
		}
	}
}
