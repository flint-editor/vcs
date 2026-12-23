package main

// Markdown, drawn with a picture's shapes: a description or a comment is laid out once per text and
// width into rectangles, texts and links, then drawn wherever its card is. Headings, lists and task
// lists, quotes, fenced code, tables, rules; in a line: code, bold, strikethrough, links and bare
// addresses, all in the editor's font. A picture has one weight of each size, so bold is the text drawn twice half a pixel
// apart where the editor has no bold sizes (feature picture-bold), and italics read as plain text.

import (
	"regexp"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/flint-editor/extension-protocol/go/flintext"
)

type mdSpan struct {
	t                  string
	bold, strike, code bool
	link               string
}

type mdOp struct {
	k          byte // r: rounded rectangle, t: text, c: a check mark, o: a filled circle
	x, y, w, h float64
	r          float64
	c          flintext.Color
	size, s    string
	bold       bool
	strike     bool
	link       string
}

type mdDoc struct {
	h   float64
	ops []mdOp
}

type mdKey struct {
	s      string
	w, adv float64
}

var mdCache = map[mdKey]*mdDoc{}

// mdSize: Markdown is set in the editor's font (a picture's mono size), as flint's own Markdown is
const mdSize = flintext.Mono

// picBold: flint draws the sizes' bolds (feature picture-bold): the font's own bold, not the text twice
var picBold bool

