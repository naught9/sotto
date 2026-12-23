package ui

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/naught9/sotto/internal/model"
)

func split(r rect) bool { return r.w >= 56 && r.h >= 9 }

func (a *App) queueFocused() bool {
	return len(a.state.Queue) > 0 && a.listenFocus == focusQueue
}

func (a *App) renderListening(f *frame, r rect) {
	if split(r) {
		gap := min(5, r.w/16)
		playerW := min((r.w-gap)/2, max(34, 2*(r.h-playerRows(r.h))))
		a.player(f, rect{r.x, r.y, playerW, r.h})
		a.queue(f, rect{r.x + playerW + gap, r.y, r.w - playerW - gap, r.h})
	} else if a.queueFocused() {
		a.queue(f, r)
	} else {
		a.player(f, r)
	}
}

func (a *App) cover(f *frame, r rect) {
	if img, key := a.currentCoverImage(); img != nil {
		f.images = append(f.images, tea.Image{Image: img, Key: key, X: r.x, Y: r.y, Width: r.w, Height: r.h, Fit: tea.FitContain})
		return
	}
	// A quiet sleeve for missing art, also used while the image is loading.
	for i := 0; i < r.h; i++ {
		line := "│" + spaces(r.w-2) + "│"
		switch i {
		case 0:
			line = "╭" + strings.Repeat("─", r.w-2) + "╮"
		case r.h - 1:
			line = "╰" + strings.Repeat("─", r.w-2) + "╯"
		case r.h / 2:
			line = "│" + spaces(r.w/2-2) + "♫ " + spaces(r.w/2-2) + "│"
		}
		f.put(r.x, r.y+i, a.theme.Dim.Render(line))
	}
}

// Includes the space between the sleeve and the title.
func playerRows(height int) int {
	// Spend the next two rows on breathing room around the bar once
	// the cover is at least five rows tall.
	return 5 + min(2, max(0, height-10))
}

func (a *App) player(f *frame, r rect) {
	t := a.theme
	// In a low, wide split put the sleeve beside the transport instead.
	if r.h >= 3 && r.h <= 10 && r.w >= 2*r.h+22 {
		a.cover(f, rect{r.x, r.y, 2 * r.h, r.h})
		r.x += 2*r.h + 2
		r.w -= 2*r.h + 2
	} else if r.h >= 8 && r.w >= 8 {
		rows := playerRows(r.h)
		artH := min(r.w/2, r.h-rows)
		r.y += (r.h - artH - rows) / 2
		a.cover(f, rect{r.x + (r.w-2*artH)/2, r.y, 2 * artH, artH})
		r.y += artH + 1
		r.h = rows - 1
	}
	y := r.y + max(0, (r.h-6)/2)
	title, sub, quality := "Nothing playing", "2 Browse your library", ""
	if tr := a.state.Track; tr != nil {
		title = clean(tr.Title)
		sub = joinNonEmpty(" · ", clean(tr.Artist), clean(tr.Album))
		quality = clean(a.state.Quality)
		if quality == "" {
			quality = clean(tr.Quality)
		}
		if _, err := strconv.Atoi(quality); err == nil {
			quality += " kbps"
		}
	}
	if r.h >= 2 {
		f.put(r.x, y, pair(t.Bold.Render(title), t.Text.Render(quality), r.w))
		y++
	}
	if r.h >= 4 {
		f.put(r.x, y, t.Muted.Render(truncate(sub, r.w)))
		y++
		if r.h >= 5 {
			y++
		}
	}
	if r.h >= 3 {
		a.timeline(f, rect{r.x, y, r.w, 1})
		y++
		if r.h >= 6 {
			y++
		}
	}
	a.controls(f, rect{r.x, y, r.w, 1}, false)
}

