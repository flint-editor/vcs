package main

// A small immediate-mode kit over flint's pictures (section 12a): each frame is drawn whole, and what
// can be clicked is recorded as hit rectangles with an action string the click handler reads.

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flint-editor/extension-protocol/go/flintext"
)

// colors: the theme's names, and a few blends that read on dark and light themes alike
const (
	cFg     = flintext.ColorFg
	cMuted  = flintext.ColorMuted
	cBg     = flintext.ColorBg
	cPanel  = flintext.ColorPanel
	cBorder = flintext.ColorBorder
	cAccent = flintext.ColorAccent
	cOK     = flintext.ColorSuccess
	cWarn   = flintext.ColorWarning
	cErr    = flintext.ColorError
)

var (
	cActive  = flintext.Color("#8f9df52e") // a chosen row or button: the accent, faint
	cActiveB = flintext.Color("#8f9df59a") //   its outline
	cChip    = flintext.Color("#8080802b") // chips, badges, quiet buttons
	cStripe  = flintext.Color("#80808016") // a table's every other row, a block of code
	cHover   = flintext.Color("#80808022")
	cDanger  = flintext.Color("#e5919022") // a failed log row
	cDim     = flintext.Color("#80808099") // text quieter than muted (anonymous volumes, dashes)
	cShade   = flintext.Color("#00000018") // the side panes' ground over the page's
)

type hit struct {
	x, y, w, h float64
	act        string
	tip        string
}

type ui struct {
	p              *flintext.Picture
	m              flintext.Metrics
	hits           []hit
	mx             float64 // the pointer, for hover grounds
	my             float64
	focus          string // the input with the keyboard
	inputs         map[string]string
	clipOn         bool // hits are cut to the clip rectangle
	spun           bool // a spinner was drawn: the frame is drawn again shortly
	cx, cy, cw, ch float64
}

// clip: shapes and hits after it stay inside the rectangle, until unclip
func (u *ui) clip(x, y, w, h float64) {
	u.p.Clip(x, y, w, h)
	u.clipOn, u.cx, u.cy, u.cw, u.ch = true, x, y, w, h
}

func (u *ui) unclip() {
	u.p.Unclip()
	u.clipOn = false
}

func newUI(m flintext.Metrics, mx, my float64, focus string, inputs map[string]string) *ui {
	return &ui{p: &flintext.Picture{}, m: m, mx: mx, my: my, focus: focus, inputs: inputs}
}

// rrect: a filled rounded rectangle. flint rasterizes a shape over its whole box, which for a card
// or a log box is most of a frame's time; a large one is drawn as plain rectangles (which flint
// fills directly) and a disc in each corner; for a translucent color a quarter disc, the pieces
// side by side so the color is laid once everywhere
func (u *ui) rrect(x, y, w, h, r float64, c flintext.Color) {
	if r < 1 || w*h < 6000 || w < 2*r+2 || h < 2*r+2 {
		u.p.RRect(x, y, w, h, r, c)
		return
	}
	x1, y1 := math.Round(x+w), math.Round(y+h)
	x, y, r = math.Round(x), math.Round(y), math.Round(r)
	u.p.Rect(x+r, y, x1-x-2*r, y1-y, c)
	u.p.Rect(x, y+r, r, y1-y-2*r, c)
	u.p.Rect(x1-r, y+r, r, y1-y-2*r, c)
	if opaque(c) {
		// whole discs: a quarter's straight sides are smoothed where the interface's zoom puts
		// them between pixels, and what is under the card shows through the seam as a tick
		u.p.Circle(x+r, y+r, r, c)
		u.p.Circle(x1-r, y+r, r, c)
		u.p.Circle(x1-r, y1-r, r, c)
		u.p.Circle(x+r, y1-r, r, c)
		return
	}
	u.p.Pie(x+r, y+r, r, 270, 360, c)
	u.p.Pie(x1-r, y+r, r, 0, 90, c)
	u.p.Pie(x1-r, y1-r, r, 90, 180, c)
	u.p.Pie(x+r, y1-r, r, 180, 270, c)
}

// opaque: a theme color's name, or #rrggbb with no alpha or a full one
func opaque(c flintext.Color) bool {
	s := string(c)
	return len(s) == 0 || s[0] != '#' || len(s) != 9 || s[7:] == "ff"
}

