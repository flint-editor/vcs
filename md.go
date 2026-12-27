package main

// Markdown is flint's own. The extension hands a text over and gets a handle (feature
// picture-markdown: "vmd"), asks how tall it is at a width ("vmdh") and names the handle in its
// picture (the shape "markdown X Y W MD"); flint's renderer, the one its Markdown preview and its
// agents panel use, lays the text out and draws it, and follows its links. So a comment reads here as
// Markdown reads anywhere in flint, and this extension has no Markdown code of its own.
//
// An editor without the feature shows the text plain, wrapped.

import (
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/flint-editor/extension-protocol/go/flintext"
)

// mdDoc: a text laid out in a column: its height, and either flint's handle or plain lines
type mdDoc struct {
	h     float64
	w     float64
	id    int64    // flint's handle; 0: plain lines, or not measured yet (the room is kept, nothing drawn)
	lines []string // plain
}

type mdKey struct {
	src         string
	w, adv, lhh float64 // the width, and the font's metrics: a change of font or zoom is another height
}

// mdMark: a Markdown shape waits in the picture as a text shape that starts so (the SDK's Picture has
// no shape of its own for it); draw() turns it into "markdown X Y W MD" on the way to flint
const mdMark = "@@markdown "

const mdMax = 200 // handles kept; flint holds 256 an extension

var (
	mdMu  sync.Mutex
	mdIDs = map[string]int64{}  // a text's handle
	mdHs  = map[mdKey]float64{} // its height at a width
	mdAsk = map[mdKey]bool{}    // asked of flint, not answered yet
	// mdHost: a request to flint, set when it agreed picture-markdown (nil: plain text)
	mdHost func(verb string, body []byte, args ...string) (flintext.Reply, error)
	// mdReady: a height came, the pages are drawn again
	mdReady func()
)

// md: the text in a column w wide. Nothing here waits for flint: a text not measured yet keeps the
// room its plain lines would take, is asked for in the background, and the page is drawn again when
// the answer comes.
func (u *ui) md(src string, w float64) *mdDoc {
	src = strings.TrimSpace(strings.ReplaceAll(src, "\r", ""))
	w = math.Floor(w)
	if mdHost == nil || w < 16 || src == "" {
		return u.mdPlain(src, w)
	}
	m := u.metric(flintext.Mono)
	k := mdKey{src, w, m.Advance, m.LineHeight}
	mdMu.Lock()
	h, ok := mdHs[k]
	id := mdIDs[src]
	if !ok && !mdAsk[k] {
		mdAsk[k] = true
		go mdMeasure(k)
	}
	mdMu.Unlock()
	if !ok {
		return &mdDoc{h: u.mdPlain(src, w).h, w: w}
	}
	return &mdDoc{h: h, w: w, id: id}
}

// mdMeasure: the text's handle (made once a text) and its height at the width, from flint
func mdMeasure(k mdKey) {
	mdMu.Lock()
	host, ready := mdHost, mdReady
	id := mdIDs[k.src]
	var old []int64
	if id == 0 && len(mdIDs) >= mdMax { // full: every handle goes, the texts on the page are asked again
		for _, v := range mdIDs {
			old = append(old, v)
		}
		mdIDs, mdHs = map[string]int64{}, map[mdKey]float64{}
		mdAsk = map[mdKey]bool{k: true}
	}
	mdMu.Unlock()
	fail := func() {
		mdMu.Lock()
		delete(mdAsk, k)
		mdMu.Unlock()
	}
	if host == nil {
		fail()
		return
	}
	for _, v := range old {
		host("unmd", nil, strconv.FormatInt(v, 10))
	}
	if id == 0 {
		r, err := host("vmd", []byte(k.src), strconv.Itoa(len(k.src)))
		if err != nil || len(r.Args) < 1 {
			fail()
			return
		}
		if id, err = strconv.ParseInt(r.Args[0], 10, 64); err != nil || id <= 0 {
			fail()
			return
		}
		mdMu.Lock()
		if other := mdIDs[k.src]; other != 0 { // asked twice at two widths: one handle is enough
			mdMu.Unlock()
			host("unmd", nil, strconv.FormatInt(id, 10))
			id = other
		} else {
			mdIDs[k.src] = id
			mdMu.Unlock()
		}
	}
	r, err := host("vmdh", nil, strconv.FormatInt(id, 10), strconv.Itoa(int(k.w)))
	if err != nil || len(r.Args) < 1 {
		fail()
		return
	}
	h, err := strconv.ParseFloat(r.Args[0], 64)
	if err != nil {
		fail()
		return
	}
	mdMu.Lock()
	mdHs[k] = h
	delete(mdAsk, k)
	mdMu.Unlock()
	if ready != nil {
		ready()
	}
}

// mdPlain: the text as wrapped lines in the editor's font, blank lines kept as half a line
func (u *ui) mdPlain(src string, w float64) *mdDoc {
	d := &mdDoc{w: w}
	lh := u.metric(flintext.Mono).LineHeight + 3
	for _, p := range strings.Split(src, "\n") {
		p = strings.TrimRight(p, " ")
		if strings.TrimSpace(p) == "" {
			if len(d.lines) > 0 && d.lines[len(d.lines)-1] != "" {
				d.lines = append(d.lines, "")
				d.h += lh / 2
			}
			continue
		}
		ls := u.wrap(flintext.Mono, p, w, 200)
		d.lines = append(d.lines, ls...)
		d.h += float64(len(ls)) * lh
	}
	for len(d.lines) > 0 && d.lines[len(d.lines)-1] == "" {
		d.lines = d.lines[:len(d.lines)-1]
		d.h -= lh / 2
	}
	if d.h < lh {
		d.h = lh
	}
	return d
}

// draw: the text with its top left at x, y
func (d *mdDoc) draw(u *ui, x, y float64) {
	if d.id != 0 {
		u.p.Text(x, y, flintext.Mono, flintext.Left, cFg, mdMark+num(d.w)+" "+strconv.FormatInt(d.id, 10))
		return
	}
	lh := u.metric(flintext.Mono).LineHeight + 3
	for _, ln := range d.lines {
		if ln == "" {
			y += lh / 2
			continue
		}
		u.p.Text(x, y, flintext.Mono, flintext.Left, cFg, ln)
		y += lh
	}
}

// mdShapes: a picture's body with every waiting Markdown shape (mdMark) written as flint reads it:
// "text X Y SIZE ALIGN COLOR @@markdown W MD" becomes "markdown X Y W MD"
func mdShapes(body []byte) []byte {
	if !strings.Contains(string(body), mdMark) {
		return body
	}
	lines := strings.Split(string(body), "\n")
	for i, ln := range lines {
		j := strings.Index(ln, " "+mdMark)
		if j < 0 || !strings.HasPrefix(ln, "text ") {
			continue
		}
		f := strings.Fields(ln[:j])
		rest := strings.Fields(ln[j+1+len(mdMark):])
		if len(f) < 3 || len(rest) != 2 {
			continue
		}
		lines[i] = "markdown " + f[1] + " " + f[2] + " " + rest[0] + " " + rest[1]
	}
	return []byte(strings.Join(lines, "\n"))
}

// mdOneLine: a line of Markdown as plain words, for a folded thread's one line: the marks that open a
// heading, an item or a quote go, and the ones around bold, code and struck words
func mdOneLine(s string) string {
	s = strings.TrimLeft(strings.TrimSpace(s), "#>-*+ ")
	s = strings.NewReplacer("**", "", "__", "", "~~", "", "`", "").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}
