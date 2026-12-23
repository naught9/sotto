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
)

type artCache struct {
	mu       sync.Mutex
	images   map[string]image.Image
	pending  map[string]bool
	attempts backend.ArtworkAttempts
	client   *http.Client
}

func newArtCache() *artCache {
	return &artCache{
		images:  make(map[string]image.Image),
		pending: make(map[string]bool),
		client:  &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *artCache) get(url string) image.Image {
	if url == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if img, ok := c.images[url]; ok {
		return img
	}
	if strings.HasPrefix(url, "demo://") {
		img := backend.GenerateDemoArt(url, 240)
		c.images[url] = img
		return img
	}
	return nil
}

func (c *artCache) resetAttempts() {
	c.mu.Lock()
	c.attempts = backend.ArtworkAttempts{}
	c.mu.Unlock()
}

func (c *artCache) markPending(trackID, url string) bool {
	if url == "" || strings.HasPrefix(url, "demo://") {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.images[url]; ok {
		return false
	}
	if c.pending[url] || !c.attempts.Allow(trackID+"\x00"+url, time.Now()) {
		return false
	}
	c.pending[url] = true
	return true
}

func errHTTPStatus(code int) error {
	return fmt.Errorf("artwork HTTP %d", code)
}

func (c *artCache) fetch(ctx context.Context, url string) (image.Image, error) {
	defer func() {
		c.mu.Lock()
		delete(c.pending, url)
		c.mu.Unlock()
	}()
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
	c.mu.Lock()
	c.images[url] = img
	c.mu.Unlock()
	return img, nil
}
