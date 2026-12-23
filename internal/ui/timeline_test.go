package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/naught9/sotto/internal/backend"
)

func TestTimelineFill(t *testing.T) {
	a := New(backend.NewDemo(""), "demo")
	a.state.Duration = 80 * time.Second
	for _, colors := range [][2]color.Color{{nil, nil}, {color.White, color.Black}, {color.Black, color.White}} {
		a.Update(tea.ForegroundColorMsg{Color: colors[0]})
		a.Update(tea.BackgroundColorMsg{Color: colors[1]})
		for _, tc := range []struct {
			sec           int
			filled, empty string
		}{
			{0, "", "    0:00 / 1:20     "},
			{40, "    0:40 /", " 1:20     "},
			{80, "    1:20 / 1:20     ", ""},
			{85, "    1:20 / 1:20     ", ""},
		} {
			a.state.Position = time.Duration(tc.sec) * time.Second
			f := frame{lines: make([]string, 1)}
			a.timeline(&f, rect{0, 0, 20, 1})
			want := a.theme.Played.Render(tc.filled) + a.theme.Unplayed.Render(tc.empty)
			if got := f.lines[0]; got != want {
				t.Fatalf("at %ds: got %q want %q", tc.sec, got, want)
			}
			if len(f.hits) != 1 || f.hits[0].x0 != 0 || f.hits[0].x1 != 20 {
				t.Fatalf("bar isn't fully seekable: %+v", f.hits)
			}
		}
	}
}

func TestTimelinePartialCellsAndMissingDuration(t *testing.T) {
	a := New(backend.NewDemo(""), "demo")
	a.state.Duration = 80 * time.Second
	a.state.Position = 6 * time.Second // 1.5 cells of a 20-cell bar
	f := frame{lines: make([]string, 3)}
	a.timeline(&f, rect{0, 0, 20, 1})
	a.timeline(&f, rect{0, 1, 8, 1})
	a.state.Duration = 0
	a.timeline(&f, rect{0, 2, 20, 1})
	if got := ansi.Strip(f.lines[0]); got != " ▌  0:06 / 1:20     " {
		t.Fatalf("partial fill: %q", got)
	}
	if got := ansi.Strip(f.lines[1]); width(got) != 8 || !strings.Contains(got, "0:06") {
		t.Fatalf("narrow bar: %q", got)
	}
	if got := ansi.Strip(f.lines[2]); !strings.Contains(got, "0:06 / -:--") || len(f.hits) != 2 {
		t.Fatalf("unknown duration: %q hits=%v", got, f.hits)
	}
}
