package backend

import (
	"context"
	"errors"
	"image"
	"image/color"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/naught9/sotto/internal/model"
)

// Demo provides a self-contained sample library with procedural cover art so
// sotto can be previewed immediately without credentials or a running player.
type Demo struct {
	mu       sync.Mutex
	tracks   []model.Track
	library  []model.Track
	album    string
	albums   []model.Collection
	index    int
	status   model.PlaybackStatus
	pos      time.Duration
	lastTick time.Time
	volume   float64
	shuffle  bool
	notice   string
	coverURL string
	cover    image.Image
}

// NewDemo returns an initialized demo backend.
func NewDemo(notice string) *Demo {
	tracks := []model.Track{
		{
			ID: "d1", Kind: "songs", Title: "Navy",
			Artist: "Tai Hirose", Album: "Deepwater / Gauze",
			Duration: 3*time.Minute + 15*time.Second, ArtworkURL: "demo://navy", Quality: "ALAC",
		},
		{
			ID: "d2", Kind: "songs", Title: "aero",
			Artist: "Tai Hirose", Album: "nephorandum - Single",
			Duration: 4*time.Minute + 4*time.Second, ArtworkURL: "demo://aero", Quality: "ALAC",
		},
		{
			ID: "d3", Kind: "songs", Title: "Winter's Gift",
			Artist: "phritz & Tai Hirose", Album: "A Visit to Wintry Shiribetsu",
			Duration: 3*time.Minute + 48*time.Second, ArtworkURL: "demo://winter", Quality: "256",
		},
		{
			ID: "d4", Kind: "songs", Title: "Faucet",
			Artist: "Tai Hirose", Album: "Hydration and Comfort - EP",
			Duration: 2*time.Minute + 54*time.Second, ArtworkURL: "demo://faucet", Quality: "ALAC",
		},
		{
			ID: "d5", Kind: "songs", Title: "Glass Tide",
			Artist: "Hana Mori", Album: "Coastal Studies",
			Duration: 4*time.Minute + 22*time.Second, ArtworkURL: "demo://tide", Quality: "ALAC",
		},
		{
			ID: "d6", Kind: "songs", Title: "Late Ferry",
			Artist: "Kaito Ren", Album: "Harbor Lights",
			Duration: 3*time.Minute + 31*time.Second, ArtworkURL: "demo://ferry", Quality: "256",
		},
		{
			ID: "d7", Kind: "songs", Title: "Gauze",
			Artist: "Tai Hirose", Album: "Deepwater / Gauze",
			Duration: 224 * time.Second, ArtworkURL: "demo://navy", Quality: "ALAC",
		},
		{
			ID: "d8", Kind: "songs", Title: "Low Water",
			Artist: "Tai Hirose", Album: "Deepwater / Gauze",
			Duration: 178 * time.Second, ArtworkURL: "demo://navy", Quality: "ALAC",
		},
	}
	albums := []model.Collection{
		{ID: "a1", Kind: "library-albums", Title: "Deepwater / Gauze", Subtitle: "Tai Hirose", ArtworkURL: "demo://navy", ItemCount: 3},
		{ID: "a2", Kind: "library-albums", Title: "Hydration and Comfort - EP", Subtitle: "Tai Hirose", ArtworkURL: "demo://faucet", ItemCount: 1},
		{ID: "a3", Kind: "library-playlists", Title: "Quiet Focus", Subtitle: "Playlist", ArtworkURL: "demo://aero", ItemCount: 18},
		{ID: "a4", Kind: "library-playlists", Title: "Rainy Transit", Subtitle: "Playlist", ArtworkURL: "demo://winter", ItemCount: 24},
	}
	return &Demo{
		tracks:   tracks,
		library:  tracks,
		albums:   albums,
		index:    0,
		status:   model.StatusPlaying,
		pos:      2*time.Minute + 12*time.Second,
		lastTick: time.Now(),
		volume:   0.78,
		notice:   notice,
	}
}

func (d *Demo) Name() string           { return "demo" }
func (d *Demo) SupportsLossless() bool { return true }
func (d *Demo) Notice() string         { return d.notice }

func (d *Demo) advanceLocked() {
	now := time.Now()
	if d.status == model.StatusPlaying {
		d.pos += now.Sub(d.lastTick)
		cur := d.tracks[d.index]
		if d.pos >= cur.Duration {
			d.pos = 0
			d.nextLocked()
		}
	}
	d.lastTick = now
}

func (d *Demo) State(context.Context) (model.PlaybackState, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.advanceLocked()

	cur := d.tracks[d.index]
	queue := make([]model.Track, 0, len(d.tracks)-1)
	for i := 1; i < len(d.tracks); i++ {
		queue = append(queue, d.tracks[(d.index+i)%len(d.tracks)])
	}
	source := "From " + cur.Artist
	history := 0
	if d.album != "" {
		source = "From " + d.album
		history = d.index
		queue = queue[:len(d.tracks)-d.index-1]
	}
	if cur.ArtworkURL != d.coverURL {
		d.cover = GenerateDemoArt(cur.ArtworkURL, 512)
		d.coverURL = cur.ArtworkURL
	}
	return model.PlaybackState{
		Status:       d.status,
		Track:        &cur,
		Position:     d.pos,
		Duration:     cur.Duration,
		Volume:       d.volume,
		Shuffle:      d.shuffle,
		Queue:        queue,
		QueueSource:  source,
		HistoryCount: history,
		Quality:      cur.Quality,
		Artwork:      d.cover,
		UpdatedAt:    time.Now(),
	}, nil
}

