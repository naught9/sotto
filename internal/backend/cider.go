package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/naught9/sotto/internal/model"
)

// Cider implements Backend against Cider's local REST API (default http://127.0.0.1:10767)
// with a live Socket.IO (Engine.IO v4) listener for real-time playback time and status updates.
// Works cross-platform on macOS, Linux (Omarchy), and Windows.
// Note: Apple Music streams in Cider are limited to 256 kbps AAC by Apple's MusicKit.js/FairPlay rules.
type Cider struct {
	baseURL string
	token   string
	client  *http.Client

	evOnce sync.Once
	evMu   sync.Mutex
	live   ciderLiveState
}

type ciderLiveState struct {
	connected bool
	trackID   string
	pos       time.Duration
	posAt     time.Time
	hasPos    bool
	dur       time.Duration
	status    model.PlaybackStatus
	hasStatus bool
	vol       float64
	hasVol    bool
	shuffle   bool
	hasShuf   bool
}

// NewCider constructs a new Cider API backend.
func NewCider(baseURL, token string) *Cider {
	return &Cider{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   strings.TrimSpace(token),
		client:  &http.Client{Timeout: 6 * time.Second},
	}
}

func (c *Cider) Name() string           { return "cider" }
func (c *Cider) SupportsLossless() bool { return false }

// Ping verifies that Cider is reachable and accepts the configured token.
func (c *Cider) Ping(ctx context.Context) error {
	var out map[string]any
	return c.getJSON(ctx, "/api/v1/playback/active", &out)
}

func (c *Cider) State(ctx context.Context) (model.PlaybackState, error) {
	c.startEvents()

	st := model.PlaybackState{
		Status:    model.StatusStopped,
		Volume:    0.75,
		Quality:   "256",
		UpdatedAt: time.Now(),
	}

	var isPlayingResp struct {
		IsPlaying bool `json:"is_playing"`
	}
	if err := c.getJSON(ctx, "/api/v1/playback/is-playing", &isPlayingResp); err != nil {
		return st, err
	}
	if isPlayingResp.IsPlaying {
		st.Status = model.StatusPlaying
	} else {
		st.Status = model.StatusPaused
	}

	var nowResp struct {
		Info map[string]any `json:"info"`
	}
	if err := c.getJSON(ctx, "/api/v1/playback/now-playing", &nowResp); err == nil && len(nowResp.Info) > 0 {
		t := parseCiderTrack(nowResp.Info)
		st.Track = &t
		st.Duration = t.Duration
		if posSec := floatFromMap(nowResp.Info, "currentPlaybackTime"); posSec > 0 {
			st.Position = time.Duration(posSec * float64(time.Second))
		}
		if t.Artist != "" {
			st.QueueSource = "From " + t.Artist
		}
	}

	var volResp struct {
		Volume *float64 `json:"volume"`
	}
	if err := c.getJSON(ctx, "/api/v1/playback/volume", &volResp); err == nil && volResp.Volume != nil {
		st.Volume = clamp01(*volResp.Volume)
	}

	var shufResp struct {
		Value any `json:"value"`
	}
	if err := c.getJSON(ctx, "/api/v1/playback/shuffle-mode", &shufResp); err == nil {
		st.Shuffle = asInt(shufResp.Value) > 0 || asBool(shufResp.Value)
	}

	// Overlay real-time Socket.IO values (Cider 4.1 omits currentPlaybackTime from now-playing).
	c.evMu.Lock()
	lv := c.live
	c.evMu.Unlock()

	if lv.hasPos {
		// Only apply live position if it belongs to the same track (or track ID wasn't sent).
		sameTrack := st.Track == nil || lv.trackID == "" || st.Track.ID == "" || lv.trackID == st.Track.ID
		if sameTrack && st.Position == 0 {
			pos := lv.pos
			if st.Status == model.StatusPlaying && !lv.posAt.IsZero() {
				delta := time.Since(lv.posAt)
				if delta > 0 && delta < 5*time.Second {
					pos += delta
				}
			}
			if st.Duration > 0 && pos > st.Duration {
				pos = st.Duration
			}
			st.Position = pos
		}
	}
	if lv.dur > 0 && st.Duration == 0 {
		st.Duration = lv.dur
	}

	if q, hist, err := c.fetchQueue(ctx, nowResp.Info); err == nil {
		st.Queue = q
		st.HistoryCount = hist
	}

	return st, nil
}

