package backend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naught9/sotto/internal/model"
)

func TestCiderHandleSocketEvent(t *testing.T) {
	c := NewCider("http://127.0.0.1:10767", "")

	c.handleSocketEvent(`["API:Playback",{"type":"playbackStatus.nowPlayingItemDidChange","data":{"name":"Navy","durationInMillis":195000,"playParams":{"id":"1702924328","kind":"song"}}}]`)
	c.handleSocketEvent(`["API:Playback",{"type":"playbackStatus.playbackTimeDidChange","data":{"currentPlaybackTime":67.5,"currentPlaybackDuration":195,"currentPlaybackTimeRemaining":127.5}}]`)
	c.handleSocketEvent(`["API:Playback",{"type":"playbackStatus.playbackStateDidChange","data":{"state":"playing"}}]`)
	c.handleSocketEvent(`["API:Playback",{"type":"playerStatus.volumeDidChange","data":0.42}]`)
	c.handleSocketEvent(`["API:Playback",{"type":"playerStatus.shuffleModeDidChange","data":1}]`)

	c.evMu.Lock()
	defer c.evMu.Unlock()

	if c.live.trackID != "1702924328" {
		t.Fatalf("expected trackID 1702924328, got %q", c.live.trackID)
	}
	if !c.live.hasPos || c.live.pos != 67500*time.Millisecond {
		t.Fatalf("expected pos 67.5s, got %v (hasPos=%v)", c.live.pos, c.live.hasPos)
	}
	if c.live.dur != 195*time.Second {
		t.Fatalf("expected dur 195s, got %v", c.live.dur)
	}
	if c.live.status != model.StatusPlaying {
		t.Fatalf("expected playing, got %v", c.live.status)
	}
	if !c.live.hasVol || c.live.vol != 0.42 {
		t.Fatalf("expected vol 0.42, got %v", c.live.vol)
	}
	if !c.live.hasShuf || !c.live.shuffle {
		t.Fatalf("expected shuffle true, got %v", c.live.shuffle)
	}
}

func TestCiderLoadsAlbumBeforeJump(t *testing.T) {
	for _, kind := range []string{"albums", "library-albums"} {
		t.Run(kind, func(t *testing.T) {
			var calls []string
			polls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.URL.Path)
				switch r.URL.Path {
				case "/api/v1/amapi/run-v3":
					fmt.Fprint(w, `{"data":{"data":[{"id":"101","type":"songs","attributes":{"name":"First"}},{"id":"102","type":"songs","attributes":{"name":"Second"}}]}}`)
				case "/api/v2/playback/play-collection", "/api/v2/playback/play-href":
					var body map[string]any
					json.NewDecoder(r.Body).Decode(&body)
					if kind == "albums" && (body["id"] != "456" || body["type"] != "albums" || body["shuffle"] != false) {
						t.Errorf("catalog playback: %v", body)
					}
					if kind == "library-albums" && body["href"] != "/v1/me/library/albums/456" {
						t.Errorf("library playback: %v", body)
					}
				case "/api/v2/queue":
					if r.URL.Query().Get("offset") != "1" {
						t.Error("wrong requested position")
					}
					polls++
					id := "old"
					if polls > 1 {
						id = "102"
					}
					fmt.Fprintf(w, `{"data":{"items":[{"track":{"id":%q}}]}}`, id)
				case "/api/v2/queue/jump":
					var body map[string]int
					json.NewDecoder(r.Body).Decode(&body)
					if polls != 2 || body["index"] != 1 {
						t.Errorf("wrong jump: %d polls, %v", polls, body)
					}
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
				}
			}))
			defer srv.Close()
			c := NewCider(srv.URL, "")
			items, err := c.OpenItem(t.Context(), model.BrowseItem{Collection: &model.Collection{ID: "456", Kind: kind}})
			if err != nil || len(items) != 2 {
				t.Fatalf("open: %v, %v", items, err)
			}
			if err := c.PlayItem(t.Context(), items[1]); err != nil {
				t.Fatal(err)
			}
			if len(calls) != 5 || calls[4] != "/api/v2/queue/jump" {
				t.Fatalf("wrong order: %v", calls)
			}
		})
	}
}

func TestDemoAlbumDoesNotWrapIntoLibrary(t *testing.T) {
	d := NewDemo("")
	ctx := t.Context()
	albums, _ := d.Albums(ctx)
	if err := d.PlayItem(ctx, albums[0]); err != nil {
		t.Fatal(err)
	}
	st, _ := d.State(ctx)
	if st.Track.Title != "Navy" || len(st.Queue) != 2 {
		t.Fatalf("album start: %+v", st)
	}
	if err := d.PlayQueueIndex(ctx, 1); err != nil {
		t.Fatal(err)
	}
	d.lastTick = time.Now().Add(-10 * time.Minute)
	st, _ = d.State(ctx)
	if st.Status != model.StatusStopped || len(st.Queue) != 0 || st.Track.Title != "Low Water" {
		t.Fatalf("end: %+v", st)
	}
	tracks, _ := d.Search(ctx, "Glass Tide")
	if err := d.PlayItem(ctx, tracks[0]); err != nil {
		t.Fatal(err)
	}
	st, _ = d.State(ctx)
	if st.Track.Title != "Glass Tide" {
		t.Fatal("standalone search lost")
	}
}
