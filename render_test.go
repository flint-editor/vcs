package main

// The pages drawn from the sample data, checked for what must hold (the sidebar's rows stay out of
// its foot, a draft offers no Merge) and, with VCS_RENDER_DIR set, written there as SVG to look at.

import (
	"context"
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/flint-editor/extension-protocol/go/flintext"
)

const sampleBody = "Adds a token-bucket limiter in front of every /v2 route. Limits come from `config.RateLimit` and a 429 carries `Retry-After`.\n\n" +
	"## Why the limiter reads `config.RateLimit`\nThe gateway picks the `bucket` from the route's `group` and the caller's key.\n\n" +
	"| Setting | What it does |\n|---|---|\n| `rate` → `burst` | `{\"rate\": 50, \"burst\": 100}`: the default for a route that names no group of its own |\n" +
	"| `key` on every request | `{}` |\n| HTTP `Retry-After` (throttled calls) | `whole seconds` |\n\n" +
	"So every throttled call answers **`429`** (\"Too Many Requests\"), and a ~~zero~~ limit never applies. See [the docs](https://example.invalid/docs) or https://example.invalid/x.\n\n" +
	"```json\n{ \"rateLimit\": { \"rate\": 50 },\n  \"burst\": 100 }\n```\n\n" +
	"### Test plan\n- [x] unit tests\n- [ ] a load test against staging\n  - nested item with `code`\n1. first\n2. second\n\n> quoted **text** here\n\n---\nDone. <!-- hidden -->"

func testExt(t *testing.T) *vcsExt {
	t.Setenv("HOME", t.TempDir())
	f := &vcsExt{filter: fReview, state: "Open", pageName: "list", tab: "overview", delBranch: true,
		inputs: map[string]string{}, scroll: map[string]float64{}, scrollMax: map[string]float64{},
		counts: map[filterKind]int{fReview: 2, fAll: 4}, pending: map[int][]newComment{}, diffs: map[diffKey]bool{}, logs: map[string]string{}}
	f.side.m, f.page.m = flintext.DefaultMetrics, flintext.DefaultMetrics
	f.side.mx, f.side.my, f.page.mx, f.page.my = -1, -1, -1, -1
	f.side.view, f.page.view = 1, 2
	dh := newDemoData("github")
	dh.prs[482].Body = sampleBody
	if p := os.Getenv("VCS_RENDER_BODY"); p != "" { // a description of one's own to look at
		if b, err := os.ReadFile(p); err == nil {
			dh.prs[482].Body = string(b)
		}
	}
	dh.prs[482].Threads[1].Outdated = true
	dh.prs[482].Threads[1].Comments[0].Body = "### Retry-After should be whole seconds"
	f.h, f.w, f.me = dh, dh.Words(), "shubham076"
	f.remotes = []remote{{Kind: "github", Host: "github.com", Owner: "acme", Repo: "api"}}
	f.list, _ = dh.List(context.Background(), fAll, "Open")
	f.branch = "main"
	return f
}

func TestMarkdown(t *testing.T) {
	sp := mdInline("a **b** `c d` [e](https://x.invalid/y) ~~f~~ snake_case_name *i*")
	var got []string
	for _, s := range sp {
		got = append(got, fmt.Sprintf("%s|%v%v%v|%s", s.t, s.bold, s.code, s.strike, s.link))
	}
	want := "a |falsefalsefalse|;b|truefalsefalse|; |falsefalsefalse|;c d|falsetruefalse|; |falsefalsefalse|;e|falsefalsefalse|https://x.invalid/y;" +
		" |falsefalsefalse|;f|falsefalsetrue|; snake_case_name i|falsefalsefalse|"
	if strings.Join(got, ";") != want {
		t.Errorf("inline:\n%s\nwant\n%s", strings.Join(got, ";"), want)
	}
	if c := mdCells("| `a|b` | c \\| d |  |"); len(c) != 2 || c[0] != "`a|b`" || c[1] != "c | d" {
		t.Errorf("cells %q", c)
	}
	if p := mdPlain("### Wrap **drops** `x`"); p != "Wrap drops x" {
		t.Errorf("plain %q", p)
	}
	u := newUI(flintext.DefaultMetrics, -1, -1, "", nil)
	d := u.md(sampleBody, 600)
	if d.h < 300 {
		t.Errorf("height %v", d.h)
	}
	for _, o := range d.ops {
		if o.x < -0.01 || o.x+o.w > 600.01 {
			t.Errorf("op outside the column: %+v", o)
		}
		if o.k == 't' && (strings.Contains(o.s, "**") || strings.Contains(o.s, "<!--") || strings.HasPrefix(o.s, "#")) {
			t.Errorf("a mark left in %q", o.s)
		}
	}
}