func (c *Cider) startEvents() {
	c.evOnce.Do(func() {
		go c.eventLoop()
	})
}

func (c *Cider) socketURL() string {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return ""
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	default:
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/socket.io/"
	u.RawQuery = "EIO=4&transport=websocket"
	return u.String()
}

func (c *Cider) eventLoop() {
	wsURL := c.socketURL()
	if wsURL == "" {
		return
	}
	backoff := time.Second
	for {
		err := c.runSocketOnce(wsURL)
		c.evMu.Lock()
		c.live.connected = false
		c.evMu.Unlock()
		if err != nil {
			time.Sleep(backoff)
			if backoff < 10*time.Second {
				backoff *= 2
			}
		} else {
			backoff = time.Second
		}
	}
}

func (c *Cider) runSocketOnce(wsURL string) error {
	ctx := context.Background()
	opts := &websocket.DialOptions{}
	if c.token != "" {
		opts.HTTPHeader = http.Header{"apptoken": {c.token}}
	}
	conn, _, err := websocket.Dial(ctx, wsURL, opts)
	if err != nil {
		return err
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	conn.SetReadLimit(1 << 20)

	c.evMu.Lock()
	c.live.connected = true
	c.evMu.Unlock()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		msg := string(data)
		switch {
		case strings.HasPrefix(msg, "0"):
			// Engine.IO open -> join default Socket.IO namespace.
			_ = conn.Write(ctx, websocket.MessageText, []byte("40"))
		case msg == "2":
			// Engine.IO ping -> pong.
			_ = conn.Write(ctx, websocket.MessageText, []byte("3"))
		case strings.HasPrefix(msg, "42"):
			c.handleSocketEvent(msg[2:])
		}
	}
}

func (c *Cider) handleSocketEvent(payload string) {
	var arr []json.RawMessage
	if err := json.Unmarshal([]byte(payload), &arr); err != nil || len(arr) < 2 {
		return
	}
	var eventName string
	if err := json.Unmarshal(arr[0], &eventName); err != nil || eventName != "API:Playback" {
		return
	}
	var envelope struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(arr[1], &envelope); err != nil {
		return
	}

	c.evMu.Lock()
	defer c.evMu.Unlock()

	switch envelope.Type {
	case "playbackStatus.playbackTimeDidChange":
		var td struct {
			CurrentPlaybackTime          float64 `json:"currentPlaybackTime"`
			CurrentPlaybackDuration      float64 `json:"currentPlaybackDuration"`
			CurrentPlaybackTimeRemaining float64 `json:"currentPlaybackTimeRemaining"`
		}
		if err := json.Unmarshal(envelope.Data, &td); err == nil {
			pos := td.CurrentPlaybackTime
			if pos == 0 && td.CurrentPlaybackDuration > 0 && td.CurrentPlaybackTimeRemaining >= 0 {
				pos = td.CurrentPlaybackDuration - td.CurrentPlaybackTimeRemaining
			}
			if pos >= 0 {
				c.live.pos = time.Duration(pos * float64(time.Second))
				c.live.posAt = time.Now()
				c.live.hasPos = true
			}
			if td.CurrentPlaybackDuration > 0 {
				c.live.dur = time.Duration(td.CurrentPlaybackDuration * float64(time.Second))
			}
		}

	case "playbackStatus.playbackStateDidChange":
		var st struct {
			State string `json:"state"`
		}
		if err := json.Unmarshal(envelope.Data, &st); err == nil {
			switch st.State {
			case "playing":
				c.live.status = model.StatusPlaying
				c.live.hasStatus = true
			case "paused":
				c.live.status = model.StatusPaused
				c.live.hasStatus = true
			case "stopped":
				c.live.status = model.StatusStopped
				c.live.hasStatus = true
			}
		}

	case "playbackStatus.nowPlayingItemDidChange":
		var item map[string]any
		if err := json.Unmarshal(envelope.Data, &item); err == nil {
			t := parseCiderTrack(item)
			c.live.trackID = t.ID
			c.live.dur = t.Duration
			c.live.pos = 0
			c.live.posAt = time.Now()
			c.live.hasPos = true
		}

	case "playerStatus.volumeDidChange":
		var vol float64
		if err := json.Unmarshal(envelope.Data, &vol); err == nil {
			c.live.vol = clamp01(vol)
			c.live.hasVol = true
		}

	case "playerStatus.shuffleModeDidChange":
		var raw any
		if err := json.Unmarshal(envelope.Data, &raw); err == nil {
			c.live.shuffle = asInt(raw) > 0 || asBool(raw)
			c.live.hasShuf = true
		}
	}
}

