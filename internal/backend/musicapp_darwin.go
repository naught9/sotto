//go:build darwin

package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/naught9/sotto/internal/model"
)

type musicTrackEntry struct {
	ID          string
	Name        string
	Artist      string
	AlbumArtist string
	Album       string
	Disc        int
	TrackNum    int
	Duration    time.Duration
	AddedAt     time.Time
}

type musicAlbumEntry struct {
	Key     string
	Title   string
	Artist  string
	AddedAt time.Time
	Tracks  []musicTrackEntry
}

type musicArtistEntry struct {
	Key    string
	Name   string
	Albums []*musicAlbumEntry
}

type musicLibraryIndex struct {
	loadedAt     time.Time
	tracks       []musicTrackEntry
	albums       []*musicAlbumEntry // sorted alphabetically by title
	recentAlbums []*musicAlbumEntry // sorted newest -> oldest by max AddedAt
	artists      []*musicArtistEntry
	albumByKey   map[string]*musicAlbumEntry
	artistByKey  map[string]*musicArtistEntry
}

// MusicApp implements Backend on macOS by controlling Apple's native Music.app via JXA/AppleScript.
// This preserves true Apple Music Lossless and Spatial Audio playback.
type MusicApp struct {
	mu           sync.Mutex
	lastTrackKey string
	lastArtwork  image.Image
	artAttempts  ArtworkAttempts
	index        *musicLibraryIndex
	indexMu      sync.Mutex
	indexLoading bool
	transportMu  sync.Mutex // serialize snapshots with album transitions
	album        *albumSession
	sessionMu    sync.Mutex
	sessionTitle string
	sessionQueue []model.Track
}

// NewMusicApp returns a native macOS Music.app backend.
func NewMusicApp() *MusicApp {
	return &MusicApp{}
}

func (m *MusicApp) Name() string           { return "music.app" }
func (m *MusicApp) SupportsLossless() bool { return true }

// InvalidateCache clears the cached library index so the next Browse load refreshes from Music.app.
func (m *MusicApp) InvalidateCache() {
	m.indexMu.Lock()
	m.index = nil
	m.indexMu.Unlock()
}

func (m *MusicApp) State(ctx context.Context) (model.PlaybackState, error) {
	m.transportMu.Lock()
	defer m.transportMu.Unlock()
	return m.state(ctx)
}

