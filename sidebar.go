package main

// The sidebar: the remote and who is signed in, this branch's pull request, then the lists' views or,
// while a pull request's Files changed shows, its files the way Source Control lists them.

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/flint-editor/extension-protocol/go/flintext"
)

// fileBadge: a small coloured square naming the file's kind, as the icon themes do
func (u *ui) fileBadge(x, y float64, path string) {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	c := flintext.Color("#9497a1")
	switch ext {
	case "go":
		c = "#4fb6d6"
	case "md", "txt", "rst":
		c = "#8f9df5"
	case "yml", "yaml", "toml", "ini", "json":
		c = "#e0b46c"
	case "py":
		c = "#6fa8dc"
	case "js", "mjs", "cjs", "ts", "tsx", "jsx":
		c = "#e8d06a"
	case "rs":
		c = "#e09a6c"
	case "s", "asm", "c", "h", "cc", "cpp":
		c = "#a3b6c9"
	case "sh", "zsh", "bash":
		c = "#93d08e"
	case "html", "css", "scss":
		c = "#e6a0c8"
	}
	label := strings.ToUpper(ext)
	if len(label) > 2 {
		label = label[:2]
	}
	if label == "" {
		label = "·"
	}
	u.rrect(x, y, 15, 15, 3, c)
	u.p.Text(x+7.5, y+(15-u.metric(flintext.Small).LineHeight)/2, flintext.Small, flintext.Center, "#15161a", label)
}

func statusColor(s string) flintext.Color {
	switch s {
	case "A":
		return cOK
	case "D":
		return cErr
	}
	return cWarn
}

func (f *forgeExt) drawSidebar(u *ui, w, h float64) {
	u.p.Rect(0, 0, w, h, cPanel)
	r := f.remote()
	kind := "GITHUB"
	if r.Kind == "gitlab" {
		kind = "GITLAB"
	}
	_ = kind // flint's place header names the view
	u.iconBtn(w-36, 4, "refresh", cMuted, "refresh")
	if f.h != nil {
		u.iconBtn(w-64, 4, "ext", cMuted, "web")
	}
	x, cw := 8.0, w-16
	y := 36.0

	// the remote
	u.rrect(x, y, cw, 46, 8, cBorder)
	u.rrect(x+1, y+1, cw-2, 44, 7, cBg)
	if r.Host != "" && u.over(x, y, cw-30, 46) {
		u.rrect(x+1, y+1, cw-2, 44, 7, cHover)
	}
	icon := "gh"
	if r.Kind == "gitlab" {
		icon = "gl"
	}
	if r.Host == "" {
		icon = "branch"
	}
	u.icon(icon, x+10, y+15, 16, cFg)
	name := r.slug()
	if r.Host == "" {
		name = "no remote"
	}
	u.text(x+36, y+6, 18, flintext.Small, cFg, name, cw-36-28)
	who := r.Host
	if f.me != "" {
		who = f.me + " · " + r.Host
	}
	u.text(x+36, y+24, 16, flintext.Small, cMuted, who, cw-36-28)
	if r.Host != "" {
		// the card switches the account (several on one host: gh's, flint's tokens)
		u.icon("chev", x+cw-22, y+17, 12, cMuted)
		u.hit(x, y, cw-30, 46, "account")
		u.hit(x+cw-30, y, 30, 46, "account")
	}
	if len(f.remotes) > 1 {
		u.iconBtn(w-92, 4, "branch", cMuted, "remote")
	}
	y += 46 + 12

	if f.authErr != "" {
		u.rrect(x, y, cw, 74, 8, cBorder)
		u.rrect(x+1, y+1, cw-2, 72, 7, cBg)
		lines := u.wrap(flintext.Small, f.authErr, cw-24, 2)
		for i, ln := range lines {
			u.text(x+12, y+8+float64(i)*16, 16, flintext.Small, cMuted, ln, 0)
		}
		if f.h != nil {
			bx := x + 12
			if f.canImport {
				bx += u.tbtn(bx, y+38, "gh", "Import from gh", true, false, "importgh") + 8
				u.tbtn(bx, y+38, "user", "Token", false, false, "signin")
			} else {
				u.tbtn(bx, y+38, "user", "Sign in", true, false, "signin")
			}
		}
		y += 74 + 12
	}

	// this branch
	u.text(16, y, 18, flintext.Small, cMuted, "THIS BRANCH", 0)
	y += 22
	if bp := f.branchPR; bp != nil {
		lit := f.pageName == "pr" && f.curNum == bp.Num && f.page.view != 0
		bd := cBorder
		if lit {
			bd = cActiveB
		}
		u.rrect(x, y, cw, 52, 8, bd)
		u.rrect(x+1, y+1, cw-2, 50, 7, cBg)
		if lit {
			u.rrect(x+1, y+1, cw-2, 50, 7, cActive)
		} else if u.over(x, y, cw, 52) {
			u.rrect(x+1, y+1, cw-2, 50, 7, cHover)
		}
		u.icon(prIcon(bp.State), x+10, y+9, 14, prColor(bp.State))
		numS := f.w.Num + strconv.Itoa(bp.Num)
		nw := u.textR(x+cw-10, y+4, 20, flintext.Small, cMuted, numS)
		u.text(x+30, y+4, 20, flintext.Small, cFg, bp.Title, cw-30-nw-16)
		sx := x + 30
		sx = f.miniStat(u, sx, y+28, checksIcon(bp.ChecksState), checksColor(bp.ChecksState), checksLabel(bp))
		if bp.Decision == "APPROVED" {
			sx = f.miniStat(u, sx, y+28, "check", cOK, "approved")
		} else if bp.Decision == "CHANGES_REQUESTED" {
			sx = f.miniStat(u, sx, y+28, "x", cErr, "changes")
		}
		if bp.Unresolved > 0 {
			f.miniStat(u, sx, y+28, "cmt", cWarn, strconv.Itoa(bp.Unresolved))
		}
		u.hit(x, y, cw, 52, "pr:"+strconv.Itoa(bp.Num))
		y += 52 + 14
	} else {
		msg := "No open " + f.wordPR() + " for this branch"
		if f.branch != "" {
			msg = "No open " + f.wordPR() + " for " + f.branch
		}
		lines := u.wrap(flintext.Small, msg, cw-16, 2)
		for i, ln := range lines {
			u.text(16, y+float64(i)*16, 16, flintext.Small, cDim, ln, 0)
		}
		y += float64(len(lines))*16 + 14
	}

	if f.pageName == "pr" && f.tab == "files" && f.cur != nil && f.page.view != 0 {
		f.sideFiles(u, x, y, cw, h)
	} else {
		f.sideViews(u, x, y, cw)
	}

	// the foot
	fy := h - 30
	u.hline(x, fy, cw)
	when := "not synced yet"
	if f.listBusy {
		when = "syncing…"
	} else if !f.listAt.IsZero() {
		when = "synced " + ago(f.listAt)
	}
	u.icon("clock", 16, fy+9, 12, cMuted)
	u.text(34, fy, 30, flintext.Small, cMuted, when, cw-30)
}

