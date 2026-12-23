package backend

import "time"

// ArtworkAttempts uses the existing playback polls rather than sleeping in a
// state request. Only call Allow for cache misses with no request in flight.
type ArtworkAttempts struct {
	key      string
	attempts int
	next     time.Time
}

func (a *ArtworkAttempts) Allow(key string, now time.Time) bool {
	if a.key != key {
		*a = ArtworkAttempts{key: key}
	}
	if a.attempts >= 3 || now.Before(a.next) {
		return false
	}
	a.attempts++
	a.next = now.Add(time.Duration(a.attempts) * time.Second)
	return true
}
