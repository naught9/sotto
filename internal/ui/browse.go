package ui

import (
	"fmt"
	"strings"

	"github.com/naught9/sotto/internal/model"
)

type browseTab int

const (
	tabRecentlyAdded browseTab = iota
	tabArtists
	tabAlbums
	tabPlaylists
	tabSearch
	browseTabCount
)

type drillLevel struct {
	filter *listFilter
	title  string
	items  []model.BrowseItem
	cursor int
	scroll int
}

func (a *App) renderBrowse(f *frame, r rect) {
	t := a.theme
	if r.h >= 7 {
		miniH := 2
		if r.h >= 11 {
			miniH = 4
		}
		a.miniPlayer(f, rect{r.x, r.y + r.h - miniH, r.w, miniH})
		r.h -= miniH
	}
	depth := len(a.drillStack)
	search := a.globalSearch()
	field := search || a.filter != nil
	if r.h >= 3 || (!field && depth == 0 && r.h >= 2) {
		a.tabs(f, r)
		r.y++
		r.h--
		if r.h >= 5 {
			f.put(r.x, r.y, t.Dim.Render(strings.Repeat("─", r.w)))
			r.y++
			r.h--
		}
	}
	if depth > 0 && r.h >= 2 && (!field || r.h >= 3) {
		crumb := "← " + clean(a.drillStack[depth-1].title)
		if depth > 1 {
			path := "← " + clean(a.drillStack[depth-2].title) + " / " + clean(a.drillStack[depth-1].title)
			if width(path) <= r.w-10 {
				crumb = path
			}
		}
		back := "esc back"
		if a.filter != nil {
			back = ""
		}
		f.put(r.x, r.y, pair(t.Bold.Render(crumb), t.Muted.Render(back), r.w))
		f.hit(rect{r.x, r.y, r.w, 1}, clickBreadcrumb, 0)
		r.y++
		r.h--
	}
	if field && r.h > 0 {
		input, kind := &a.searchInput, clickSearch
		if a.filter != nil {
			input, kind = &a.filter.input, clickFilter
		}
		f.put(r.x, r.y, truncate(t.Bold.Render("/ ")+input.View(), r.w))
		f.hit(rect{r.x, r.y, r.w, 1}, kind, 0)
		r.y++
		r.h--
	}
	if r.h <= 0 {
		return
	}
	if r.h >= 8 {
		r.y++
		r.h--
	}
	items := a.currentBrowseItems()
	if a.browseLoading || a.browseErr != "" || len(items) == 0 {
		msg := "Nothing here yet"
		style := t.Muted
		switch {
		case a.browseLoading:
			msg = "Loading…"
			if a.backend.Name() == "music.app" && a.browseTab <= tabAlbums {
				msg = "Indexing Music.app library…"
			}
		case a.browseErr != "":
			msg = clean(a.browseErr)
			style = t.Warning
		case a.filterActive():
			switch {
			case a.filter.cancel != nil:
				msg = "Searching library…"
			case a.filter.err != "":
				msg = clean(a.filter.err)
				style = t.Warning
			default:
				msg = "No matches · esc clear"
			}
		case search && strings.TrimSpace(a.searchInput.Value()) != "":
			msg = "No matches · / edit search"
			if a.searchFocused {
				msg = "Press enter to search"
			}
		case search && a.searchFocused:
			return
		case search:
			msg = "Press / to search"
		}
		f.put(r.x, r.y, style.Render(truncate(msg, r.w)))
		return
	}

	rows, gap := 1, 0
	if r.h >= 6 && r.w >= 30 && (r.w < 60 || len(items)*2 <= r.h) {
		rows = 2
	}
	if rows == 2 && r.h >= 11 && len(items)*3-1 <= r.h {
		gap = 1
	}
	n := (r.h + gap) / (rows + gap)
	a.browseScroll = windowStart(a.browseScroll, a.browseCursor, len(items), n)
	for i := a.browseScroll; i < min(len(items), a.browseScroll+n); i++ {
		it := items[i]
		y := r.y + (i-a.browseScroll)*(rows+gap)
		selected := !a.searchFocused && i == a.browseCursor
		prefix := "  "
		style := t.Text
		if selected {
			style = t.Bold
			prefix = t.Bold.Render("▸ ")
		}
		if it.Track != nil && a.state.Track != nil && it.Track.ID != "" && it.Track.ID == a.state.Track.ID {
			prefix += t.Text.Render("♫ ")
		}
		meta := clean(it.Meta)
		if it.Collection != nil && r.w >= 24 {
			meta = joinNonEmpty("  ", meta, "›")
		}
		a.listRow(f, rect{r.x, y, r.w, rows}, prefix, style.Render(clean(it.Title)), clean(it.Subtitle), meta)
		f.hit(rect{r.x, y, r.w, rows}, clickBrowseRow, i)
	}
}

