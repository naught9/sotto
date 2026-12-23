package ui

import (
	"context"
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

type albumSource struct{ backend.Backend }

func (albumSource) AlbumCover(context.Context, model.Track) (image.Image, error) {
	return image.NewRGBA(image.Rect(0, 0, 3, 3)), nil
}

func TestLateAlbumCoverDoesNotReplaceCurrentTrack(t *testing.T) {
	a := New(albumSource{backend.NewDemo("")}, "")
	state := func(id, album string) stateMsg {
		return stateMsg{state: model.PlaybackState{Track: &model.Track{ID: id, Album: album, Artist: "artist"}}}
	}
	_, first := a.Update(state("1", "One"))
	_, second := a.Update(state("2", "Two"))
	a.Update(first())
	if img, _ := a.currentCoverImage(); img != nil {
		t.Fatal("stale cover displayed")
	}
	a.Update(second())
	if _, cmd := a.Update(state("3", "Two")); cmd != nil {
		t.Fatal("duplicate lookup on same album")
	}
	if img, _ := a.currentCoverImage(); img == nil {
		t.Fatal("missing shared cover")
	}
	direct := state("3", "Two")
	direct.state.Artwork = image.NewRGBA(image.Rect(0, 0, 5, 5))
	a.Update(direct)
	if img, _ := a.currentCoverImage(); img != direct.state.Artwork {
		t.Fatal("native artwork should win")
	}
}
