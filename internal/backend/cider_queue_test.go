package backend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// Cider can report a library ID for now-playing, a catalog ID for the
// same song in the queue, and library IDs for songs it hasn't played yet.
func TestCiderAlbumQueueFollowsPlayback(t *testing.T) {
	for _, pos := range []int{0, 1, 2, 3} {
		t.Run(fmt.Sprintf("track_%d", pos+1), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/playback/now-playing":
					fmt.Fprintf(w, `{"info":{"name":"Track %d","playParams":{"id":"i.%d"}}}`, pos+1, pos+1)
				case "/api/v1/playback/queue", "/api/v2/queue":
					var rows []any
					for n := 1; n <= 4; n++ {
						id := strconv.Itoa(n)
						if n > pos+1 {
							id = "i." + id
						}
						var row any = map[string]any{"id": id, "type": "songs", "attributes": map[string]any{"name": fmt.Sprintf("Track %d", n), "playParams": map[string]string{"id": id}}}
						if r.URL.Path == "/api/v2/queue" {
							row = map[string]any{"track": row}
						}
						rows = append(rows, row)
					}
					if r.URL.Path == "/api/v1/playback/queue" {
						json.NewEncoder(w).Encode(rows)
						return
					}
					json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"position": pos, "items": rows}, "meta": map[string]int{"total": len(rows)}})
				case "/api/v2/queue/position":
					fmt.Fprintf(w, `{"data":{"position":%d,"total":4}}`, pos)
				case "/api/v2/queue/jump":
					var body struct{ Index int }
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Index != pos+1 {
						t.Errorf("first upcoming row jumped to %d, want %d", body.Index, pos+1)
					}
				default:
					fmt.Fprint(w, `{}`)
				}
			}))
			defer srv.Close()
			c := NewCider(srv.URL, "")
			c.evOnce.Do(func() {}) // No Socket.IO server in this fixture.
			st, err := c.State(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if st.Track == nil || st.Track.Title != fmt.Sprintf("Track %d", pos+1) || st.HistoryCount != pos || len(st.Queue) != 3-pos {
				t.Fatalf("position %d: history=%d upcoming=%v", pos, st.HistoryCount, st.Queue)
			}
			for i, tr := range st.Queue {
				if want := fmt.Sprintf("Track %d", pos+2+i); tr.Title != want {
					t.Fatalf("upcoming[%d] = %q, want %q", i, tr.Title, want)
				}
			}
			if err := c.PlayQueueIndex(t.Context(), 0); (err == nil) != (pos < 3) {
				t.Fatalf("selection at position %d: %v", pos, err)
			}
		})
	}
}

// Queue positions stay absolute across pages. A second copy of a song
// after the playhead is still upcoming, even if it has the same ID.
func TestCiderQueueAcrossPages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("offset") {
		case "0":
			fmt.Fprint(w, `{"data":{"position":1,"items":[
				{"track":{"id":"1"}},{"track":{"id":"2"}},{"track":{"id":"3"}}
			]},"meta":{"total":5}}`)
		case "3":
			fmt.Fprint(w, `{"data":{"position":1,"items":[
				{"track":{"id":"2"}},{"track":{"id":"4"}}
			]},"meta":{"total":5}}`)
		default:
			t.Errorf("unexpected page: %s", r.URL)
		}
	}))
	defer srv.Close()
	q, h, err := NewCider(srv.URL, "").fetchQueue(t.Context(), map[string]any{"id": "2"})
	if err != nil || h != 1 || len(q) != 3 || q[0].ID != "3" || q[1].ID != "2" || q[2].ID != "4" {
		t.Fatalf("history=%d queue=%v err=%v", h, q, err)
	}
}

func TestCiderLegacyQueueCatalogAlias(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/queue" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `[{"id":"1"},{"id":"2"},{"id":"i.3"}]`)
	}))
	defer srv.Close()
	now := map[string]any{"playParams": map[string]any{"id": "i.2", "catalogId": "2"}}
	q, h, err := NewCider(srv.URL, "").fetchQueue(t.Context(), now)
	if err != nil || h != 1 || len(q) != 1 || q[0].ID != "i.3" {
		t.Fatalf("history=%d queue=%v err=%v", h, q, err)
	}
}