// A line ends at a space only: what stands against a code span stays on its line.
func TestMarkdownKeepsPunctuationWithCode(t *testing.T) {
	u := newUI(flintext.DefaultMetrics, -1, -1, "", nil)
	for w := 120.0; w < 400; w += 7 {
		var d mdDoc
		u.mdFlow(&d, mdInline("the job copies `input.txt` to `.cache`, so (`CODE`) runs"), 0, 0, w, mdSize, cFg, false)
		for i, o := range d.ops {
			if o.k != 't' || i == 0 {
				continue
			}
			if (strings.HasPrefix(o.s, ",") || strings.HasPrefix(o.s, ")")) && o.x < 1 {
				t.Errorf("width %v: %q starts a line", w, o.s)
			}
			if o.s == "CODE" && o.x < 5 { // at a line's start, only its chip's padding before it
				t.Errorf("width %v: the bracket before CODE was left on the line above", w)
			}
		}
	}
}

// A table that does not fit: the column of short labels is the narrow one, the head is bold and in
// the middle of its column, every other row of the body is tinted, nothing leaves the column.
func TestMarkdownTable(t *testing.T) {
	u := newUI(flintext.DefaultMetrics, -1, -1, "", nil)
	src := "| | Before | After |\n|---|---|---|\n" +
		"| **Upgrade** | a question that the user must answer before the server runs again | no question at all |\n" +
		"| **Rollback** | the old server is started again by the previous release's own script, as before | the same, and `RestartOnFailure` starts the workers because the new step stops them earlier than the old one did |\n"
	d := u.md(src, 520)
	var cols []float64 // the vertical lines
	stripes := 0
	for _, o := range d.ops {
		if o.x < -0.01 || o.x+o.w > 520.01 {
			t.Errorf("op outside the column: %+v", o)
		}
		if o.k == 'r' && o.w == 1 && o.h > 30 {
			cols = append(cols, o.x)
		}
		if o.k == 'r' && o.c == cStripe {
			stripes++
		}
		if o.k == 't' && o.s == "Before" {
			if !o.bold {
				t.Error("the head is not bold")
			}
			if mid := o.x + o.w/2; len(cols) == 0 && math.Abs(mid-260) > 200 {
				t.Errorf("the head at %v", mid)
			}
		}
	}
	if len(cols) != 4 {
		t.Fatalf("columns %v", cols)
	}
	if a, b, c := cols[1]-cols[0], cols[2]-cols[1], cols[3]-cols[2]; !(a < b && b < c) {
		t.Errorf("widths %v %v %v: not by how much text they hold", a, b, c)
	}
	if stripes != 1 {
		t.Errorf("%d tinted rows, want the second of the body", stripes)
	}
	for _, o := range d.ops {
		if o.k == 't' && o.s == "Before" {
			if mid := o.x + o.w/2; math.Abs(mid-(cols[1]+cols[2])/2) > 1 {
				t.Errorf("the head's middle %v, its column's %v", mid, (cols[1]+cols[2])/2)
			}
		}
	}
}

