package model

import (
	"image"
	"time"
)

// Track represents a playable song from any backend.
type Track struct {
	ID          string
	Kind        string // e.g. "songs", "library-songs"
	Title       string
	Artist      string
	AlbumArtist string
	Album       string
	Duration    time.Duration
	ArtworkURL  string
	Quality     string // e.g. "256", "ALAC", "Lossless"
	IsLibrary   bool
}

// Collection represents an album or playlist shown in Browse view.
type Collection struct {
	ID         string
	Kind       string // "albums", "library-albums", "playlists", "library-playlists"
	Title      string
	Subtitle   string // Artist or item count / curator
	ArtworkURL string
	ItemCount  int
	AddedAt    string
}

// BrowseItem is a unified selectable row in the Browse view.
type BrowseItem struct {
	Title      string
	Subtitle   string
	Meta       string // right-aligned badge, e.g. duration or item count
	ArtworkURL string
	Track      *Track
	Collection *Collection
	// Album is set only on tracks opened inside an album, not search hits.
	Album      *Collection
	AlbumIndex int // zero-based position in the album
}

// PlaybackAlbum distinguishes a track in an opened album from a standalone
// result, even when both tracks have identical metadata.
func (item BrowseItem) PlaybackAlbum() *Collection {
	if c := item.Collection; c != nil && (c.Kind == "albums" || c.Kind == "library-albums") {
		return c
	}
	return item.Album
}

// PlaybackStatus is the current transport state.
type PlaybackStatus string

const (
	StatusStopped PlaybackStatus = "stopped"
	StatusPaused  PlaybackStatus = "paused"
	StatusPlaying PlaybackStatus = "playing"
)

// PlaybackState captures a point-in-time snapshot of the player.
type PlaybackState struct {
	Status       PlaybackStatus
	Track        *Track
	Position     time.Duration
	Duration     time.Duration
	Volume       float64 // 0.0 to 1.0
	Shuffle      bool
	Queue        []Track // Upcoming items (Continue Playing)
	QueueSource  string  // e.g. "From Tai Hirose"
	HistoryCount int
	Quality      string // Override/current stream quality badge
	Artwork      image.Image
	UpdatedAt    time.Time
}

// Remaining returns the negative-friendly remaining time.
func (s PlaybackState) Remaining() time.Duration {
	if s.Duration <= 0 || s.Position >= s.Duration {
		return 0
	}
	return s.Duration - s.Position
}

// Progress returns playback progress in [0, 1].
func (s PlaybackState) Progress() float64 {
	if s.Duration <= 0 {
		return 0
	}
	p := float64(s.Position) / float64(s.Duration)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

// FormatDuration formats d as m:ss.
func FormatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Round(time.Second).Seconds())
	m := total / 60
	s := total % 60
	return itoa(m) + ":" + twoDigits(s)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	buf := [20]byte{}
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func twoDigits(n int) string {
	if n < 0 {
		n = 0
	}
	n %= 100
	return string([]byte{byte('0' + n/10), byte('0' + n%10)})
}
