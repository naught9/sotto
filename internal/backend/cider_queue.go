package backend

import (
	"context"
	"fmt"

	"github.com/naught9/sotto/internal/model"
)

type ciderQueuePage struct {
	Data struct {
		Position *int
		Items    []struct {
			Track struct {
				ID, Type   string
				Attributes map[string]any
			}
		}
	}
	Meta struct{ Total int }
}

func (c *Cider) queuePage(ctx context.Context, offset, limit int) (ciderQueuePage, error) {
	var page ciderQueuePage
	path := fmt.Sprintf("/api/v2/queue?offset=%d&limit=%d", offset, limit)
	err := c.getJSON(ctx, path, &page)
	return page, err
}

// Cider includes playback history and the current song in its queue. Use the
// absolute position from the same snapshot: a song's library and catalog IDs
// can differ, and a recording can appear more than once.
func (c *Cider) fetchQueue(ctx context.Context, now map[string]any) ([]model.Track, int, error) {
	const pageSize = 200
	page, err := c.queuePage(ctx, 0, pageSize)
	if err != nil || page.Data.Position == nil {
		return c.legacyQueue(ctx, now)
	}
	pos := *page.Data.Position
	total := max(page.Meta.Total, len(page.Data.Items))
	var upcoming []model.Track
	for offset := 0; offset < total; {
		if page.Data.Position == nil || *page.Data.Position != pos || len(page.Data.Items) == 0 {
			// Do not stitch together pages from different playback positions.
			return c.legacyQueue(ctx, now)
		}
		for i, item := range page.Data.Items {
			if offset+i <= pos {
				continue
			}
			tr := parseCiderTrack(item.Track.Attributes)
			tr.ID = firstNonEmpty(tr.ID, item.Track.ID)
			tr.Kind = firstNonEmpty(tr.Kind, item.Track.Type)
			upcoming = append(upcoming, tr)
		}
		offset = max(offset+len(page.Data.Items), pos+1)
		if offset >= total {
			break
		}
		page, err = c.queuePage(ctx, offset, pageSize)
		if err != nil {
			return nil, 0, err
		}
	}
	return upcoming, max(pos, 0), nil
}

func (c *Cider) legacyQueue(ctx context.Context, now map[string]any) ([]model.Track, int, error) {
	var raw any
	if err := c.getJSON(ctx, "/api/v1/playback/queue", &raw); err != nil {
		return nil, 0, err
	}
	items := extractSlice(raw)
	tracks := make([]model.Track, 0, len(items))
	currentIdx := -1
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if attrs, ok := m["attributes"].(map[string]any); ok {
			t := parseCiderTrack(attrs)
			if t.ID == "" {
				t.ID = stringFromMap(m, "id")
			}
			if t.Kind == "" {
				t.Kind = stringFromMap(m, "type")
			}
			tracks = append(tracks, t)
		} else {
			tracks = append(tracks, parseCiderTrack(m))
		}
		if asBool(m["isPlaying"]) || asBool(m["current"]) {
			currentIdx = len(tracks) - 1
		}
	}
	if currentIdx < 0 {
		current := parseCiderTrack(now)
		params, _ := now["playParams"].(map[string]any)
		catalogID, libraryID := stringFromMap(params, "catalogId"), stringFromMap(params, "libraryId")
		for i, tr := range tracks {
			if tr.ID != "" && (tr.ID == current.ID || tr.ID == catalogID || tr.ID == libraryID) {
				currentIdx = i
				break
			}
		}
	}
	if currentIdx >= 0 && currentIdx+1 <= len(tracks) {
		return tracks[currentIdx+1:], currentIdx, nil
	}
	return tracks, 0, nil
}
