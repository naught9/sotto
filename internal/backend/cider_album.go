package backend

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/naught9/sotto/internal/model"
)

// Collection loading is asynchronous. Never jump into the previous queue
// just because the play request has returned. Check the selected recording
// at the requested offset in the newly loaded album first.
func (c *Cider) playAlbum(ctx context.Context, album *model.Collection, item model.BrowseItem) error {
	if album.ID == "" {
		return errors.New("missing album ID")
	}
	var err error
	if album.Kind == "library-albums" {
		href := "/v1/me/library/albums/" + url.PathEscape(album.ID)
		err = c.postJSON(ctx, "/api/v2/playback/play-href", map[string]string{"href": href}, nil)
	} else {
		body := map[string]any{"type": "albums", "id": album.ID, "shuffle": false}
		err = c.postJSON(ctx, "/api/v2/playback/play-collection", body, nil)
	}
	if err != nil || item.Track == nil || item.AlbumIndex == 0 {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	tick := time.NewTicker(175 * time.Millisecond)
	defer tick.Stop()
	for {
		page, err := c.queuePage(ctx, item.AlbumIndex, 1)
		if err != nil {
			return err
		}
		if len(page.Data.Items) > 0 {
			row := page.Data.Items[0].Track
			tr := parseCiderTrack(row.Attributes)
			// Library IDs may be translated to catalog IDs by MusicKit.
			if (item.Track.ID != "" && (row.ID == item.Track.ID || tr.ID == item.Track.ID)) ||
				(tr.Title != "" && tr.Title == item.Track.Title && tr.Artist == item.Track.Artist && tr.Album == album.Title) {
				return c.postJSON(ctx, "/api/v2/queue/jump", map[string]int{"index": item.AlbumIndex}, nil)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Cider did not queue %s: %w", item.Track.Title, ctx.Err())
		case <-tick.C:
		}
	}
}
