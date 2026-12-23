package ui

import (
	"image"
	"image/color"
	"math"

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

// A five-cell target leaves room for the volume readout even at 100%.
const buttonWidth = 5

func (a *App) graphicButton(f *frame, x, y int, idx controlIndex, focused bool) {
	key := button{control: idx, focused: focused}
	key.on = idx == ctrlShuffle && a.state.Shuffle || idx == ctrlPlayPause && a.state.Status == model.StatusPlaying
	if a.icons.cache == nil {
		a.icons.cache = make(map[button]*image.NRGBA)
	}
	img := a.icons.cache[key]
	if img == nil {
		img = key.render(a.icons.ink)
		a.icons.cache[key] = img
	}
	f.images = append(f.images, tea.Image{Image: img, X: x, Y: y, Width: buttonWidth, Height: 1})
}

// One terminal row is roughly two cells tall. Center the drawing on
// the image midpoint, independent of the font's baseline.
func (b button) render(ink color.Color) *image.NRGBA {
	const scale = 4
	img := image.NewNRGBA(image.Rect(0, 0, buttonWidth*10*scale, 20*scale))
	c := color.NRGBAModel.Convert(ink).(color.NRGBA)
	if b.control == ctrlShuffle && !b.focused && !b.on {
		c.A = 170
	}
	for j := range img.Bounds().Dy() {
		y := (float64(j) + 0.5 - float64(img.Bounds().Dy())/2) / scale
		for i := range img.Bounds().Dx() {
			x := (float64(i) + 0.5 - float64(img.Bounds().Dx())/2) / scale
			mark := b.contains(x, y)
			if b.control == ctrlShuffle && b.on && math.Hypot(x, y-7.5) < 1.25 {
				mark = true
			}
			if b.focused {
				// Invert inside a rounded focus plate.
				mark = !mark && math.Hypot(max(math.Abs(x)-17, 0), max(math.Abs(y)-6, 0)) <= 4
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
