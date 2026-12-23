package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/naught9/sotto/internal/model"
)

// Use the terminal foreground as ink; the transparent parts (including
// the cutout in the focused button) reveal the actual terminal background.
type transportIcons struct {
	native bool
	ink    color.Color
	cache  map[button]*image.NRGBA
}

type button struct {
	control controlIndex
	focused bool
	on      bool // pause instead of play, or shuffle enabled
}

func (a *App) graphicControls(f *frame, r rect) {
	// Keep all targets two rows high. Only the space between them grows.
	centers := []int{3, r.w/2 - 6, r.w / 2, r.w/2 + 6}
	selected := !a.queueFocused()
	for i, center := range centers {
		idx := controlIndex(i)
		key := button{control: idx, focused: selected && a.ctrlCursor == idx}
		key.on = idx == ctrlShuffle && a.state.Shuffle || idx == ctrlPlayPause && a.state.Status == model.StatusPlaying
		if a.icons.cache == nil {
			a.icons.cache = make(map[button]*image.NRGBA)
		}
		img := a.icons.cache[key]
		if img == nil {
			img = key.render(a.icons.ink)
			a.icons.cache[key] = img
		}
		x := r.x + center - 3
		f.images = append(f.images, tea.Image{Image: img, X: x, Y: r.y, Width: 6, Height: 2})
		f.hit(rect{x, r.y, 6, 2}, clickControl, i)
	}

	x := r.x + r.w - 6
	level := min(1.0, max(0.0, a.state.Volume))
	label := fmt.Sprintf("%3d%%", int(level*100+0.5))
	if level == 0 {
		label = "mute"
	}
	style := a.theme.Text
	if selected && a.ctrlCursor == ctrlVolume {
		style = a.theme.ActiveTab
	}
	f.put(x, r.y, style.Render(" "+label+" "))
	n := int(level*6 + 0.5)
	f.put(x, r.y+1, a.theme.Text.Render(strings.Repeat("▔", n))+a.theme.Dim.Render(strings.Repeat("▔", 6-n)))
	f.hit(rect{x, r.y, 6, 2}, clickControl, int(ctrlVolume))
}

// A 36×24 coordinate system centered on (0,0), rasterized at 4×. Equal
// padding on both axes is independent of the font's baseline or glyphs.
func (b button) render(ink color.Color) *image.NRGBA {
	const scale = 4
	img := image.NewNRGBA(image.Rect(0, 0, 36*scale, 24*scale))
	c := color.NRGBAModel.Convert(ink).(color.NRGBA)
	if b.control == ctrlShuffle && !b.focused && !b.on {
		c.A = 170
	}
	for j := range img.Bounds().Dy() {
		y := (float64(j)+0.5)/scale - 12
		for i := range img.Bounds().Dx() {
			x := (float64(i)+0.5)/scale - 18
			mark := b.contains(x, y)
			if b.control == ctrlShuffle && b.on && math.Hypot(x, y-9) < 1.35 {
				mark = true
			}
			if b.focused {
				// Invert inside a rounded focus plate.
				mark = !mark && math.Hypot(max(math.Abs(x)-11, 0), max(math.Abs(y)-7, 0)) <= 4
			}
			if mark {
				img.SetNRGBA(i, j, c)
			}
		}
	}
	return img
}

func (b button) contains(x, y float64) bool {
	switch b.control {
	case ctrlPlayPause:
		if b.on {
			return math.Abs(math.Abs(x)-3.75) <= 2 && math.Abs(y) <= 7
		}
		return x >= -5 && x <= 8-1.7*math.Abs(y)
	case ctrlPrev, ctrlNext:
		if b.control == ctrlPrev {
			x = -x
		}
		return (x >= -7 && x <= 3.5-1.6*math.Abs(y)) || (x >= 4 && x <= 6.75 && math.Abs(y) <= 6.5)
	case ctrlShuffle:
		// Mirror the two paths about the horizontal axis.
		y = math.Abs(y)
		path := min(4.5, math.Abs(x)*1.15)
		return (x >= -8 && x <= 5 && math.Abs(y-path) < 1.25) || (x >= 4 && x <= 9-1.25*math.Abs(y-4.5))
	}
	return false
}
