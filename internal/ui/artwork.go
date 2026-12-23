package ui

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/naught9/sotto/internal/backend"
	"github.com/naught9/sotto/internal/model"
)

type artCache struct {
	mu        sync.Mutex
	images    map[string]image.Image
	pending   map[string]bool
	attempts  backend.ArtworkAttempts
	albumKeys []string
	client    *http.Client
}

func newArtCache() *artCache {
	return &artCache{
		images:  make(map[string]image.Image),
		pending: make(map[string]bool),
		client:  &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *artCache) get(key string) image.Image {
	if key == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if img, ok := c.images[key]; ok {
		return img
	}
	if strings.HasPrefix(key, "demo://") {
		img := backend.GenerateDemoArt(key, 240)
		c.images[key] = img
		return img
	}
	return nil
}

func (c *artCache) resetAttempts() {
	c.mu.Lock()
	c.attempts = backend.ArtworkAttempts{}
	c.mu.Unlock()
}

func (c *artCache) markPending(trackID, key string) bool {
	if key == "" || strings.HasPrefix(key, "demo://") {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.images[key]; ok {
		return false
	}
	if c.pending[key] || !c.attempts.Allow(trackID+"\x00"+key, time.Now()) {
		return false
	}
	c.pending[key] = true
	return true
}

func errHTTPStatus(code int) error {
	return fmt.Errorf("artwork HTTP %d", code)
}

func (c *artCache) fetch(ctx context.Context, key string, tr model.Track, source backend.AlbumCoverSource) error {
	defer func() {
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
	}()
	var img image.Image
	var err error
	if source != nil && tr.ArtworkURL == "" {
		img, err = source.AlbumCover(ctx, tr)
	} else {
		img, err = c.download(ctx, tr.ArtworkURL)
	}
	if err != nil {
		return err
	}
	c.mu.Lock()
	// Keep a small hot set of decoded album covers; older ones remain on disk.
	if tr.ArtworkURL == "" {
		if len(c.albumKeys) >= 16 {
			delete(c.images, c.albumKeys[0])
			c.albumKeys = c.albumKeys[1:]
		}
		c.albumKeys = append(c.albumKeys, key)
	}
	c.images[key] = img
	c.mu.Unlock()
	return nil
}

func (c *artCache) download(ctx context.Context, url string) (image.Image, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errHTTPStatus(resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return img, nil
}
