package backend

import (
	"context"
	"time"

	"github.com/naught9/sotto/internal/model"
)

// Backend abstracts playback and library browsing across Cider, macOS Music.app, and demo mode.
type Backend interface {
	// Name returns a short human-readable identifier (e.g. "cider", "music.app", "demo").
	Name() string
	// SupportsLossless reports whether this backend can deliver lossless Apple Music audio.
	SupportsLossless() bool

	// State returns the current playback state, track, progress, and queue.
	State(ctx context.Context) (model.PlaybackState, error)

	// Transport controls.
	TogglePlayPause(ctx context.Context) error
	Next(ctx context.Context) error
	Previous(ctx context.Context) error
	ToggleShuffle(ctx context.Context) error
	Seek(ctx context.Context, pos time.Duration) error
	SetVolume(ctx context.Context, vol float64) error

	// Queue & playback selection.
	PlayQueueIndex(ctx context.Context, idx int) error
	PlayItem(ctx context.Context, item model.BrowseItem) error

	// Browse views.
	RecentlyAdded(ctx context.Context) ([]model.BrowseItem, error)
	Artists(ctx context.Context) ([]model.BrowseItem, error)
	Albums(ctx context.Context) ([]model.BrowseItem, error)
	Playlists(ctx context.Context) ([]model.BrowseItem, error)
	Search(ctx context.Context, query string) ([]model.BrowseItem, error)
	OpenItem(ctx context.Context, item model.BrowseItem) ([]model.BrowseItem, error)
}

// Refresher is optionally implemented by backends that cache a local library index.
type Refresher interface {
	InvalidateCache()
}