func (a *App) timeline(f *frame, r rect) {
	if r.w <= 0 {
		return
	}
	// Inset the visible bar and its seek target together.
	inset := min(2, max(0, (r.w-20)/4))
	r.x += inset
	r.w -= 2 * inset
	total := "-:--"
	pos := a.state.Position
	if a.state.Duration > 0 {
		total = model.FormatDuration(a.state.Duration)
		pos = min(pos, a.state.Duration)
		f.hit(r, clickSeek, 0)
	}
	elapsed := model.FormatDuration(pos)
	label := elapsed + " / " + total
	if len(label) > r.w {
		label = elapsed
	}
	if len(label) > r.w {
		label = ""
	}

	// The label is ASCII, so each byte occupies exactly one terminal cell.
	left := (r.w - len(label)) / 2
	right := left + len(label)
	line := spaces(left) + label + spaces(r.w-right)

	// Use eighth-cell steps in the margins. Over text, switch the ink
	// one character at a time rather than obscuring a digit with a block.
	units := int(a.state.Progress() * float64(r.w*8))
	fill, part := units/8, units%8
	t := a.theme
	if part != 0 && (fill < left || fill >= right) {
		edge := string([]rune(" ▏▎▍▌▋▊▉")[part])
		f.put(r.x, r.y, t.Played.Render(line[:fill])+t.Edge.Render(edge)+t.Unplayed.Render(line[fill+1:]))
		return
	}
	if part >= 4 {
		fill++
	}
	f.put(r.x, r.y, t.Played.Render(line[:fill])+t.Unplayed.Render(line[fill:]))
}

func (a *App) controls(f *frame, r rect, mini bool) {
	t := a.theme
	play := "▶"
	if a.state.Status == model.StatusPlaying {
		play = "⏸"
	}
	graphics := !mini && r.w >= 30 && r.y < a.height-1 && a.icons.native && a.theme.foreground != nil
	vol := fmt.Sprintf("%d%%", int(min(1.0, max(0.0, a.state.Volume))*100+0.5))
	// Reserve the widest label so volume changes never move the buttons.
	volSpace := len("100%")
	if r.w >= 27 {
		vol = "vol: " + vol
		volSpace = len("vol: 100%")
	} else if r.w < 14 {
		vol = "♪"
		volSpace = 1
	}
	shuffle := "⇄"
	if a.state.Shuffle && r.w >= 20 {
		shuffle += "·"
	}
	spacing := min(2, max(0, (r.w-15)/5))
	if mini || (r.w >= 26 && r.w < 32) {
		spacing = 1
	}
	pad := spaces(spacing)
	prev, next := "⏮", "⏭"
	if !mini && r.w >= 26 {
		prev, next = "▐◀", "▶▌"
		play += " "
		if a.state.Status == model.StatusPlaying {
			play = "▌▐"
		}
		shuffle = " " + shuffle + " "
	}
	transport := []string{pad + prev + pad, pad + play + pad, pad + next + pad}
	tw := width(strings.Join(transport, ""))
	if graphics {
		tw = 3 * buttonWidth
	}
	x := r.x
	draw := func(idx controlIndex, label string) {
		focused := !mini && !a.queueFocused() && idx == a.ctrlCursor
		if graphics && idx != ctrlVolume {
			a.graphicButton(f, x, r.y, idx, focused)
			f.hit(rect{x, r.y, buttonWidth, 1}, clickControl, int(idx))
			x += buttonWidth
			return
		}
		style := t.Text
		if idx == ctrlShuffle || idx == ctrlVolume {
			style = t.Muted
		}
		if idx == ctrlPlayPause || (idx == ctrlShuffle && a.state.Shuffle) {
			style = t.Bold
		}
		if focused {
			style = t.ActiveTab
		}
		w := min(width(label), r.x+r.w-x)
		if w <= 0 {
			return
		}
		f.put(x, r.y, style.Render(truncate(label, w)))
		f.hit(rect{x, r.y, w, 1}, clickControl, int(idx))
		x += w
	}
	if !mini {
		draw(ctrlShuffle, shuffle)
		x = max(x, min(r.x+(r.w-tw)/2, r.x+r.w-volSpace-tw-1))
	}
	for i, label := range transport {
		draw(ctrlPrev+controlIndex(i), label)
	}
	if !mini {
		x = max(x, r.x+r.w-width(vol))
		draw(ctrlVolume, vol)
	}
}