func (d *Demo) TogglePlayPause(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.advanceLocked()
	if d.status == model.StatusPlaying {
		d.status = model.StatusPaused
	} else {
		d.status = model.StatusPlaying
	}
	return nil
}

func (d *Demo) Next(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.nextLocked()
	d.pos = 0
	d.lastTick = time.Now()
	return nil
}

func (d *Demo) nextLocked() {
	if d.album != "" && d.index == len(d.tracks)-1 {
		d.status = model.StatusStopped
		return
	}
	d.index = (d.index + 1) % len(d.tracks)
}

func (d *Demo) Previous(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pos > 5*time.Second || (d.album != "" && d.index == 0) {
		d.pos = 0
		return nil
	}
	d.index = (d.index - 1 + len(d.tracks)) % len(d.tracks)
	d.pos = 0
	d.lastTick = time.Now()
	return nil
}

func (d *Demo) ToggleShuffle(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.shuffle = !d.shuffle
	return nil
}

func (d *Demo) Seek(_ context.Context, pos time.Duration) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	cur := d.tracks[d.index]
	if pos < 0 {
		pos = 0
	}
	if pos > cur.Duration {
		pos = cur.Duration
	}
	d.pos = pos
	d.lastTick = time.Now()
	return nil
}

func (d *Demo) SetVolume(_ context.Context, vol float64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.volume = clamp01(vol)
	return nil
}

func (d *Demo) PlayQueueIndex(_ context.Context, idx int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if idx < 0 || idx >= len(d.tracks)-1 || (d.album != "" && d.index+idx+1 >= len(d.tracks)) {
		return errors.New("queue index out of range")
	}
	d.index = (d.index + 1 + idx) % len(d.tracks)
	d.pos = 0
	d.status = model.StatusPlaying
	d.lastTick = time.Now()
	return nil
}

func (d *Demo) PlayItem(_ context.Context, item model.BrowseItem) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	album := item.PlaybackAlbum()
	tracks := d.library
	title := ""
	if album != nil {
		title = album.Title
		tracks = nil
		for _, tr := range d.library {
			if tr.Album == title {
				tracks = append(tracks, tr)
			}
		}
	}
	for i, tr := range tracks {
		if item.Track == nil || tr.ID == item.Track.ID {
			d.tracks, d.album, d.index = tracks, title, i
			d.pos = 0
			d.status = model.StatusPlaying
			d.lastTick = time.Now()
			return nil
		}
	}
	return errors.New("track not found")
}

func (d *Demo) RecentlyAdded(context.Context) ([]model.BrowseItem, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []model.BrowseItem
	for _, a := range d.albums {
		if !strings.Contains(a.Kind, "album") {
			continue
		}
		c := a
		out = append(out, model.BrowseItem{
			Title:      a.Title,
			Subtitle:   a.Subtitle,
			Meta:       "Dec 20",
			Collection: &c,
		})
	}
	return out, nil
}

func (d *Demo) Artists(context.Context) ([]model.BrowseItem, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	counts := map[string]int{}
	order := []string{}
	for _, t := range d.library {
		if _, ok := counts[t.Artist]; !ok {
			order = append(order, t.Artist)
		}
		counts[t.Artist]++
	}
	out := make([]model.BrowseItem, 0, len(order))
	for _, name := range order {
		c := model.Collection{ID: name, Kind: "library-artists", Title: name, Subtitle: "Artist", ItemCount: counts[name]}
		out = append(out, model.BrowseItem{
			Title:      name,
			Subtitle:   "Artist",
			Meta:       strconvCount(counts[name]),
			Collection: &c,
		})
	}
	return out, nil
}

func (d *Demo) Albums(context.Context) ([]model.BrowseItem, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []model.BrowseItem
	for _, a := range d.albums {
		if !strings.Contains(a.Kind, "album") {
			continue
		}
		c := a
		out = append(out, model.BrowseItem{
			Title:      a.Title,
			Subtitle:   a.Subtitle,
			Meta:       strconvCount(a.ItemCount),
			Collection: &c,
		})
	}
	return out, nil
}

func (d *Demo) Playlists(context.Context) ([]model.BrowseItem, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []model.BrowseItem
	for _, a := range d.albums {
		if !strings.Contains(a.Kind, "playlist") {
			continue
		}
		c := a
		out = append(out, model.BrowseItem{
			Title:      a.Title,
			Subtitle:   "Playlist",
			Meta:       strconvCount(a.ItemCount),
			Collection: &c,
		})
	}
	return out, nil
}

