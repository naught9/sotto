//go:build darwin

package backend

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naught9/sotto/internal/model"
)

func makeRow(id, name, artist, albumArtist, album string, disc, num int, dur float64, added time.Time) []json.RawMessage {
	vals := []any{id, name, artist, albumArtist, album, disc, num, dur, added.UnixMilli()}
	out := make([]json.RawMessage, len(vals))
	for i, v := range vals {
		b, _ := json.Marshal(v)
		out[i] = b
	}
	return out
}

func TestBuildMusicLibraryIndex(t *testing.T) {
	old := time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC)
	mid := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	newest := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

	rows := [][]json.RawMessage{
		makeRow("1", "Track Two", "Tai Hirose", "Tai Hirose", "Deepwater", 1, 2, 180, newest),
		makeRow("2", "Track One", "Tai Hirose", "Tai Hirose", "Deepwater", 1, 1, 160, mid),
		makeRow("3", "Old Song", "Hana Mori", "", "Early Works", 1, 1, 200, old),
		makeRow("4", "Loose Single", "Hana Mori", "", "", 1, 1, 150, newest),
	}

	idx := buildMusicLibraryIndex(rows)
	if len(idx.albums) != 2 {
		t.Fatalf("expected 2 albums (skipping empty album), got %d", len(idx.albums))
	}
	if idx.recentAlbums[0].Title != "Deepwater" {
		t.Fatalf("expected Deepwater first in recentAlbums, got %q", idx.recentAlbums[0].Title)
	}
	if !idx.recentAlbums[0].AddedAt.Equal(newest) {
		t.Fatalf("expected album AddedAt to be max track date %v, got %v", newest, idx.recentAlbums[0].AddedAt)
	}
	if got := idx.recentAlbums[0].Tracks[0].Name; got != "Track One" {
		t.Fatalf("expected Track One sorted first, got %q", got)
	}
	if len(idx.artists) != 2 {
		t.Fatalf("expected 2 artists, got %d", len(idx.artists))
	}
	if idx.artists[0].Name != "Hana Mori" || idx.artists[1].Name != "Tai Hirose" {
		t.Fatalf("unexpected artist sort order: %q, %q", idx.artists[0].Name, idx.artists[1].Name)
	}
}

func TestResolveQueueFallbackAndSession(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	rows := [][]json.RawMessage{
		makeRow("1", "Track One", "Tai Hirose", "Tai Hirose", "Deepwater", 1, 1, 160, now),
		makeRow("2", "Track Two", "Tai Hirose", "Tai Hirose", "Deepwater", 1, 2, 180, now),
		makeRow("3", "Track Three", "Tai Hirose", "Tai Hirose", "Deepwater", 1, 3, 200, now),
	}
	m := NewMusicApp()
	m.index = buildMusicLibraryIndex(rows)

	// Album inference fallback
	q, src := m.resolveQueue(model.Track{ID: "1", Title: "Track One", Artist: "Tai Hirose", Album: "Deepwater"})
	if src != "From Deepwater" || len(q) != 2 || q[0].ID != "2" || q[1].ID != "3" {
		t.Fatalf("unexpected fallback queue: src=%q len=%d q=%+v", src, len(q), q)
	}

	// Explicit session queue overrides album inference
	m.setSessionQueue("Playlist · Focus", []model.Track{
		{ID: "10", Title: "A"},
		{ID: "1", Title: "Track One"},
		{ID: "20", Title: "B"},
	})
	q2, src2 := m.resolveQueue(model.Track{ID: "1", Title: "Track One", Artist: "Tai Hirose", Album: "Deepwater"})
	if src2 != "Playlist · Focus" || len(q2) != 1 || q2[0].ID != "20" {
		t.Fatalf("unexpected session queue: src=%q len=%d q=%+v", src2, len(q2), q2)
	}
}