func (u *ui) hit(x, y, w, h float64, act string) {
	if act == "" {
		return
	}
	if u.clipOn {
		x0, y0 := maxf(x, u.cx), maxf(y, u.cy)
		x1, y1 := minf(x+w, u.cx+u.cw), minf(y+h, u.cy+u.ch)
		if x1 <= x0 || y1 <= y0 {
			return
		}
		x, y, w, h = x0, y0, x1-x0, y1-y0
	}
	u.hits = append(u.hits, hit{x, y, w, h, act, ""})
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func (u *ui) over(x, y, w, h float64) bool {
	if u.clipOn && !(u.mx >= u.cx && u.mx < u.cx+u.cw && u.my >= u.cy && u.my < u.cy+u.ch) {
		return false
	}
	return u.mx >= x && u.mx < x+w && u.my >= y && u.my < y+h
}

// find: the action under a point, the last drawn (topmost) first
func findHit(hits []hit, x, y float64) string {
	for i := len(hits) - 1; i >= 0; i-- {
		h := hits[i]
		if x >= h.x && x < h.x+h.w && y >= h.y && y < h.y+h.h {
			return h.act
		}
	}
	return ""
}

func (u *ui) metric(size string) flintext.Metric {
	switch size {
	case flintext.Small:
		return u.m.Small
	case flintext.Large:
		return u.m.Large
	case flintext.Mono:
		return u.m.Mono
	}
	return u.m.Normal
}

// textW: a text's width (the interface font is monospaced; wide characters count twice, rare here)
func (u *ui) textW(size, s string) float64 {
	return float64(utf8.RuneCountInString(s)) * u.metric(size).Advance
}

// fit: s cut to maxw with an ellipsis
func (u *ui) fit(size, s string, maxw float64) string {
	adv := u.metric(size).Advance
	if adv <= 0 || maxw <= 0 {
		return ""
	}
	n := int(maxw / adv)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	if n <= 1 {
		return ""
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// text at x, vertically centred in [y, y+h); maxw 0 is no limit; returns its width
func (u *ui) text(x, y, h float64, size string, c flintext.Color, s string, maxw float64) float64 {
	if maxw > 0 {
		s = u.fit(size, s, maxw)
	}
	if s == "" {
		return 0
	}
	lh := u.metric(size).LineHeight
	u.p.Text(x, y+(h-lh)/2, size, flintext.Left, c, s)
	return u.textW(size, s)
}

func (u *ui) textR(right, y, h float64, size string, c flintext.Color, s string) float64 {
	lh := u.metric(size).LineHeight
	u.p.Text(right, y+(h-lh)/2, size, flintext.Right, c, s)
	return u.textW(size, s)
}

func (u *ui) icon(name string, x, y, size float64, c flintext.Color) {
	s := size / 24
	w := 1.8 * s * 24 / 16 // a 16 px icon draws a 1.8 px stroke, as the mocks
	if w < 1.2 {
		w = 1.2
	}
	for _, poly := range iconPolys(name) {
		pts := make([][2]float64, len(poly))
		for i, p := range poly {
			pts[i] = [2]float64{x + p[0]*s, y + p[1]*s}
		}
		u.p.Poly(w, c, pts)
	}
}

// iconBtn: a 28 px square button with an icon, a hover ground, its action
func (u *ui) iconBtn(x, y float64, name string, c flintext.Color, act string) {
	const s = 28
	if act != "" && u.over(x, y, s, s) {
		u.rrect(x, y, s, s, 6, cHover)
	}
	u.icon(name, x+6, y+6, 16, c)
	u.hit(x, y, s, s, act)
}

// tbtn: a labelled button; returns its width
func (u *ui) tbtn(x, y float64, icon, label string, primary, danger bool, act string) float64 {
	w := 12 + 14 + 7 + u.textW(flintext.Small, label) + 12
	bg, bd, fg := cChip, cBorder, cFg
	if primary {
		bg, bd = cActive, cActiveB
	}
	if danger {
		fg = cErr
	}
	if u.over(x, y, w, 30) {
		bg = cHover
		if primary {
			bg = cActiveB
		}
	}
	u.rrect(x, y, w, 30, 6, bd)
	u.rrect(x+1, y+1, w-2, 28, 5, cBg)
	u.rrect(x+1, y+1, w-2, 28, 5, bg)
	u.icon(icon, x+12, y+8, 14, fg)
	u.text(x+12+14+7, y, 30, flintext.Small, fg, label, 0)
	u.hit(x, y, w, 30, act)
	return w
}

func (u *ui) tbtnW(icon, label string) float64 {
	return 12 + 14 + 7 + u.textW(flintext.Small, label) + 12
}

// chip: a small rounded label; returns its width
func (u *ui) chip(x, y float64, text string, c flintext.Color) float64 {
	w := u.textW(flintext.Small, text) + 14
	u.rrect(x, y, w, 20, 4, cChip)
	u.text(x+7, y, 20, flintext.Small, c, text, 0)
	return w
}

// spinner: an arc going round a faint ring while something loads
func (u *ui) spinner(x, y, size float64) {
	u.spun = true
	r := size / 2
	cx, cy := x+r, y+r
	u.p.Ring(cx, cy, r-1, 1.6, cChip)
	a0 := float64(time.Now().UnixMilli()%900) / 900 * 2 * math.Pi
	pts := make([][2]float64, 0, 9)
	for i := 0; i <= 8; i++ {
		a := a0 + float64(i)/8*math.Pi*0.6
		pts = append(pts, [2]float64{cx + (r-1)*math.Cos(a), cy + (r-1)*math.Sin(a)})
	}
	u.p.Poly(1.8, cAccent, pts)
}

// loading: a spinner and what is loading; returns the width
func (u *ui) loading(x, y, h float64, label string) float64 {
	u.spinner(x, y+(h-14)/2, 14)
	return 22 + u.text(x+22, y, h, flintext.Small, cMuted, label, 0)
}

func (u *ui) dot(x, y float64, c flintext.Color) { u.p.Circle(x+4, y+4, 4, c) }

// searchbox: an input the keyboard types into once it is clicked
func (u *ui) searchbox(x, y, w float64, id, placeholder string) {
	focused := u.focus == id
	bd := cBorder
	if focused {
		bd = cActiveB
	}
	u.rrect(x, y, w, 30, 6, bd)
	u.rrect(x+1, y+1, w-2, 28, 5, cBg)
	u.icon("search", x+10, y+8, 14, cMuted)
	val := u.inputs[id]
	tx := x + 10 + 14 + 8
	maxw := w - (tx - x) - 26
	if val == "" {
		u.text(tx, y, 30, flintext.Small, cMuted, placeholder, maxw)
	} else {
		// the end of a long value shows
		adv := u.metric(flintext.Small).Advance
		shown := val
		if adv > 0 {
			if n := int(maxw / adv); utf8.RuneCountInString(val) > n && n > 1 {
				r := []rune(val)
				shown = "…" + string(r[len(r)-n+1:])
			}
		}
		tw := u.text(tx, y, 30, flintext.Small, cFg, shown, 0)
		if focused {
			u.p.Rect(tx+tw+1, y+8, 1.5, 14, cAccent)
		}
		u.iconBtnSmall(x+w-24, y+7, "x", "clear:"+id)
	}
	if focused && val == "" {
		u.p.Rect(tx, y+8, 1.5, 14, cAccent)
	}
	u.hit(x, y, w-26, 30, "focus:"+id)
}

func (u *ui) iconBtnSmall(x, y float64, name, act string) {
	if u.over(x, y, 16, 16) {
		u.rrect(x-2, y-2, 20, 20, 4, cHover)
	}
	u.icon(name, x+2, y+2, 12, cMuted)
	u.hit(x-2, y-2, 20, 20, act)
}

// segmented: buttons of which one is chosen; returns its width
func (u *ui) segmented(x, y float64, items []string, on, prefix string) float64 {
	w := 4.0
	for _, it := range items {
		w += u.textW(flintext.Small, it) + 20 + 2
	}
	u.rrect(x, y, w, 30, 7, cBorder)
	u.rrect(x+1, y+1, w-2, 28, 6, cBg)
	bx := x + 2
	for _, it := range items {
		bw := u.textW(flintext.Small, it) + 20
		c := cMuted
		if it == on {
			u.rrect(bx, y+2, bw, 26, 5, cActive)
			c = cFg
		} else if u.over(bx, y+2, bw, 26) {
			u.rrect(bx, y+2, bw, 26, 5, cHover)
		}
		u.text(bx+10, y+2, 26, flintext.Small, c, it, 0)
		u.hit(bx, y+2, bw, 26, prefix+it)
		bx += bw + 2
	}
	return w
}

func (u *ui) segW(items []string) float64 {
	w := 4.0
	for _, it := range items {
		w += u.textW(flintext.Small, it) + 20 + 2
	}
	return w
}

// badge: a count in a pill, right-aligned at right; returns its width
func (u *ui) badge(right, y, h float64, text string) float64 {
	w := u.textW(flintext.Small, text) + 14
	u.rrect(right-w, y+(h-18)/2, w, 18, 9, cChip)
	u.text(right-w+7, y, h, flintext.Small, cMuted, text, 0)
	return w
}

func (u *ui) hline(x, y, w float64) { u.p.Rect(x, y, w, 1, cBorder) }
func (u *ui) vline(x, y, h float64) { u.p.Rect(x, y, 1, h, cBorder) }

func lower(s string) string { return strings.ToLower(s) }
func (u *ui) wrap(size, s string, maxw float64, n int) []string {
	adv := u.metric(size).Advance
	if adv <= 0 {
		return nil
	}
	per := int(maxw / adv)
	if per < 4 {
		return nil
	}
	var lines []string
	cur := ""
	for _, word := range strings.Fields(s) {
		if cur == "" {
			cur = word
		} else if len([]rune(cur))+1+len([]rune(word)) <= per {
			cur += " " + word
		} else {
			lines = append(lines, cur)
			cur = word
		}
		if len(lines) == n {
			break
		}
	}
	if len(lines) < n && cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) == n && strings.Join(lines, " ") != strings.Join(strings.Fields(s), " ") {
		r := []rune(lines[n-1])
		if len(r) >= per {
			r = r[:per-1]
		}
		lines[n-1] = strings.TrimRight(string(r), " .,;:") + "…"
	}
	for i := range lines {
		lines[i] = u.fit(size, lines[i], maxw)
	}
	return lines
}
