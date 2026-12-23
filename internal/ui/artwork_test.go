package ui

import (
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/naught9/sotto/internal/backend"
	"github.com/naught9/sotto/internal/model"
)

func TestCoverFailureRefreshAndCache(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "not ready", 503)
			return
		}
		png.Encode(w, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	}))
	defer srv.Close()
	a := New(backend.NewDemo(""), "demo")
	msg := stateMsg{state: model.PlaybackState{Track: &model.Track{ID: "1", ArtworkURL: srv.URL}}}
	_, cmd := a.Update(msg)
	if cmd == nil {
		t.Fatal("missing initial fetch")
	}
	if _, dup := a.Update(msg); dup != nil {
		t.Fatal("duplicate in-flight fetch")
	}
	cmd()
	if _, early := a.Update(msg); early != nil {
		t.Fatal("no backoff after failure")
	}
	pressKey(a, 'r')
	_, retry := a.Update(msg)
	if retry == nil {
		t.Fatal("refresh did not retry")
	}
	a.Update(retry())
	if img, _ := a.currentCoverImage(); img == nil {
		t.Fatal("cover missing after retry")
	}
	if _, again := a.Update(msg); again != nil || calls.Load() != 2 {
		t.Fatal("successful cover not cached")
	}
}