// A shared text grid keeps selection, secondary text and timing aligned in
// the queue and library. Preserve the artist inline in shallow windows.
func (a *App) listRow(f *frame, r rect, prefix, label, sub, meta string) {
	t := a.theme
	if r.h == 1 && r.w >= 41 {
		col := r.w / 2
		f.put(r.x, r.y, truncate(prefix+label, col-2))
		f.put(r.x+col, r.y, pair(t.Muted.Render(sub), t.Muted.Render(meta), r.w-col))
		return
	}
	if r.h == 1 && sub != "" && width(prefix+label+meta)+9 < r.w {
		label += t.Muted.Render(" · " + sub)
	}
	f.put(r.x, r.y, pair(prefix+label, t.Muted.Render(meta), r.w))
	if r.h > 1 && width(prefix) < r.w {
		f.put(r.x+width(prefix), r.y+1, t.Muted.Render(truncate(sub, r.w-width(prefix))))
	}
}

func (a *App) tabs(f *frame, r rect) {
	t := a.theme
	labels := []string{"Recent", "Artists", "Albums", "Playlists", "Search"}
	gap := "   "
	if r.w < width(strings.Join(labels, gap)) {
		gap = " "
	}
	if r.w < width(strings.Join(labels, gap)) {
		labels = []string{"Rec", "Art", "Alb", "Lists", "Find"}
	}
	if r.w < width(strings.Join(labels, gap)) {
		f.put(r.x, r.y, t.Bold.Render(truncate("‹ "+labels[a.browseTab]+" ›", r.w)))
		return
	}
	var line string
	for i, label := range labels {
		if i != 0 {
			line += gap
		}
		f.hit(rect{r.x + width(line), r.y, width(label), 1}, clickBrowseTab, i)
		style := t.Muted
		if browseTab(i) == a.browseTab {
			style = t.Bold.Underline(true)
		}
		line += style.Render(label)
	}
	counter := ""
	if count := len(a.currentBrowseItems()); count > 0 && !a.browseLoading && a.browseErr == "" {
		suffix := ""
		if a.filter != nil && a.filter.next > 0 {
			suffix = "+"
		}
		counter = t.Muted.Render(fmt.Sprintf("%d / %d%s", a.browseCursor+1, count, suffix))
	}
	if width(line)+width(counter)+2 > r.w {
		counter = ""
	}
	f.put(r.x, r.y, pair(line, counter, r.w))
}

func (a *App) miniPlayer(f *frame, r rect) {
	t := a.theme
	if r.h == 4 && r.w >= 32 && a.state.Track != nil {
		a.cover(f, rect{r.x, r.y + 1, 4, 2})
		f.hit(rect{r.x, r.y + 1, 4, 2}, clickMode, int(viewListening))
		r.x += 6
		r.w -= 6
	}
	y := r.y
	if r.h == 4 {
		y++ // Leave a row between the library and the mini player.
	}
	title := "Nothing playing"
	if tr := a.state.Track; tr != nil {
		title = t.Bold.Render(clean(tr.Title))
		if tr.Artist != "" {
			title += t.Muted.Render(" · " + clean(tr.Artist))
		}
	}
	if r.w >= 15 {
		f.put(r.x, y, truncate(title, r.w-11))
		a.controls(f, rect{r.x + r.w - 9, y, 9, 1}, true)
	} else {
		f.put(r.x, y, truncate(title, r.w))
	}
	f.hit(rect{r.x, y, max(0, r.w-9), 1}, clickMode, int(viewListening))
	a.timeline(f, rect{r.x, r.y + r.h - 1, r.w, 1})
}
