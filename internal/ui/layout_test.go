package ui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/naught9/sotto/internal/backend"
	"github.com/naught9/sotto/internal/model"
)

func demoApp(t *testing.T) *App {
	t.Helper()
	b := backend.NewDemo("")
	a := New(b, "demo")
	a.state, _ = b.State(context.Background())
	a.recentItems, _ = b.RecentlyAdded(context.Background())
	return a
}

func TestLayoutExtremes(t *testing.T) {
	a := demoApp(t)
	a.state.Track.Title = "Water\n夜明け 🌱 " + strings.Repeat("雨", 50)
	a.state.Track.Quality = "Unknown"
	a.state.Quality = strings.Repeat("x", 50)
	a.recentItems[0].Title = a.state.Track.Title
	a.recentItems[0].Meta = strings.Repeat("2026", 50)
	for _, w := range []int{1, 4, 8, 12, 14, 15, 17, 20, 25, 29, 35, 39, 44, 51, 59, 60, 69, 80, 100, 160} {
		for _, h := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 15, 16, 18, 23, 30, 50} {
			a.Update(tea.WindowSizeMsg{Width: w, Height: h})
			for i := 0; i < 6; i++ {
				a.help = i == 5
				a.mode = viewListening
				a.listenFocus = focusControls
				a.browseTab = tabRecentlyAdded
				if i == 1 {
					a.listenFocus = focusQueue
				}
				if i == 2 || i == 3 {
					a.mode = viewBrowse
				}
				if i == 3 {
					a.browseTab = tabSearch
				}
				art := a.state.Artwork
				url := a.state.Track.ArtworkURL
				if i == 4 {
					a.state.Artwork = nil
					a.state.Track.ArtworkURL = ""
				}
				v := a.View()
				a.state.Artwork = art
				a.state.Track.ArtworkURL = url
				lines := strings.Split(v.Content, "\n")
				if len(lines) != h {
					t.Fatalf("%dx%d case %d: height %d", w, h, i, len(lines))
				}
				for _, ln := range lines {
					if width(ln) > w {
						t.Fatalf("%dx%d case %d: width %d %q", w, h, i, width(ln), ansi.Strip(ln))
					}
				}
				for _, img := range v.Images {
					if img.X < 0 || img.Y < 0 || img.X+img.Width > w || img.Y+img.Height > h {
						t.Fatalf("%dx%d image overflow", w, h)
					}
					for y := img.Y; y < img.Y+img.Height; y++ {
						if strings.TrimSpace(ansi.Cut(ansi.Strip(lines[y]), img.X, img.X+img.Width)) != "" {
							t.Fatalf("%dx%d: image covers text", w, h)
						}
					}
				}
			}
		}
	}
}

func TestDenseQueueScrollAndFocus(t *testing.T) {
	a := demoApp(t)
	for i := range 45 {
		a.state.Queue = append(a.state.Queue, model.Track{Title: fmt.Sprintf("Song %02d", i), ArtworkURL: "demo://navy"})
	}
	a.queueCursor = len(a.state.Queue) - 1
	v := a.View()
	if len(v.Images) != 1 || !strings.Contains(ansi.Strip(v.Content), "› Song 44") {
		t.Fatal("queue selection not visible or thumbnail rendered")
	}
	check := func(v tea.View) {
		for y, line := range strings.Split(ansi.Strip(v.Content), "\n") {
			if before, _, ok := strings.Cut(line, "Song 44"); ok {
				cmd := v.OnMouse(tea.MouseClickMsg{X: width(before), Y: y, Button: tea.MouseLeft})
				if cmd == nil || cmd().(uiClickMsg).hit.index != a.queueCursor {
					t.Fatal("scrolled queue mouse target")
				}
				return
			}
		}
		t.Fatal("missing last track")
	}
	check(v)
	a.Update(tea.WindowSizeMsg{Width: 32, Height: 10})
	if len(a.View().Images) != 1 {
		t.Fatal("expected compact player")
	}
	a.handleKey(tea.KeyPressMsg{Code: 'u'})
	check(a.View())
	a.handleKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if a.listenFocus != focusControls {
		t.Fatal("did not return to player")
	}
}

func TestSelectAlbumTrack(t *testing.T) {
	for _, mouse := range []bool{false, true} {
		a := demoApp(t)
		a.mode = viewBrowse
		_, cmd := a.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		a.Update(cmd())
		if mouse {
			for y, line := range strings.Split(ansi.Strip(a.View().Content), "\n") {
				if before, _, ok := strings.Cut(line, "Gauze"); ok && !strings.Contains(line, "Deepwater") {
					click := a.View().OnMouse(tea.MouseClickMsg{X: width(before), Y: y, Button: tea.MouseLeft})
					_, cmd = a.Update(click())
					break
				}
			}
		} else {
			a.handleKey(tea.KeyPressMsg{Code: tea.KeyDown})
			_, cmd = a.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		a.Update(cmd())
		if a.mode != viewListening || a.state.Track.Title != "Gauze" || len(a.state.Queue) != 1 || a.state.Queue[0].Title != "Low Water" {
			t.Fatalf("mouse=%v: wrong album context: %+v", mouse, a.state)
		}
		_, cmd = a.handleKey(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		a.Update(cmd())
		if a.state.Status != model.StatusPaused {
			t.Fatal("space did not pause")
		}
	}
}

func TestSeekTargets(t *testing.T) {
	a := demoApp(t)
	for _, mode := range []viewMode{viewListening, viewBrowse} {
		a.mode = mode
		v := a.View()
		var fractions []float64
		for y := range a.height {
			for x := range a.width {
				cmd := v.OnMouse(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				if cmd != nil {
					h := cmd().(uiClickMsg).hit
					if h.kind == clickSeek {
						fractions = append(fractions, h.fraction)
					}
				}
			}
		}
		if len(fractions) < 2 || fractions[0] != 0 || fractions[len(fractions)-1] != 1 {
			t.Fatalf("mode %d seek bounds %v", mode, fractions)
		}
	}
}