// The coloured circles are drawn as shapes, a variation selector takes no room, the first two
// levels of heading are bold in the text's own font (not the interface's large size).
func TestMarkdownMarksAndHeadings(t *testing.T) {
	u := newUI(flintext.DefaultMetrics, -1, -1, "", nil)
	d := u.md("## Risk\n\U0001F534 high \u26a0\ufe0f now\n\n### Later", 400)
	dots, head := 0, false
	for _, o := range d.ops {
		if o.k == 'o' {
			dots++
		}
		if o.k == 't' && strings.ContainsRune(o.s, 0xFE0F) {
			t.Errorf("a variation selector left in %q", o.s)
		}
		if o.k == 't' && o.s == "Risk" {
			head = o.size == mdSize && o.bold
		}
		if o.k == 't' && o.s == "Later" && (o.size != mdSize || !o.bold) {
			t.Errorf("a third-level heading: %+v", o)
		}
	}
	if dots != 1 || !head {
		t.Errorf("dots %d, heading in the text's font and bold %v", dots, head)
	}
}

func TestSidebarStaysOutOfItsFoot(t *testing.T) {
	f := testExt(t)
	f.authErr, f.canImport = "gh is signed in as octo, octo-work: import those accounts, or sign in with a token", true
	for _, h := range []float64{900, 380, 240} {
		u := newUI(f.side.m, -1, -1, "", nil)
		f.drawSidebar(u, 290, h)
		for _, ht := range u.hits {
			if strings.HasPrefix(ht.act, "view:") && ht.y+ht.h > h-30+0.01 {
				t.Errorf("height %v: %s reaches into the foot (%v)", h, ht.act, ht.y+ht.h)
			}
		}
		if h == 240 && f.scrollMax["side"] <= 0 {
			t.Errorf("a short sidebar does not scroll")
		}
		if h == 900 && f.scrollMax["side"] != 0 {
			t.Errorf("a tall sidebar scrolls: %v", f.scrollMax["side"])
		}
		writeSVG(t, fmt.Sprintf("sidebar-%d", int(h)), u.p, 290, h)
	}
}

func TestDraftOffersNoMerge(t *testing.T) {
	f := testExt(t)
	p, _ := f.h.Load(context.Background(), 482)
	f.cur, f.curNum, f.pageName = p, 482, "pr"
	acts := func() string {
		u := newUI(f.page.m, -1, -1, "", f.inputs)
		f.drawPage(u, 1200, 800)
		var a []string
		for _, h := range u.hits {
			a = append(a, h.act)
		}
		return " " + strings.Join(a, " ") + " "
	}
	if a := acts(); !strings.Contains(a, " merge ") {
		t.Errorf("an open pull request has no Merge: %s", a)
	}
	p.State = "draft"
	if a := acts(); strings.Contains(a, " merge ") || !strings.Contains(a, " ready ") {
		t.Errorf("its author's draft: %s", a)
	}
	p.Author = "someone"
	if a := acts(); strings.Contains(a, " merge ") || strings.Contains(a, " ready ") {
		t.Errorf("another's draft: %s", a)
	}
}

func TestRenderPages(t *testing.T) {
	f := testExt(t)
	u := newUI(f.page.m, 500, 250, "", f.inputs)
	f.drawPage(u, 1200, 520)
	writeSVG(t, "list", u.p, 1200, 520)
	p, _ := f.h.Load(context.Background(), 482)
	f.cur, f.curNum, f.pageName = p, 482, "pr"
	for _, tab := range []string{"overview", "checks"} {
		f.tab = tab
		u = newUI(f.page.m, -1, -1, "", f.inputs)
		f.scrollBoxes = nil
		ph := 1500.0
		if v, err := strconv.ParseFloat(os.Getenv("VCS_RENDER_H"), 64); err == nil && v > 0 { // a taller page
			ph = v
		}
		f.drawPage(u, 1200, ph)
		writeSVG(t, tab, u.p, 1200, ph)
	}
	f.cur, f.pageName = nil, "pr"
	u = newUI(f.page.m, -1, -1, "", f.inputs)
	f.drawPage(u, 600, 120)
	if !u.spun {
		t.Error("loading shows no spinner")
	}
	writeSVG(t, "loading", u.p, 600, 120)
}