var (
	mdCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	mdTagRe     = regexp.MustCompile(`^</?[a-zA-Z][a-zA-Z0-9-]*(\s[^<>]*)?/?>`)
	mdAutoRe    = regexp.MustCompile(`^<(https?://[^>\s]+)>`)
	mdURLRe     = regexp.MustCompile(`^https?://[^\s<>]+`)
	mdHeadRe    = regexp.MustCompile(`^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	mdItemRe    = regexp.MustCompile(`^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$`)
	mdJoinRe    = regexp.MustCompile("[\\x{FE0E}\\x{FE0F}\\x{200D}]") // variation selectors, the joiner: no room of their own
	mdSepRe     = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)
)

// md: the layout of a Markdown text in a column w wide
func (u *ui) md(src string, w float64) *mdDoc {
	k := mdKey{src, w, u.metric(mdSize).Advance}
	if d := mdCache[k]; d != nil {
		return d
	}
	if len(mdCache) > 400 {
		mdCache = map[mdKey]*mdDoc{}
	}
	d := &mdDoc{}
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r", ""), "\t", "    ")
	src = mdCommentRe.ReplaceAllString(src, "")
	d.h = u.mdBlocks(d, strings.Split(strings.TrimSpace(src), "\n"), 0, 0, w, cFg)
	mdCache[k] = d
	return d
}

func (d *mdDoc) draw(u *ui, ox, oy float64) {
	for i := range d.ops {
		o := &d.ops[i]
		x, y := ox+o.x, oy+o.y
		if u.clipOn && (y+o.h < u.cy || y > u.cy+u.ch) {
			continue
		}
		switch o.k {
		case 'r':
			u.p.RRect(x, y, o.w, o.h, o.r, o.c)
		case 'c':
			u.icon("check", x, y, o.w, o.c)
		case 'o':
			u.p.Circle(x+o.w/2, y+o.h/2, o.w/2, o.c)
		case 't':
			ty := y + (o.h-u.metric(o.size).LineHeight)/2
			switch {
			case o.bold && picBold:
				u.p.Text(x, ty, o.size+"-bold", flintext.Left, o.c, o.s)
			case o.bold: // an editor without bold sizes: the text twice
				u.p.Text(x, ty, o.size, flintext.Left, o.c, o.s)
				u.p.Text(x+0.5, ty, o.size, flintext.Left, o.c, o.s)
			default:
				u.p.Text(x, ty, o.size, flintext.Left, o.c, o.s)
			}
			if o.strike {
				u.p.Rect(x, y+o.h/2, o.w, 1, o.c)
			}
			if o.link != "" {
				if u.over(x, y, o.w, o.h) {
					u.p.Rect(x, y+o.h-3, o.w, 1, o.c)
				}
				u.hit(x, y, o.w, o.h, "url:"+o.link)
			}
		}
	}
}

func (d *mdDoc) rect(x, y, w, h, r float64, c flintext.Color) {
	d.ops = append(d.ops, mdOp{k: 'r', x: x, y: y, w: w, h: h, r: r, c: c})
}

func mdAlnum(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// mdInline: a line's spans, the marks taken out
func mdInline(s string) []mdSpan {
	var out []mdSpan
	var buf []rune
	bold, ital, strike := false, false, false
	flush := func() {
		if len(buf) > 0 {
			out = append(out, mdSpan{t: string(buf), bold: bold, strike: strike})
			buf = buf[:0]
		}
	}
	r := []rune(s)
	n := len(r)
	later := func(i int, m string) bool { return i < n && strings.Contains(string(r[i:]), m) }
	for i := 0; i < n; {
		c := r[i]
		switch {
		case c == '\\' && i+1 < n && strings.ContainsRune("\\`*_{}[]()#+-.!|<>~", r[i+1]):
			buf = append(buf, r[i+1])
			i += 2
		case c == '`':
			j := i
			for j < n && r[j] == '`' {
				j++
			}
			ticks, end := j-i, -1
			for k := j; k < n; {
				if r[k] != '`' {
					k++
					continue
				}
				m := k
				for m < n && r[m] == '`' {
					m++
				}
				if m-k == ticks {
					end = k
					break
				}
				k = m
			}
			if end < 0 {
				buf = append(buf, r[i:j]...)
				i = j
				continue
			}
			flush()
			if t := strings.TrimSpace(string(r[j:end])); t != "" {
				out = append(out, mdSpan{t: t, code: true, bold: bold})
			}
			i = end + ticks
		case (c == '*' || c == '_' || c == '~') && i+1 < n && r[i+1] == c:
			mark := string([]rune{c, c})
			on := &bold
			if c == '~' {
				on = &strike
			}
			inWord := c == '_' && i > 0 && mdAlnum(r[i-1]) && i+2 < n && mdAlnum(r[i+2])
			switch {
			case inWord:
				buf = append(buf, c, c)
			case *on:
				flush()
				*on = false
			case i+2 < n && !unicode.IsSpace(r[i+2]) && later(i+2, mark):
				flush()
				*on = true
			default:
				buf = append(buf, c, c)
			}
			i += 2
		case c == '*' || c == '_':
			inWord := c == '_' && i > 0 && mdAlnum(r[i-1]) && i+1 < n && mdAlnum(r[i+1])
			switch {
			case inWord:
				buf = append(buf, c)
			case ital && i > 0 && !unicode.IsSpace(r[i-1]):
				ital = false
			case !ital && i+1 < n && !unicode.IsSpace(r[i+1]) && later(i+1, string(c)):
				ital = true
			default:
				buf = append(buf, c)
			}
			i++
		case c == '[' || c == '!' && i+1 < n && r[i+1] == '[':
			img := c == '!'
			st := i + 1
			if img {
				st++
			}
			depth, cl := 1, -1
			for k := st; k < n; k++ {
				if r[k] == '[' {
					depth++
				} else if r[k] == ']' {
					depth--
					if depth == 0 {
						cl = k
						break
					}
				}
			}
			pe := -1
			if cl >= 0 && cl+1 < n && r[cl+1] == '(' {
				depth = 1
				for k := cl + 2; k < n; k++ {
					if r[k] == '(' {
						depth++
					} else if r[k] == ')' {
						depth--
						if depth == 0 {
							pe = k
							break
						}
					}
				}
			}
			if pe < 0 {
				buf = append(buf, c)
				i++
				continue
			}
			flush()
			href := strings.TrimSpace(string(r[cl+2 : pe]))
			if k := strings.IndexByte(href, ' '); k > 0 {
				href = href[:k] // a title after the address
			}
			inner := mdInline(string(r[st:cl]))
			if len(inner) == 0 {
				t := "link"
				if img {
					t = "image"
				}
				inner = []mdSpan{{t: t}}
			}
			for _, sp := range inner {
				if sp.link == "" {
					sp.link = href
				}
				sp.bold = sp.bold || bold
				out = append(out, sp)
			}
			i = pe + 1
		case c == '<':
			rest := string(r[i:])
			if m := mdAutoRe.FindStringSubmatch(rest); m != nil {
				flush()
				out = append(out, mdSpan{t: m[1], link: m[1]})
				i += utf8.RuneCountInString(m[0])
			} else if m := mdTagRe.FindString(rest); m != "" {
				if strings.HasPrefix(strings.ToLower(m), "<br") {
					buf = append(buf, ' ')
				}
				i += utf8.RuneCountInString(m)
			} else {
				buf = append(buf, c)
				i++
			}
		case c == 'h' && (i == 0 || !mdAlnum(r[i-1])) && i+8 < n && r[i+1] == 't' && r[i+2] == 't' && r[i+3] == 'p':
			m := mdURLRe.FindString(string(r[i:]))
			for m != "" {
				last := m[len(m)-1]
				if strings.IndexByte(".,;:!?'\"*_", last) >= 0 || last == ')' && !strings.Contains(m, "(") {
					m = m[:len(m)-1]
					continue
				}
				break
			}
			if len(m) < 10 {
				buf = append(buf, c)
				i++
				continue
			}
			flush()
			out = append(out, mdSpan{t: m, link: m, bold: bold})
			i += utf8.RuneCountInString(m)
		default:
			buf = append(buf, c)
			i++
		}
	}
	flush()
	return out
}

