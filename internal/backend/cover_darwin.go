package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/naught9/sotto/internal/model"
)

// AlbumCover runs in the UI's asynchronous artwork command, never under the
// transport lock. Current-track artwork, if it arrives, takes precedence.
func (m *MusicApp) AlbumCover(ctx context.Context, t model.Track) (image.Image, error) {
	key := AlbumCoverKey(t)
	if key == "" {
		return nil, errors.New("missing album identity")
	}
	var path string
	if root, err := os.UserCacheDir(); err == nil {
		path = filepath.Join(root, "sotto", "covers", key)
		if data, err := os.ReadFile(path); err == nil {
			if img, err := decodeCover(data); err == nil {
				return img, nil
			}
		}
	}
	artist := firstNonEmpty(t.AlbumArtist, t.Artist)
	local, cancel := context.WithTimeout(ctx, 2*time.Second)
	data := libraryCover(local, t.Album, artist)
	cancel()
	img, err := decodeCover(data)
	if err != nil {
		if os.Getenv("SOTTO_CATALOG_ART") == "0" {
			return nil, err
		}
		data, err = catalogCover(ctx, http.DefaultClient, t.Album, artist)
		if err != nil {
			return nil, err
		}
		img, err = decodeCover(data)
		if err != nil {
			return nil, err
		}
	}
	if path != "" {
		saveCover(path, data)
	}
	return img, nil
}

func decodeCover(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, errors.New("oversize artwork")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// Write only validated artwork. A failed cache write must not hide the cover.
func saveCover(path string, data []byte) {
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	f, err := os.CreateTemp(dir, ".cover-")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if f.Close() == nil && err == nil {
		_ = os.Rename(f.Name(), path)
	}
}

func libraryCover(ctx context.Context, album, artist string) []byte {
	// Pass metadata as arguments rather than interpolating it into AppleScript.
	const script = `on run argv
 set wantedAlbum to item 1 of argv
 set wantedArtist to item 2 of argv
 set outputPath to item 3 of argv
 if application "Music" is not running then return
 tell application "Music"
  set candidates to every track of library playlist 1 whose album is wantedAlbum and (album artist is wantedArtist or artist is wantedArtist)
  repeat with candidate in candidates
   try
    set coverData to raw data of artwork 1 of candidate
    set dest to open for access (POSIX file outputPath) with write permission
    write coverData to dest
    close access dest
    return
   end try
  end repeat
 end tell
end run`
	dir, err := os.MkdirTemp("", "sotto-library-art-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "cover")
	if exec.CommandContext(ctx, "osascript", "-e", script, "--", album, artist, path).Run() != nil {
		return nil
	}
	data, _ := os.ReadFile(path)
	return data
}

func catalogCover(ctx context.Context, client *http.Client, album, artist string) ([]byte, error) {
	q := url.Values{"term": {artist + " " + album}, "media": {"music"}, "entity": {"album"}, "limit": {"25"}}
	get := func(address string) (io.ReadCloser, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("Apple artwork: %s", resp.Status)
		}
		return resp.Body, nil
	}
	body, err := get("https://itunes.apple.com/search?" + q.Encode())
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var result struct {
		Results []struct{ ArtistName, CollectionName, ArtworkURL100 string }
	}
	if err := json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(&result); err != nil {
		return nil, err
	}
	for _, row := range result.Results {
		if coverName(row.ArtistName) != coverName(artist) || coverName(row.CollectionName) != coverName(album) {
			continue
		}
		u, err := url.Parse(row.ArtworkURL100)
		if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".mzstatic.com") {
			continue
		}
		u.Path = strings.Replace(u.Path, "/100x100bb.", "/600x600bb.", 1)
		cover, err := get(u.String())
		if err != nil {
			return nil, err
		}
		defer cover.Close()
		return io.ReadAll(io.LimitReader(cover, 4<<20))
	}
	return nil, errors.New("no matching Apple album artwork")
}
