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
		if btn.Height != 2 || btn.Width != 6 || btn.Y+btn.Height > len(lines)-1 {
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
	for _, x := range []int{w/2 - w/10, w/2 + w/10} {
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
