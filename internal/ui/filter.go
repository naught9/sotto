package ui

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/naught9/sotto/internal/backend"
	"github.com/naught9/sotto/internal/model"
)

// Each open list owns its filter. A drill level retains the parent results
// so Back restores the exact row without requesting a search again.
type listFilter struct {
	input          textinput.Model
	cursor, scroll int // unfiltered position
	items          []model.BrowseItem
	kind           string // remote library type, empty for local lists
	cancel         context.CancelFunc
	next           int
	err            string
}

type filterMsg struct {
	filter *listFilter
	ctx    context.Context
	items  []model.BrowseItem
	next   int
	err    error
}

func (f *listFilter) stop() {
	if f != nil && f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
}

func (a *App) filtering() bool { return a.filter != nil && a.filter.input.Focused() }

func (a *App) filterActive() bool {
	return a.filter != nil && strings.TrimSpace(a.filter.input.Value()) != ""
}

func (a *App) globalSearch() bool { return a.browseTab == tabSearch && len(a.drillStack) == 0 }

func (a *App) focusFilter() tea.Cmd {
	if a.filter == nil {
		f := &listFilter{input: newSearchInput(), cursor: a.browseCursor, scroll: a.browseScroll}
		f.input.SetWidth(max(1, a.body().w-3))
		f.input.Placeholder = "Filter this list…"
		if len(a.drillStack) == 0 {
			switch a.browseTab {
			case tabArtists:
				f.input.Placeholder = "Filter artists…"
				f.kind = "library-artists"
			case tabAlbums:
				f.input.Placeholder = "Filter albums by title or artist…"
				f.kind = "library-albums"
			case tabPlaylists:
				f.input.Placeholder = "Filter playlists…"
				f.kind = "library-playlists"
			case tabRecentlyAdded:
				f.input.Placeholder = "Filter recently added…"
			}
			if _, ok := a.backend.(backend.LibrarySearcher); !ok {
				f.kind = ""
			}
		}
		a.filter = f
	}
	return a.filter.input.Focus()
}

func (a *App) clearFilter() {
	f := a.filter
	f.stop()
	a.filter = nil
	a.browseCursor, a.browseScroll = f.cursor, f.scroll
}

func (a *App) updateFilter(msg tea.Msg) tea.Cmd {
	f := a.filter
	before := f.input.Value()
	var cmd tea.Cmd
	f.input, cmd = f.input.Update(msg)
	if f.input.Value() == before {
		return cmd
	}
	f.stop()
	f.items, f.next, f.err = nil, 0, ""
	if !a.filterActive() {
		a.browseCursor, a.browseScroll = f.cursor, f.scroll
		return cmd
	}
	a.browseCursor, a.browseScroll = 0, 0
	if f.kind != "" {
		return tea.Batch(cmd, a.fetchMatches())
	}
	a.filterLocal()
	return cmd
}

func (a *App) filterLocal() {
	f := a.filter
	terms := strings.Fields(strings.ToLower(f.input.Value()))
	f.items = nil
	for _, it := range a.unfilteredItems() {
		text := it.Title
		switch {
		case it.Album != nil && it.Track != nil:
			// The album name is repeated on every row, not part of the title.
			text += " " + it.Track.Artist
		case it.Collection == nil || strings.Contains(it.Collection.Kind, "album"):
			text += " " + it.Subtitle
		}
		text = strings.ToLower(text)
		match := true
		for _, term := range terms {
			if !strings.Contains(text, term) {
				match = false
				break
			}
		}
		if match {
			f.items = append(f.items, it)
		}
	}
}

// Debounce typing, but load subsequent pages immediately on navigation.
// A canceled response must not replace a newer query, even after A → B → A.
func (a *App) fetchMatches() tea.Cmd {
	f := a.filter
	searcher := a.backend.(backend.LibrarySearcher)
	query, offset := f.input.Value(), f.next
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	return func() tea.Msg {
		if offset == 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(200 * time.Millisecond):
			}
		}
		req, done := context.WithTimeout(ctx, 10*time.Second)
		defer done()
		items, next, err := searcher.SearchLibrary(req, f.kind, query, offset)
		return filterMsg{filter: f, ctx: ctx, items: items, next: next, err: err}
	}
}

func (a *App) moveBrowse(delta int) tea.Cmd {
	n := len(a.currentBrowseItems())
	a.browseCursor = max(0, min(a.browseCursor+delta, n-1))
	if f := a.filter; delta > 0 && f != nil && f.next > 0 && f.cancel == nil && a.browseCursor >= n-3 {
		f.err = ""
		return a.fetchMatches()
	}
	return nil
}

func (a *App) filterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		a.clearFilter()
	case "up":
		return a, a.moveBrowse(-1)
	case "down":
		return a, a.moveBrowse(1)
	case "enter":
		return a.selectItem(a.browseCursor, false)
	case "tab":
		a.filter.input.Blur()
		if !a.filterActive() {
			a.filter = nil
		}
	default:
		return a, a.updateFilter(msg)
	}
	return a, nil
}
