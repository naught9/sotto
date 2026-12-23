package backend

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/naught9/sotto/internal/model"
)

// LibrarySearcher is for backends whose Browse lists are only the first
// page. Search the user's library, not the global catalog.
type LibrarySearcher interface {
	SearchLibrary(ctx context.Context, kind, query string, offset int) (items []model.BrowseItem, nextOffset int, err error)
}

func (c *Cider) SearchLibrary(ctx context.Context, kind, query string, offset int) ([]model.BrowseItem, int, error) {
	params := url.Values{
		"types":  {kind},
		"term":   {strings.TrimSpace(query)},
		"limit":  {"25"},
		"offset": {strconv.Itoa(offset)},
	}
	var resp struct {
		Data struct {
			Results map[string]struct {
				Data []map[string]any
				Next string
			}
		}
	}
	if err := c.amapi(ctx, "/v1/me/library/search?"+params.Encode(), &resp); err != nil {
		return nil, 0, err
	}
	page := resp.Data.Results[kind]
	// The API may skip unavailable records (e.g. 23 results but the next
	// page starts at offset 25). Follow the cursor, not the result count.
	next := nextOffset(page.Next, offset)
	return parseAMAPIItems(page.Data), next, nil
}

func nextOffset(next string, current int) int {
	if u, err := url.Parse(next); err == nil {
		if n, err := strconv.Atoi(u.Query().Get("offset")); err == nil && n > current {
			return n
		}
	}
	return 0
}
