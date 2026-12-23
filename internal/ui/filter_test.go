package ui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/naught9/sotto/internal/backend"
	"github.com/naught9/sotto/internal/model"
)

func pressKey(a *App, key rune) tea.Cmd {
	msg := tea.KeyPressMsg{Code: key}
	if key >= 32 && key <= 126 {
		msg.Text = string(key)
	}
	_, cmd := a.Update(msg)
	return cmd
}

func TestFilterByCategory(t *testing.T) {
	for _, tc := range []struct {
		tab         browseTab
		query, want string
	}{
		{tabRecentlyAdded, "tai deep", "Deepwater / Gauze"},
		{tabArtists, "HANA", "Hana Mori"},
		{tabAlbums, "comfort", "Hydration and Comfort - EP"},
		{tabPlaylists, "quiet f", "Quiet Focus"},
	} {
		a := demoApp(t)
		_, cmd := a.handleClick(hitbox{kind: clickBrowseTab, index: int(tc.tab)})
		if cmd != nil {
			a.Update(cmd())
		}
		a.browseCursor = 1
		pressKey(a, '/')
		for _, r := range tc.query {
			pressKey(a, r)
		}
		if got := a.currentBrowseItems(); len(got) != 1 || got[0].Title != tc.want || a.browseTab != tc.tab || a.browseCursor != 0 {
			t.Fatalf("tab %d: %q returned %v", tc.tab, tc.query, got)
		}
		pressKey(a, 'x')
		if !strings.Contains(ansi.Strip(a.View().Content), "No matches") || pressKey(a, tea.KeyEnter) != nil {
			t.Fatal("empty results should not activate an item")
		}
		pressKey(a, tea.KeyBackspace)
		if len(a.currentBrowseItems()) != 1 {
			t.Fatal("backspace didn't update results")
		}
		pressKey(a, tea.KeyEscape)
		if a.filter != nil || a.browseCursor != 1 {
			t.Fatal("escape didn't restore the unfiltered selection")
		}
	}
}

func TestNestedFiltersRestoreAndPlayOriginalTrack(t *testing.T) {
	a := demoApp(t)
	_, cmd := a.handleClick(hitbox{kind: clickBrowseTab, index: int(tabArtists)})
	a.Update(cmd())
	filter := func(query string) {
		pressKey(a, '/')
		a.Update(tea.PasteMsg{Content: query})
	}
	open := func() {
		t.Helper()
		cmd := pressKey(a, tea.KeyEnter)
		if cmd == nil {
			t.Fatal("no selection")
		}
		a.Update(cmd())
	}
	filter("hirose")
	open()
	if a.filter != nil || len(a.currentBrowseItems()) != 2 {
		t.Fatal("expected both albums for artist, without the parent filter")
	}
	filter("deep")
	open()
	filter("gauze")

	if got := a.currentBrowseItems(); len(got) != 1 || got[0].AlbumIndex != 1 {
		t.Fatalf("filtered track lost its original position: %v", got)
	}
	open()
	if a.mode != viewListening || a.state.Track.Title != "Gauze" || len(a.state.Queue) != 1 || a.state.Queue[0].Title != "Low Water" {
		t.Fatal("wrong track or album queue")
	}
	pressKey(a, '2')
	for _, query := range []string{"gauze", "deep", "hirose"} {
		if a.filter == nil || a.filter.input.Value() != query || a.filtering() {
			t.Fatalf("expected restored results for %s", query)
		}
		pressKey(a, tea.KeyEscape)
		if a.filter != nil {
			t.Fatal("filter still active")
		}
		pressKey(a, tea.KeyEscape)
	}
}

func TestFilterMouseAndGlobalSearch(t *testing.T) {
	a := demoApp(t)
	a.mode = viewBrowse
	click := func(label string) tea.Cmd {
		t.Helper()
		v := a.View()
		for y, line := range strings.Split(ansi.Strip(v.Content), "\n") {
			if before, _, ok := strings.Cut(line, label); ok {
				cmd := v.OnMouse(tea.MouseClickMsg{X: width(before), Y: y, Button: tea.MouseLeft})
				if cmd == nil {
					t.Fatalf("no target for %q", label)
				}
				_, next := a.Update(cmd())
				return next
			}
		}
		t.Fatalf("missing %s", label)
		return nil
	}
	click("/ filter")
	a.Update(tea.PasteMsg{Content: "hydration"})
	cmd := click("Hydration")
	a.Update(cmd())
	if rows := a.currentBrowseItems(); len(rows) != 1 || rows[0].Title != "Faucet" {
		t.Fatalf("wrong filtered row: %v", rows)
	}
	pressKey(a, '1')
	pressKey(a, '/')
	if !a.globalSearch() || !a.searchFocused || a.filter != nil {
		t.Fatal("Listen / should start global search")
	}
}

type pagedLibrary struct{ *backend.Demo }

func (p pagedLibrary) SearchLibrary(_ context.Context, kind, query string, offset int) ([]model.BrowseItem, int, error) {
	if kind != "library-albums" {
		return nil, 0, nil
	}
	if offset == 25 {
		return []model.BrowseItem{{Title: "page two"}}, 0, nil
	}
	return []model.BrowseItem{{Title: query}}, 25, nil
}

func TestRemoteFilterRejectsStaleResults(t *testing.T) {
	a := New(pagedLibrary{backend.NewDemo("")}, "")
	a.mode, a.browseTab = viewBrowse, tabAlbums
	pressKey(a, '/')
	a.filter.input.SetVirtualCursor(false)
	first := pressKey(a, 'a')()
	second := pressKey(a, 'b')()
	a.Update(second)
	a.Update(first)
	if items := a.currentBrowseItems(); len(items) != 1 || items[0].Title != "ab" {
		t.Fatalf("stale result replaced new search: %v", items)
	}
	a.Update(pressKey(a, tea.KeyDown)())
	if items := a.currentBrowseItems(); len(items) != 2 || items[1].Title != "page two" {
		t.Fatal("didn't follow server page offset")
	}
	pressKey(a, tea.KeyTab)
	pressKey(a, tea.KeyLeft)
	if a.filter != nil || a.browseTab != tabArtists {
		t.Fatal("filter leaked across tabs")
	}
}

func TestFilterWhileLoadingAndResizing(t *testing.T) {
	a := demoApp(t)
	_, load := a.handleClick(hitbox{kind: clickBrowseTab, index: int(tabAlbums)})
	pressKey(a, '/')
	a.Update(tea.PasteMsg{Content: "tai"})
	a.Update(load())
	if len(a.currentBrowseItems()) != 2 {
		t.Fatal("query lost while loading")
	}
	pressKey(a, tea.KeyDown)
	if a.browseCursor != 1 {
		t.Fatal("arrow did not select second match")
	}
	a.Update(tea.PasteMsg{Content: strings.Repeat("長", 35)})
	for _, size := range [][2]int{{80, 24}, {35, 12}, {18, 6}, {8, 3}, {96, 26}} {
		a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, line := range strings.Split(a.View().Content, "\n") {
			if width(line) > size[0] {
				t.Fatalf("filter overflow at %v: %q", size, ansi.Strip(line))
			}
		}
	}
}
