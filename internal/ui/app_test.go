package ui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/naught9/sotto/internal/backend"
)

func TestListenPaneFocusNavigation(t *testing.T) {
	b := backend.NewDemo("")
	app := New(b, "demo")
	app.width = 96
	app.height = 26
	st, _ := b.State(context.Background())
	app.state = st

	if app.listenFocus != focusQueue {
		t.Fatalf("expected initial focusQueue, got %v", app.listenFocus)
	}

	press := func(code rune) {
		m, _ := app.handleKey(tea.KeyPressMsg{Code: code})
		app = m.(*App)
	}

	// Left from queue lands on Volume control.
	press(tea.KeyLeft)
	if app.listenFocus != focusControls || app.ctrlCursor != ctrlVolume {
		t.Fatalf("expected focusControls/ctrlVolume, got %v/%v", app.listenFocus, app.ctrlCursor)
	}

	// Left 4 times walks Next -> PlayPause -> Prev -> Shuffle.
	press(tea.KeyLeft)
	press(tea.KeyLeft)
	press(tea.KeyLeft)
	press(tea.KeyLeft)
	if app.ctrlCursor != ctrlShuffle {
		t.Fatalf("expected ctrlShuffle, got %v", app.ctrlCursor)
	}

	// Right 5 times walks back to queue.
	for i := 0; i < 5; i++ {
		press(tea.KeyRight)
	}
	if app.listenFocus != focusQueue {
		t.Fatalf("expected focusQueue after moving right past Volume, got %v", app.listenFocus)
	}
}

func TestMouseHitboxes(t *testing.T) {
	b := backend.NewDemo("")
	app := New(b, "demo")
	app.width = 96
	app.height = 26
	st, _ := b.State(context.Background())
	app.state = st

	v := app.View()
	if v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected MouseModeCellMotion, got %v", v.MouseMode)
	}
	if v.OnMouse == nil {
		t.Fatal("expected OnMouse handler to be set")
	}
	// Clicking "2 Browse" on row 0 should switch to Browse mode.
	header := ansi.Strip(strings.Split(v.Content, "\n")[0])
	before, _, found := strings.Cut(header, "2 Browse")
	if !found {
		t.Fatal("missing Browse tab")
	}
	cmd := v.OnMouse(tea.MouseClickMsg{X: lipgloss.Width(before), Y: 0, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("expected clicking '2 Browse' to produce a command")
	}
	m, _ := app.Update(cmd())
	app = m.(*App)
	if app.mode != viewBrowse {
		t.Fatalf("expected viewBrowse after clicking tab, got %v", app.mode)
	}
}

func TestViewsAndImageBounds(t *testing.T) {
	b := backend.NewDemo("")
	st, err := b.State(context.Background())
	if err != nil {
		t.Fatalf("demo state: %v", err)
	}
	recent, err := b.RecentlyAdded(context.Background())
	if err != nil {
		t.Fatalf("demo recent: %v", err)
	}

	sizes := []struct{ w, h int }{
		{96, 26},
		{72, 20},
		{46, 18},
		{36, 12},
	}

	for _, sz := range sizes {
		app := New(b, "demo")
		app.width = sz.w
		app.height = sz.h
		app.state = st
		app.recentItems = recent

		// Listening view
		app.mode = viewListening
		v := app.View()
		if v.Content == "" {
			t.Fatalf("empty listening view at %dx%d", sz.w, sz.h)
		}
		lines := strings.Split(v.Content, "\n")
		if len(lines) > sz.h {
			t.Errorf("listening %dx%d overflowed height: got %d lines", sz.w, sz.h, len(lines))
		}
		for i, ln := range lines {
			if got := lipgloss.Width(ln); got > sz.w {
				t.Errorf("listening %dx%d line %d overflowed width: got %d", sz.w, sz.h, i, got)
			}
		}
		for _, img := range v.Images {
			if img.X < 0 || img.Y < 0 || img.X+img.Width > sz.w || img.Y+img.Height > sz.h {
				t.Errorf("listening %dx%d image out of bounds: (%d,%d) %dx%d", sz.w, sz.h, img.X, img.Y, img.Width, img.Height)
			}
		}

		// Browse view
		app.mode = viewBrowse
		for _, tab := range []browseTab{tabRecentlyAdded, tabArtists, tabAlbums, tabPlaylists, tabSearch} {
			app.browseTab = tab
			bv := app.View()
			blines := strings.Split(bv.Content, "\n")
			if len(blines) > sz.h {
				t.Errorf("browse tab %d %dx%d overflowed height: got %d lines", tab, sz.w, sz.h, len(blines))
			}
			for i, ln := range blines {
				if got := lipgloss.Width(ln); got > sz.w {
					t.Errorf("browse tab %d %dx%d line %d overflowed width: got %d", tab, sz.w, sz.h, i, got)
				}
			}
		}
	}
}
