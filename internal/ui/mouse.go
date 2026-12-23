package ui

import tea "charm.land/bubbletea/v2"

type clickKind int

const (
	clickMode clickKind = iota
	clickControl
	clickSeek
	clickQueue
	clickBrowseTab
	clickBreadcrumb
	clickSearch
	clickFilter
	clickBrowseRow
	clickHelp
)

type hitbox struct {
	x0, y0, x1, y1 int // half-open [x0, x1) x [y0, y1) in terminal cell coordinates
	kind           clickKind
	index          int
	fraction       float64 // filled in on click for clickSeek
}

func (h hitbox) contains(x, y int) bool {
	return x >= h.x0 && x < h.x1 && y >= h.y0 && y < h.y1
}

type uiClickMsg struct {
	hit hitbox
}

type uiWheelMsg struct {
	x, y int
	up   bool
}

func makeMouseHandler(hits []hitbox) func(tea.MouseMsg) tea.Cmd {
	return func(msg tea.MouseMsg) tea.Cmd {
		switch e := msg.(type) {
		case tea.MouseClickMsg:
			if e.Button != tea.MouseLeft {
				return nil
			}
			// Search in reverse so topmost/specific controls win over broader areas.
			for i := len(hits) - 1; i >= 0; i-- {
				h := hits[i]
				if !h.contains(e.X, e.Y) {
					continue
				}
				if h.kind == clickSeek {
					span := h.x1 - h.x0
					if span > 1 {
						h.fraction = float64(e.X-h.x0) / float64(span-1)
					} else {
						h.fraction = 0
					}
					if h.fraction < 0 {
						h.fraction = 0
					}
					if h.fraction > 1 {
						h.fraction = 1
					}
				}
				return func() tea.Msg {
					return uiClickMsg{hit: h}
				}
			}
		case tea.MouseWheelMsg:
			if e.Button == tea.MouseWheelUp || e.Button == tea.MouseWheelDown {
				up := e.Button == tea.MouseWheelUp
				x, y := e.X, e.Y
				return func() tea.Msg {
					return uiWheelMsg{x: x, y: y, up: up}
				}
			}
		}
		return nil
	}
}