func (f *forgeExt) wordPR() string {
	if f.h == nil {
		return "pull request"
	}
	return f.w.PR
}

func (f *forgeExt) miniStat(u *ui, x, y float64, icon string, c flintext.Color, label string) float64 {
	if label == "" {
		return x
	}
	u.icon(icon, x, y+2, 11, c)
	tw := u.text(x+14, y, 16, flintext.Small, c, label, 0)
	return x + 14 + tw + 10
}

func (f *forgeExt) sideViews(u *ui, x, y, cw float64) {
	title := "PULL REQUESTS"
	if f.h != nil {
		title = strings.ToUpper(f.w.PRs)
	}
	u.text(16, y, 18, flintext.Small, cMuted, title, 0)
	y += 22
	type row struct {
		k     filterKind
		label string
	}
	rows := []row{{fReview, "Review requested"}, {fMine, "Created by me"}, {fAssigned, "Assigned to me"}, {fAll, "All open"}}
	for _, r := range rows {
		lit := f.pageName == "list" && f.filter == r.k && f.page.view != 0
		if lit {
			u.rrect(x, y, cw, 28, 6, cActive)
		} else if u.over(x, y, cw, 28) {
			u.rrect(x, y, cw, 28, 6, cHover)
		}
		u.text(x+14, y, 28, flintext.Small, cFg, r.label, cw-60)
		if n, ok := f.counts[r.k]; ok {
			u.textR(x+cw-10, y, 28, flintext.Small, cMuted, strconv.Itoa(n))
		}
		u.hit(x, y, cw, 28, "view:"+string(r.k))
		y += 29
	}
}

func (f *forgeExt) sideFiles(u *ui, x, y, cw, h float64) {
	p := f.cur
	viewedN := 0
	u.text(16, y, 18, flintext.Small, cMuted, "FILES CHANGED", 0)
	u.textR(x+cw-8, y, 18, flintext.Small, cMuted, strconv.Itoa(len(p.Files)))
	y += 22
	threads := map[string]int{}
	for _, t := range p.Threads {
		if !t.Resolved {
			threads[t.Path]++
		}
	}
	for _, c := range f.pending[p.Num] {
		threads[c.Path] += 0
	}
	_ = viewedN
	maxY := h - 40
	for _, fl := range p.Files {
		if y+26 > maxY {
			u.text(16, y, 20, flintext.Small, cDim, "more in Files changed", 0)
			break
		}
		lit := f.selFile == fl.Path
		if lit {
			u.rrect(x, y, cw, 26, 6, cActive)
		} else if u.over(x, y, cw, 26) {
			u.rrect(x, y, cw, 26, 6, cHover)
		}
		u.fileBadge(x+10, y+5.5, fl.Path)
		base := filepath.Base(fl.Path)
		dir := filepath.Base(filepath.Dir(fl.Path))
		if dir == "." {
			dir = ""
		}
		right := x + cw - 10
		u.text(right-8, y, 26, flintext.Small, statusColor(fl.Status), fl.Status, 0)
		right -= 18
		if n := threads[fl.Path]; n > 0 {
			s := strconv.Itoa(n)
			tw := u.textW(flintext.Small, s)
			u.text(right-tw, y, 26, flintext.Small, cWarn, s, 0)
			u.icon("cmt", right-tw-14, y+7.5, 11, cWarn)
			right -= tw + 20
		}
		bw := u.text(x+32, y, 26, flintext.Small, cFg, base, right-x-36)
		if dir != "" {
			u.text(x+32+bw+8, y, 26, flintext.Small, cMuted, dir, right-(x+32+bw+8)-4)
		}
		u.hit(x, y, cw, 26, "file:"+fl.Path)
		y += 27
	}
}