// writeSVG: a picture as SVG in VCS_RENDER_DIR, the theme's names as a light theme's colours
func writeSVG(t *testing.T, name string, p *flintext.Picture, w, h float64) {
	dir := os.Getenv("VCS_RENDER_DIR")
	if dir == "" {
		return
	}
	theme := map[string]string{"fg": "#3b4252", "muted": "#6b7280", "bg": "#ffffff", "panel": "#eef0f3", "border": "#c5c8d0",
		"accent": "#6a4fb3", "error": "#c0392b", "warning": "#a8851a", "success": "#7d9a3c"}
	col := func(c string) string {
		if v, ok := theme[c]; ok {
			return v
		}
		return c
	}
	sizes := map[string][2]float64{"small": {10, 16}, "normal": {11.67, 18}, "large": {16.67, 26}, "mono": {11.67, 19}}
	var b strings.Builder
	side := math.Max(w, h) // square, as the thumbnails made of it are
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%v" height="%v" viewBox="0 0 %v %v" font-family="Menlo, monospace">`+"\n", side*2, side*2, side, side)
	open, clips := false, 0
	closeG := func() {
		if open {
			b.WriteString("</g>\n")
			open = false
		}
	}
	for _, ln := range strings.Split(strings.TrimRight(string(p.Bytes()), "\n"), "\n") {
		a := strings.Split(ln, " ")
		n := func(i int) float64 { v, _ := strconv.ParseFloat(a[i], 64); return v }
		switch a[0] {
		case "rect":
			fmt.Fprintf(&b, `<rect x="%v" y="%v" width="%v" height="%v" fill="%s"/>`+"\n", n(1), n(2), n(3), n(4), col(a[5]))
		case "rrect":
			fmt.Fprintf(&b, `<rect x="%v" y="%v" width="%v" height="%v" rx="%v" fill="%s"/>`+"\n", n(1), n(2), n(3), n(4), n(5), col(a[6]))
		case "circle":
			fmt.Fprintf(&b, `<circle cx="%v" cy="%v" r="%v" fill="%s"/>`+"\n", n(1), n(2), n(3), col(a[4]))
		case "ring":
			fmt.Fprintf(&b, `<circle cx="%v" cy="%v" r="%v" stroke-width="%v" stroke="%s" fill="none"/>`+"\n", n(1), n(2), n(3), n(4), col(a[5]))
		case "pie":
			r := n(3)
			pt := func(deg float64) (float64, float64) {
				rad := deg * math.Pi / 180
				return n(1) + r*math.Sin(rad), n(2) - r*math.Cos(rad)
			}
			x1, y1 := pt(n(4))
			x2, y2 := pt(n(5))
			fmt.Fprintf(&b, `<path d="M%v %v L%v %v A%v %v 0 0 1 %v %v Z" fill="%s"/>`+"\n", n(1), n(2), x1, y1, r, r, x2, y2, col(a[6]))
		case "poly":
			fmt.Fprintf(&b, `<polyline points="%s" stroke-width="%v" stroke="%s" fill="none" stroke-linecap="round" stroke-linejoin="round"/>`+"\n",
				strings.Join(a[3:], " "), n(1), col(a[2]))
		case "fill":
			fmt.Fprintf(&b, `<polygon points="%s" fill="%s"/>`+"\n", strings.Join(a[2:], " "), col(a[1]))
		case "line":
			fmt.Fprintf(&b, `<line x1="%v" y1="%v" x2="%v" y2="%v" stroke-width="%v" stroke="%s" stroke-linecap="round"/>`+"\n", n(1), n(2), n(3), n(4), n(5), col(a[6]))
		case "text":
			sz := sizes[a[3]]
			anchor := map[string]string{"left": "start", "center": "middle", "right": "end"}[a[4]]
			fmt.Fprintf(&b, `<text x="%v" y="%v" font-size="%v" text-anchor="%s" fill="%s" xml:space="preserve">%s</text>`+"\n",
				n(1), n(2)+sz[1]*0.74, sz[0], anchor, col(a[5]), html.EscapeString(strings.Join(a[6:], " ")))
		case "clip":
			closeG()
			clips++
			fmt.Fprintf(&b, `<clipPath id="c%d"><rect x="%v" y="%v" width="%v" height="%v"/></clipPath><g clip-path="url(#c%d)">`+"\n", clips, n(1), n(2), n(3), n(4), clips)
			open = true
		case "unclip":
			closeG()
		}
	}
	closeG()
	b.WriteString("</svg>\n")
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, name+".svg"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