func (a *App) currentCoverImage() (image.Image, string) {
	if a.state.Artwork != nil {
		key := "state-art"
		if a.state.Track != nil {
			key = "art-" + a.state.Track.ID + "-" + a.state.Track.ArtworkURL
		}
		return a.state.Artwork, key
	}
	if a.state.Track != nil && a.state.Track.ArtworkURL != "" {
		if img := a.art.get(a.state.Track.ArtworkURL); img != nil {
			return img, "art-" + a.state.Track.ArtworkURL
		}
	}
	return nil, ""
}

// One list, one line per track. The playing marker stays pinned while the
// independently focused selection scrolls through upcoming songs.
func (a *App) queue(f *frame, r rect) {
	t := a.theme
	focused := a.queueFocused()
	count := len(a.state.Queue)
	var total time.Duration
	for _, tr := range a.state.Queue {
		if tr.Duration <= 0 {
			total = 0
			break
		}
		total += tr.Duration
	}
	summary := fmt.Sprintf("%d up next", count)
	if total > 0 && r.w >= 29 {
		summary += " · " + model.FormatDuration(total)
	}
	title := t.Bold.Render("Queue")
	if r.h >= 3 {
		f.put(r.x, r.y, pair(title, t.Muted.Render(summary), r.w))
		r.y++
		r.h--
		if r.h >= 6 && a.state.QueueSource != "" {
			history := ""
			if a.state.HistoryCount > 0 {
				history = fmt.Sprintf("%d of %d", a.state.HistoryCount+1, a.state.HistoryCount+1+count)
			}
			f.put(r.x, r.y, t.Muted.Render(pair(clean(a.state.QueueSource), history, r.w)))
			r.y++
			r.h--
		}
		if r.h >= 4 {
			f.put(r.x, r.y, t.Dim.Render(strings.Repeat("─", r.w)))
			r.y++
			r.h--
		}
	}
	row := func(tr model.Track, prefix, label string) {
		duration := ""
		if tr.Duration > 0 {
			duration = model.FormatDuration(tr.Duration)
		}
		a.listRow(f, rect{r.x, r.y, r.w, 1}, prefix, label, clean(tr.Artist), duration)
		r.y++
		r.h--
	}
	if tr := a.state.Track; tr != nil && r.h >= 2 {
		icon := "▶ "
		if a.state.Status != model.StatusPlaying {
			icon = "⏸ "
		}
		f.hit(rect{r.x, r.y, r.w, 1}, clickControl, int(ctrlPlayPause))
		row(*tr, t.Bold.Render(icon), t.Bold.Render(clean(tr.Title)))
	}
	if count == 0 {
		msg := "Nothing up next"
		if a.backend.Name() == "music.app" {
			msg = "No more tracks in this session"
		}
		f.put(r.x, r.y+1, t.Muted.Render(truncate(msg, r.w)))
		f.put(r.x, r.y+2, truncate(t.Text.Render("2 Browse")+" albums & playlists", r.w))
		f.hit(rect{r.x, r.y + 2, min(8, r.w), 1}, clickMode, int(viewBrowse))
		return
	}
	a.queueScroll = windowStart(a.queueScroll, a.queueCursor, count, r.h)
	end := min(count, a.queueScroll+r.h)
	for i := a.queueScroll; i < end; i++ {
		prefix := "  "
		style := t.Text
		if focused && a.queueCursor == i {
			style = t.Bold
			prefix = t.ActiveTab.Render("›") + " "
		}
		f.hit(rect{r.x, r.y, r.w, 1}, clickQueue, i)
		row(a.state.Queue[i], prefix, style.Render(clean(a.state.Queue[i].Title)))
	}
}