func TestAlbumSessionPlayback(t *testing.T) {
	// Stub both JXA and AppleScript. Real Music.app and the library remain untouched.
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("SESSION_DIR", dir)
	stub := `#!/bin/sh
if [ "$1" = "-l" ]; then
  /bin/cat "$SESSION_DIR/state"
else
  case "$2" in
    *"once true"*) echo "$2" >> "$SESSION_DIR/played"; echo "started" ;;
  esac
fi`
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	state := func(status, id string, position float64) {
		s := fmt.Sprintf(`{"running":true,"state":%q,"position":%f,"track":{"id":%q,"duration":180}}`, status, position, id)
		if status == "stopped" {
			s = `{"running":true,"state":"stopped"}`
		}
		if err := os.WriteFile(filepath.Join(dir, "state"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	m := NewMusicApp()
	m.index = buildMusicLibraryIndex([][]json.RawMessage{
		makeRow("3", "Three", "A", "A", "LP", 2, 1, 180, now),
		makeRow("1", "One", "A", "A", "LP", 1, 1, 180, now),
		makeRow("2", "Two", "A", "A", "LP", 1, 2, 180, now),
	})
	ctx := t.Context()
	items, _ := m.Albums(ctx)
	rows, err := m.OpenItem(ctx, items[0])
	if err != nil || len(rows) != 3 {
		t.Fatalf("album: %v, %v", rows, err)
	}
	if err := m.PlayItem(ctx, rows[1]); err != nil {
		t.Fatal(err)
	}
	state("playing", "2", 179.95)
	st, err := m.State(ctx)
	if err != nil || len(st.Queue) != 1 || st.Queue[0].ID != "3" {
		t.Fatalf("expected remaining disc: %+v, %v", st, err)
	}
	state("stopped", "", 0)
	if _, err = m.State(ctx); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(filepath.Join(dir, "played"))
	if err != nil || !strings.Contains(string(log), `"2") once true`) || !strings.Contains(string(log), `"3") once true`) || strings.Count(string(log), "once true") != 2 {
		t.Fatalf("playback: %s %v", log, err)
	}
	if err := m.PlayItem(ctx, items[0]); err != nil {
		t.Fatal(err)
	}
	state("playing", "1", 20)
	if _, err = m.State(ctx); err != nil {
		t.Fatal(err)
	}
	state("stopped", "", 0)
	if _, err = m.State(ctx); err != nil {
		t.Fatal(err)
	}
	log, _ = os.ReadFile(filepath.Join(dir, "played"))
	if strings.Count(string(log), "once true") != 3 {
		t.Fatalf("early stop triggered playback: %s", log)
	}
}

func TestMusicAcknowledgementWithoutPlayback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte("#!/bin/sh\necho 'not started'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	m := NewMusicApp()
	tr := model.Track{ID: "2"}
	err := m.startAlbumTrack(t.Context(), []model.Track{tr}, 0)
	if err == nil || !strings.Contains(err.Error(), "Restart Music.app") || m.album != nil {
		t.Fatalf("unconfirmed album: %v, %v", m.album, err)
	}
	if err := m.PlayItem(t.Context(), model.BrowseItem{Track: &tr}); err == nil {
		t.Fatal("standalone track did not require confirmation")
	}
}

func TestMusicAppDelayedCover(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("ART_TEST", dir)
	stub := `#!/bin/sh
echo attempt >> "$ART_TEST/log"
case "$(/usr/bin/wc -l < "$ART_TEST/log")" in
  *1) echo none; exit 0;;
esac
path=$(echo "$2" | /usr/bin/sed -n 's/.*POSIX file "\([^"]*\)".*/\1/p')
/bin/cp "$ART_TEST/cover.png" "$path"
echo ok`
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, "cover.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	file.Close()
	m := NewMusicApp()
	ctx := t.Context()
	if m.currentArtwork(ctx, "one") != nil || m.currentArtwork(ctx, "one") != nil {
		t.Fatal("expected cover to be pending")
	}
	m.artAttempts.next = time.Time{}
	img := m.currentArtwork(ctx, "one")
	if img == nil || m.currentArtwork(ctx, "one") != img {
		t.Fatal("expected second attempt to cache the cover")
	}
	log, err := os.ReadFile(filepath.Join(dir, "log"))
	if err != nil || strings.Count(string(log), "attempt") != 2 {
		t.Fatalf("attempts: %q, %v", log, err)
	}
}