func (c *Cider) TogglePlayPause(ctx context.Context) error {
	return c.postJSON(ctx, "/api/v1/playback/playpause", nil, nil)
}

func (c *Cider) Next(ctx context.Context) error {
	return c.postJSON(ctx, "/api/v1/playback/next", nil, nil)
}

func (c *Cider) Previous(ctx context.Context) error {
	return c.postJSON(ctx, "/api/v1/playback/previous", nil, nil)
}

func (c *Cider) ToggleShuffle(ctx context.Context) error {
	return c.postJSON(ctx, "/api/v1/playback/toggle-shuffle", nil, nil)
}

func (c *Cider) Seek(ctx context.Context, pos time.Duration) error {
	if pos < 0 {
		pos = 0
	}
	body := map[string]any{"position": pos.Seconds()}
	if err := c.postJSON(ctx, "/api/v1/playback/seek", body, nil); err != nil {
		return err
	}
	c.evMu.Lock()
	c.live.pos = pos
	c.live.posAt = time.Now()
	c.live.hasPos = true
	c.evMu.Unlock()
	return nil
}

func (c *Cider) SetVolume(ctx context.Context, vol float64) error {
	body := map[string]any{"volume": clamp01(vol)}
	return c.postJSON(ctx, "/api/v1/playback/volume", body, nil)
}

func (c *Cider) PlayQueueIndex(ctx context.Context, idx int) error {
	var position struct{ Data struct{ Position, Total int } }
	if err := c.getJSON(ctx, "/api/v2/queue/position", &position); err != nil {
		return err
	}
	target := position.Data.Position + 1 + idx
	if idx < 0 || target >= position.Data.Total {
		return errors.New("queue index out of range")
	}
	return c.postJSON(ctx, "/api/v2/queue/jump", map[string]int{"index": target}, nil)
}

func (c *Cider) PlayItem(ctx context.Context, item model.BrowseItem) error {
	if album := item.PlaybackAlbum(); album != nil {
		return c.playAlbum(ctx, album, item)
	}
	var id, kind string
	if item.Track != nil {
		id, kind = item.Track.ID, item.Track.Kind
		if kind == "" {
			kind = "songs"
		}
	} else if item.Collection != nil {
		id, kind = item.Collection.ID, item.Collection.Kind
		if kind == "" {
			kind = "albums"
		}
	}
	if id == "" {
		return errors.New("item has no playable ID")
	}
	body := map[string]any{
		"type": kind,
		"id":   id,
	}
	return c.postJSON(ctx, "/api/v1/playback/play-item", body, nil)
}

func (c *Cider) RecentlyAdded(ctx context.Context) ([]model.BrowseItem, error) {
	var resp struct {
		Data struct {
			Data []map[string]any `json:"data"`
		} `json:"data"`
	}
	// Apple Music API caps /v1/me/library/recently-added at limit <= 25.
	err := c.amapi(ctx, "/v1/me/library/recently-added?limit=25", &resp)
	if err != nil {
		return nil, err
	}
	return parseAMAPIItems(resp.Data.Data), nil
}

func (c *Cider) Artists(ctx context.Context) ([]model.BrowseItem, error) {
	var resp struct {
		Data struct {
			Data []map[string]any `json:"data"`
		} `json:"data"`
	}
	if err := c.amapi(ctx, "/v1/me/library/artists?limit=100", &resp); err != nil {
		return nil, err
	}
	return parseAMAPIItems(resp.Data.Data), nil
}

func (c *Cider) Albums(ctx context.Context) ([]model.BrowseItem, error) {
	var resp struct {
		Data struct {
			Data []map[string]any `json:"data"`
		} `json:"data"`
	}
	if err := c.amapi(ctx, "/v1/me/library/albums?limit=100", &resp); err != nil {
		return nil, err
	}
	return parseAMAPIItems(resp.Data.Data), nil
}

