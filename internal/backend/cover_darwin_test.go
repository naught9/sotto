package backend

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naught9/sotto/internal/model"
)

type artTransport func(*http.Request) (*http.Response, error)

func (f artTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCatalogMatchesArtistAndAlbum(t *testing.T) {
	client := &http.Client{Transport: artTransport(func(r *http.Request) (*http.Response, error) {
		var data string
		switch r.URL.Hostname() {
		case "itunes.apple.com":
			if r.URL.Query().Get("term") != "A & B Album / LP" {
				t.Fatal(r.URL)
			}
			data = `{"results":[
   {"artistName":"Other","collectionName":"Album / LP","artworkUrl100":"https://is1.mzstatic.com/other.jpg"},
   {"artistName":"A & B","collectionName":"Album / LP Deluxe","artworkUrl100":"https://is1.mzstatic.com/deluxe.jpg"},
   {"artistName":"A & B","collectionName":"Album / LP","artworkUrl100":"https://notmzstatic.com/art.jpg"},
   {"artistName":"a & b","collectionName":"album / lp","artworkUrl100":"https://is1.mzstatic.com/right/100x100bb.jpg"}]}`
		case "is1.mzstatic.com":
			if r.URL.Path != "/right/600x600bb.jpg" {
				t.Fatal(r.URL)
			}
			data = "match"
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	got, err := catalogCover(t.Context(), client, "Album / LP", "A & B")
	if err != nil || string(got) != "match" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestLocalCoverThenOfflineCache(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	t.Setenv("SOTTO_CATALOG_ART", "0")
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "library.png")
	if err := os.WriteFile(src, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	stub := fmt.Sprintf("#!/bin/sh\n/bin/cp %q \"$6\"\n", src)
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	track := model.Track{ID: "one", Artist: "A", AlbumArtist: "Group", Album: "Album"}
	img, err := NewMusicApp().AlbumCover(t.Context(), track)
	if err != nil || img.Bounds().Dx() != 3 {
		t.Fatalf("library: %v", err)
	}
	track.ID, track.Artist = "two", "B"
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	img, err = NewMusicApp().AlbumCover(ctx, track)
	if err != nil || img.Bounds().Dx() != 3 {
		t.Fatalf("offline: %v", err)
	}
	track.AlbumArtist = "different"
	if _, err := NewMusicApp().AlbumCover(ctx, track); err == nil {
		t.Fatal("reused cover of unrelated artist")
	}
}