func (m *MusicApp) state(ctx context.Context) (model.PlaybackState, error) {
	script := `
const app = Application("Music");
if (!app.running()) {
  JSON.stringify({ running: false });
} else {
  const state = String(app.playerState());
  let out = {
    running: true,
    state: state,
    volume: app.soundVolume() / 100.0,
    shuffle: Boolean(app.shuffleEnabled()),
    position: state === "stopped" ? 0 : Number(app.playerPosition() || 0)
  };
  if (state === "playing" || state === "paused") {
    try {
      const t = app.currentTrack;
      let albumArtist = "";
      try { albumArtist = String(t.albumArtist() || ""); } catch (e) {}
      out.track = {
        albumArtist,
        id: String(t.persistentID()),
        name: String(t.name()),
        artist: String(t.artist()),
        album: String(t.album()),
        duration: Number(t.duration() || 0),
        sampleRate: Number(t.sampleRate() || 0),
        bitRate: Number(t.bitRate() || 0)
      };
    } catch (e) {}
  }
  JSON.stringify(out);
}`
	raw, err := runJXA(ctx, script)
	if err != nil {
		return model.PlaybackState{}, err
	}

	var resp struct {
		Running  bool    `json:"running"`
		State    string  `json:"state"`
		Volume   float64 `json:"volume"`
		Shuffle  bool    `json:"shuffle"`
		Position float64 `json:"position"`
		Track    *struct {
			ID          string  `json:"id"`
			Name        string  `json:"name"`
			Artist      string  `json:"artist"`
			AlbumArtist string  `json:"albumArtist"`
			Album       string  `json:"album"`
			Duration    float64 `json:"duration"`
			SampleRate  int     `json:"sampleRate"`
			BitRate     int     `json:"bitRate"`
		} `json:"track"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		return model.PlaybackState{}, err
	}

	st := model.PlaybackState{
		Status:    model.StatusStopped,
		Volume:    clamp01(resp.Volume),
		Shuffle:   resp.Shuffle,
		Position:  time.Duration(resp.Position * float64(time.Second)),
		Quality:   "Lossless",
		UpdatedAt: time.Now(),
	}
	if !resp.Running {
		m.album = nil
		return st, errors.New("Music.app is not running")
	}
	switch resp.State {
	case "playing":
		st.Status = model.StatusPlaying
	case "paused":
		st.Status = model.StatusPaused
	}
	if resp.Track != nil {
		q := "Lossless"
		if resp.Track.BitRate > 0 && resp.Track.BitRate <= 320 {
			q = strconv.Itoa(resp.Track.BitRate)
		} else if resp.Track.SampleRate > 0 {
			q = "ALAC"
		}
		t := model.Track{
			ID:          resp.Track.ID,
			Kind:        "library-songs",
			Title:       resp.Track.Name,
			Artist:      resp.Track.Artist,
			AlbumArtist: resp.Track.AlbumArtist,
			Album:       resp.Track.Album,
			Duration:    time.Duration(resp.Track.Duration * float64(time.Second)),
			Quality:     q,
			IsLibrary:   true,
		}
		st.Track = &t
		st.Duration = t.Duration
		st.Quality = q
		if t.Artist != "" {
			st.QueueSource = "Library · " + t.Artist
		}
		st.Artwork = m.currentArtwork(ctx, t.ID)

		if a := m.album; a != nil && a.tracks[a.index].ID == t.ID {
			a.last = st
			st.Queue = a.tracks[a.index+1:]
			st.HistoryCount = a.index
			st.QueueSource = "From " + a.tracks[a.index].Album
			return st, nil
		}
		// Music.app doesn't expose its internal Up Next queue via AppleScript,
		// so we populate Continue Playing from the active sotto session (playlist/album)
		// or infer the remaining tracks of the current album from our cached library index.
		queue, source := m.resolveQueue(t)
		st.Queue = queue
		if source != "" {
			st.QueueSource = source
		} else {
			m.ensureIndexAsync()
		}
	}
	if m.album != nil {
		session := m.album
		switch {
		case session.last.UpdatedAt.IsZero() && time.Since(session.started) < 4*time.Second:
			// Cloud tracks may report the old song or a stopped player
			// briefly before the selected track has buffered.
			return st, nil
		case st.Track == nil && st.Status != model.StatusStopped:
			// A transient metadata read failure isn't a change of track.
			return st, nil
		case st.Status == model.StatusStopped && session.finished(st.UpdatedAt) && session.index+1 < len(session.tracks):
			if err := m.startAlbumTrack(ctx, session.tracks, session.index+1); err != nil {
				m.album = nil
				return st, err
			}
			return m.state(ctx)
		default:
			// An external selection or an early stop releases the session.
			m.album = nil
		}
	}
	return st, nil
}

func (m *MusicApp) ensureIndexAsync() {
	m.indexMu.Lock()
	if m.index != nil || m.indexLoading {
		m.indexMu.Unlock()
		return
	}
	m.indexLoading = true
	m.indexMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = m.loadIndex(ctx)
		m.indexMu.Lock()
		m.indexLoading = false
		m.indexMu.Unlock()
	}()
}

func (m *MusicApp) setSessionQueue(source string, tracks []model.Track) {
	m.sessionMu.Lock()
	m.sessionTitle = source
	m.sessionQueue = tracks
	m.sessionMu.Unlock()
}

func (m *MusicApp) resolveQueue(cur model.Track) ([]model.Track, string) {
	// 1. Prefer explicit session queue (e.g. when user started a playlist/album from sotto).
	m.sessionMu.Lock()
	if len(m.sessionQueue) > 0 {
		for i, tr := range m.sessionQueue {
			if tr.ID == cur.ID || (tr.Title == cur.Title && tr.Album == cur.Album && tr.Artist == cur.Artist) {
				rem := make([]model.Track, len(m.sessionQueue)-i-1)
				copy(rem, m.sessionQueue[i+1:])
				src := m.sessionTitle
				m.sessionMu.Unlock()
				return rem, src
			}
		}
		// Current track is no longer part of the session; drop it.
		m.sessionQueue = nil
		m.sessionTitle = ""
	}
	m.sessionMu.Unlock()

	// 2. Otherwise infer remaining tracks from the current album in our cached index.
	m.indexMu.Lock()
	idx := m.index
	m.indexMu.Unlock()
	if idx == nil || cur.Album == "" {
		return nil, ""
	}

	albumTitle := strings.ToLower(strings.TrimSpace(cur.Album))
	var match *musicAlbumEntry
	if cur.Artist != "" {
		key := albumTitle + "\x00" + strings.ToLower(cur.Artist)
		match = idx.albumByKey[key]
	}
	if match == nil {
		for _, al := range idx.albums {
			if strings.ToLower(al.Title) != albumTitle {
				continue
			}
			for _, tr := range al.Tracks {
				if tr.ID == cur.ID {
					match = al
					break
				}
			}
			if match != nil {
				break
			}
		}
	}
	if match == nil {
		return nil, ""
	}

	pos := -1
	for i, tr := range match.Tracks {
		if tr.ID == cur.ID {
			pos = i
			break
		}
	}
	if pos < 0 || pos+1 >= len(match.Tracks) {
		return nil, "From " + match.Title
	}
	rem := make([]model.Track, 0, len(match.Tracks)-pos-1)
	for _, tr := range match.Tracks[pos+1:] {
		rem = append(rem, model.Track{
			ID:        tr.ID,
			Kind:      "library-songs",
			Title:     tr.Name,
			Artist:    firstNonEmpty(tr.Artist, match.Artist),
			Album:     match.Title,
			Duration:  tr.Duration,
			Quality:   "ALAC",
			IsLibrary: true,
		})
	}
	return rem, "From " + match.Title
}

// ResetArtworkAttempts lets a manual refresh retry a missing cover.
func (m *MusicApp) ResetArtworkAttempts() {
	m.mu.Lock()
	m.artAttempts = ArtworkAttempts{}
	m.mu.Unlock()
}

func (m *MusicApp) currentArtwork(ctx context.Context, trackID string) image.Image {
	if trackID == "" {
		return nil
	}
	m.mu.Lock()
	if m.lastTrackKey == trackID {
		m.artAttempts = ArtworkAttempts{}
		img := m.lastArtwork
		m.mu.Unlock()
		return img
	}
	allowed := m.artAttempts.Allow(trackID, time.Now())
	m.mu.Unlock()
	if !allowed {
		return nil
	}

	dir, err := os.MkdirTemp("", "sotto-art-*")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "cover.img")
	as := fmt.Sprintf(`
tell application "Music"
	if persistent ID of current track is not %[1]q then return "changed"
	if exists (artwork 1 of current track) then
		set artData to raw data of artwork 1 of current track
		if persistent ID of current track is not %[1]q then return "changed"
		set f to open for access (POSIX file %[2]q) with write permission
		set eof f to 0
		write artData to f
		close access f
		return "ok"
	end if
	return "none"
end tell`, trackID, tmp)
	out, err := runAppleScript(ctx, as)
	if err != nil || strings.TrimSpace(out) != "ok" {
		return nil
	}
	f, err := os.Open(tmp)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil
	}

	m.mu.Lock()
	m.lastTrackKey = trackID
	m.lastArtwork = img
	m.mu.Unlock()
	return img
}

func (m *MusicApp) loadIndex(ctx context.Context) (*musicLibraryIndex, error) {
	m.indexMu.Lock()
	if m.index != nil {
		idx := m.index
		m.indexMu.Unlock()
		return idx, nil
	}
	m.indexMu.Unlock()

	// Batched property reads over JXA are orders of magnitude faster than per-track loops
	// (~2.8s for 36k tracks vs minutes).
	script := `
const app = Application("Music");
const lib = app.libraryPlaylists[0].tracks;
const ids = lib.persistentID();
const names = lib.name();
const artists = lib.artist();
const albumArtists = lib.albumArtist();
const albums = lib.album();
const discs = lib.discNumber();
const nums = lib.trackNumber();
const durs = lib.duration();
const dates = lib.dateAdded();
const n = ids.length;
const out = new Array(n);
for (let i = 0; i < n; i++) {
  const d = dates[i];
  out[i] = [
    ids[i] || "",
    names[i] || "",
    artists[i] || "",
    albumArtists[i] || "",
    albums[i] || "",
    discs[i] || 0,
    nums[i] || 0,
    durs[i] || 0,
    d ? d.getTime() : 0
  ];
}
JSON.stringify(out);`

	raw, err := runJXA(ctx, script)
	if err != nil {
		return nil, err
	}

	var rows [][]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return nil, err
	}

	idx := buildMusicLibraryIndex(rows)
	m.indexMu.Lock()
	m.index = idx
	m.indexMu.Unlock()
	return idx, nil
}

func buildMusicLibraryIndex(rows [][]json.RawMessage) *musicLibraryIndex {
	idx := &musicLibraryIndex{
		loadedAt:    time.Now(),
		tracks:      make([]musicTrackEntry, 0, len(rows)),
		albumByKey:  make(map[string]*musicAlbumEntry),
		artistByKey: make(map[string]*musicArtistEntry),
	}

	for _, r := range rows {
		if len(r) < 9 {
			continue
		}
		var (
			id, name, artist, albumArtist, album string
			disc, num                            int
			durSec                               float64
			addedMs                              int64
		)
		_ = json.Unmarshal(r[0], &id)
		_ = json.Unmarshal(r[1], &name)
		_ = json.Unmarshal(r[2], &artist)
		_ = json.Unmarshal(r[3], &albumArtist)
		_ = json.Unmarshal(r[4], &album)
		_ = json.Unmarshal(r[5], &disc)
		_ = json.Unmarshal(r[6], &num)
		_ = json.Unmarshal(r[7], &durSec)
		_ = json.Unmarshal(r[8], &addedMs)

		var added time.Time
		if addedMs > 0 {
			added = time.UnixMilli(addedMs)
		}
		tr := musicTrackEntry{
			ID:          id,
			Name:        name,
			Artist:      artist,
			AlbumArtist: albumArtist,
			Album:       album,
			Disc:        disc,
			TrackNum:    num,
			Duration:    time.Duration(durSec * float64(time.Second)),
			AddedAt:     added,
		}
		idx.tracks = append(idx.tracks, tr)

		displayArtist := firstNonEmpty(albumArtist, artist, "Unknown Artist")
		albumTitle := strings.TrimSpace(album)
		if albumTitle == "" {
			continue
		}
		albumKey := strings.ToLower(albumTitle) + "\x00" + strings.ToLower(displayArtist)
		al, ok := idx.albumByKey[albumKey]
		if !ok {
			al = &musicAlbumEntry{
				Key:     albumKey,
				Title:   albumTitle,
				Artist:  displayArtist,
				AddedAt: added,
			}
			idx.albumByKey[albumKey] = al
			idx.albums = append(idx.albums, al)
		}
		al.Tracks = append(al.Tracks, tr)
		if added.After(al.AddedAt) {
			al.AddedAt = added
		}
	}

	// Sort tracks inside each album by disc -> track number -> title.
	for _, al := range idx.albums {
		sort.Slice(al.Tracks, func(i, j int) bool {
			a, b := al.Tracks[i], al.Tracks[j]
			if a.Disc != b.Disc {
				return a.Disc < b.Disc
			}
			if a.TrackNum != b.TrackNum {
				return a.TrackNum < b.TrackNum
			}
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		})

		artistKey := strings.ToLower(al.Artist)
		ar, ok := idx.artistByKey[artistKey]
		if !ok {
			ar = &musicArtistEntry{
				Key:  artistKey,
				Name: al.Artist,
			}
			idx.artistByKey[artistKey] = ar
			idx.artists = append(idx.artists, ar)
		}
		ar.Albums = append(ar.Albums, al)
	}

	// Recent albums: newest -> oldest by max dateAdded across album tracks.
	idx.recentAlbums = append([]*musicAlbumEntry(nil), idx.albums...)
	sort.Slice(idx.recentAlbums, func(i, j int) bool {
		if !idx.recentAlbums[i].AddedAt.Equal(idx.recentAlbums[j].AddedAt) {
			return idx.recentAlbums[i].AddedAt.After(idx.recentAlbums[j].AddedAt)
		}
		return strings.ToLower(idx.recentAlbums[i].Title) < strings.ToLower(idx.recentAlbums[j].Title)
	})

	// Albums: alphabetical by title.
	sort.Slice(idx.albums, func(i, j int) bool {
		ti, tj := strings.ToLower(idx.albums[i].Title), strings.ToLower(idx.albums[j].Title)
		if ti != tj {
			return ti < tj
		}
		return strings.ToLower(idx.albums[i].Artist) < strings.ToLower(idx.albums[j].Artist)
	})

	// Artists: alphabetical by name, with each artist's albums newest first.
	sort.Slice(idx.artists, func(i, j int) bool {
		return strings.ToLower(idx.artists[i].Name) < strings.ToLower(idx.artists[j].Name)
	})
	for _, ar := range idx.artists {
		sort.Slice(ar.Albums, func(i, j int) bool {
			if !ar.Albums[i].AddedAt.Equal(ar.Albums[j].AddedAt) {
				return ar.Albums[i].AddedAt.After(ar.Albums[j].AddedAt)
			}
			return strings.ToLower(ar.Albums[i].Title) < strings.ToLower(ar.Albums[j].Title)
		})
	}

	return idx
}

func (m *MusicApp) TogglePlayPause(ctx context.Context) error {
	_, err := runAppleScript(ctx, `tell application "Music" to playpause`)
	return err
}

func (m *MusicApp) Next(ctx context.Context) error {
	m.transportMu.Lock()
	defer m.transportMu.Unlock()
	if a := m.album; a != nil {
		if a.index+1 == len(a.tracks) {
			_, err := runAppleScript(ctx, `tell application "Music" to stop`)
			if err == nil {
				m.album = nil
			}
			return err
		}
		return m.startAlbumTrack(ctx, a.tracks, a.index+1)
	}
	_, err := runAppleScript(ctx, `tell application "Music" to next track`)
	return err
}

func (m *MusicApp) Previous(ctx context.Context) error {
	m.transportMu.Lock()
	defer m.transportMu.Unlock()
	if a := m.album; a != nil {
		i := a.index
		if a.last.Position < 5*time.Second && i > 0 {
			i--
		}
		return m.startAlbumTrack(ctx, a.tracks, i)
	}
	_, err := runAppleScript(ctx, `tell application "Music" to previous track`)
	return err
}

func (m *MusicApp) ToggleShuffle(ctx context.Context) error {
	_, err := runAppleScript(ctx, `tell application "Music" to set shuffle enabled to not shuffle enabled`)
	return err
}

func (m *MusicApp) Seek(ctx context.Context, pos time.Duration) error {
	if pos < 0 {
		pos = 0
	}
	_, err := runAppleScript(ctx, fmt.Sprintf(`tell application "Music" to set player position to %.2f`, pos.Seconds()))
	return err
}

func (m *MusicApp) SetVolume(ctx context.Context, vol float64) error {
	v := int(clamp01(vol) * 100)
	_, err := runAppleScript(ctx, fmt.Sprintf(`tell application "Music" to set sound volume to %d`, v))
	return err
}

func (m *MusicApp) PlayQueueIndex(ctx context.Context, idx int) error {
	m.transportMu.Lock()
	defer m.transportMu.Unlock()
	if idx < 0 {
		return errors.New("queue index out of range")
	}
	if a := m.album; a != nil {
		return m.startAlbumTrack(ctx, a.tracks, a.index+1+idx)
	}
	st, err := m.state(ctx)
	if err != nil {
		return err
	}
	if idx < 0 || idx >= len(st.Queue) {
		return errors.New("queue index out of range")
	}
	return playLibraryTrack(ctx, st.Queue[idx].ID, false)
}

func (m *MusicApp) PlayItem(ctx context.Context, item model.BrowseItem) error {
	m.transportMu.Lock()
	defer m.transportMu.Unlock()
	album := item.PlaybackAlbum()
	if album != nil {
		rows, err := m.OpenItem(ctx, model.BrowseItem{Collection: album})
		if err != nil {
			return err
		}
		tracks := make([]model.Track, 0, len(rows))
		start := 0
		if item.Track != nil {
			start = -1
		}
		for i, row := range rows {
			tracks = append(tracks, *row.Track)
			if item.Track != nil && row.Track.ID == item.Track.ID {
				start = i
			}
		}
		return m.startAlbumTrack(ctx, tracks, start)
	}
	m.album = nil
	m.setSessionQueue("", nil)
	if item.Collection != nil && strings.Contains(item.Collection.Kind, "playlist") {
		if children, err := m.OpenItem(ctx, item); err == nil {
			tracks := make([]model.Track, 0, len(children))
			for _, c := range children {
				if c.Track != nil {
					tracks = append(tracks, *c.Track)
				}
			}
			m.setSessionQueue("Playlist · "+item.Collection.Title, tracks)
		}
		as := fmt.Sprintf(`tell application "Music" to play playlist %q`, item.Collection.Title)
		_, err := runAppleScript(ctx, as)
		return err
	}
	if item.Track != nil {
		return playLibraryTrack(ctx, item.Track.ID, false)
	}
	return errors.New("unsupported item type for Music.app")
}

func (m *MusicApp) RecentlyAdded(ctx context.Context) ([]model.BrowseItem, error) {
	idx, err := m.loadIndex(ctx)
	if err != nil {
		return nil, err
	}
	limit := 100
	if len(idx.recentAlbums) < limit {
		limit = len(idx.recentAlbums)
	}
	nowYear := time.Now().Year()
	out := make([]model.BrowseItem, 0, limit)
	for _, al := range idx.recentAlbums[:limit] {
		meta := ""
		if !al.AddedAt.IsZero() {
			if al.AddedAt.Year() == nowYear {
				meta = al.AddedAt.Format("Jan 2")
			} else {
				meta = al.AddedAt.Format("2006-01")
			}
		}
		col := model.Collection{
			ID:        al.Key,
			Kind:      "library-albums",
			Title:     al.Title,
			Subtitle:  al.Artist,
			ItemCount: len(al.Tracks),
			AddedAt:   meta,
		}
		out = append(out, model.BrowseItem{
			Title:      al.Title,
			Subtitle:   fmt.Sprintf("%s · %d tracks", al.Artist, len(al.Tracks)),
			Meta:       meta,
			Collection: &col,
		})
	}
	return out, nil
}

func (m *MusicApp) Artists(ctx context.Context) ([]model.BrowseItem, error) {
	idx, err := m.loadIndex(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.BrowseItem, 0, len(idx.artists))
	for _, ar := range idx.artists {
		unit := "albums"
		if len(ar.Albums) == 1 {
			unit = "album"
		}
		col := model.Collection{
			ID:        ar.Key,
			Kind:      "library-artists",
			Title:     ar.Name,
			Subtitle:  fmt.Sprintf("%d %s", len(ar.Albums), unit),
			ItemCount: len(ar.Albums),
		}
		out = append(out, model.BrowseItem{
			Title:      ar.Name,
			Subtitle:   fmt.Sprintf("%d %s", len(ar.Albums), unit),
			Meta:       fmt.Sprintf("%d", len(ar.Albums)),
			Collection: &col,
		})
	}
	return out, nil
}

func (m *MusicApp) Albums(ctx context.Context) ([]model.BrowseItem, error) {
	idx, err := m.loadIndex(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.BrowseItem, 0, len(idx.albums))
	for _, al := range idx.albums {
		unit := "tracks"
		if len(al.Tracks) == 1 {
			unit = "track"
		}
		col := model.Collection{
			ID:        al.Key,
			Kind:      "library-albums",
			Title:     al.Title,
			Subtitle:  al.Artist,
			ItemCount: len(al.Tracks),
		}
		out = append(out, model.BrowseItem{
			Title:      al.Title,
			Subtitle:   al.Artist,
			Meta:       fmt.Sprintf("%d %s", len(al.Tracks), unit),
			Collection: &col,
		})
	}
	return out, nil
}

func (m *MusicApp) Playlists(ctx context.Context) ([]model.BrowseItem, error) {
	script := `
const app = Application("Music");
const names = app.userPlaylists.name();
const kinds = app.userPlaylists.specialKind();
const tracks = app.userPlaylists.tracks();
const out = [];
for (let i = 0; i < names.length; i++) {
  if (String(kinds[i]) === "Music") continue;
  out.push({ title: String(names[i]), count: tracks[i].length });
}
JSON.stringify(out);`
	raw, err := runJXA(ctx, script)
	if err != nil {
		return nil, err
	}
	var pls []struct {
		Title string `json:"title"`
		Count int    `json:"count"`
	}
	if err := json.Unmarshal([]byte(raw), &pls); err != nil {
		return nil, err
	}
	items := make([]model.BrowseItem, 0, len(pls))
	for _, p := range pls {
		col := model.Collection{
			ID:        p.Title,
			Kind:      "library-playlists",
			Title:     p.Title,
			Subtitle:  "Playlist",
			ItemCount: p.Count,
		}
		items = append(items, model.BrowseItem{
			Title:      p.Title,
			Subtitle:   "Playlist",
			Meta:       fmt.Sprintf("%d tracks", p.Count),
			Collection: &col,
		})
	}
	return items, nil
}

func (m *MusicApp) Search(ctx context.Context, query string) ([]model.BrowseItem, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	idx, err := m.loadIndex(ctx)
	if err != nil {
		return nil, err
	}

	var out []model.BrowseItem
	// Matching artists (up to 15).
	arCount := 0
	for _, ar := range idx.artists {
		if strings.Contains(strings.ToLower(ar.Name), q) {
			col := model.Collection{
				ID:        ar.Key,
				Kind:      "library-artists",
				Title:     ar.Name,
				Subtitle:  fmt.Sprintf("Artist · %d albums", len(ar.Albums)),
				ItemCount: len(ar.Albums),
			}
			out = append(out, model.BrowseItem{
				Title:      ar.Name,
				Subtitle:   fmt.Sprintf("Artist · %d albums", len(ar.Albums)),
				Meta:       "Artist",
				Collection: &col,
			})
			arCount++
			if arCount >= 15 {
				break
			}
		}
	}
	// Matching albums (up to 25).
	alCount := 0
	for _, al := range idx.albums {
		if strings.Contains(strings.ToLower(al.Title), q) || strings.Contains(strings.ToLower(al.Artist), q) {
			col := model.Collection{
				ID:        al.Key,
				Kind:      "library-albums",
				Title:     al.Title,
				Subtitle:  al.Artist,
				ItemCount: len(al.Tracks),
			}
			out = append(out, model.BrowseItem{
				Title:      al.Title,
				Subtitle:   al.Artist,
				Meta:       "Album",
				Collection: &col,
			})
			alCount++
			if alCount >= 25 {
				break
			}
		}
	}
	// Matching tracks (up to 40).
	trCount := 0
	for _, tr := range idx.tracks {
		if strings.Contains(strings.ToLower(tr.Name), q) ||
			strings.Contains(strings.ToLower(tr.Artist), q) ||
			strings.Contains(strings.ToLower(tr.Album), q) {
			t := model.Track{
				ID:        tr.ID,
				Kind:      "library-songs",
				Title:     tr.Name,
				Artist:    tr.Artist,
				Album:     tr.Album,
				Duration:  tr.Duration,
				Quality:   "ALAC",
				IsLibrary: true,
			}
			out = append(out, model.BrowseItem{
				Title:    tr.Name,
				Subtitle: joinNonEmpty(" — ", tr.Artist, tr.Album),
				Meta:     model.FormatDuration(tr.Duration),
				Track:    &t,
			})
			trCount++
			if trCount >= 40 {
				break
			}
		}
	}
	return out, nil
}

func (m *MusicApp) OpenItem(ctx context.Context, item model.BrowseItem) ([]model.BrowseItem, error) {
	if item.Collection == nil {
		return nil, nil
	}
	switch {
	case strings.Contains(item.Collection.Kind, "artist"):
		idx, err := m.loadIndex(ctx)
		if err != nil {
			return nil, err
		}
		ar, ok := idx.artistByKey[item.Collection.ID]
		if !ok {
			return nil, errors.New("artist not found in cache")
		}
		out := make([]model.BrowseItem, 0, len(ar.Albums))
		for _, al := range ar.Albums {
			col := model.Collection{
				ID:        al.Key,
				Kind:      "library-albums",
				Title:     al.Title,
				Subtitle:  al.Artist,
				ItemCount: len(al.Tracks),
			}
			out = append(out, model.BrowseItem{
				Title:      al.Title,
				Subtitle:   fmt.Sprintf("%d tracks", len(al.Tracks)),
				Meta:       al.AddedAt.Format("2006"),
				Collection: &col,
			})
		}
		return out, nil

	case strings.Contains(item.Collection.Kind, "album"):
		idx, err := m.loadIndex(ctx)
		if err != nil {
			return nil, err
		}
		al, ok := idx.albumByKey[item.Collection.ID]
		if !ok {
			return nil, errors.New("album not found in cache")
		}
		out := make([]model.BrowseItem, 0, len(al.Tracks))
		for _, tr := range al.Tracks {
			t := model.Track{
				ID:        tr.ID,
				Kind:      "library-songs",
				Title:     tr.Name,
				Artist:    firstNonEmpty(tr.Artist, al.Artist),
				Album:     al.Title,
				Duration:  tr.Duration,
				Quality:   "ALAC",
				IsLibrary: true,
			}
			title := tr.Name
			if tr.TrackNum > 0 {
				title = fmt.Sprintf("%d. %s", tr.TrackNum, tr.Name)
			}
			out = append(out, model.BrowseItem{
				Title:      title,
				Album:      item.Collection,
				AlbumIndex: len(out),
				Subtitle:   firstNonEmpty(tr.Artist, al.Artist),
				Meta:       model.FormatDuration(tr.Duration),
				Track:      &t,
			})
		}
		return out, nil

	case strings.Contains(item.Collection.Kind, "playlist"):
		script := fmt.Sprintf(`
const app = Application("Music");
const pl = app.userPlaylists.byName(%q);
const ts = pl.tracks;
const ids = ts.persistentID();
const names = ts.name();
const artists = ts.artist();
const albums = ts.album();
const durs = ts.duration();
const out = ids.map((id, i) => ({
  id: id || "",
  name: names[i] || "",
  artist: artists[i] || "",
  album: albums[i] || "",
  duration: durs[i] || 0
}));
JSON.stringify(out);`, item.Collection.Title)
		raw, err := runJXA(ctx, script)
		if err != nil {
			return nil, err
		}
		var tracks []struct {
			ID       string  `json:"id"`
			Name     string  `json:"name"`
			Artist   string  `json:"artist"`
			Album    string  `json:"album"`
			Duration float64 `json:"duration"`
		}
		if err := json.Unmarshal([]byte(raw), &tracks); err != nil {
			return nil, err
		}
		out := make([]model.BrowseItem, 0, len(tracks))
		for _, tr := range tracks {
			dur := time.Duration(tr.Duration * float64(time.Second))
			t := model.Track{
				ID:        tr.ID,
				Kind:      "library-songs",
				Title:     tr.Name,
				Artist:    tr.Artist,
				Album:     tr.Album,
				Duration:  dur,
				Quality:   "ALAC",
				IsLibrary: true,
			}
			out = append(out, model.BrowseItem{
				Title:    tr.Name,
				Subtitle: joinNonEmpty(" — ", tr.Artist, tr.Album),
				Meta:     model.FormatDuration(dur),
				Track:    &t,
			})
		}
		return out, nil
	}
	return nil, nil
}

func runAppleScript(ctx context.Context, script string) (string, error) {
	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return out.String(), nil
}

func runJXA(ctx context.Context, script string) (string, error) {
	cmd := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", script)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return out.String(), nil
}
