//go:build !darwin

package backend

import (
	"context"
	"errors"
	"time"

	"github.com/naught9/sotto/internal/model"
)

var errMusicAppUnsupported = errors.New("Music.app backend is only available on macOS; use Cider on Linux/Windows")

// MusicApp is a non-macOS stub so sotto builds cleanly on Linux (Omarchy) and Windows.
type MusicApp struct{}

func NewMusicApp() *MusicApp { return &MusicApp{} }

func (m *MusicApp) Name() string           { return "music.app" }
func (m *MusicApp) SupportsLossless() bool { return false }

func (m *MusicApp) State(context.Context) (model.PlaybackState, error) {
	return model.PlaybackState{}, errMusicAppUnsupported
}
func (m *MusicApp) TogglePlayPause(context.Context) error            { return errMusicAppUnsupported }
func (m *MusicApp) Next(context.Context) error                       { return errMusicAppUnsupported }
func (m *MusicApp) Previous(context.Context) error                   { return errMusicAppUnsupported }
func (m *MusicApp) ToggleShuffle(context.Context) error              { return errMusicAppUnsupported }
func (m *MusicApp) Seek(context.Context, time.Duration) error        { return errMusicAppUnsupported }
func (m *MusicApp) SetVolume(context.Context, float64) error         { return errMusicAppUnsupported }
func (m *MusicApp) PlayQueueIndex(context.Context, int) error        { return errMusicAppUnsupported }
func (m *MusicApp) PlayItem(context.Context, model.BrowseItem) error { return errMusicAppUnsupported }
func (m *MusicApp) RecentlyAdded(context.Context) ([]model.BrowseItem, error) {
	return nil, errMusicAppUnsupported
}
func (m *MusicApp) Artists(context.Context) ([]model.BrowseItem, error) {
	return nil, errMusicAppUnsupported
}
func (m *MusicApp) Albums(context.Context) ([]model.BrowseItem, error) {
	return nil, errMusicAppUnsupported
}
func (m *MusicApp) Playlists(context.Context) ([]model.BrowseItem, error) {
	return nil, errMusicAppUnsupported
}
func (m *MusicApp) Search(context.Context, string) ([]model.BrowseItem, error) {
	return nil, errMusicAppUnsupported
}
func (m *MusicApp) OpenItem(context.Context, model.BrowseItem) ([]model.BrowseItem, error) {
	return nil, errMusicAppUnsupported
}
