package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/naught9/sotto/internal/model"
)

type rect struct{ x, y, w, h int }

// All coordinates are absolute terminal cells. Paint left to right on each
// line so text, native images and mouse targets share the same geometry.
type frame struct {
	lines  []string
	hits   []hitbox
	images []tea.Image
}

func (f *frame) put(x, y int, s string) {
	if y < 0 || y >= len(f.lines) {
		return
	}
	f.lines[y] += spaces(x-width(f.lines[y])) + s
}

func (f *frame) hit(r rect, kind clickKind, index int) {
	if r.w > 0 && r.h > 0 {
		f.hits = append(f.hits, hitbox{x0: r.x, y0: r.y, x1: r.x + r.w, y1: r.y + r.h, kind: kind, index: index})
	}
}

func width(s string) int  { return ansi.StringWidth(s) }
func spaces(n int) string { return strings.Repeat(" ", max(0, n)) }

// Keep the right label intact or omit it; never sacrifice the whole title.
func pair(left, right string, w int) string {
	if right == "" || width(right)+2+min(10, width(left)) > w {
		return truncate(left, w)
	}
	left = truncate(left, w-width(right)-2)
	return left + spaces(w-width(left)-width(right)) + right
}

func clean(s string) string {
	return strings.Join(strings.Fields(ansi.Strip(s)), " ")
}

func windowStart(start, cursor, count, capacity int) int {
	start = min(start, max(0, count-capacity), cursor)
	return max(0, start, cursor-capacity+1)
}

func (a *App) body() rect {
	w, h := max(1, a.width), max(1, a.height)
	margin := min(2, w/25)
	x := max(margin, (w-120)/2)
	y := 1
	if h >= 9 {
		h-- // shortcut row
	}
	if h >= 15 {
		// Breathing room around content.
		y++
		h--
	}
	return rect{x, y, w - 2*x, h - y}
}

func (a *App) View() tea.View {
	f := frame{lines: make([]string, max(1, a.height))}
	r := a.body()
	a.header(&f, r)
	if r.h > 0 {
		switch {
		case a.help:
			a.renderHelp(&f, r)
		case a.mode == viewListening:
			a.renderListening(&f, r)
		default:
			a.renderBrowse(&f, r)
		}
	}
	if a.height >= 9 {
		a.footer(&f, r)
	}
	v := tea.NewView(strings.Join(f.lines, "\n"))
	v.AltScreen = true
	v.WindowTitle = "sotto"
	v.Images = f.images
	v.MouseMode = tea.MouseModeCellMotion
	v.OnMouse = makeMouseHandler(f.hits)
	return v
}

func (a *App) header(f *frame, r rect) {
	t := a.theme
	labels := []string{" 1 Listen ", " 2 Browse "}
	if r.w < 20 {
		labels = []string{" Listen ", " Browse "}
	}
	if r.w < 16 {
		labels = []string{" 1 ", " 2 "}
	}
	var left string
	for i, label := range labels {
		style := t.Muted
		if a.mode == viewMode(i) {
			style = t.ActiveTab
		}
		f.hit(rect{r.x + width(left), 0, min(width(label), r.w-width(left)), 1}, clickMode, i)
		left += style.Render(label)
	}
	status := a.backend.Name()
	if a.notice != "" {
		status = clean(a.notice)
	}
	right := t.Muted.Render(status)
	room := r.w - width(left) - 2
	if a.statusErr != "" {
		right = t.Warning.Render(truncate("! "+clean(a.statusErr), room))
		if a.errorInFooter(r) {
			right = t.Warning.Render("!")
		}
	} else {
		state := t.Muted.Render("Stopped")
		switch a.state.Status {
		case model.StatusPlaying:
			state = t.Text.Render("● Playing")
		case model.StatusPaused:
			state = t.Text.Render("⏸ Paused")
		}
		if width(state)+3+width(right) <= room {
			right = state + t.Dim.Render(" · ") + right
		} else if width(right) > room {
			right = t.Muted.Render(a.backend.Name())
		}
	}
	f.put(r.x, 0, pair(left, right, r.w))
}

func (a *App) errorInFooter(r rect) bool {
	// Two ten-cell tabs, a gap, and the error marker.
	return a.height >= 9 && a.statusErr != "" && width(a.statusErr)+24 > r.w
}

type hint struct{ key, action string }

