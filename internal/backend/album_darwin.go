package backend

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/naught9/sotto/internal/model"
)

// Music.app exposes neither an album queue nor an enqueue command. Playing
// each library track once prevents Music from moving on to an unrelated song,
// without creating or syncing temporary playlists in the user's library.
type albumSession struct {
	tracks  []model.Track
	index   int
	last    model.PlaybackState
	started time.Time
}

// Only a stop at the expected end of a playing track advances the album.
// A pause, manual stop, or a long gap in polling must not restart playback.
func (a *albumSession) finished(now time.Time) bool {
	st := a.last
	elapsed := now.Sub(st.UpdatedAt)
	return st.Status == model.StatusPlaying && st.Duration > 0 && elapsed >= 0 && elapsed < 4*time.Second && st.Remaining() <= elapsed+250*time.Millisecond
}

func (m *MusicApp) startAlbumTrack(ctx context.Context, tracks []model.Track, i int) error {
	if i < 0 || i >= len(tracks) || tracks[i].ID == "" {
		return errors.New("album track not found")
	}
	if err := playLibraryTrack(ctx, tracks[i].ID, true); err != nil {
		return err
	}
	m.setSessionQueue("", nil)
	m.album = &albumSession{tracks: tracks, index: i, started: time.Now()}
	return nil
}

// Music can acknowledge play even after its playback service has shut down.
// Verify the actual song, not just the Apple event or a previous playing track.
// Keep the bounded wait inside one osascript process and never replay on timeout.
func playLibraryTrack(ctx context.Context, id string, once bool) error {
	if id == "" {
		return errors.New("missing Music.app track ID")
	}
	script := fmt.Sprintf(`tell application "Music"
	play (first track of library playlist 1 whose persistent ID is %[1]q) once %[2]t
	repeat 40 times
		try
			if player state is playing then
				if persistent ID of current track is %[1]q then return "started"
			end if
		end try
		delay 0.1
	end repeat
	return "not started"
end tell`, id, once)
	result, err := runAppleScript(ctx, script)
	if err != nil {
		return err
	}
	if strings.TrimSpace(result) != "started" {
		return errors.New("Music.app did not start the track. Restart Music.app and retry.")
	}
	return nil
}
