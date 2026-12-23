package backend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestCiderSearchLibrary(t *testing.T) {
	const query = "A & B / 雨"
	for _, kind := range []string{"library-artists", "library-albums", "library-playlists"} {
		t.Run(kind, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Path, Method string }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				u, err := url.Parse(body.Path)
				if err != nil || body.Method != "GET" || u.Path != "/v1/me/library/search" || u.Query().Get("types") != kind || u.Query().Get("term") != query || u.Query().Get("offset") != "25" {
					t.Errorf("unexpected request: %v", body)
				}
				fmt.Fprintf(w, `{"data":{"results":{%q:{"next":"/v1/me/library/search?offset=50","data":[{"type":%q,"id":"found","attributes":{"name":"Match"}}]}}}}`, kind, kind)
			}))
			defer srv.Close()
			items, next, err := NewCider(srv.URL, "").SearchLibrary(t.Context(), kind, query, 25)
			if err != nil || next != 50 || len(items) != 1 || items[0].Collection == nil || items[0].Collection.ID != "found" || items[0].Collection.Kind != kind {
				t.Fatalf("items=%v next=%d err=%v", items, next, err)
			}
		})
	}
}