func (c *Cider) Playlists(ctx context.Context) ([]model.BrowseItem, error) {
	var resp struct {
		Data struct {
			Data []map[string]any `json:"data"`
		} `json:"data"`
	}
	if err := c.amapi(ctx, "/v1/me/library/playlists?limit=100", &resp); err != nil {
		return nil, err
	}
	return parseAMAPIItems(resp.Data.Data), nil
}

func (c *Cider) OpenItem(ctx context.Context, item model.BrowseItem) ([]model.BrowseItem, error) {
	if item.Collection == nil {
		return nil, nil
	}
	var path string
	switch item.Collection.Kind {
	case "library-artists":
		path = fmt.Sprintf("/v1/me/library/artists/%s/albums", url.PathEscape(item.Collection.ID))
	case "library-albums":
		path = fmt.Sprintf("/v1/me/library/albums/%s/tracks", url.PathEscape(item.Collection.ID))
	case "library-playlists":
		path = fmt.Sprintf("/v1/me/library/playlists/%s/tracks", url.PathEscape(item.Collection.ID))
	case "albums":
		path = fmt.Sprintf("/v1/catalog/us/albums/%s/tracks", url.PathEscape(item.Collection.ID))
	case "playlists":
		path = fmt.Sprintf("/v1/catalog/us/playlists/%s/tracks", url.PathEscape(item.Collection.ID))
	default:
		return nil, nil
	}
	var resp struct {
		Data struct {
			Data []map[string]any `json:"data"`
		} `json:"data"`
	}
	if err := c.amapi(ctx, path, &resp); err != nil {
		return nil, err
	}
	items := parseAMAPIItems(resp.Data.Data)
	if strings.Contains(item.Collection.Kind, "album") {
		for i := range items {
			if items[i].Track != nil {
				items[i].Album = item.Collection
				items[i].AlbumIndex = i
			}
		}
	}
	return items, nil
}