func (d *Demo) OpenItem(_ context.Context, item model.BrowseItem) ([]model.BrowseItem, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if item.Collection == nil {
		return nil, nil
	}
	var filtered []model.Track
	switch item.Collection.Kind {
	case "library-artists":
		var albums []model.BrowseItem
		for _, a := range d.albums {
			if strings.Contains(a.Kind, "album") && strings.Contains(strings.ToLower(a.Subtitle), strings.ToLower(item.Collection.Title)) {
				c := a
				albums = append(albums, model.BrowseItem{Title: a.Title, Subtitle: a.Subtitle, Meta: strconvCount(a.ItemCount), Collection: &c})
			}
		}
		if len(albums) > 0 {
			return albums, nil
		}
		for _, t := range d.library {
			if strings.EqualFold(t.Artist, item.Collection.Title) {
				filtered = append(filtered, t)
			}
		}
	case "library-albums":
		for _, t := range d.library {
			if strings.EqualFold(t.Album, item.Collection.Title) {
				filtered = append(filtered, t)
			}
		}
	default:
		filtered = d.library
	}
	items := d.trackItems(filtered)
	if item.Collection.Kind == "library-albums" {
		for i := range items {
			items[i].Album = item.Collection
			items[i].AlbumIndex = i
		}
	}
	return items, nil
}

func (d *Demo) Search(_ context.Context, query string) ([]model.BrowseItem, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return d.trackItems(d.library), nil
	}
	var filtered []model.Track
	for _, t := range d.library {
		if strings.Contains(strings.ToLower(t.Title+" "+t.Artist+" "+t.Album), q) {
			filtered = append(filtered, t)
		}
	}
	return d.trackItems(filtered), nil
}

func (d *Demo) trackItems(tracks []model.Track) []model.BrowseItem {
	out := make([]model.BrowseItem, 0, len(tracks))
	for _, tr := range tracks {
		t := tr
		out = append(out, model.BrowseItem{
			Title:      t.Title,
			Subtitle:   joinNonEmpty(" — ", t.Artist, t.Album),
			Meta:       model.FormatDuration(t.Duration),
			ArtworkURL: t.ArtworkURL,
			Track:      &t,
		})
	}
	return out
}

func strconvCount(n int) string {
	if n == 1 {
		return "1 item"
	}
	return itoaSimple(n) + " items"
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// GenerateDemoArt creates clean procedural album art for demo mode.
func GenerateDemoArt(key string, size int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	switch key {
	case "demo://navy":
		drawDeepwater(img, size)
	case "demo://aero":
		drawGradient(img, size, [3]float64{135, 185, 226}, [3]float64{242, 196, 175}, 1.4)
	case "demo://winter":
		drawGradient(img, size, [3]float64{190, 218, 238}, [3]float64{74, 114, 148}, 0.9)
	case "demo://faucet":
		drawGradient(img, size, [3]float64{58, 118, 86}, [3]float64{182, 224, 198}, 1.2)
	case "demo://tide":
		drawGradient(img, size, [3]float64{38, 72, 108}, [3]float64{146, 194, 212}, 1.1)
	default:
		drawGradient(img, size, [3]float64{62, 74, 96}, [3]float64{184, 152, 132}, 1.0)
	}
	return img
}

// A grainy two-tone seascape. Keep the large silhouettes legible even
// when the terminal downsamples the sleeve to a few rows of half blocks.
func drawDeepwater(img *image.NRGBA, size int) {
	seed := uint32(41)
	for y := range size {
		v := float64(y) / float64(size)
		for x := range size {
			u := float64(x) / float64(size)
			seed = 1664525*seed + 1013904223
			grain := (float64(seed>>24)/255 - .5) * 19
			r, g, b := 114+205*v, 160+147*v, 178+94*v
			if math.Hypot(u-.66, v-.32) < .165 {
				r, g, b = 255, 235, 182
			}
			for layer := range 5 {
				k := float64(layer)
				ridge := .46 + k*.108 + .055*math.Sin(u*5.5+k*2) + .035*math.Sin(u*8-k) + .006*math.Sin(u*31+k*1.3)
				if v < ridge {
					continue
				}
				depth := v - ridge
				foam := math.Exp(-depth*10) * (18 + 14*math.Cos(depth*420+u*3))
				r = 54 - 12*k + foam
				g = 132 - 23*k + foam
				b = 154 - 19*k + foam
			}
			img.SetNRGBA(x, y, color.NRGBA{u8(r + grain), u8(g + grain), u8(b + grain), 255})
		}
	}
}

func drawGradient(img *image.NRGBA, size int, c1, c2 [3]float64, freq float64) {
	for y := 0; y < size; y++ {
		fy := float64(y) / float64(size)
		for x := 0; x < size; x++ {
			fx := float64(x) / float64(size)
			t := clamp01(0.5*fy + 0.35*fx + 0.15*math.Sin((fx+fy)*math.Pi*freq*2.5))
			img.SetNRGBA(x, y, color.NRGBA{
				u8(lerp(c1[0], c2[0], t)),
				u8(lerp(c1[1], c2[1], t)),
				u8(lerp(c1[2], c2[2], t)),
				255,
			})
		}
	}
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
func u8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
