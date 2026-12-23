package backend

import (
	"testing"
	"time"
)

func TestArtworkAttempts(t *testing.T) {
	var attempts ArtworkAttempts
	start := time.Now()
	for _, tc := range []struct {
		delay time.Duration
		want  bool
	}{
		{0, true}, {500 * time.Millisecond, false}, {time.Second, true}, {2 * time.Second, false}, {3 * time.Second, true}, {time.Hour, false},
	} {
		if got := attempts.Allow("song", start.Add(tc.delay)); got != tc.want {
			t.Fatalf("at %v: allowed=%v", tc.delay, got)
		}
	}
	if !attempts.Allow("new song", start.Add(time.Hour)) {
		t.Fatal("new song inherited previous failures")
	}
}