func (c *Cider) Search(ctx context.Context, query string) ([]model.BrowseItem, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	path := fmt.Sprintf("/v1/catalog/us/search?term=%s&types=songs,albums,playlists&limit=12", url.QueryEscape(q))
	var resp struct {
		Data struct {
			Results struct {
				Songs struct {
					Data []map[string]any `json:"data"`
				} `json:"songs"`
				Albums struct {
					Data []map[string]any `json:"data"`
				} `json:"albums"`
				Playlists struct {
					Data []map[string]any `json:"data"`
				} `json:"playlists"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := c.amapi(ctx, path, &resp); err != nil {
		return nil, err
	}
	var out []model.BrowseItem
	out = append(out, parseAMAPIItems(resp.Data.Results.Songs.Data)...)
	out = append(out, parseAMAPIItems(resp.Data.Results.Albums.Data)...)
	out = append(out, parseAMAPIItems(resp.Data.Results.Playlists.Data)...)
	return out, nil
}

func (c *Cider) amapi(ctx context.Context, path string, out any) error {
	body := map[string]any{
		"path":   path,
		"method": "GET",
	}
	var raw json.RawMessage
	if err := c.postJSON(ctx, "/api/v1/amapi/run-v3", body, &raw); err != nil {
		return err
	}
	// Cider wraps Apple Music API errors inside HTTP 200 {"data":{"errors":[...]}}.
	var errEnv struct {
		Data struct {
			Errors []struct {
				Title  string `json:"title"`
				Detail string `json:"detail"`
			} `json:"errors"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &errEnv); err == nil && len(errEnv.Data.Errors) > 0 {
		e := errEnv.Data.Errors[0]
		return fmt.Errorf("apple music API: %s", firstNonEmpty(e.Detail, e.Title, "request failed"))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (c *Cider) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	c.applyHeaders(req)
	return c.do(req, out)
}

func (c *Cider) postJSON(ctx context.Context, path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.applyHeaders(req)
	return c.do(req, out)
}

func (c *Cider) applyHeaders(req *http.Request) {
	if c.token != "" {
		req.Header.Set("apptoken", c.token)
	}
}

func (c *Cider) do(req *http.Request, out any) error {
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("cider API token required (set SOTTO_CIDER_TOKEN or cider_token in ~/.config/sotto/config.json)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("cider %s %s: %s", req.Method, req.URL.Path, resp.Status)
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func parseCiderTrack(m map[string]any) model.Track {
	t := model.Track{
		ID:      stringFromMap(m, "id"),
		Title:   firstNonEmpty(stringFromMap(m, "name"), stringFromMap(m, "title")),
		Artist:  stringFromMap(m, "artistName"),
		Album:   stringFromMap(m, "albumName"),
		Quality: "256",
	}
	if pp, ok := m["playParams"].(map[string]any); ok {
		if t.ID == "" {
			t.ID = stringFromMap(pp, "id")
		}
		t.Kind = stringFromMap(pp, "kind")
		t.IsLibrary = asBool(pp["isLibrary"])
	}
	if ms := floatFromMap(m, "durationInMillis"); ms > 0 {
		t.Duration = time.Duration(ms) * time.Millisecond
	}
	if aw, ok := m["artwork"].(map[string]any); ok {
		t.ArtworkURL = formatArtworkURL(stringFromMap(aw, "url"), 300)
	}
	return t
}

func parseAMAPIItems(items []map[string]any) []model.BrowseItem {
	out := make([]model.BrowseItem, 0, len(items))
	for _, m := range items {
		kind := stringFromMap(m, "type")
		id := stringFromMap(m, "id")
		attrs, _ := m["attributes"].(map[string]any)
		if attrs == nil {
			continue
		}
		title := stringFromMap(attrs, "name")
		artist := stringFromMap(attrs, "artistName")
		album := stringFromMap(attrs, "albumName")
		curator := stringFromMap(attrs, "curatorName")
		var artURL string
		if aw, ok := attrs["artwork"].(map[string]any); ok {
			artURL = formatArtworkURL(stringFromMap(aw, "url"), 400)
		}

		if strings.Contains(kind, "song") {
			dur := time.Duration(floatFromMap(attrs, "durationInMillis")) * time.Millisecond
			sub := joinNonEmpty(" — ", artist, album)
			t := model.Track{
				ID:         id,
				Kind:       kind,
				Title:      title,
				Artist:     artist,
				Album:      album,
				Duration:   dur,
				ArtworkURL: artURL,
				Quality:    "256",
				IsLibrary:  strings.HasPrefix(kind, "library-"),
			}
			out = append(out, model.BrowseItem{
				Title:      title,
				Subtitle:   sub,
				Meta:       model.FormatDuration(dur),
				ArtworkURL: artURL,
				Track:      &t,
			})
			continue
		}

		sub := firstNonEmpty(artist, curator, "Playlist")
		meta := "Album"
		if strings.Contains(kind, "artist") {
			sub = "Artist"
			meta = "Artist"
		} else if strings.Contains(kind, "playlist") {
			meta = "Playlist"
		}
		if tc := asInt(attrs["trackCount"]); tc > 0 {
			meta = fmt.Sprintf("%d tracks", tc)
		}
		col := model.Collection{
			ID:         id,
			Kind:       kind,
			Title:      title,
			Subtitle:   sub,
			ArtworkURL: artURL,
			ItemCount:  asInt(attrs["trackCount"]),
		}
		out = append(out, model.BrowseItem{
			Title:      title,
			Subtitle:   sub,
			Meta:       meta,
			ArtworkURL: artURL,
			Collection: &col,
		})
	}
	return out
}

func formatArtworkURL(raw string, size int) string {
	if raw == "" {
		return ""
	}
	s := strconv.Itoa(size)
	r := strings.ReplaceAll(raw, "{w}", s)
	r = strings.ReplaceAll(r, "{h}", s)
	// Cider 4.1 sometimes returns pre-sized mzstatic URLs like .../600x600bb.png.
	if strings.Contains(r, "mzstatic.com/") {
		for _, pre := range []string{"1200x1200bb", "1000x1000bb", "600x600bb"} {
			if strings.Contains(r, pre) {
				r = strings.ReplaceAll(r, pre, s+"x"+s+"bb")
				break
			}
		}
	}
	return r
}

func extractSlice(raw any) []any {
	switch v := raw.(type) {
	case []any:
		return v
	case map[string]any:
		for _, k := range []string{"queue", "items", "data"} {
			if s, ok := v[k].([]any); ok {
				return s
			}
		}
	}
	return nil
}

func stringFromMap(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func floatFromMap(m map[string]any, key string) float64 {
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case string:
		f, _ := strconv.ParseFloat(v, 64)
		return f
	}
	return 0
}

func asInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

func asBool(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func joinNonEmpty(sep string, vals ...string) string {
	var out []string
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, sep)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
