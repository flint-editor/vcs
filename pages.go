package main

// The editor tab: the list of pull (merge) requests, or one of them with its bar fixed on top
// (title, checks, approvals, open threads, then Comment, Approve ▾ and Merge ▾) over Overview,
// Commits, Checks and Files changed.

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/flint-editor/extension-protocol/go/flintext"
)

var (
	cMergeBg = flintext.Color("#3c8a4a")
	cMergeBd = flintext.Color("#4b9e5a")
	cPrimBg  = flintext.Color("#4f5bb0")
	cPrimBd  = flintext.Color("#5b67b8")
	cWhite   = flintext.Color("#ffffff")
	cPop     = flintext.Color("#00000060")
)

func prIcon(state string) string {
	switch state {
	case "merged":
		return "merged"
	case "closed":
		return "prclosed"
	}
	return "pr"
}

func prColor(state string) flintext.Color {
	switch state {
	case "merged":
		return "#b9a2f0"
	case "closed":
		return cErr
	case "draft":
		return cMuted
	}
	return cOK
}

func checksIcon(s string) string {
	switch s {
	case "fail":
		return "x"
	case "pending":
		return "clock"
	}
	return "check"
}

func checksColor(s string) flintext.Color {
	switch s {
	case "pass":
		return cOK
	case "fail":
		return cErr
	case "pending":
		return cWarn
	}
	return cMuted
}

func checksLabel(p *pr) string {
	if p.ChecksTotal > 0 {
		return fmt.Sprintf("%d/%d", p.ChecksPass, p.ChecksTotal)
	}
	switch p.ChecksState {
	case "pass":
		return "passed"
	case "fail":
		return "failed"
	case "pending":
		return "running"
	}
	return ""
}

func decisionText(d string) (string, flintext.Color) {
	switch d {
	case "APPROVED":
		return "Approved", cOK
	case "CHANGES_REQUESTED":
		return "Changes requested", cErr
	case "REVIEW_REQUIRED":
		return "Review required", cWarn
	}
	return "No reviews", cMuted
}

// ---------------- small parts ----------------

// cbtn: a button in given colours; returns its width
func (u *ui) cbtn(x, y float64, icon, label string, bg, bd, fg flintext.Color, act string) float64 {
	w := 12 + u.textW(flintext.Small, label) + 12
	if icon != "" {
		w += 14 + 7
	}
	u.rrect(x, y, w, 30, 6, bd)
	u.rrect(x+1, y+1, w-2, 28, 5, bg)
	if act != "" && u.over(x, y, w, 30) {
		u.rrect(x+1, y+1, w-2, 28, 5, cHover)
	}
	tx := x + 12
	if icon != "" {
		u.icon(icon, x+12, y+8, 14, fg)
		tx += 21
	}
	u.text(tx, y, 30, flintext.Small, fg, label, 0)
	u.hit(x, y, w, 30, act)
	return w
}

// linkBtn: a quiet action in a row, its right edge at right: muted until the pointer is over it;
// returns its width
func (u *ui) linkBtn(right, y float64, icon, label, act string) float64 {
	w := 8 + 12 + 6 + u.textW(flintext.Small, label) + 8
	x := right - w
	c := cMuted
	if u.over(x, y, w, 24) {
		u.rrect(x, y, w, 24, 5, cHover)
		c = cFg
	}
	u.icon(icon, x+8, y+6, 12, c)
	u.text(x+26, y, 24, flintext.Small, c, label, 0)
	u.hit(x, y, w, 24, act)
	return w
}

func (u *ui) cbtnW(icon, label string) float64 {
	w := 24 + u.textW(flintext.Small, label)
	if icon != "" {
		w += 21
	}
	return w
}

// split: a button with a ▾ part that opens its menu; returns its width
func (u *ui) split(x, y float64, icon, label, badge string, bg, bd flintext.Color, act, menuAct string) float64 {
	mw := 12 + 14 + 7 + u.textW(flintext.Small, label) + 12
	if badge != "" {
		mw += u.textW(flintext.Small, badge) + 14 + 6
	}
	w := mw + 26
	u.rrect(x, y, w, 30, 6, bd)
	u.rrect(x+1, y+1, w-2, 28, 5, bg)
	if u.over(x, y, mw, 30) {
		u.rrect(x+1, y+1, mw-1, 28, 5, cHover)
	} else if u.over(x+mw, y, 26, 30) {
		u.rrect(x+mw, y+1, 25, 28, 5, cHover)
	}
	u.icon(icon, x+12, y+8, 14, cWhite)
	tw := u.text(x+33, y, 30, flintext.Small, cWhite, label, 0)
	if badge != "" {
		bx := x + 33 + tw + 6
		bw := u.textW(flintext.Small, badge) + 12
		u.rrect(bx, y+7, bw, 16, 8, "#ffffff30")
		u.text(bx+6, y+7, 16, flintext.Small, cWhite, badge, 0)
	}
	u.p.Rect(x+mw, y+5, 1, 20, "#00000040")
	u.icon("chev", x+mw+7, y+9, 12, cWhite)
	u.hit(x, y, mw, 30, act)
	u.hit(x+mw, y, 26, 30, menuAct)
	return w
}

func (u *ui) splitW(label, badge string) float64 {
	w := 12 + 14 + 7 + u.textW(flintext.Small, label) + 12 + 26
	if badge != "" {
		w += u.textW(flintext.Small, badge) + 14 + 6
	}
	return w
}

// pill: a status in a rounded chip; returns its width
func (u *ui) pill(x, y float64, icon string, c flintext.Color, label string) float64 {
	w := 8 + 12 + 5 + u.textW(flintext.Small, label) + 9
	u.rrect(x, y, w, 24, 12, cChip)
	u.icon(icon, x+8, y+6, 12, c)
	u.text(x+25, y, 24, flintext.Small, c, label, 0)
	return w
}

func (u *ui) pillW(label string) float64 { return 8 + 12 + 5 + u.textW(flintext.Small, label) + 9 }

