package ui

import (
	"image"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/naught9/sotto/internal/model"
)

func TestRexTransport(t *testing.T) {
	a := demoApp(t)
	a.Update(tea.WindowSizeMsg{Width: 103, Height: 19})
	a.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 14, CellHeight: 28})
	a.Update(tea.ForegroundColorMsg{Color: color.White})
	a.listenFocus = focusControls
	a.ctrlCursor = ctrlPlayPause
	v := a.View()
	if len(v.Images) != 5 {
		t.Fatalf("expected cover and four buttons, got %d images", len(v.Images))
	}
	lines := strings.Split(ansi.Strip(v.Content), "\n")
	for i, btn := range v.Images[1:] {
		if btn.Height != 1 || btn.Width != 5 || btn.Y+btn.Height > len(lines)-1 {
			t.Fatalf("bad button bounds for %d", i)
		}
		for y := btn.Y; y < btn.Y+btn.Height; y++ {
			if strings.TrimSpace(ansi.Cut(lines[y], btn.X, btn.X+btn.Width)) != "" {
				t.Fatalf("button %d obscures text", i)
			}
			for x := btn.X; x < btn.X+btn.Width; x++ {
				cmd := v.OnMouse(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				if cmd == nil {
					t.Fatalf("no hit for %d,%d", x, y)
				}
				h := cmd().(uiClickMsg).hit
				if h.kind != clickControl || h.index != i {
					t.Fatalf("wrong hit for %d,%d: %+v", x, y, h)
				}
			}
		}
	}
	pause := v.Images[1+ctrlPlayPause]
	if pause.Image != a.View().Images[1+ctrlPlayPause].Image {
		t.Fatal("icon rasterized again on unchanged frame")
	}
	a.state.Status = model.StatusPaused
	play := a.View().Images[1+ctrlPlayPause]
	if play.Image == pause.Image || play.X != pause.X || play.Y != pause.Y {
		t.Fatal("play/pause toggle did not update in place")
	}
	a.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks})
	if len(a.View().Images) != 1 {
		t.Fatal("expected text controls with half-block art")
	}
}

func TestPauseCenteredInFocusPlate(t *testing.T) {
	img := button{control: ctrlPlayPause, focused: true, on: true}.render(color.White)
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	// The bars are two transparent cutouts in the foreground plate.
	for _, x := range []int{w/2 - w/13, w/2 + w/13} {
		var plate, bars image.Rectangle
		for y := 0; y < h; y++ {
			pixel := image.Rect(x, y, x+1, y+1)
			if img.NRGBAAt(x, y).A > 0 {
				plate = plate.Union(pixel)
			}
		}
		for y := plate.Min.Y; y < plate.Max.Y; y++ {
			if img.NRGBAAt(x, y).A == 0 {
				bars = bars.Union(image.Rect(x, y, x+1, y+1))
			}
		}
		if bars.Dy() < h/2 || bars.Min.Y-plate.Min.Y != plate.Max.Y-bars.Max.Y {
			t.Fatalf("pause not centered: plate %v, bars %v", plate, bars)
		}
	}
	if img.NRGBAAt(w/2, h/2).A == 0 {
		t.Fatal("no gap between bars")
	}
}

func TestInlineVolume(t *testing.T) {
	a := demoApp(t)
	a.theme.foreground = color.White
	a.listenFocus = focusControls
	a.ctrlCursor = ctrlVolume
	for _, native := range []bool{false, true} {
		a.icons.native = native
		for _, w := range []int{27, 30, 34, 42} {
			for _, tc := range []struct {
				level float64
				label string
			}{
				{0, "vol: 0%"}, {.07, "vol: 7%"}, {.78, "vol: 78%"}, {1, "vol: 100%"},
			} {
				a.state.Volume = tc.level
				f := frame{lines: make([]string, 2)}
				a.controls(&f, rect{0, 0, w, 1}, false)
				line := ansi.Strip(f.lines[0])
				if width(line) != w || !strings.HasSuffix(line, tc.label) || f.lines[1] != "" {
					t.Fatalf("native=%t width=%d: expected inline %q, got %q", native, w, tc.label, line)
				}
				h := f.hits[len(f.hits)-1]
				if h.index != int(ctrlVolume) || h.x0 != w-len(tc.label) || h.x1 != w || h.y0 != 0 || h.y1 != 1 {
					t.Fatalf("wrong volume target: %+v", h)
				}
			}
		}
	}
}