func (a *App) footer(f *frame, r rect) {
	t := a.theme
	y := a.height - 1
	if a.errorInFooter(r) {
		f.put(r.x, y, t.Warning.Render(truncate("! "+clean(a.statusErr), r.w)))
		return
	}
	if a.starting && a.mode == viewBrowse && !a.help {
		f.put(r.x, y, t.Bold.Render(truncate("Starting playback…", r.w)))
		return
	}
	play := "play"
	if a.state.Status == model.StatusPlaying {
		play = "pause"
	}
	keys := []hint{{"space", play}}
	switch {
	case a.help:
		keys = []hint{{"esc", "close"}, {"↑↓", "scroll"}}
	case a.searchFocused:
		keys = []hint{{"enter", "search"}, {"esc", "cancel"}}
	case a.mode == viewBrowse:
		action := "open"
		if items := a.currentBrowseItems(); a.browseCursor < len(items) && items[a.browseCursor].Track != nil {
			action = "play"
		}
		if a.filter != nil && a.filter.err != "" && len(a.filter.items) > 0 {
			f.put(r.x, y, t.Warning.Render(truncate("↓ retry · "+clean(a.filter.err), r.w)))
			return
		}
		if a.filtering() {
			keys = []hint{{"enter", action}, {"esc", "clear"}, {"↑↓", "select"}, {"tab", "results"}}
			break
		}
		search := "filter"
		if a.globalSearch() {
			search = "search"
		}
		keys = []hint{{"/", search}, {"enter", action}}
		if a.filter != nil {
			keys = append(keys, hint{"esc", "clear"})
		} else if len(a.drillStack) > 0 {
			keys = append(keys, hint{"esc", "back"})
		}
		keys = append(keys, hint{"←→", "tabs"}, hint{"↑↓", "select"})
		if action == "open" {
			keys = append(keys, hint{"P", "play"})
		}
	case a.queueFocused():
		back := "←"
		if !split(r) {
			back = "u"
		}
		keys = append(keys, hint{back, "player"}, hint{"↑↓", "select"}, hint{"enter", "play"}, hint{"/", "search"}, hint{"[ ]", "seek"})
	default:
		if len(a.state.Queue) > 0 {
			keys = append(keys, hint{"u", "queue"})
		}
		if a.ctrlCursor == ctrlVolume {
			mute := "mute"
			if a.state.Volume == 0 {
				mute = "unmute"
			}
			keys = append(keys, hint{"↑↓", "volume"}, hint{"enter", mute})
		}
		keys = append(keys, hint{"←→", "controls"}, hint{"[ ]", "seek"}, hint{"/", "search"}, hint{"- +", "volume"})
	}
	right := ""
	if !a.searchFocused && !a.filtering() && !a.help && r.w >= 15 {
		right = t.Text.Render("?") + t.Muted.Render(" keys")
		f.hit(rect{r.x + r.w - width(right), y, width(right), 1}, clickHelp, 0)
	}
	var left string
	for _, key := range keys {
		label := t.Text.Render(key.key) + " " + t.Muted.Render(key.action)
		if left != "" {
			label = "   " + label
		}
		if width(left+label)+width(right)+2 <= r.w {
			if key.key == "/" && key.action == "filter" {
				f.hit(rect{r.x + width(left), y, width(label), 1}, clickFilter, 0)
			}
			left += label
		}
	}
	f.put(r.x, y, pair(left, right, r.w))
}

var shortcuts = []hint{
	{"1 / 2", "Listen / Browse"}, {"tab", "Switch view"}, {"/", "Filter list · Search from Listen"}, {"space", "Play or pause"},
	{"p / n", "Previous / next"}, {"[ / ]", "Seek 5s in Listen"}, {"s", "Shuffle"}, {"- / +", "Change volume"},
	{"u", "Queue / player in Listen"}, {"← →  h l", "Controls or library tabs"}, {"↑ ↓  k j", "Select or adjust volume"},
	{"enter", "Open, play or activate"}, {"P", "Play selection in Browse"}, {"esc / ⌫", "Back in Browse"},
	{"r", "Refresh"}, {"q", "Quit"},
}

func (a *App) renderHelp(f *frame, r rect) {
	n := max(1, r.h-2)
	a.helpScroll = min(a.helpScroll, max(0, len(shortcuts)-n))
	x := r.x + max(0, (r.w-48)/2)
	w := min(48, r.w)
	if r.h >= 3 {
		title := a.theme.Bold.Render("Keyboard shortcuts")
		f.put(x, r.y, pair(title, a.theme.Muted.Render("esc close"), w))
		r.y += 2
	}
	for i, key := range shortcuts[a.helpScroll:min(len(shortcuts), a.helpScroll+n)] {
		f.put(x, r.y+i, truncate(a.theme.Bold.Render(fmt.Sprintf("%-10s", key.key))+key.action, w))
	}
}