// avatar: a circle with initials
func (u *ui) avatar(x, y, s float64, login string) {
	cols := []flintext.Color{"#8f9df5", "#e0b46c", "#93d08e", "#e6a0c8", "#6fc3d6", "#d6a26f"}
	h := 0
	for _, r := range login {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	u.p.Circle(x+s/2, y+s/2, s/2, cols[h%len(cols)])
	in := strings.ToUpper(string([]rune(login + "?")[:1]))
	u.p.Text(x+s/2, y+(s-u.metric(flintext.Small).LineHeight)/2, flintext.Small, flintext.Center, "#15161a", in)
}

// radio: a choice row; returns its height
func (u *ui) radio(x, y, w float64, on bool, label, sub, act string) float64 {
	h := 40.0
	if sub == "" {
		h = 30
	}
	if on {
		u.rrect(x, y, w, h, 6, cActiveB)
		u.rrect(x+1, y+1, w-2, h-2, 5, cPanel)
		u.rrect(x+1, y+1, w-2, h-2, 5, cActive)
	} else if u.over(x, y, w, h) {
		u.rrect(x, y, w, h, 6, cHover)
	}
	ring := cMuted
	if on {
		ring = cAccent
	}
	u.p.Circle(x+15, y+15, 7, ring)
	u.p.Circle(x+15, y+15, 5.5, cPanel)
	if on {
		u.p.Circle(x+15, y+15, 3.5, cAccent)
	}
	u.text(x+30, y+5, 20, flintext.Small, cFg, label, w-36)
	if sub != "" {
		u.text(x+30, y+21, 16, flintext.Small, cMuted, sub, w-36)
	}
	u.hit(x, y, w, h, act)
	return h
}

// checkbox: a ticked or empty box with a label; returns its width
func (u *ui) checkbox(x, y float64, on bool, label, act string) float64 {
	u.rrect(x, y+4, 14, 14, 3, cMuted)
	if on {
		u.rrect(x, y+4, 14, 14, 3, cAccent)
		u.icon("check", x+1.5, y+5.5, 11, cBg)
	} else {
		u.rrect(x+1, y+5, 12, 12, 2, cBg)
	}
	tw := u.text(x+22, y, 22, flintext.Small, cMuted, label, 0)
	u.hit(x, y, 22+tw, 22, act)
	return 22 + tw
}

// paras: body text wrapped, blank lines kept as a half line; at most n lines
func (u *ui) paras(s string, maxw float64, n int) []string {
	var out []string
	for _, p := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		p = strings.TrimRight(p, " ")
		if strings.TrimSpace(p) == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		ls := u.wrap(flintext.Small, p, maxw, n)
		out = append(out, ls...)
		if len(out) >= n {
			out = out[:n]
			if !strings.HasSuffix(out[n-1], "…") {
				out[n-1] = u.fit(flintext.Small, out[n-1]+" …", maxw)
			}
			break
		}
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// textarea: a box the keyboard writes into; grows to its text up to maxH; returns its height
func (u *ui) textarea(x, y, w, minH, maxH float64, id, placeholder string) float64 {
	focused := u.focus == id
	val := u.inputs[id]
	lh := u.metric(flintext.Small).LineHeight + 2
	var lines []string
	if val != "" {
		for _, p := range strings.Split(val, "\n") {
			if p == "" {
				lines = append(lines, "")
				continue
			}
			ws := u.wrapHard(p, w-20)
			lines = append(lines, ws...)
		}
	}
	h := minH
	if need := float64(len(lines))*lh + 16; need > h {
		h = need
	}
	if h > maxH {
		h = maxH
	}
	bd := cBorder
	if focused {
		bd = cActiveB
	}
	u.rrect(x, y, w, h, 6, bd)
	u.rrect(x+1, y+1, w-2, h-2, 5, cBg)
	if val == "" {
		u.text(x+10, y+6, lh, flintext.Small, cMuted, placeholder, w-20)
		if focused {
			u.p.Rect(x+10, y+8, 1.5, lh-4, cAccent)
		}
	} else {
		// the end shows when the text is taller than the box
		shown := lines
		if max := int((h - 12) / lh); len(shown) > max && max > 0 {
			shown = shown[len(shown)-max:]
		}
		ty := y + 6
		for _, ln := range shown {
			u.p.Text(x+10, ty+1, flintext.Small, flintext.Left, cFg, ln)
			ty += lh
		}
		if focused {
			last := shown[len(shown)-1]
			u.p.Rect(x+10+u.textW(flintext.Small, last)+1, ty-lh+3, 1.5, lh-4, cAccent)
		}
	}
	u.hit(x, y, w, h, "focus:"+id)
	return h
}

// wrapHard: a line broken at spaces, or anywhere when a word is too long
func (u *ui) wrapHard(s string, maxw float64) []string {
	adv := u.metric(flintext.Small).Advance
	per := 40
	if adv > 0 {
		per = int(maxw / adv)
	}
	if per < 4 {
		per = 4
	}
	var out []string
	r := []rune(s)
	for len(r) > per {
		cut := per
		for i := per; i > per/2; i-- {
			if r[i] == ' ' {
				cut = i + 1
				break
			}
		}
		out = append(out, string(r[:cut]))
		r = r[cut:]
	}
	return append(out, string(r))
}

// ---------------- the page ----------------

func (f *vcsExt) drawPage(u *ui, w, h float64) {
	u.p.Rect(0, 0, w, h, cBg)
	switch {
	case f.h == nil || f.authErr != "" && f.me == "":
		f.drawSignedOut(u, w, h)
	case f.pageName == "pr":
		f.drawPR(u, w, h)
	default:
		f.drawList(u, w, h)
	}
	// the note, bottom right
	if f.note != "" && !f.noteAt.IsZero() && timeSince(f.noteAt) < 5 {
		tw := u.textW(flintext.Small, f.note)
		nw := minf(tw+28, w-40)
		x, y := w-nw-20, h-52
		c := cFg
		bd := cBorder
		if f.noteErr {
			c, bd = cErr, cErr
		}
		u.rrect(x, y, nw, 34, 8, bd)
		u.rrect(x+1, y+1, nw-2, 32, 7, cPanel)
		u.text(x+14, y, 34, flintext.Small, c, f.note, nw-28)
	}
}

func (f *vcsExt) drawSignedOut(u *ui, w, h float64) {
	msg := f.authErr
	if msg == "" {
		msg = "Reading the project's remotes…"
	}
	cx := w / 2
	u.icon("pr", cx-16, h/2-90, 32, cMuted)
	lines := u.wrap(flintext.Normal, msg, minf(560, w-80), 3)
	for i, ln := range lines {
		tw := u.textW(flintext.Normal, ln)
		u.text(cx-tw/2, h/2-40+float64(i)*22, 22, flintext.Normal, cFg, ln, 0)
	}
	if f.h != nil && f.canImport {
		bw := u.tbtnW("gh", "Import from gh") + 8 + u.tbtnW("user", "Sign in with a token")
		bx := cx - bw/2
		bx += u.tbtn(bx, h/2+30, "gh", "Import from gh", true, false, "importgh") + 8
		u.tbtn(bx, h/2+30, "user", "Sign in with a token", false, false, "signin")
		sub := "Runs gh auth token in a terminal tab; flint keeps the tokens in your keychain"
		tw := u.textW(flintext.Small, sub)
		u.text(cx-tw/2, h/2+72, 18, flintext.Small, cMuted, sub, 0)
	} else if f.h != nil {
		bw := u.tbtnW("user", "Sign in")
		u.tbtn(cx-bw/2, h/2+30, "user", "Sign in", true, false, "signin")
		sub := "gh and glab sign-ins are used when present; GH_TOKEN, GITLAB_TOKEN too"
		tw := u.textW(flintext.Small, sub)
		u.text(cx-tw/2, h/2+72, 18, flintext.Small, cMuted, sub, 0)
	}
}

// ---------------- the list ----------------

func (f *vcsExt) drawList(u *ui, w, h float64) {
	x0, y := 24.0, 18.0
	title := f.w.PRs
	u.p.Text(x0, y, flintext.Large, flintext.Left, cFg, title)
	sub := f.remote().slug()
	if n, ok := f.counts[fAll]; ok {
		sub += fmt.Sprintf(" · %d open", n)
	}
	if n, ok := f.counts[fReview]; ok && n > 0 {
		sub += fmt.Sprintf(" · %d waiting on your review", n)
	}
	u.text(x0, y+26, 18, flintext.Small, cMuted, sub, w-x0-420)
	// right: the state and refresh
	states := []string{"Open", "Draft", "Merged", "Closed"}
	sw := u.segW(states)
	rx := w - 24 - 28
	u.iconBtn(rx, y+6, "refresh", cMuted, "refresh")
	rx -= sw + 10
	u.segmented(rx, y+5, states, f.state, "state:")
	y += 58
	// the views: words in a row, the chosen one in the text's colour over a line in the accent
	cx := x0 - 9
	for _, v := range []struct {
		k filterKind
		l string
	}{{fReview, "Review requested"}, {fMine, "Created by me"}, {fAssigned, "Assigned to me"}, {fAll, "All"}} {
		label := v.l
		if n, ok := f.counts[v.k]; ok && f.state == "Open" {
			label += " · " + strconv.Itoa(n)
		}
		cw := u.textW(flintext.Small, label) + 18
		c := cMuted
		if f.filter == v.k {
			c = cFg
			u.p.Rect(cx+9, y+25, cw-18, 2, cAccent)
		} else if u.over(cx, y, cw, 24) {
			u.rrect(cx, y, cw, 24, 5, cHover)
			c = cFg
		}
		u.text(cx+9, y, 24, flintext.Small, c, label, 0)
		u.hit(cx, y, cw, 24, "filter:"+string(v.k))
		cx += cw + 8
	}
	y += 36
	// the table: no card and no band; the head is quiet words over a line, the rows lines apart, the
	// title taking the room the other columns leave
	tx, tw := 24.0, w-48
	top := y + 33
	viewH := h - top - 44
	if viewH < 60 {
		viewH = 60
	}
	u.p.Rect(tx, y+32, tw, 1, cBorder)
	colBy, colChk, colRev, colThr, colUpd := 150.0, 120.0, 170.0, 120.0, 108.0
	if tw < 1000 {
		colBy = 44 // the avatar alone
	}
	if tw < 820 {
		colRev = 0
	}
	if tw < 640 {
		colThr = 0
	}
	xEnd := tx + tw - 16
	xUpd := xEnd - colUpd
	xThr := xUpd - colThr
	xRev := xThr - colRev
	xChk := xRev - colChk
	xBy := xChk - colBy
	xT := tx + 44
	head := func(x float64, s string) { u.text(x, y+1, 32, flintext.Small, cMuted, strings.ToUpper(s), 0) }
	head(xT, f.w.PR)
	if colBy > 44 {
		head(xBy, "Author")
	}
	head(xChk, f.w.Checks)
	if colRev > 0 {
		head(xRev, "Review")
	}
	if colThr > 0 {
		head(xThr, f.w.Threads)
	}
	u.textR(xEnd, y+1, 32, flintext.Small, cMuted, "UPDATED")
	if f.listErr != "" && len(f.list) == 0 {
		u.text(xT, top+16, 20, flintext.Small, cErr, f.listErr, tw-80)
		return
	}
	if len(f.list) == 0 {
		if f.listBusy || f.list == nil {
			u.loading(xT, top+16, 20, "Loading "+f.wordPRs()+"…")
		} else {
			u.text(xT, top+16, 20, flintext.Small, cMuted, "Nothing here", 0)
		}
		return
	}
	rowH := 56.0
	contentH := float64(len(f.list)) * rowH
	off := f.scrolled("list", tx, top, tw, viewH, contentH)
	u.clip(tx+1, top, tw-2, viewH)
	ry := top - off
	for i := range f.list {
		p := &f.list[i]
		if ry+rowH < top || ry > top+viewH {
			ry += rowH
			continue
		}
		hov := u.over(tx, ry, tw, rowH)
		if hov {
			u.rrect(tx, ry+1, tw, rowH-1, 6, cHover)
		} else if i > 0 {
			u.p.Rect(tx, ry, tw, 1, cStripe)
		}
		u.icon(prIcon(p.State), tx+16, ry+11, 16, prColor(p.State))
		titleW := xBy - xT - 20
		if p.State == "draft" {
			titleW -= u.textW(flintext.Small, "Draft") + 14 + 8
		}
		tw1 := u.text(xT, ry+8, 22, flintext.Normal, cFg, p.Title, titleW)
		if p.State == "draft" {
			u.chip(xT+tw1+8, ry+9, "Draft", cMuted)
		}
		nw := u.text(xT, ry+31, 16, flintext.Small, cMuted, f.w.Num+strconv.Itoa(p.Num), 0)
		u.text(xT+nw+10, ry+31, 16, flintext.Small, cDim, p.Head+" → "+p.Base, xBy-xT-nw-30)
		u.avatar(xBy, ry+17, 22, p.Author)
		if colBy > 44 {
			u.text(xBy+30, ry, rowH, flintext.Small, cMuted, p.Author, colBy-40)
		}
		if l := checksLabel(p); l != "" {
			u.icon(checksIcon(p.ChecksState), xChk, ry+21.5, 13, checksColor(p.ChecksState))
			u.text(xChk+19, ry, rowH, flintext.Small, checksColor(p.ChecksState), l, colChk-28)
		} else {
			u.text(xChk, ry, rowH, flintext.Small, cDim, "–", 0)
		}
		if colRev > 0 {
			if t, c := decisionText(p.Decision); t == "" || p.Decision == "" {
				u.text(xRev, ry, rowH, flintext.Small, cDim, "–", 0)
			} else {
				// a dot and the word in the decision's colour, as the checks beside it are
				u.p.Circle(xRev+5, ry+rowH/2, 3.5, c)
				u.text(xRev+17, ry, rowH, flintext.Small, c, t, colRev-26)
			}
		}
		if colThr > 0 {
			switch {
			case p.Unresolved > 0:
				u.icon("cmt", xThr, ry+21.5, 13, cWarn)
				u.text(xThr+19, ry, rowH, flintext.Small, cWarn, strconv.Itoa(p.Unresolved)+" open", colThr-28)
			case p.ThreadCount > 0:
				u.icon("check", xThr, ry+21.5, 13, cMuted)
				u.text(xThr+19, ry, rowH, flintext.Small, cMuted, strconv.Itoa(p.ThreadCount)+" resolved", colThr-28)
			default:
				u.text(xThr, ry, rowH, flintext.Small, cDim, "–", 0)
			}
		}
		u.hit(tx, ry, tw, rowH, "open:"+strconv.Itoa(p.Num))
		if hov {
			// the row's actions, where its time was
			u.iconBtn(xEnd-28, ry+14, "ext", cMuted, "url:"+p.URL)
			u.iconBtn(xEnd-58, ry+14, "branch", cMuted, "checkout:"+strconv.Itoa(p.Num))
		} else {
			u.textR(xEnd, ry, rowH, flintext.Small, cMuted, ago(p.Updated))
		}
		ry += rowH
	}
	u.unclip()
	scrollbar(u, tx+tw-7, top, viewH, contentH, off)
	u.text(tx+2, h-34, 30, flintext.Small, cDim, "Return opens · the branch button checks a "+f.w.PR+" out in a terminal", tw-4)
}

// scrolled: the region scrolls with the wheel; returns the offset
func (f *vcsExt) scrolled(key string, x, y, w, h, contentH float64) float64 {
	max := contentH - h
	if max < 0 {
		max = 0
	}
	f.scrollMax[key] = max
	if f.scroll[key] > max {
		f.scroll[key] = max
	}
	f.scrollBoxes = append(f.scrollBoxes, scrollBox{x, y, w, h, key})
	return f.scroll[key]
}

func scrollbar(u *ui, x, y, h, contentH, off float64) {
	if contentH <= h || contentH <= 0 {
		return
	}
	th := maxf(24, h*h/contentH)
	ty := y + (h-th)*off/(contentH-h)
	u.rrect(x, ty, 4, th, 2, cChip)
}

// ---------------- a pull request ----------------

const barH = 96.0

func (f *vcsExt) drawPR(u *ui, w, h float64) {
	p := f.cur
	if p == nil {
		if f.prErr != "" {
			u.text(24, 24, 20, flintext.Small, cMuted, f.prErr, w-48)
		} else {
			u.loading(24, 24, 20, "Loading "+f.w.Num+strconv.Itoa(f.curNum)+"…")
		}
		return
	}
	// the body first; the bar and its menus are drawn over it
	bodyY := barH + 1
	bodyH := h - bodyY
	switch f.tab {
	case "commits":
		f.drawCommits(u, p, 0, bodyY, w, bodyH)
	case "checks":
		f.drawChecks(u, p, 0, bodyY, w, bodyH)
	case "files":
		f.drawFiles(u, p, 0, bodyY, w, bodyH)
	default:
		f.drawOverview(u, p, 0, bodyY, w, bodyH)
	}
	f.drawBar(u, p, w)
	switch f.menu {
	case "comment":
		f.popComment(u, p, w, h)
	case "review":
		f.popReview(u, p, w, h)
	case "merge":
		f.popMerge(u, p, w, h)
	case "manage":
		_, revX, _, _ := f.barButtons(u, p, w)
		f.popManage(u, p, revX+f.midW(u, p, ""), 50)
	case "more":
		f.popManage(u, p, w-16-28*3-8, 98)
	}
}

// the bar's buttons, right to left, so the popovers know where they hang
func (f *vcsExt) barButtons(u *ui, p *pr, w float64) (cmtX, revX, mrgX, mrgW float64) {
	badge := ""
	if n := len(f.pending[p.Num]); n > 0 {
		badge = strconv.Itoa(n)
	}
	mrgW = f.mergeW(u, p)
	mrgX = w - 16 - mrgW
	revX = mrgX - 8 - f.midW(u, p, badge)
	cmtX = revX - 8 - u.cbtnW("cmt", "Comment")
	return
}

// mergeW: the last button's width: Merge ▾, or on a draft (which no host merges) Ready for review
// for its author and a Draft chip for everyone else, or the state of one that is closed or merged
func (f *vcsExt) mergeW(u *ui, p *pr) float64 {
	switch {
	case p.State == "draft" && f.midMode(p) == "manage":
		return u.cbtnW("eye", "Ready for review")
	case p.State == "draft":
		return u.cbtnW(prIcon(p.State), "Draft")
	case p.State == "open":
		return u.splitW("Merge", "")
	}
	return u.cbtnW(prIcon(p.State), strings.Title(p.State))
}

// the middle button: Approve ▾ on others' pull requests, Manage ▾ on yours, Reopen when closed
func (f *vcsExt) midMode(p *pr) string {
	switch {
	case p.State == "closed":
		return "reopen"
	case p.State == "merged":
		return "merged"
	case p.Author == f.me && f.me != "":
		return "manage"
	}
	return "approve"
}

func (f *vcsExt) midW(u *ui, p *pr, badge string) float64 {
	switch f.midMode(p) {
	case "manage":
		return u.cbtnW("dots", "Manage") + 18
	case "reopen":
		return u.cbtnW("pr", "Reopen")
	case "merged":
		return u.cbtnW("merged", "Merged")
	}
	return u.splitW("Approve", badge)
}

func (f *vcsExt) drawBar(u *ui, p *pr, w float64) {
	u.p.Rect(0, 0, w, barH, cBg)
	y := 12.0
	u.icon(prIcon(p.State), 16, y+4, 18, prColor(p.State))
	cmtX, revX, mrgX, _ := f.barButtons(u, p, w)
	// pills, left of the buttons
	pills := []struct {
		icon  string
		c     flintext.Color
		label string
	}{}
	if l := checksLabel(p); l != "" {
		pills = append(pills, struct {
			icon  string
			c     flintext.Color
			label string
		}{checksIcon(p.ChecksState), checksColor(p.ChecksState), l})
	}
	appr := strconv.Itoa(p.Approvals)
	if p.Required > 0 {
		appr += "/" + strconv.Itoa(p.Required)
	}
	ac := cMuted
	if p.Decision == "APPROVED" {
		ac = cOK
	} else if p.Decision == "CHANGES_REQUESTED" {
		ac = cErr
	}
	pills = append(pills, struct {
		icon  string
		c     flintext.Color
		label string
	}{"user", ac, appr})
	tc := cMuted
	if p.Unresolved > 0 {
		tc = cWarn
	}
	pills = append(pills, struct {
		icon  string
		c     flintext.Color
		label string
	}{"cmt", tc, strconv.Itoa(p.Unresolved) + " open"})
	pw := 0.0
	for _, pl := range pills {
		pw += u.pillW(pl.label) + 6
	}
	sepX := cmtX - 12
	px := sepX - 10 - pw
	titleMax := px - 46 - 12
	showPills := titleMax > 180
	if !showPills {
		titleMax = sepX - 46 - 12
	}
	title := p.Title + "  "
	u.text(44, y, 22, flintext.Normal, cFg, p.Title, titleMax)
	_ = title
	meta := f.w.Num + strconv.Itoa(p.Num) + " · " + p.Author + " · " + p.Head + " → " + p.Base
	if len(p.Commits) > 0 {
		meta += fmt.Sprintf(" · %d commits", len(p.Commits))
	}
	switch p.State {
	case "merged":
		meta = "Merged · " + meta
	case "closed":
		meta = "Closed · " + meta
	case "draft":
		meta = "Draft · " + meta
	}
	u.avatar(44, y+25, 16, p.Author)
	u.text(66, y+23, 20, flintext.Small, cMuted, meta, titleMax-22)
	if showPills {
		for i, pl := range pills {
			pw := u.pill(px, y+5, pl.icon, pl.c, pl.label)
			act := "tab:checks"
			if pl.icon == "cmt" {
				act = "tab:files"
			} else if pl.icon == "user" {
				act = "tab:overview"
			}
			_ = i
			u.hit(px, y+5, pw, 24, act)
			px += pw + 6
		}
	}
	u.p.Rect(sepX, y+8, 1, 22, cBorder)
	// the actions, always here
	open := p.State == "open" || p.State == "draft"
	u.cbtn(cmtX, y+4, "cmt", "Comment", cBg, cBorder, cFg, "menu:comment")
	badge := ""
	if n := len(f.pending[p.Num]); n > 0 {
		badge = strconv.Itoa(n)
	}
	switch f.midMode(p) {
	case "manage":
		bw := u.cbtnW("dots", "Manage") + 18
		u.rrect(revX, y+4, bw, 30, 6, cBorder)
		u.rrect(revX+1, y+5, bw-2, 28, 5, cBg)
		if u.over(revX, y+4, bw, 30) {
			u.rrect(revX+1, y+5, bw-2, 28, 5, cHover)
		}
		u.icon("dots", revX+12, y+12, 14, cFg)
		u.text(revX+33, y+4, 30, flintext.Small, cFg, "Manage", 0)
		u.icon("chev", revX+bw-24, y+13, 12, cMuted)
		u.hit(revX, y+4, bw, 30, "menu:manage")
	case "reopen":
		u.cbtn(revX, y+4, "pr", "Reopen", cBg, cBorder, cFg, "reopen")
	case "merged":
		u.cbtn(revX, y+4, "merged", "Merged", cBg, cBorder, prColor("merged"), "")
	default:
		u.split(revX, y+4, "check", "Approve", badge, cPrimBg, cPrimBd, "approve", "menu:review")
	}
	switch {
	case p.State == "draft" && f.midMode(p) == "manage":
		u.cbtn(mrgX, y+4, "eye", "Ready for review", cPrimBg, cPrimBd, cWhite, "ready")
	case p.State == "draft":
		u.cbtn(mrgX, y+4, prIcon(p.State), "Draft", cBg, cBorder, cMuted, "")
	case open:
		u.split(mrgX, y+4, "merged", "Merge", "", cMergeBg, cMergeBd, "merge", "menu:merge")
	default:
		u.cbtn(mrgX, y+4, prIcon(p.State), strings.Title(p.State), cBg, cBorder, prColor(p.State), "")
	}
	if f.busy != "" {
		u.text(cmtX-12-u.textW(flintext.Small, f.busy+"…")-pw-20, y+48, 20, flintext.Small, cMuted, f.busy+"…", 0)
	}
	// tabs
	ty := 58.0
	tabs := []struct{ key, label, icon, count string }{
		{"overview", "Overview", "cmt", strconv.Itoa(len(p.Timeline) + len(p.Threads))},
		{"commits", "Commits", "branch", strconv.Itoa(len(p.Commits))},
		{"checks", f.w.Checks, "rocket", strconv.Itoa(len(p.Checks))},
		{"files", "Files changed", "code", strconv.Itoa(len(p.Files))},
	}
	tx := 10.0
	for _, t := range tabs {
		tw := 12 + 14 + 7 + u.textW(flintext.Small, t.label) + 8 + u.textW(flintext.Small, t.count) + 12
		on := f.tab == t.key
		if !on && u.over(tx, ty, tw, 38) {
			u.rrect(tx, ty+4, tw, 30, 6, cHover)
		}
		c := cMuted
		if on {
			c = cFg
			u.p.Rect(tx+6, ty+36, tw-12, 2, cAccent)
		}
		u.icon(t.icon, tx+12, ty+12, 14, c)
		lw := u.text(tx+33, ty, 38, flintext.Small, c, t.label, 0)
		u.text(tx+33+lw+8, ty, 38, flintext.Small, cMuted, t.count, 0)
		u.hit(tx, ty, tw, 38, "tab:"+t.key)
		tx += tw + 2
	}
	// right of the tabs: back to the list, web, sync
	rx := w - 16 - 28
	u.iconBtn(rx, ty+5, "ext", cMuted, "web")
	rx -= 30
	u.iconBtn(rx, ty+5, "branch", cMuted, "checkout:"+strconv.Itoa(p.Num))
	rx -= 30
	u.iconBtn(rx, ty+5, "back", cMuted, "back")
	rx -= 30
	u.iconBtn(rx, ty+5, "dots", cMuted, "menu:more")
	if f.prBusy {
		tw := u.textR(rx-8, ty, 38, flintext.Small, cDim, "syncing…")
		u.spinner(rx-8-tw-18, ty+13, 12)
	}
	u.hline(0, barH, w)
}

// ---------------- popovers ----------------

func (f *vcsExt) popFrame(u *ui, right, w, h float64, title string) (x, y float64) {
	x = right - w
	if x < 8 {
		x = 8
	}
	y = 50
	u.rrect(x-1, y-1, w+2, h+2, 11, cPop)
	u.rrect(x, y, w, h, 10, cBorder)
	u.rrect(x+1, y+1, w-2, h-2, 9, cPanel)
	u.hit(x, y, w, h, "pop")
	u.text(x+14, y+10, 20, flintext.Normal, cFg, title, w-28)
	return x, y
}

func (f *vcsExt) popComment(u *ui, p *pr, w, h float64) {
	cmtX, _, _, _ := f.barButtons(u, p, w)
	pw := 440.0
	right := cmtX + u.cbtnW("cmt", "Comment")
	taH := 110.0
	ph := 40 + taH + 26 + 50
	x, y := f.popFrame(u, right, pw, ph, "Post a comment")
	u.textarea(x+14, y+40, pw-28, taH, taH, "comment", "Markdown; @ mentions; Cmd+Return posts")
	u.text(x+14, y+40+taH+2, 22, flintext.Small, cMuted, "Posts to the "+f.w.PR+"'s conversation", pw-28)
	by := y + ph - 44
	u.hline(x+1, by-6, pw-2)
	bw := u.cbtnW("", "Comment")
	u.cbtn(x+pw-14-bw, by, "", "Comment", cPrimBg, cPrimBd, cWhite, "submitcomment")
	cw := u.cbtnW("", "Cancel")
	u.cbtn(x+pw-14-bw-8-cw, by, "", "Cancel", cPanel, cPanel, cMuted, "dismiss")
}

func (f *vcsExt) popReview(u *ui, p *pr, w, h float64) {
	_, revX, mrgX, _ := f.barButtons(u, p, w)
	_ = revX
	pw := 440.0
	right := mrgX - 8
	pend := f.pending[p.Num]
	taH := 64.0
	ph := 40 + taH + 10 + 3*42 + 54
	if len(pend) > 0 {
		ph += 22
	}
	title := "Review"
	if len(pend) > 0 {
		title = "Finish your review"
	}
	x, y := f.popFrame(u, right, pw, ph, title)
	cy := y + 40
	cy += u.textarea(x+14, cy, pw-28, taH, taH, "summary", "Summary (optional)") + 6
	if len(pend) > 0 {
		s := fmt.Sprintf("%d pending line comment", len(pend))
		if len(pend) > 1 {
			s += "s"
		}
		u.text(x+14, cy, 20, flintext.Small, cWarn, s+" go out with it", pw-28)
		cy += 22
	}
	kinds := []struct{ l, s string }{{"Approve", "Give your approval to merge"},
		{"Request changes", "Must be addressed before merging"}, {"Comment", "Feedback without approval"}}
	if f.remote().Kind == "gitlab" {
		kinds[1].s = "Posted as a comment marked Changes requested"
	}
	if p.Author == f.me {
		kinds[0].s = "You cannot approve your own " + f.w.PR
		kinds[1].s = "You cannot request changes on your own " + f.w.PR
	}
	for i, k := range kinds {
		cy += u.radio(x+8, cy, pw-16, f.kind == i, k.l, k.s, "kind:"+strconv.Itoa(i)) + 2
	}
	by := y + ph - 44
	u.hline(x+1, by-6, pw-2)
	bw := u.cbtnW("", "Submit review")
	u.cbtn(x+pw-14-bw, by, "", "Submit review", cPrimBg, cPrimBd, cWhite, "submitreview")
	if len(pend) > 0 {
		dw := u.cbtnW("", "Discard pending")
		u.cbtn(x+pw-14-bw-8-dw, by, "", "Discard pending", cPanel, cPanel, cMuted, "discard")
	}
}

func (f *vcsExt) popMerge(u *ui, p *pr, w, h float64) {
	_, _, mrgX, mrgW := f.barButtons(u, p, w)
	pw := 400.0
	right := mrgX + mrgW
	methods := p.MergeMethods
	gl := f.remote().Kind == "gitlab"
	subs := map[string]string{"Merge commit": "Every commit kept, one merge commit", "Squash and merge": "One commit on " + p.Base,
		"Rebase and merge": "Commits replayed onto " + p.Base, "Fast-forward": "No merge commit",
		"Semi-linear merge": "A merge commit over a rebased branch", "Squash commits": "One commit, then the project's merge"}
	var warns []struct {
		t string
		c flintext.Color
	}
	if p.Unresolved > 0 {
		warns = append(warns, struct {
			t string
			c flintext.Color
		}{fmt.Sprintf("%d unresolved %s", p.Unresolved, f.w.Threads), cWarn})
	}
	if p.ChecksState == "fail" {
		warns = append(warns, struct {
			t string
			c flintext.Color
		}{f.w.Checks + " failing", cErr})
	} else if p.ChecksState == "pending" {
		warns = append(warns, struct {
			t string
			c flintext.Color
		}{f.w.Checks + " still running", cWarn})
	}
	if p.MergeNote != "" && p.Mergeable != "clean" {
		c := cWarn
		if p.Mergeable == "conflict" {
			c = cErr
		}
		warns = append(warns, struct {
			t string
			c flintext.Color
		}{p.MergeNote, c})
	}
	ph := 40 + float64(len(methods))*42 + 8 + 2*26 + float64(len(warns))*22 + 60
	x, y := f.popFrame(u, right, pw, ph, "Merge "+f.w.Num+strconv.Itoa(p.Num)+" into "+p.Base)
	cy := y + 40
	for i, m := range methods {
		cy += u.radio(x+8, cy, pw-16, f.method == i, m, subs[m], "method:"+strconv.Itoa(i)) + 2
	}
	cy += 8
	label := "Delete " + p.Head
	if !p.SameRepo && !gl {
		label = "Delete " + p.Head + " (a fork: not here)"
	}
	u.checkbox(x+16, cy, f.delBranch, label, "toggle:del")
	cy += 26
	ready := "Merge when checks pass (auto-merge)"
	if gl {
		ready = "Merge when the pipeline succeeds"
	}
	u.checkbox(x+16, cy, f.whenReady, ready, "toggle:ready")
	cy += 26
	for _, wn := range warns {
		u.icon("warn", x+16, cy+4, 13, wn.c)
		u.text(x+36, cy, 22, flintext.Small, wn.c, wn.t, pw-50)
		cy += 22
	}
	by := y + ph - 44
	u.hline(x+1, by-6, pw-2)
	ml := "Merge"
	if f.whenReady {
		ml = "Enable"
	}
	bw := u.cbtnW("merged", ml)
	u.cbtn(x+pw-14-bw, by, "merged", ml, cMergeBg, cMergeBd, cWhite, "submitmerge")
	cw := u.cbtnW("", "Cancel")
	u.cbtn(x+pw-14-bw-8-cw, by, "", "Cancel", cPanel, cPanel, cMuted, "dismiss")
}

// ---------------- overview ----------------

type tlItem struct {
	when int64
	c    *comment
	t    *thread
	body bool
}

func (f *vcsExt) drawOverview(u *ui, p *pr, x0, y0, w, h float64) {
	side := 0.0
	if w > 980 {
		side = 240
	}
	cx, cw := x0+20, w-40-side
	if side > 0 {
		cw -= 20
	}
	// what the timeline holds: the description, comments and reviews, threads (by their first comment)
	items := []tlItem{{when: p.Created.Unix(), body: true}}
	for i := range p.Timeline {
		items = append(items, tlItem{when: p.Timeline[i].When.Unix(), c: &p.Timeline[i]})
	}
	for i := range p.Threads {
		t := &p.Threads[i]
		var when int64
		if len(t.Comments) > 0 {
			when = t.Comments[0].When.Unix()
		}
		items = append(items, tlItem{when: when, t: t})
	}
	for i := 1; i < len(items); i++ { // stable insertion sort by time
		for j := i; j > 1 && items[j].when < items[j-1].when; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
	key := "pr"
	// a first pass measures, the second draws
	measure := func(draw bool, top float64) float64 {
		y := top
		for _, it := range items {
			switch {
			case it.body:
				body := strings.TrimSpace(p.Body)
				if body == "" {
					body = "No description."
				}
				y += f.card(u, cx, y, cw, p.Author, "opened "+ago(p.Created), body, draw) + 12
			case it.c != nil:
				c := it.c
				if c.Kind == "review" {
					txt, col := map[string]string{"APPROVED": "approved", "CHANGES_REQUESTED": "requested changes",
						"COMMENTED": "reviewed", "DISMISSED": "had a review dismissed"}[c.State], cMuted
					if c.State == "APPROVED" {
						col = cOK
					} else if c.State == "CHANGES_REQUESTED" {
						col = cErr
					}
					if strings.TrimSpace(c.Body) == "" {
						if draw {
							ic := "check"
							if c.State == "CHANGES_REQUESTED" {
								ic = "x"
							}
							u.icon(ic, cx+4, y+4, 14, col)
							u.text(cx+30, y, 22, flintext.Small, cMuted, c.Author+" "+txt+" · "+ago(c.When), cw-30)
						}
						y += 22 + 12
						continue
					}
					y += f.card(u, cx, y, cw, c.Author, txt+" · "+ago(c.When), c.Body, draw) + 12
					continue
				}
				y += f.card(u, cx, y, cw, c.Author, ago(c.When), c.Body, draw) + 12
			case it.t != nil:
				y += f.threadCard(u, cx, y, cw, it.t, true, draw) + 12
			}
		}
		y += f.readiness(u, p, cx, y, cw, draw) + 20
		return y - top
	}
	contentH := measure(false, 0) + 16
	if f.jump != "" && f.tab == "overview" {
		f.jump = ""
	}
	off := f.scrolled(key, x0, y0, w-side, h, contentH)
	u.clip(x0, y0, w-side, h)
	measure(true, y0+16-off)
	u.unclip()
	scrollbar(u, x0+w-side-8, y0, h, contentH, off)
	if side > 0 {
		f.details(u, p, w-side, y0+12, side-20)
	}
}

// card: a comment with its author and body; returns its height
func (f *vcsExt) card(u *ui, x, y, w float64, author, when, body string, draw bool) float64 {
	d := u.md(body, w-30-24)
	ch := 34 + 10 + d.h + 10
	if !draw {
		return ch
	}
	u.avatar(x, y+6, 22, author)
	bx, bw := x+30, w-30
	u.rrect(bx, y, bw, ch, 8, cBorder)
	u.rrect(bx+1, y+1, bw-2, ch-2, 7, cBg)
	u.p.Rect(bx+12, y+34, bw-24, 1, cStripe)
	aw := u.text(bx+12, y, 34, flintext.Small, cFg, author, 0)
	u.text(bx+12+aw+8, y, 34, flintext.Small, cMuted, when, bw-aw-40)
	d.draw(u, bx+12, y+34+10)
	return ch
}

// threadCard: a line thread with its comments, a reply box and Resolve; returns its height
func (f *vcsExt) threadCard(u *ui, x, y, w float64, t *thread, withAvatar bool, draw bool) float64 {
	bx, bw := x, w
	if withAvatar {
		bx, bw = x+30, w-30
	}
	ch := 34.0
	type cl struct {
		c *comment
		d *mdDoc
	}
	var cls []cl
	if !t.Resolved || f.focus == "reply:"+t.ID {
		for i := range t.Comments {
			d := u.md(t.Comments[i].Body, bw-40-14)
			cls = append(cls, cl{&t.Comments[i], d})
			ch += 10 + 18 + 4 + d.h
		}
		ch += 10
		replyKey := "reply:" + t.ID
		rh := 30.0
		if f.focus == replyKey || f.inputs[replyKey] != "" {
			rh = 64
		}
		ch += rh + 12
	} else {
		ch += 36
	}
	if !draw {
		return ch
	}
	if withAvatar && len(t.Comments) > 0 {
		u.avatar(x, y+6, 22, t.Comments[0].Author)
	}
	bd := cBorder
	if f.jump == t.ID {
		bd = cActiveB
	}
	u.rrect(bx, y, bw, ch, 8, bd)
	u.rrect(bx+1, y+1, bw-2, ch-2, 7, cBg)
	u.p.Rect(bx+12, y+34, bw-24, 1, cStripe)
	u.fileBadge(bx+12, y+9.5, t.Path)
	loc := t.Path
	if t.Line > 0 {
		loc += ":" + strconv.Itoa(t.Line)
	}
	chip := "Unresolved"
	cc := cWarn
	if t.Resolved {
		chip, cc = "Resolved", cOK
	}
	// the state, and Outdated in a chip of its own to its left
	chW := u.textW(flintext.Small, chip) + 14
	chips := chW
	if t.Outdated {
		chips += 6 + u.textW(flintext.Small, "Outdated") + 14
	}
	lw := u.text(bx+34, y, 34, flintext.Small, cAccent, loc, bw-34-chips-24)
	u.hit(bx+34, y+6, lw, 22, "diff:"+t.Path)
	u.rrect(bx+bw-12-chW, y+7, chW, 20, 4, cChip)
	u.text(bx+bw-12-chW+7, y+7, 20, flintext.Small, cc, chip, 0)
	if t.Outdated {
		u.chip(bx+bw-12-chips, y+7, "Outdated", cMuted)
	}
	cy := y + 34
	if len(cls) == 0 {
		// resolved and folded
		who := ""
		if len(t.Comments) > 0 {
			who = t.Comments[0].Author + ": " + mdPlain(firstLine(t.Comments[0].Body))
		}
		uw := u.linkBtn(bx+bw-10, cy+6, "undo", "Unresolve", "unresolve:"+t.ID)
		u.text(bx+12, cy, 36, flintext.Small, cMuted, who, bw-24-uw-12)
		return ch
	}
	for _, c := range cls {
		cy += 10
		u.avatar(bx+12, cy, 20, c.c.Author)
		aw := u.text(bx+40, cy, 18, flintext.Small, cFg, c.c.Author, 0)
		u.text(bx+40+aw+8, cy, 18, flintext.Small, cMuted, ago(c.c.When), 0)
		cy += 18 + 4
		c.d.draw(u, bx+40, cy)
		cy += c.d.h
	}
	cy += 10
	replyKey := "reply:" + t.ID
	rbw := u.cbtnW("check", f.w.Resolve)
	resolveAct := "resolve:" + t.ID
	label := f.w.Resolve
	if t.Resolved {
		rbw = u.cbtnW("undo", "Unresolve")
		resolveAct, label = "unresolve:"+t.ID, "Unresolve"
	}
	typing := f.focus == replyKey || f.inputs[replyKey] != ""
	taW := bw - 24 - rbw - 8
	if typing {
		taW -= u.cbtnW("reply", "Reply") + 8
	}
	rh := 30.0
	if typing {
		rh = 64
	}
	u.textarea(bx+12, cy, taW, rh, rh, replyKey, "Reply…")
	bxr := bx + 12 + taW + 8
	if typing {
		bxr += u.cbtn(bxr, cy, "reply", "Reply", cPrimBg, cPrimBd, cWhite, "reply:"+t.ID) + 8
	}
	icon := "check"
	if t.Resolved {
		icon = "undo"
	}
	u.cbtn(bxr, cy, icon, label, cBg, cBorder, cFg, resolveAct)
	return ch
}

func (f *vcsExt) readiness(u *ui, p *pr, x, y, w float64, draw bool) float64 {
	type row struct {
		icon string
		c    flintext.Color
		t, s string
	}
	var rows []row
	if p.ChecksTotal > 0 || p.ChecksState != "" {
		t := f.w.Checks + " passed"
		switch p.ChecksState {
		case "fail":
			t = f.w.Checks + " failing"
		case "pending":
			t = f.w.Checks + " running"
		}
		names := make([]string, 0, len(p.Checks))
		for _, c := range p.Checks {
			names = append(names, c.Name)
		}
		rows = append(rows, row{checksIcon(p.ChecksState), checksColor(p.ChecksState), t,
			checksLabel(p) + " · " + strings.Join(names, ", ")})
	}
	dt, dc := decisionText(p.Decision)
	appr := fmt.Sprintf("%d approval", p.Approvals)
	if p.Approvals != 1 {
		appr += "s"
	}
	if p.Required > 0 {
		appr += fmt.Sprintf(" · %d required", p.Required)
	}
	rows = append(rows, row{"user", dc, dt, appr})
	if p.ThreadCount > 0 {
		c, t := cOK, "All "+f.w.Threads+" resolved"
		if p.Unresolved > 0 {
			c, t = cWarn, fmt.Sprintf("%d unresolved %s", p.Unresolved, f.w.Threads)
		}
		rows = append(rows, row{"cmt", c, t, fmt.Sprintf("%d in all", p.ThreadCount)})
	}
	mc, mi := cOK, "branch"
	switch p.Mergeable {
	case "conflict":
		mc, mi = cErr, "warn"
	case "blocked", "unknown":
		mc, mi = cWarn, "warn"
	}
	if p.MergeNote != "" {
		rows = append(rows, row{mi, mc, p.MergeNote, ""})
	}
	ch := float64(len(rows))*36 + 2
	if !draw {
		return ch
	}
	u.icon("merged", x+3, y+10, 16, "#b9a2f0")
	bx, bw := x+30, w-30
	u.rrect(bx, y, bw, ch, 8, cBorder)
	u.rrect(bx+1, y+1, bw-2, ch-2, 7, cBg)
	ry := y + 1
	for i, r := range rows {
		if i > 0 {
			u.hline(bx+1, ry, bw-2)
		}
		u.icon(r.icon, bx+12, ry+11, 14, r.c)
		u.text(bx+36, ry, 35, flintext.Small, cFg, r.t, 260)
		u.text(bx+36+270, ry, 35, flintext.Small, cMuted, r.s, bw-36-270-12)
		ry += 36
	}
	return ch
}

func (f *vcsExt) details(u *ui, p *pr, x, y, w float64) {
	sec := func(title string, body func(y float64) float64) {
		u.text(x, y, 20, flintext.Small, cMuted, title, w)
		y2 := body(y + 24)
		u.hline(x, y2+8, w)
		y = y2 + 18
	}
	_ = sec
	cy := y
	head := func(t string) {
		u.text(x, cy, 20, flintext.Small, cMuted, t, w)
		cy += 24
	}
	line := func() {
		u.hline(x, cy+4, w)
		cy += 16
	}
	rv := "REVIEWERS"
	if f.remote().Kind == "gitlab" {
		rv = "APPROVERS"
	}
	head(rv)
	if len(p.Reviewers) == 0 {
		u.text(x, cy, 20, flintext.Small, cDim, "none", 0)
		cy += 24
	}
	for _, r := range p.Reviewers {
		u.avatar(x, cy, 20, r.Login)
		u.text(x+28, cy, 20, flintext.Small, cFg, r.Login, w-100)
		switch r.State {
		case "APPROVED":
			u.icon("check", x+w-16, cy+3, 14, cOK)
		case "CHANGES_REQUESTED":
			u.icon("x", x+w-16, cy+3, 14, cErr)
		case "COMMENTED":
			u.icon("cmt", x+w-16, cy+3, 14, cMuted)
		default:
			u.textR(x+w, cy, 20, flintext.Small, cWarn, "pending")
		}
		cy += 26
	}
	line()
	head("ASSIGNEES")
	if len(p.Assignees) == 0 {
		u.text(x, cy, 20, flintext.Small, cDim, "none", 0)
		cy += 24
	}
	for _, a := range p.Assignees {
		u.avatar(x, cy, 20, a)
		u.text(x+28, cy, 20, flintext.Small, cFg, a, w-30)
		cy += 26
	}
	line()
	head("LABELS")
	lx := x
	if len(p.Labels) == 0 {
		u.text(x, cy, 20, flintext.Small, cDim, "none", 0)
	}
	for _, l := range p.Labels {
		cw := u.textW(flintext.Small, l) + 14
		if lx+cw > x+w {
			lx = x
			cy += 26
		}
		lx += u.chip(lx, cy, l, cAccent) + 6
	}
	cy += 30
	if p.Milestone != "" {
		line()
		head("MILESTONE")
		u.text(x, cy, 20, flintext.Small, cAccent, p.Milestone, w)
	}
}

// ---------------- commits and checks ----------------

func (f *vcsExt) drawCommits(u *ui, p *pr, x0, y0, w, h float64) {
	rowH := 44.0
	contentH := float64(len(p.Commits))*rowH + 24
	off := f.scrolled("commits", x0, y0, w, h, contentH)
	u.clip(x0, y0, w, h)
	y := y0 + 12 - off
	for i := len(p.Commits) - 1; i >= 0; i-- {
		c := p.Commits[i]
		u.avatar(x0+24, y+11, 22, c.Author)
		u.text(x0+56, y+4, 20, flintext.Small, cFg, c.Msg, w-56-140)
		u.text(x0+56, y+22, 18, flintext.Small, cMuted, c.Author+" · "+ago(c.When), w-200)
		sha := c.SHA
		if len(sha) > 7 {
			sha = sha[:7]
		}
		u.textR(w-24, y, rowH, flintext.Mono, cMuted, sha)
		u.hline(x0+20, y+rowH-1, w-40)
		y += rowH
	}
	u.unclip()
	scrollbar(u, w-8, y0, h, contentH, off)
}

func durText(c check) string {
	if c.Started.IsZero() {
		return ""
	}
	end := c.Ended
	if end.IsZero() {
		end = timeNow()
	}
	d := end.Sub(c.Started)
	switch {
	case d < 0:
		return ""
	case d < 60e9:
		return strconv.Itoa(int(d.Seconds())) + "s"
	case d < 3600e9:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

func checkKey(c check) string { return c.Name + "|" + strconv.FormatInt(c.ID, 10) }

func (f *vcsExt) drawChecks(u *ui, p *pr, x0, y0, w, h float64) {
	if len(p.Checks) == 0 {
		u.text(x0+24, y0+20, 20, flintext.Small, cMuted, "No "+strings.ToLower(f.w.Checks)+" on the head commit", 0)
		return
	}
	gl := f.remote().Kind == "gitlab"
	// groups in first-seen order
	var groups []string
	byGroup := map[string][]int{}
	pass, fail, run := 0, 0, 0
	for i, c := range p.Checks {
		g := c.Group
		if g == "" {
			g = "Other"
		}
		if _, ok := byGroup[g]; !ok {
			groups = append(groups, g)
		}
		byGroup[g] = append(byGroup[g], i)
		switch c.State {
		case "pass":
			pass++
		case "fail":
			fail++
		case "pending":
			run++
		}
	}
	// the head: counts and the retries of everything
	hy := y0 + 12
	sum := fmt.Sprintf("%d passed", pass)
	if fail > 0 {
		sum += fmt.Sprintf(" · %d failed", fail)
	}
	if run > 0 {
		sum += fmt.Sprintf(" · %d running", run)
	}
	u.text(x0+24, hy, 30, flintext.Small, cMuted, sum, w/2)
	rx := w - 24
	rx -= u.cbtnW("refresh", "Refresh")
	u.cbtn(rx, hy, "refresh", "Refresh", cBg, cBorder, cFg, "refreshpr")
	if gl && len(p.Checks) > 0 && p.Checks[0].RunID > 0 {
		rx -= 8 + u.cbtnW("restart", "Run pipeline again")
		u.cbtn(rx, hy, "restart", "Run pipeline again", cBg, cBorder, cFg, "rerunrun:0:all")
	}
	if fail > 0 {
		label := "Re-run all failed"
		if gl {
			label = "Retry failed jobs"
		}
		rx -= 8 + u.cbtnW("restart", label)
		u.cbtn(rx, hy, "restart", label, cPrimBg, cPrimBd, cWhite, "rerunfailed")
	}
	top := hy + 42
	u.hline(x0, top-1, w)
	vh := y0 + h - top
	rowH := 40.0
	contentH := 8.0
	for _, g := range groups {
		contentH += 36
		contentH += float64(len(byGroup[g])) * rowH
		contentH += 10
	}
	off := f.scrolled("checks", x0, top, w, vh, contentH)
	u.clip(x0, top, w, vh)
	y := top + 8 - off
	for _, g := range groups {
		idx := byGroup[g]
		gp, gf := 0, 0
		var run0 check
		for _, i := range idx {
			if p.Checks[i].State == "pass" {
				gp++
			}
			if p.Checks[i].State == "fail" {
				gf++
			}
			if run0.RunID == 0 {
				run0 = p.Checks[i]
			}
		}
		u.text(x0+24, y, 36, flintext.Small, cFg, g, w/2)
		gs := fmt.Sprintf("%d/%d", gp, len(idx))
		u.text(x0+24+u.textW(flintext.Small, g)+10, y, 36, flintext.Small, cMuted, gs, 0)
		if !gl && run0.RunID > 0 {
			bx := w - 24
			bx -= u.cbtnW("", "Re-run all jobs")
			u.cbtn(bx, y+3, "", "Re-run all jobs", cPanel, cBorder, cMuted, "rerunrun:"+strconv.Itoa(idx[0])+":all")
			if gf > 0 {
				bx -= 8 + u.cbtnW("", "Re-run failed jobs")
				u.cbtn(bx, y+3, "", "Re-run failed jobs", cBg, cBorder, cFg, "rerunrun:"+strconv.Itoa(idx[0])+":failed")
			}
		}
		y += 36
		for _, i := range idx {
			c := p.Checks[i]
			col := checksColor(c.State)
			ic := checksIcon(c.State)
			if c.State == "skip" {
				col, ic = cDim, "dot"
			}
			// a check's log opens in an editor tab; one that never ran has none
			reading := f.logFor == checkKey(c)
			hasLog := c.ID > 0 && c.State != "skip"
			if u.over(x0+16, y, w-32, rowH) {
				u.rrect(x0+16, y, w-32, rowH-2, 6, cHover)
			}
			u.icon(ic, x0+28, y+12, 14, col)
			// right side: buttons, duration, result
			bx := w - 28
			if c.URL != "" {
				bx -= 28
				u.iconBtn(bx, y+5, "ext", cMuted, "url:"+c.URL)
			}
			if c.ID > 0 && c.State != "pending" {
				bx -= 28
				u.iconBtn(bx, y+5, "restart", cMuted, "rerun:"+strconv.Itoa(i))
			}
			if hasLog {
				bx -= 28
				if reading {
					u.spinner(bx+7, y+12, 14)
				} else {
					u.iconBtn(bx, y+5, "list", cMuted, "log:"+strconv.Itoa(i))
				}
			}
			bx -= 12
			if d := durText(c); d != "" {
				dw := u.textW(flintext.Small, d)
				u.text(bx-dw, y, rowH, flintext.Small, cMuted, d, 0)
				bx -= dw + 16
			}
			res := strings.ReplaceAll(c.Result, "_", " ")
			if res == "" {
				res = c.State
			}
			rw := u.textW(flintext.Small, res)
			u.text(bx-rw, y, rowH, flintext.Small, col, res, 0)
			bx -= rw + 16
			nw := u.text(x0+52, y, rowH, flintext.Small, cFg, c.Name, (bx-x0-52)*0.55)
			if c.Summary != "" {
				u.text(x0+52+nw+12, y, rowH, flintext.Small, cMuted, c.Summary, bx-(x0+52+nw+12)-8)
			}
			if hasLog {
				u.hit(x0+16, y, bx-x0-16, rowH, "log:"+strconv.Itoa(i))
			} else if c.URL != "" {
				u.hit(x0+16, y, bx-x0-16, rowH, "url:"+c.URL)
			}
			y += rowH
		}
		y += 10
	}
	u.unclip()
	scrollbar(u, w-8, top, vh, contentH, off)
}

// cleanLog: lines without colour codes and without GitHub's timestamps
func cleanLog(t string) []string {
	t = stripANSI(strings.ReplaceAll(t, "\r\n", "\n"))
	var out []string
	for _, ln := range strings.Split(t, "\n") {
		if i := strings.LastIndexByte(ln, '\r'); i >= 0 {
			ln = ln[i+1:]
		}
		// 2026-12-22T06:03:34.1234567Z text
		if len(ln) > 29 && ln[4] == '-' && ln[10] == 'T' && ln[28] == 'Z' {
			ln = ln[29:]
		} else if len(ln) > 21 && ln[4] == '-' && ln[10] == 'T' {
			if sp := strings.IndexByte(ln, ' '); sp > 18 && sp < 36 {
				ln = ln[sp+1:]
			}
		}
		ln = strings.ReplaceAll(ln, "\t", "    ")
		out = append(out, ln)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return out
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// ---------------- files changed ----------------

func (f *vcsExt) drawFiles(u *ui, p *pr, x0, y0, w, h float64) {
	// left: the files; right: the selected file's threads, pending comments and the line composer.
	// The diff itself is flint's diff tab (Open diff, or a file in the sidebar).
	lw := 300.0
	if w < 820 {
		lw = 220
	}
	if f.sideVisible {
		lw = 0 // the sidebar lists the files
	} else {
		u.p.Rect(x0+lw, y0, 1, h, cBorder)
	}
	threads := map[string]int{}
	for _, t := range p.Threads {
		if !t.Resolved {
			threads[t.Path]++
		}
	}
	pendBy := map[string]int{}
	for _, c := range f.pending[p.Num] {
		pendBy[c.Path]++
	}
	rowH := 30.0
	listH := float64(len(p.Files))*rowH + 16
	files := p.Files
	if lw == 0 {
		files = nil
	}
	loff := f.scrolled("filelist", x0, y0, lw, h, listH)
	u.clip(x0, y0, maxf(lw, 1), h)
	y := y0 + 8 - loff
	for _, fl := range files {
		lit := f.selFile == fl.Path
		if lit {
			u.rrect(x0+6, y, lw-12, rowH-2, 6, cActive)
		} else if u.over(x0+6, y, lw-12, rowH-2) {
			u.rrect(x0+6, y, lw-12, rowH-2, 6, cHover)
		}
		u.fileBadge(x0+14, y+6.5, fl.Path)
		right := x0 + lw - 14
		cnt := fmt.Sprintf("+%d", fl.Add)
		if fl.Del > 0 {
			cnt += fmt.Sprintf(" −%d", fl.Del)
		}
		cw := u.textW(flintext.Small, cnt)
		u.text(right-cw, y, rowH-2, flintext.Small, cMuted, cnt, 0)
		right -= cw + 8
		if n := threads[fl.Path] + pendBy[fl.Path]; n > 0 {
			s := strconv.Itoa(n)
			sw := u.textW(flintext.Small, s)
			u.text(right-sw, y, rowH-2, flintext.Small, cWarn, s, 0)
			u.icon("cmt", right-sw-14, y+8.5, 11, cWarn)
			right -= sw + 20
		}
		u.text(x0+36, y, rowH-2, flintext.Small, cFg, filepath.Base(fl.Path), right-x0-40)
		u.hit(x0+6, y, lw-12, rowH-2, "file:"+fl.Path)
		y += rowH
	}
	u.unclip()

	// the selected file
	rx, rw := x0+lw+1, w-lw-1
	if lw == 0 {
		rx, rw = x0, w
	}
	if f.selFile == "" {
		u.text(rx+24, y0+20, 20, flintext.Small, cMuted, "Choose a file", 0)
		return
	}
	var fl file
	for _, x := range p.Files {
		if x.Path == f.selFile {
			fl = x
		}
	}
	// its header, as the diff's file header
	hy := y0
	u.p.Rect(rx, hy, rw, 40, cPanel)
	u.fileBadge(rx+16, hy+12.5, f.selFile)
	dir := filepath.Dir(f.selFile)
	tx := rx + 40
	if dir != "." {
		tx += u.text(tx, hy, 40, flintext.Small, cMuted, dir+"/", 0)
	}
	tx += u.text(tx, hy, 40, flintext.Small, cFg, filepath.Base(f.selFile), 0)
	cnt := fmt.Sprintf("+%d", fl.Add)
	if fl.Del > 0 {
		cnt += fmt.Sprintf(" −%d", fl.Del)
	}
	ow := u.cbtnW("code", "Open diff")
	u.cbtn(rx+rw-16-ow, hy+5, "code", "Open diff", cBg, cBorder, cFg, "diff:"+f.selFile)
	u.textR(rx+rw-16-ow-12, hy, 40, flintext.Small, cMuted, cnt)
	u.hline(rx, hy+40, rw)

	var ts []*thread
	for i := range p.Threads {
		if p.Threads[i].Path == f.selFile {
			ts = append(ts, &p.Threads[i])
		}
	}
	type pend struct {
		i int
		c newComment
	}
	var ps []pend
	for i, c := range f.pending[p.Num] {
		if c.Path == f.selFile {
			ps = append(ps, pend{i, c})
		}
	}
	cx, cw := rx+20, rw-40
	measure := func(draw bool, top float64) float64 {
		y := top
		if f.line != nil && f.line.Path == f.selFile {
			y += f.lineComposer(u, cx, y, cw, draw) + 14
		}
		for _, pc := range ps {
			y += f.pendingCard(u, cx, y, cw, pc.i, pc.c, draw) + 10
		}
		for _, t := range ts {
			y += f.threadCard(u, cx, y, cw, t, false, draw) + 12
		}
		if f.line == nil && len(ps) == 0 && len(ts) == 0 && draw {
			u.text(cx, y, 20, flintext.Small, cMuted, "No comments on this file.", cw)
			u.text(cx, y+22, 20, flintext.Small, cDim, "Open diff, then Alt+C (or the + by a line) to comment on a line.", cw)
		}
		return y - top + 40
	}
	top := hy + 41
	vh := y0 + h - top
	contentH := measure(false, 0) + 16
	if f.jump != "" {
		// scroll the thread asked for into view
		yy := 16.0
		if f.line != nil && f.line.Path == f.selFile {
			yy += f.lineComposer(u, cx, 0, cw, false) + 14
		}
		for _, pc := range ps {
			yy += f.pendingCard(u, cx, 0, cw, pc.i, pc.c, false) + 10
		}
		for _, t := range ts {
			if t.ID == f.jump {
				break
			}
			yy += f.threadCard(u, cx, 0, cw, t, false, false) + 12
		}
		f.scroll["files"] = maxf(0, yy-16)
	}
	off := f.scrolled("files", rx, top, rw, vh, contentH)
	u.clip(rx, top, rw, vh)
	measure(true, top+16-off)
	u.unclip()
	scrollbar(u, rx+rw-8, top, vh, contentH, off)
}

func (f *vcsExt) lineComposer(u *ui, x, y, w float64, draw bool) float64 {
	l := f.line
	taH := 80.0
	ch := 34 + taH + 16 + 44
	if !draw {
		return ch
	}
	u.rrect(x, y, w, ch, 8, cActiveB)
	u.rrect(x+1, y+1, w-2, ch-2, 7, cPanel)
	loc := fmt.Sprintf("line %d", l.Line)
	if l.StartLine > 0 {
		loc = fmt.Sprintf("lines %d–%d", l.StartLine, l.Line)
	}
	side := "new"
	if l.Side == "old" {
		side = "old"
	}
	u.text(x+12, y, 34, flintext.Small, cMuted, "Comment on "+loc+" ("+side+" side) of "+filepath.Base(l.Path), w-24)
	u.hline(x+1, y+34, w-2)
	u.textarea(x+12, y+42, w-24, taH, taH, "line", "Your comment… Return for a new line, Cmd+Return adds it to the review")
	by := y + ch - 42
	aw := u.cbtnW("", "Add to review")
	u.cbtn(x+w-12-aw, by, "", "Add to review", cPrimBg, cPrimBd, cWhite, "lineadd")
	sw := u.cbtnW("", "Add single comment")
	u.cbtn(x+w-12-aw-8-sw, by, "", "Add single comment", cBg, cBorder, cFg, "linesingle")
	cw := u.cbtnW("", "Cancel")
	u.cbtn(x+w-12-aw-8-sw-8-cw, by, "", "Cancel", cPanel, cPanel, cMuted, "linecancel")
	return ch
}

func (f *vcsExt) pendingCard(u *ui, x, y, w float64, i int, c newComment, draw bool) float64 {
	lines := u.paras(c.Body, w-24, 10)
	lh := u.metric(flintext.Small).LineHeight + 4
	ch := 34 + 8 + float64(len(lines))*lh + 8
	if !draw {
		return ch
	}
	u.rrect(x, y, w, ch, 8, cWarn)
	u.rrect(x+1, y+1, w-2, ch-2, 7, cPanel)
	loc := fmt.Sprintf("line %d", c.Line)
	if c.StartLine > 0 {
		loc = fmt.Sprintf("lines %d–%d", c.StartLine, c.Line)
	}
	u.text(x+12, y, 34, flintext.Small, cWarn, "Pending · "+loc, w-60)
	u.iconBtn(x+w-34, y+3, "trash", cMuted, "pendingdel:"+strconv.Itoa(i))
	u.hline(x+1, y+34, w-2)
	ty := y + 34 + 8
	for _, ln := range lines {
		if ln != "" {
			u.p.Text(x+12, ty, flintext.Small, flintext.Left, cFg, ln)
		}
		ty += lh
	}
	return ch
}

// popManage: what the author (or anyone with rights) can do besides reviewing
func (f *vcsExt) popManage(u *ui, p *pr, right, top float64) {
	gl := f.remote().Kind == "gitlab"
	type item struct {
		icon, label, sub, act string
		c                     flintext.Color
	}
	var items []item
	switch p.State {
	case "draft":
		items = append(items, item{"eye", "Ready for review", "Take it out of draft", "ready", cFg})
	case "open":
		items = append(items, item{"pr", "Convert to draft", "Not ready for review yet", "todraft", cFg})
	}
	if p.State == "open" || p.State == "draft" {
		sub := "Merge " + p.Base + "'s new commits into " + p.Head
		if gl {
			sub = "Rebase " + p.Head + " onto " + p.Base
		}
		items = append(items, item{"refresh", "Update branch", sub, "update", cFg},
			item{"user", "Request reviewers…", "By username; org/team on GitHub", "reviewers", cFg})
	}
	items = append(items, item{"file", "Edit title…", clip(p.Title, 44), "title", cFg})
	switch p.State {
	case "open", "draft":
		items = append(items, item{"prclosed", "Close " + f.w.PR, "Without merging; it can be reopened", "close", cErr})
	case "closed":
		items = append(items, item{"pr", "Reopen", "Open it again", "reopen", cFg})
	}
	pw := 340.0
	ph := 12 + float64(len(items))*44 + 8
	x := right - pw
	if x < 8 {
		x = 8
	}
	y := top
	u.rrect(x-1, y-1, pw+2, ph+2, 11, cPop)
	u.rrect(x, y, pw, ph, 10, cBorder)
	u.rrect(x+1, y+1, pw-2, ph-2, 9, cPanel)
	u.hit(x, y, pw, ph, "pop")
	cy := y + 8
	for _, it := range items {
		if u.over(x+6, cy, pw-12, 42) {
			u.rrect(x+6, cy, pw-12, 42, 6, cHover)
		}
		u.icon(it.icon, x+16, cy+13, 15, it.c)
		u.text(x+42, cy+4, 18, flintext.Small, it.c, it.label, pw-56)
		u.text(x+42, cy+21, 16, flintext.Small, cMuted, it.sub, pw-56)
		u.hit(x+6, cy, pw-12, 42, it.act)
		cy += 44
	}
}