// mdPlain: a line as plain text, for a one-line summary
func mdPlain(s string) string {
	if m := mdHeadRe.FindStringSubmatch(s); m != nil {
		s = m[2]
	} else if m := mdItemRe.FindStringSubmatch(s); m != nil {
		s = m[3]
	}
	s = strings.TrimLeft(s, "> ")
	var b strings.Builder
	for _, sp := range mdInline(s) {
		b.WriteString(sp.t)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// mdDots: the coloured circles people mark a line with, drawn as shapes (the editor's fonts have
// no colour pictures)
var mdDots = map[rune]flintext.Color{0x1F534: "#d1343f", 0x1F7E0: "#e8811c", 0x1F7E1: "#e3b21f", 0x1F7E2: "#2da44e",
	0x1F535: "#2f7de1", 0x1F7E3: "#8250df", 0x1F7E4: "#8a5a3c", 0x26AB: "#30363d", 0x26AA: "#c9d1d9"}

// mdNoColour: flint finds no glyph for the pictographs from U+1F000 here (macOS has them only in
// its colour font, which flint's rasterizer does not read)
var mdNoColour = runtime.GOOS == "darwin"

// mdWide: a pictograph, two cells wide and set on its own (its glyph comes from another font)
func mdWide(r rune) bool {
	return r >= 0x1F000 && r <= 0x1FAFF || r >= 0x2600 && r <= 0x27BF || r >= 0x2B00 && r <= 0x2BFF
}

// mdTok: a piece of a line that is never cut where it fits: a word, a code span, a pictograph
type mdTok struct {
	sp    *mdSpan
	s     string
	space bool // a space before it: a line may end there
	cells int
	wide  bool
}

// mdToks: the spans' pieces. Variation selectors and joiners take no room and are left out
func mdToks(spans []mdSpan) []mdTok {
	var out []mdTok
	space := false
	add := func(sp *mdSpan, s string, cells int, wide bool) {
		out = append(out, mdTok{sp: sp, s: s, space: space && len(out) > 0, cells: cells, wide: wide})
		space = false
	}
	for i := range spans {
		sp := &spans[i]
		if sp.code {
			add(sp, sp.t, utf8.RuneCountInString(sp.t), false)
			continue
		}
		if strings.HasPrefix(sp.t, " ") {
			space = true
		}
		for j, word := range strings.Fields(sp.t) {
			if j > 0 {
				space = true
			}
			var run []rune
			for _, r := range word {
				switch {
				case r == 0xFE0F || r == 0xFE0E || r == 0x200D:
				case r >= 0x1F000 && mdNoColour && mdDots[r] == "":
					// no font of this system's that flint reads has it: left out, not an empty box
				case mdWide(r):
					if len(run) > 0 {
						add(sp, string(run), len(run), false)
						run = run[:0]
					}
					add(sp, string(r), 2, true)
				default:
					run = append(run, r)
				}
			}
			if len(run) > 0 {
				add(sp, string(run), len(run), false)
			}
		}
		if strings.HasSuffix(sp.t, " ") {
			space = true
		}
	}
	return out
}

func (u *ui) mdTokW(t *mdTok, sadv float64) float64 {
	if t.sp.code {
		return float64(t.cells)*sadv + 8
	}
	return float64(t.cells) * sadv
}

// mdMeasure: a line's width set on one line, and the width of its widest run without a space (what
// a column must have for the line to wrap between words only)
func (u *ui) mdMeasure(spans []mdSpan, size string) (nat, min float64) {
	sadv := u.metric(size).Advance
	toks := mdToks(spans)
	run := 0.0
	for i := range toks {
		w := u.mdTokW(&toks[i], sadv)
		if toks[i].space {
			nat += sadv
			run = 0
		}
		nat += w
		if run += w; run > min {
			min = run
		}
	}
	return nat, min
}

// mdFlow: spans wrapped at maxw from (x, y); returns the height taken. A line ends at a space: what
// stands against a code span (a comma, a bracket) stays with it
func (u *ui) mdFlow(d *mdDoc, spans []mdSpan, x, y, maxw float64, size string, col flintext.Color, bold bool) float64 {
	lh := u.metric(size).LineHeight + 4
	sadv := u.metric(size).Advance
	if sadv <= 0 || maxw < 4*sadv {
		return 0
	}
	toks := mdToks(spans)
	cx, cy := 0.0, y
	merge := -1 // the text op a next word of the same kind joins
	for i := range toks {
		t := &toks[i]
		sp := t.sp
		adv, pad := sadv, 0.0
		if sp.code {
			pad = 4
		}
		gap := 0.0
		if t.space && cx > 0 {
			gap = sadv
		}
		if i == 0 || t.space { // the run to the next space, kept on a line where a line holds it
			run := 0.0
			for j := i; j < len(toks) && (j == i || !toks[j].space); j++ {
				run += u.mdTokW(&toks[j], sadv)
			}
			if cx > 0 && cx+gap+run > maxw && run <= maxw {
				cx, cy, gap, merge = 0, cy+lh, 0, -1
			}
		}
		c := col
		if sp.link != "" {
			c = cAccent
		}
		link := ""
		if strings.HasPrefix(sp.link, "http://") || strings.HasPrefix(sp.link, "https://") {
			link = sp.link
		}
		b := bold || sp.bold
		if t.wide {
			ww := 2 * sadv
			if cx+gap+ww > maxw && cx > 0 {
				cx, cy, gap = 0, cy+lh, 0
			}
			if dot, ok := mdDots[[]rune(t.s)[0]]; ok {
				r := minf(sadv*0.8, lh*0.3)
				d.ops = append(d.ops, mdOp{k: 'o', x: x + cx + gap + sadv - r, y: cy + lh/2 - r, w: 2 * r, h: 2 * r, c: dot})
			} else {
				d.ops = append(d.ops, mdOp{k: 't', x: x + cx + gap, y: cy, w: ww, h: lh, c: c, size: size, s: t.s, link: link})
			}
			cx += gap + ww
			merge = -1
			continue
		}
		rs := []rune(t.s)
		for len(rs) > 0 {
			ww := float64(len(rs))*adv + 2*pad
			if cx+gap+ww > maxw && cx > 0 {
				cx, cy, gap, merge = 0, cy+lh, 0, -1
			}
			part := rs
			if ww > maxw {
				per := int((maxw - 2*pad) / adv)
				if per < 1 {
					per = 1
				}
				part = rs[:per]
				ww = float64(per)*adv + 2*pad
			}
			rs = rs[len(part):]
			if m := merge; m >= 0 && !sp.code && gap > 0 && d.ops[m].c == c && d.ops[m].bold == b &&
				d.ops[m].strike == sp.strike && d.ops[m].link == link {
				d.ops[m].s += " " + string(part)
				d.ops[m].w += gap + ww
			} else {
				if sp.code {
					d.rect(x+cx+gap, cy+2.5, ww, lh-5, 4, cChip)
				}
				d.ops = append(d.ops, mdOp{k: 't', x: x + cx + gap + pad, y: cy, w: ww - 2*pad, h: lh, c: c, size: size,
					s: string(part), bold: b, strike: sp.strike, link: link})
				merge = -1
				if !sp.code {
					merge = len(d.ops) - 1
				}
			}
			cx += gap + ww
			gap = 0
			if len(rs) > 0 {
				cx, cy, merge = 0, cy+lh, -1
			}
		}
	}
	if len(toks) == 0 {
		return 0
	}
	return cy + lh - y
}

func mdIndent(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

func mdRule(s string) bool {
	s = strings.ReplaceAll(s, " ", "")
	if len(s) < 3 || strings.IndexByte("-*_", s[0]) < 0 {
		return false
	}
	return strings.Trim(s, s[:1]) == ""
}

func mdFence(s string) string {
	t := strings.TrimLeft(s, " ")
	if strings.HasPrefix(t, "```") {
		return "```"
	}
	if strings.HasPrefix(t, "~~~") {
		return "~~~"
	}
	return ""
}

// mdCells: a table row's cells; a | in code or after a backslash is the cell's own
func mdCells(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "|")
	if strings.HasSuffix(s, "|") && !strings.HasSuffix(s, "\\|") {
		s = s[:len(s)-1]
	}
	var cells []string
	var cur []rune
	code := false
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		switch {
		case r[i] == '\\' && i+1 < len(r) && r[i+1] == '|':
			cur = append(cur, '|')
			i++
		case r[i] == '`':
			code = !code
			cur = append(cur, r[i])
		case r[i] == '|' && !code:
			cells = append(cells, strings.TrimSpace(string(cur)))
			cur = cur[:0]
		default:
			cur = append(cur, r[i])
		}
	}
	if t := strings.TrimSpace(string(cur)); t != "" {
		cells = append(cells, t)
	}
	return cells
}

// mdBlocks: the lines' blocks from (x, y) in a column w wide; returns the y under them
func (u *ui) mdBlocks(d *mdDoc, lines []string, x, y, w float64, col flintext.Color) float64 {
	top := y
	adv := u.metric(mdSize).Advance
	lh := u.metric(mdSize).LineHeight + 4
	itemX := -1.0 // where a list item's text starts, for the lines that continue it
	blank := false
	gap := func(g float64) {
		if y > top {
			y += g
		}
	}
	for i := 0; i < len(lines); i++ {
		ln := strings.TrimRight(lines[i], " ")
		if strings.TrimSpace(ln) == "" {
			blank = true
			continue
		}
		if blank {
			gap(12)
			blank = false
		}
		// fenced code
		if fence := mdFence(ln); fence != "" {
			ind := mdIndent(ln)
			lang := strings.TrimSpace(strings.TrimLeft(strings.TrimLeft(ln, " "), fence[:1]))
			if k := strings.IndexAny(lang, " {"); k >= 0 {
				lang = lang[:k]
			}
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimLeft(lines[i], " "), fence); i++ {
				l := lines[i]
				if n := mdIndent(l); n >= ind {
					l = l[ind:]
				} else {
					l = l[n:]
				}
				code = append(code, strings.TrimRight(mdJoinRe.ReplaceAllString(l, ""), " "))
			}
			madv, mlh := u.metric(flintext.Mono).Advance, u.metric(flintext.Mono).LineHeight+3
			size := flintext.Mono
			if madv <= 0 {
				size, madv, mlh = mdSize, adv, lh
			}
			per := int((w - 24) / madv)
			if per < 8 {
				per = 8
			}
			var rows []string
			for _, l := range code {
				r := []rune(l)
				if len(r) == 0 {
					rows = append(rows, "")
				}
				for len(r) > 0 {
					n := minInt(per, len(r))
					rows = append(rows, string(r[:n]))
					r = r[n:]
				}
			}
			gap(4)
			top := 12.0 // the block's language over its lines
			if lang != "" {
				top += u.metric(flintext.Small).LineHeight + 4
			}
			bh := float64(len(rows))*mlh + top + 12
			d.rect(x, y, w, bh, 6, cStripe)
			if lang != "" {
				d.ops = append(d.ops, mdOp{k: 't', x: x + 12, y: y + 8, w: float64(utf8.RuneCountInString(lang)) * u.metric(flintext.Small).Advance,
					h: u.metric(flintext.Small).LineHeight, c: cMuted, size: flintext.Small, s: lang})
			}
			for j, row := range rows {
				t := strings.TrimLeft(row, " ")
				if t == "" {
					continue
				}
				d.ops = append(d.ops, mdOp{k: 't', x: x + 12 + float64(len(row)-len(t))*madv, y: y + top + float64(j)*mlh,
					w: float64(utf8.RuneCountInString(t)) * madv, h: mlh, c: col, size: size, s: t})
			}
			y += bh + 4
			itemX = -1
			continue
		}
		// a heading
		if m := mdHeadRe.FindStringSubmatch(ln); m != nil {
			// bold, the first two levels in the large size over a rule (the editor's font has one size)
			gap(10)
			size := mdSize
			if len(m[1]) <= 2 && u.metric(flintext.Large).Advance > 0 {
				size = flintext.Large
			}
			y += u.mdFlow(d, mdInline(m[2]), x, y, w, size, cFg, true)
			if len(m[1]) <= 2 {
				d.rect(x, y+4, w, 1, 0, cBorder)
				y += 15
			} else {
				y += 5
			}
			blank = false
			itemX = -1
			continue
		}
		if mdRule(ln) {
			gap(6)
			d.rect(x, y, w, 1, 0, cBorder)
			y += 7
			itemX = -1
			continue
		}
		// a table
		if strings.Contains(ln, "|") && i+1 < len(lines) && strings.Contains(lines[i+1], "-") && mdSepRe.MatchString(lines[i+1]) {
			rows := [][]string{mdCells(ln)}
			for i += 2; i < len(lines) && strings.Contains(lines[i], "|") && strings.TrimSpace(lines[i]) != ""; i++ {
				rows = append(rows, mdCells(lines[i]))
			}
			i--
			gap(4)
			y = u.mdTable(d, rows, x, y, w, col) + 4
			itemX = -1
			continue
		}
		// a quote
		if strings.HasPrefix(strings.TrimLeft(ln, " "), ">") {
			var q []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimLeft(lines[i], " "), ">"); i++ {
				q = append(q, strings.TrimPrefix(strings.TrimPrefix(strings.TrimLeft(lines[i], " "), ">"), " "))
			}
			i--
			y0 := y
			y = u.mdBlocks(d, q, x+14, y, w-14, cMuted)
			d.rect(x, y0+2, 3, y-y0-4, 1.5, cBorder)
			itemX = -1
			continue
		}
		// a list item
		if m := mdItemRe.FindStringSubmatch(ln); m != nil {
			level := minInt(len(m[1])/2, 6)
			ix := x + 6 + float64(level)*18
			text := m[3]
			tx := ix + 14
			switch {
			case strings.HasPrefix(text, "[ ] ") || strings.HasPrefix(lower(text), "[x] "):
				done := text[1] != ' '
				text = text[4:]
				tx = ix + 20
				if done {
					d.rect(ix, y+(lh-13)/2, 13, 13, 3, cAccent)
					d.ops = append(d.ops, mdOp{k: 'c', x: ix + 1.5, y: y + (lh-13)/2 + 1.5, w: 10, h: 10, c: cBg})
				} else {
					d.rect(ix, y+(lh-13)/2, 13, 13, 3, cMuted)
					d.rect(ix+1, y+(lh-13)/2+1, 11, 11, 2, cBg)
				}
			case m[2][0] >= '0' && m[2][0] <= '9':
				tx = ix + float64(len(m[2])+1)*adv
				d.ops = append(d.ops, mdOp{k: 't', x: ix, y: y, w: float64(len(m[2])) * adv, h: lh, c: cMuted, size: mdSize, s: m[2]})
			default:
				d.rect(ix+3, y+(lh-5)/2, 5, 5, 2.5, cMuted)
			}
			h := u.mdFlow(d, mdInline(text), tx, y, w-(tx-x), mdSize, col, false)
			if h == 0 {
				h = lh
			}
			y += h + 2
			itemX = tx
			continue
		}
		// text: a line of a comment is a line (as GitHub and GitLab break them)
		tx := x
		if itemX >= 0 && mdIndent(ln) >= 2 {
			tx = itemX
		} else {
			itemX = -1
		}
		y += u.mdFlow(d, mdInline(ln), tx, y, w-(tx-x), mdSize, col, false)
	}
	return y
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// mdTable: rows[0] the head, bold and centred; every other row of the body tinted. The columns are
// as wide as their text where the table fits; else each has its widest word and they share the rest
// by how much text they hold, so a column of short labels stays narrow
func (u *ui) mdTable(d *mdDoc, rows [][]string, x, y, w float64, col flintext.Color) float64 {
	n := 0
	for _, r := range rows {
		if len(r) > n {
			n = len(r)
		}
	}
	if n == 0 {
		return y
	}
	const padX, padY = 13.0, 6.0
	lh := u.metric(mdSize).LineHeight + 4
	cells := make([][][]mdSpan, len(rows))
	nat, min := make([]float64, n), make([]float64, n)
	for i, r := range rows {
		cells[i] = make([][]mdSpan, n)
		for j := 0; j < n && j < len(r); j++ {
			cells[i][j] = mdInline(r[j])
			a, b := u.mdMeasure(cells[i][j], mdSize)
			nat[j], min[j] = maxf(nat[j], a), maxf(min[j], b)
		}
	}
	inner := w - float64(n)*2*padX - 1
	sumNat, sumMin := 0.0, 0.0
	for j := range nat {
		min[j] = minf(min[j], inner/float64(n)) // a word wider than its share is cut
		nat[j] = maxf(nat[j], min[j])
		sumNat += nat[j]
		sumMin += min[j]
	}
	cw := make([]float64, n)
	for j := range cw {
		switch {
		case sumNat <= inner:
			cw[j] = nat[j]
		case sumNat > sumMin:
			cw[j] = min[j] + (inner-sumMin)*(nat[j]-min[j])/(sumNat-sumMin)
		default:
			cw[j] = inner / float64(n)
		}
		cw[j] += 2 * padX
	}
	tw := 0.0
	for _, c := range cw {
		tw += c
	}
	y0 := y
	var lineYs []float64
	for i := range rows {
		docs := make([]mdDoc, n)
		hs := make([]float64, n)
		rh := lh
		for j := 0; j < n; j++ {
			// a hair more than the column, so a line exactly as wide as it is not wrapped by rounding
			hs[j] = u.mdFlow(&docs[j], cells[i][j], 0, 0, cw[j]-2*padX+0.01, mdSize, col, i == 0)
			rh = maxf(rh, hs[j])
		}
		rh += 2 * padY
		if i > 0 && i%2 == 0 {
			d.rect(x, y, tw, rh, 0, cStripe)
		}
		cx := x
		for j := 0; j < n; j++ {
			dx, dy := cx+padX, y+padY+(rh-2*padY-hs[j])/2 // a cell's text in the middle of its row
			if i == 0 && hs[j] <= lh+0.01 {               // a one-line head in the middle of its column
				used := 0.0
				for _, o := range docs[j].ops {
					used = maxf(used, o.x+o.w)
				}
				dx += maxf(0, (cw[j]-2*padX-used)/2)
			}
			for _, o := range docs[j].ops {
				o.x += dx
				o.y += dy
				d.ops = append(d.ops, o)
			}
			cx += cw[j]
		}
		y += rh
		lineYs = append(lineYs, y)
	}
	d.rect(x, y0, tw, 1, 0, cBorder)
	for _, ly := range lineYs {
		d.rect(x, ly, tw, 1, 0, cBorder)
	}
	cx := x
	for j := 0; j <= n; j++ {
		d.rect(minf(cx, x+tw-1), y0, 1, y-y0+1, 0, cBorder)
		if j < n {
			cx += cw[j]
		}
	}
	return y + 1
}
