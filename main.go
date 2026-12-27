// GitHub & GitLab for flint: a sidebar in the panel bar (place = rail) with the remote, the pull or
// merge request of the checked-out branch and the lists, and one editor tab the extension draws for
// the list and for a pull request (Overview, Commits, Checks, Files changed). Comment, Approve and
// Merge stay at the tab's top right. A file's changes open in flint's own diff tab; the review's
// threads are drawn on its lines and Alt+C there comments on a line (flint's diff-notes feature).
package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flint-editor/extension-protocol/go/flintext"
)

type surface struct {
	spin   bool // its last frame had a spinner
	view   flintext.View
	w, h   float64
	m      flintext.Metrics
	mx, my float64
	hits   []hit
	hover  string
	dirty  bool
}

type scrollBox struct {
	x, y, w, h float64
	key        string
}

// diffKey: a diff view the extension opened, and the notes it gave flint for it
type diffKey struct{ rev1, rev2, path string }

type vcsExt struct {
	ext     *flintext.Ext
	project string

	mu        sync.Mutex
	remotes   []remote
	rix       int
	h         host
	w         words
	me        string
	tokenSrc  string
	accounts  []account
	acct      int
	canImport bool
	demo      bool
	demoMe    string // gh knows accounts whose tokens the sandbox cannot read: Import from gh
	authErr   string // why the host cannot be used: no token, refused, no remote
	branch    string

	list     []pr
	listErr  string
	listBusy bool
	listAt   time.Time
	filter   filterKind
	state    string // Open Draft Merged Closed
	counts   map[filterKind]int
	branchPR *pr // the open PR whose head is the checked-out branch

	cur     *pr
	curNum  int
	prErr   string
	prBusy  bool
	pending map[int][]newComment // the pending review's line comments, per PR

	side, page  surface
	sideVisible bool
	pageName    string // list pr
	tab         string // overview commits checks files
	selFile     string
	menu        string // comment review merge
	kind        int    // 0 approve 1 changes 2 comment
	method      int
	delBranch   bool
	whenReady   bool
	focus       string
	inputs      map[string]string
	scroll      map[string]float64
	scrollMax   map[string]float64
	scrollBoxes []scrollBox
	line        *newComment // the line comment being written (from the diff)
	jump        string      // a thread to scroll to
	busy        string      // an action in flight
	note        string
	noteAt      time.Time
	noteErr     bool

	diffs  map[diffKey]bool
	logFor string            // the check whose log is being read
	logs   map[string]string // check key -> its log
	gitOK  bool

	quick   map[int64]func(ev flintext.QuickEvent)
	kick    chan struct{}
	drawReq chan struct{}
}

func main() {
	f := &vcsExt{filter: fReview, state: "Open", pageName: "list", tab: "overview", delBranch: true,
		inputs: map[string]string{}, scroll: map[string]float64{}, scrollMax: map[string]float64{},
		counts: map[filterKind]int{}, pending: map[int][]newComment{}, diffs: map[diffKey]bool{}, logs: map[string]string{},
		quick: map[int64]func(flintext.QuickEvent){}, kick: make(chan struct{}, 1), drawReq: make(chan struct{}, 1)}
	f.side.m, f.page.m = flintext.DefaultMetrics, flintext.DefaultMetrics
	f.side.mx, f.side.my, f.page.mx, f.page.my = -1, -1, -1, -1
	flintext.RunWith([]string{flintext.FeatureViews, flintext.FeatureViewTree, flintext.FeatureViewKeys, flintext.FeatureQuickInput,
		flintext.FeatureTerminals, flintext.FeatureURLs, flintext.FeatureGitData, flintext.FeatureSecrets, "diff-notes",
		// flint-personal, where the editor has them: a line comment is written in a box under the diff's
		// line (its text comes as diff-comment-text), and flint draws a picture's Markdown (md.go)
		"diff-compose", "picture-markdown"}, f)
}

func (f *vcsExt) Ready(ext *flintext.Ext, project string) {
	f.ext = ext
	f.project = project
	if ext.Has("picture-markdown") { // flint draws Markdown itself (md.go)
		mdHost, mdReady = ext.Request, func() {
			f.mu.Lock()
			f.page.dirty = true
			f.mu.Unlock()
			f.redraw()
		}
	}
	f.gitOK = true
	go f.connect()
	go f.refresher()
	go f.drawer()
	go f.spinTicker()
}

// spinTicker: a surface that shows a spinner is drawn again while it does
func (f *vcsExt) spinTicker() {
	for range time.Tick(80 * time.Millisecond) {
		f.mu.Lock()
		any := false
		if f.side.spin && f.side.view != 0 {
			f.side.dirty, any = true, true
		}
		if f.page.spin && f.page.view != 0 {
			f.page.dirty, any = true, true
		}
		f.mu.Unlock()
		if any {
			f.redraw()
		}
	}
}

func (f *vcsExt) Event(ext *flintext.Ext, ev flintext.Event) {
	switch ev.Name {
	case "project":
		if len(ev.Args) > 0 {
			f.mu.Lock()
			f.project = ev.Args[len(ev.Args)-1]
			f.mu.Unlock()
			go f.connect()
		}
	case "git":
		// "0 git changed": the branch may have moved
		go f.readBranch()
	case "diff-note":
		if len(ev.Args) > 0 {
			go f.onDiffNote(ev.Args[0])
		}
	case "diff-comment":
		go f.onDiffComment(ev)
	case "diff-comment-text":
		go f.onDiffCommentText(ev)
	}
}

func (f *vcsExt) Run(ext *flintext.Ext, command string, doc flintext.Doc) {
	switch command {
	case "vcs.pull_requests":
		go f.openList(fReview)
	case "vcs.this_branch":
		go f.openBranchPR()
	case "vcs.refresh":
		f.refreshNow()
	case "vcs.sign_in":
		go f.signIn()
	case "vcs.sign_out":
		go f.signOut()
	case "vcs.switch_remote":
		go f.pickRemote()
	case "vcs.switch_account":
		go f.pickAccount()
	case "vcs.open_on_web":
		go f.openWeb()
	}
}

// ---------------- the host ----------------

func (f *vcsExt) connect() {
	f.mu.Lock()
	project := f.project
	f.mu.Unlock()
	rs := remotesOf(project, strings.Split(os.Getenv("FLINT_VCS_GITLAB_HOSTS"), ","))
	f.ext.Logf("connect: project %q, %d remotes, state %s", project, len(rs), stateDir())
	f.mu.Lock()
	f.remotes = rs
	if f.rix >= len(rs) {
		f.rix = 0
	}
	f.h, f.me, f.authErr, f.tokenSrc, f.canImport = nil, "", "", "", false
	f.list, f.cur, f.branchPR = nil, nil, nil
	if len(rs) == 0 {
		f.authErr = "This project has no GitHub or GitLab remote"
		f.dirtyAll()
		f.mu.Unlock()
		f.redraw()
		return
	}
	r := rs[f.rix]
	f.dirtyAll()
	f.mu.Unlock()
	f.redraw()
	if demoOn() {
		d := newDemo(r.Kind)
		me := "shubham076"
		if b, err := os.ReadFile(filepath.Join(stateDir(), "demo")); err == nil && strings.TrimSpace(string(b)) != "" {
			me = strings.Fields(string(b))[0]
		}
		f.mu.Lock()
		f.h, f.w, f.me, f.demo, f.demoMe = d, d.Words(), me, true, me
		f.dirtyAll()
		f.mu.Unlock()
		f.refreshNow()
		return
	}
	accts := accountsFor(r.Kind, r.Host, f.storedAccounts(r))
	f.ext.Logf("connect: %s %s: %d accounts (gh: %s)", r.Kind, r.Host, len(accts), lastRunErr)
	mk := func(tok string) host {
		if r.Kind == "github" {
			return newGitHub(r, tok)
		}
		return newGitLab(r, tok)
	}
	// try the chosen account first, then gh's active one, then the rest: the first that can see
	// the repository is used (two accounts on github.com, one with access, is the usual case)
	want := chosenAccount(r.Host)
	order := make([]int, 0, len(accts))
	for i, a := range accts {
		if want != "" && a.Login == want {
			order = append(order, i)
		}
	}
	for i, a := range accts {
		if a.Active && (want == "" || a.Login != want) {
			order = append(order, i)
		}
	}
	for i, a := range accts {
		if !a.Active && (want == "" || a.Login != want) {
			order = append(order, i)
		}
	}
	var h host = mk("")
	pick, firstErr := -1, ""
	for _, i := range order {
		hh := mk(accts[i].token)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		me, err := hh.Me(ctx)
		if err == nil {
			accts[i].Login = me
			err = hh.CanSee(ctx)
		}
		cancel()
		if err == nil {
			h, pick = hh, i
			break
		}
		f.ext.Logf("connect: account %s: %v", accts[i].label(), err)
		if firstErr == "" {
			firstErr = accts[i].label() + ": " + errText(err)
		}
	}
	f.mu.Lock()
	f.h, f.w, f.accounts, f.acct = h, h.Words(), accts, pick
	switch {
	case len(accts) == 0 && r.Kind == "github" && len(f.ghUsersOf(r)) > 0:
		f.authErr = "gh is signed in as " + strings.Join(f.ghUsersOf(r), ", ") + ": import those accounts, or sign in with a token"
		f.canImport = true
	case len(accts) == 0:
		f.authErr = "Sign in to " + h.Words().Host + " (" + r.Host + ")"
	case pick < 0:
		f.authErr = "No account here can open " + r.slug() + " (" + firstErr + ")"
	default:
		f.me, f.tokenSrc = accts[pick].Login, accts[pick].Source
	}
	f.dirtyAll()
	f.mu.Unlock()
	f.readBranch()
	f.refreshNow()
	f.redraw()
}

func (f *vcsExt) readBranch() {
	f.mu.Lock()
	ext := f.ext
	f.mu.Unlock()
	if ext == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	repo, err := ext.GitRepo(ctx)
	cancel()
	if err != nil {
		return
	}
	f.mu.Lock()
	if repo.Branch != f.branch {
		f.branch = repo.Branch
		f.kickLocked()
	}
	f.mu.Unlock()
}

func (f *vcsExt) remote() remote {
	if f.rix < len(f.remotes) {
		return f.remotes[f.rix]
	}
	return remote{}
}

func (f *vcsExt) signIn() {
	f.mu.Lock()
	r := f.remote()
	f.mu.Unlock()
	if r.Host == "" {
		return
	}
	where := "https://github.com/settings/tokens (scopes: repo, read:org)"
	if r.Kind == "github" && r.Host != "github.com" {
		where = "https://" + r.Host + "/settings/tokens"
	}
	if r.Kind == "gitlab" {
		where = "https://" + r.Host + "/-/user_settings/personal_access_tokens (scope: api)"
	}
	f.openQuick(flintext.QuickInput("Sign in to "+r.Host).
		Prompt("Paste a personal access token from "+where+". flint keeps it in its state folder, readable by you only.").
		Placeholder("token").Flags("password"), func(ev flintext.QuickEvent) {
		if ev.Kind != "accept" {
			return
		}
		tok := strings.TrimSpace(ev.Text)
		if tok == "" {
			return
		}
		go func() {
			var hh host
			if r.Kind == "github" {
				hh = newGitHub(r, tok)
			} else {
				hh = newGitLab(r, tok)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			me, err := hh.Me(ctx)
			cancel()
			if err != nil {
				f.toast("That token did not work: "+errText(err), true)
				return
			}
			if err := f.keepToken(r, me, tok); err != nil {
				f.toast("Could not keep the token: "+errText(err), true)
				return
			}
			chooseAccount(r.Host, me)
			f.connect()
		}()
	})
}

func (f *vcsExt) signOut() {
	f.mu.Lock()
	r := f.remote()
	login := ""
	if f.acct >= 0 && f.acct < len(f.accounts) && f.accounts[f.acct].Source == "flint" {
		login = f.accounts[f.acct].Login
	}
	f.mu.Unlock()
	forgetToken(r.Kind, r.Host, login)
	forgetToken(r.Kind, r.Host, "")
	if login != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		f.ext.SecretDeleteContext(ctx, secretKey(r, login))
		cancel()
	}
	chooseAccount(r.Host, "")
	go f.connect()
}

// pickAccount: the accounts that can call this host (gh's several, flint's tokens, the
// environment's), another token, and signing out of flint's
func (f *vcsExt) pickAccount() {
	f.mu.Lock()
	r := f.remote()
	accts := append([]account(nil), f.accounts...)
	cur := f.acct
	f.mu.Unlock()
	if r.Host == "" {
		return
	}
	items := make([]*flintext.QuickItem, 0, len(accts)+2)
	for i, a := range accts {
		it := flintext.NewQuickItem(strconv.Itoa(i), a.label())
		d := r.Host
		if i == cur {
			d += " · in use"
		}
		items = append(items, it.Detail(d))
	}
	items = append(items, flintext.NewQuickItem("new", "Sign in with a token…").Detail("another account on "+r.Host))
	if f.hasFlintToken() {
		items = append(items, flintext.NewQuickItem("out", "Sign out").Detail("forget the token flint keeps for "+r.Host))
	}
	f.openQuick(flintext.QuickPick("Account on "+r.Host).Items(items...).Active(strconv.Itoa(cur)), func(ev flintext.QuickEvent) {
		if ev.Kind != "accept" || len(ev.IDs) == 0 {
			return
		}
		switch ev.IDs[0] {
		case "new":
			go f.signIn()
		case "out":
			go f.signOut()
		default:
			i, _ := strconv.Atoi(ev.IDs[0])
			if i >= 0 && i < len(accts) {
				chooseAccount(r.Host, accts[i].Login)
				go f.connect()
			}
		}
	})
}

func (f *vcsExt) hasFlintToken() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range f.accounts {
		if a.Source == "flint" {
			return true
		}
	}
	return false
}

func (f *vcsExt) pickRemote() {
	f.mu.Lock()
	rs := append([]remote(nil), f.remotes...)
	cur := f.rix
	f.mu.Unlock()
	if len(rs) < 2 {
		f.toast("This project has one GitHub or GitLab remote", false)
		return
	}
	items := make([]*flintext.QuickItem, 0, len(rs))
	for i, r := range rs {
		it := flintext.NewQuickItem(strconv.Itoa(i), r.slug()).Detail(r.Name + " · " + r.Host)
		items = append(items, it)
	}
	f.openQuick(flintext.QuickPick("Remote").Items(items...).Active(strconv.Itoa(cur)), func(ev flintext.QuickEvent) {
		if ev.Kind == "accept" && len(ev.IDs) > 0 {
			i, _ := strconv.Atoi(ev.IDs[0])
			f.mu.Lock()
			f.rix = i
			f.mu.Unlock()
			go f.connect()
		}
	})
}

func (f *vcsExt) openWeb() {
	f.mu.Lock()
	h, p := f.h, f.cur
	if f.pageName != "pr" {
		p = nil
	}
	f.mu.Unlock()
	if h == nil {
		return
	}
	f.ext.OpenURLContext(context.Background(), h.WebURL(p))
}

// ---------------- refresh ----------------

func (f *vcsExt) refreshNow() {
	f.mu.Lock()
	f.kickLocked()
	f.mu.Unlock()
}

func (f *vcsExt) kickLocked() {
	select {
	case f.kick <- struct{}{}:
	default:
	}
}

// refresher: the list and the open PR every 60 s while shown, at once when kicked
func (f *vcsExt) refresher() {
	t := time.NewTicker(60 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-f.kick:
		case <-t.C:
			f.mu.Lock()
			shown := f.sideVisible || f.page.view != 0
			f.mu.Unlock()
			if !shown {
				continue
			}
		}
		f.loadList()
		f.mu.Lock()
		n := 0
		if f.pageName == "pr" && f.page.view != 0 {
			n = f.curNum
		}
		f.mu.Unlock()
		if n > 0 {
			f.loadPR(n, false)
		}
	}
}

func (f *vcsExt) loadList() {
	f.mu.Lock()
	h, filt, state, branch := f.h, f.filter, f.state, f.branch
	ok := h != nil && f.me != ""
	if ok {
		f.listBusy = true
		f.dirtyAll()
	}
	f.mu.Unlock()
	if !ok {
		return
	}
	f.redraw()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	list, err := h.List(ctx, filt, state)
	// the counts of the sidebar's views, and this branch's PR, from the open list of all
	all, aerr := list, err
	if filt != fAll || state != "Open" {
		all, aerr = h.List(ctx, fAll, "Open")
	}
	counts := map[filterKind]int{}
	var mine *pr
	if aerr == nil {
		counts[fAll] = len(all)
		for i := range all {
			if (all[i].Head == branch || f.demo && all[i].Num == 482) && mine == nil {
				p := all[i]
				mine = &p
			}
		}
		for _, k := range []filterKind{fReview, fMine, fAssigned} {
			if k == filt && state == "Open" && err == nil {
				counts[k] = len(list)
				continue
			}
			if l, e := h.List(ctx, k, "Open"); e == nil {
				counts[k] = len(l)
			}
		}
	}
	f.mu.Lock()
	f.listBusy = false
	if err != nil {
		f.listErr = errText(err)
	} else {
		f.list, f.listErr, f.listAt = list, "", time.Now()
	}
	if aerr == nil {
		f.counts = counts
		f.branchPR = mine
	}
	f.dirtyAll()
	f.mu.Unlock()
	f.redraw()
}

func (f *vcsExt) loadPR(n int, fresh bool) {
	f.mu.Lock()
	h := f.h
	if h == nil {
		f.mu.Unlock()
		return
	}
	f.prBusy = true
	if fresh {
		f.prErr = ""
	}
	f.dirtyAll()
	f.mu.Unlock()
	f.redraw()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	p, err := h.Load(ctx, n)
	cancel()
	f.mu.Lock()
	f.prBusy = false
	if f.curNum == n {
		if err != nil {
			f.prErr = errText(err)
		} else {
			f.cur, f.prErr = p, ""
			if f.method >= len(p.MergeMethods) {
				f.method = 0
			}
			if f.selFile == "" && len(p.Files) > 0 {
				f.selFile = p.Files[0].Path
			}
		}
	}
	f.dirtyAll()
	f.mu.Unlock()
	f.redraw()
	if err == nil {
		f.pushNotes()
	}
}

// ---------------- pages ----------------

func (f *vcsExt) ensurePage(title string) {
	f.mu.Lock()
	v := f.page.view
	f.page.dirty, f.side.dirty = true, true
	f.mu.Unlock()
	if v == 0 {
		nv, err := f.ext.OpenView(title)
		if err != nil {
			f.ext.Logf("open view: %v", err)
			return
		}
		f.mu.Lock()
		f.page.view = nv
		f.page.dirty = true
		f.mu.Unlock()
	} else {
		f.ext.Request("vtitle", nil, itoa(int64(v)), title)
		f.ext.Request("vfront", nil, itoa(int64(v)))
	}
	f.redraw()
}

func (f *vcsExt) openList(k filterKind) {
	f.mu.Lock()
	changed := f.filter != k
	f.filter, f.pageName, f.menu, f.focus = k, "list", "", ""
	title := "Pull requests"
	if f.h != nil {
		title = f.w.PRs
	}
	if changed {
		f.list = nil
	}
	f.mu.Unlock()
	f.ensurePage(title)
	f.refreshNow()
}

func (f *vcsExt) openPR(n int) {
	f.mu.Lock()
	if f.curNum != n {
		f.cur, f.selFile, f.tab, f.line = nil, "", "overview", nil
		// the list's row shows at once while the rest loads
		for i := range f.list {
			if f.list[i].Num == n {
				p := f.list[i]
				f.cur = &p
			}
		}
		if f.cur == nil && f.branchPR != nil && f.branchPR.Num == n {
			p := *f.branchPR
			f.cur = &p
		}
	}
	f.curNum, f.pageName, f.menu, f.focus = n, "pr", "", ""
	f.scroll["pr"] = 0
	num := "#"
	if f.h != nil {
		num = f.w.Num
	}
	title := num + strconv.Itoa(n)
	if f.cur != nil {
		title += " " + clip(f.cur.Title, 40)
	}
	f.mu.Unlock()
	f.ensurePage(title)
	go f.loadPR(n, true)
}

func (f *vcsExt) openBranchPR() {
	f.mu.Lock()
	p := f.branchPR
	f.mu.Unlock()
	if p == nil {
		f.toast("No open pull request for this branch", false)
		return
	}
	f.openPR(p.Num)
}

// ---------------- actions ----------------

func (f *vcsExt) toast(s string, isErr bool) {
	f.mu.Lock()
	f.note, f.noteAt, f.noteErr = s, time.Now(), isErr
	f.page.dirty, f.side.dirty = true, true
	f.mu.Unlock()
	f.redraw()
	go func() {
		time.Sleep(5100 * time.Millisecond)
		f.mu.Lock()
		f.page.dirty = true
		f.mu.Unlock()
		f.redraw()
	}()
}

// act runs a host call with the busy mark, then reloads the PR
func (f *vcsExt) act(label string, fn func(ctx context.Context, h host, p *pr) error, done string) {
	f.mu.Lock()
	h, p := f.h, f.cur
	if h == nil || p == nil || !p.Loaded || f.busy != "" {
		f.mu.Unlock()
		return
	}
	f.busy = label
	f.dirtyAll()
	f.mu.Unlock()
	f.redraw()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	err := fn(ctx, h, p)
	cancel()
	f.mu.Lock()
	f.busy = ""
	f.mu.Unlock()
	if err != nil {
		f.toast(label+" failed: "+errText(err), true)
	} else if done != "" {
		f.toast(done, false)
	}
	f.loadPR(p.Num, false)
	f.refreshNow()
}

func (f *vcsExt) sideAction(act string) {
	switch {
	case act == "signin":
		f.signIn()
	case act == "remote":
		f.pickRemote()
	case act == "account":
		f.pickAccount()
	case act == "importgh":
		f.importGh()
	case act == "refresh":
		f.refreshNow()
	case act == "web":
		f.openWeb()
	case strings.HasPrefix(act, "view:"):
		f.openList(filterKind(act[5:]))
	case strings.HasPrefix(act, "pr:"):
		n, _ := strconv.Atoi(act[3:])
		f.openPR(n)
	case strings.HasPrefix(act, "file:"):
		f.mu.Lock()
		f.tab, f.selFile = "files", act[5:]
		f.mu.Unlock()
		f.openDiff(act[5:])
	}
}

func (f *vcsExt) pageAction(act string) {
	arg := ""
	if i := strings.Index(act, ":"); i >= 0 {
		act, arg = act[:i], act[i+1:]
	}
	switch act {
	case "focus":
		f.mu.Lock()
		f.focus = arg
		f.dirtyAll()
		f.mu.Unlock()
	case "clear":
		f.mu.Lock()
		f.inputs[arg] = ""
		f.mu.Unlock()
	case "state":
		f.mu.Lock()
		f.state, f.list = arg, nil
		f.mu.Unlock()
		f.refreshNow()
	case "filter":
		f.openList(filterKind(arg))
	case "open":
		n, _ := strconv.Atoi(arg)
		f.openPR(n)
	case "back":
		f.mu.Lock()
		k := f.filter
		f.mu.Unlock()
		f.openList(k)
	case "checkout":
		n, _ := strconv.Atoi(arg)
		f.checkout(n)
	case "web":
		f.openWeb()
	case "url":
		f.ext.OpenURLContext(context.Background(), arg)
	case "tab":
		f.mu.Lock()
		f.tab, f.menu = arg, ""
		f.scroll["pr"] = 0
		sel := f.selFile
		f.mu.Unlock()
		// Files changed is the changes: the chosen file's diff (the first, until one is chosen)
		if arg == "files" && sel != "" {
			f.openDiff(sel)
		}
	case "menu":
		f.mu.Lock()
		if f.menu == arg {
			f.menu, f.focus = "", ""
		} else {
			f.menu = arg
			switch arg {
			case "comment":
				f.focus = "comment"
			case "review":
				f.focus = "summary"
			default:
				f.focus = ""
			}
		}
		f.mu.Unlock()
	case "kind":
		f.mu.Lock()
		f.kind, _ = strconv.Atoi(arg)
		f.mu.Unlock()
	case "method":
		f.mu.Lock()
		f.method, _ = strconv.Atoi(arg)
		f.mu.Unlock()
	case "toggle":
		f.mu.Lock()
		switch arg {
		case "del":
			f.delBranch = !f.delBranch
		case "ready":
			f.whenReady = !f.whenReady
		}
		f.mu.Unlock()
	case "approve":
		// the main part of the split button: approve now (with the pending comments)
		f.mu.Lock()
		f.kind = 0
		f.mu.Unlock()
		f.submitReview()
	case "submitcomment":
		f.submitComment()
	case "submitreview":
		f.submitReview()
	case "discard":
		f.mu.Lock()
		delete(f.pending, f.curNum)
		f.menu, f.inputs["summary"] = "", ""
		f.mu.Unlock()
		f.pushNotes()
	case "merge":
		f.mu.Lock()
		f.menu = "merge"
		f.mu.Unlock()
	case "submitmerge":
		f.submitMerge()
	case "close":
		f.mu.Lock()
		w := f.w
		f.menu = ""
		f.mu.Unlock()
		f.confirm("Close this "+w.PR+"?", "It can be reopened on the web.", "Close", func() {
			f.act("Close", func(ctx context.Context, h host, p *pr) error { return h.Close(ctx, p) }, "Closed")
		})
	case "reopen":
		f.mu.Lock()
		f.menu = ""
		f.mu.Unlock()
		f.act("Reopen", func(ctx context.Context, h host, p *pr) error { return h.Reopen(ctx, p) }, "Reopened")
	case "ready", "todraft":
		f.mu.Lock()
		f.menu = ""
		f.mu.Unlock()
		draft := act == "todraft"
		done := "Ready for review"
		if draft {
			done = "Converted to draft"
		}
		f.act("Draft", func(ctx context.Context, h host, p *pr) error { return h.SetDraft(ctx, p, draft) }, done)
	case "update":
		f.mu.Lock()
		f.menu = ""
		f.mu.Unlock()
		f.act("Update branch", func(ctx context.Context, h host, p *pr) error { return h.UpdateBranch(ctx, p) }, "Branch updated")
	case "reviewers":
		f.mu.Lock()
		f.menu = ""
		f.mu.Unlock()
		f.openQuick(flintext.QuickInput("Request reviewers").Prompt("Usernames, separated by spaces or commas").
			Placeholder("octocat, org/team"), func(ev flintext.QuickEvent) {
			if ev.Kind != "accept" {
				return
			}
			var ls []string
			for _, s := range strings.FieldsFunc(ev.Text, func(r rune) bool { return r == ',' || r == ' ' }) {
				if s = strings.TrimPrefix(strings.TrimSpace(s), "@"); s != "" {
					ls = append(ls, s)
				}
			}
			if len(ls) == 0 {
				return
			}
			go f.act("Request reviewers", func(ctx context.Context, h host, p *pr) error { return h.RequestReviewers(ctx, p, ls) }, "Reviewers requested")
		})
	case "title":
		f.mu.Lock()
		f.menu = ""
		cur := ""
		if f.cur != nil {
			cur = f.cur.Title
		}
		f.mu.Unlock()
		f.openQuick(flintext.QuickInput("Edit title").Value(1, cur), func(ev flintext.QuickEvent) {
			t := strings.TrimSpace(ev.Text)
			if ev.Kind != "accept" || t == "" || t == cur {
				return
			}
			go f.act("Edit title", func(ctx context.Context, h host, p *pr) error { return h.EditTitle(ctx, p, t) }, "Title changed")
		})
	case "refreshpr":
		f.mu.Lock()
		n := f.curNum
		f.mu.Unlock()
		go f.loadPR(n, false)
	case "log":
		i, _ := strconv.Atoi(arg)
		f.openLog(i)
	case "rerun":
		i, _ := strconv.Atoi(arg)
		f.rerun(i, "job")
	case "rerunrun":
		parts := strings.SplitN(arg, ":", 2)
		if len(parts) == 2 {
			i, _ := strconv.Atoi(parts[0])
			f.rerun(i, parts[1])
		}
	case "rerunfailed":
		f.rerunAllFailed()
	case "reply":
		f.reply(arg)
	case "resolve", "unresolve":
		f.resolve(arg, act == "resolve")
	case "file":
		f.mu.Lock()
		f.selFile = arg
		f.scroll["files"] = 0
		f.mu.Unlock()
		f.openDiff(arg)
	case "diff":
		f.openDiff(arg)
	case "lineadd":
		f.lineDone(false)
	case "linesingle":
		f.lineDone(true)
	case "linecancel":
		f.mu.Lock()
		f.line, f.focus = nil, ""
		f.mu.Unlock()
	case "pendingdel":
		i, _ := strconv.Atoi(arg)
		f.mu.Lock()
		ps := f.pending[f.curNum]
		if i >= 0 && i < len(ps) {
			f.pending[f.curNum] = append(ps[:i:i], ps[i+1:]...)
		}
		f.mu.Unlock()
		f.pushNotes()
	case "signin":
		f.signIn()
	case "importgh":
		f.importGh()
	case "dismiss":
		f.mu.Lock()
		f.menu, f.focus = "", ""
		f.mu.Unlock()
	}
	f.mu.Lock()
	f.dirtyAll()
	f.mu.Unlock()
	f.redraw()
}

func (f *vcsExt) submitComment() {
	f.mu.Lock()
	body := strings.TrimSpace(f.inputs["comment"])
	f.mu.Unlock()
	if body == "" {
		return
	}
	f.act("Comment", func(ctx context.Context, h host, p *pr) error {
		if err := h.Comment(ctx, p, body); err != nil {
			return err
		}
		f.mu.Lock()
		f.inputs["comment"], f.menu, f.focus = "", "", ""
		f.mu.Unlock()
		return nil
	}, "Comment posted")
}

func (f *vcsExt) submitReview() {
	f.mu.Lock()
	ev := []string{"approve", "changes", "comment"}[f.kind]
	body := strings.TrimSpace(f.inputs["summary"])
	cs := append([]newComment(nil), f.pending[f.curNum]...)
	f.mu.Unlock()
	if ev == "comment" && body == "" && len(cs) == 0 {
		f.toast("Write a summary or add line comments first", true)
		return
	}
	if ev == "changes" && body == "" && len(cs) == 0 {
		f.toast("Say what should change: a summary or line comments", true)
		return
	}
	done := map[string]string{"approve": "Approved", "changes": "Changes requested", "comment": "Review posted"}[ev]
	f.act("Review", func(ctx context.Context, h host, p *pr) error {
		if err := h.Review(ctx, p, ev, body, cs); err != nil {
			return err
		}
		f.mu.Lock()
		delete(f.pending, p.Num)
		f.inputs["summary"], f.menu, f.focus = "", "", ""
		f.mu.Unlock()
		return nil
	}, done)
}

func (f *vcsExt) submitMerge() {
	f.mu.Lock()
	p := f.cur
	if p == nil || !p.Loaded || p.State != "open" {
		f.mu.Unlock()
		return
	}
	method := ""
	if f.method < len(p.MergeMethods) {
		method = p.MergeMethods[f.method]
	}
	del, ready := f.delBranch, f.whenReady
	f.mu.Unlock()
	done := "Merged"
	if ready {
		done = "Will merge when ready"
	}
	f.act("Merge", func(ctx context.Context, h host, p *pr) error {
		if err := h.Merge(ctx, p, method, del, ready); err != nil {
			return err
		}
		f.mu.Lock()
		f.menu = ""
		f.mu.Unlock()
		return nil
	}, done)
}

func (f *vcsExt) findThread(id string) *thread {
	if f.cur == nil {
		return nil
	}
	for i := range f.cur.Threads {
		if f.cur.Threads[i].ID == id {
			return &f.cur.Threads[i]
		}
	}
	return nil
}

func (f *vcsExt) reply(id string) {
	f.mu.Lock()
	key := "reply:" + id
	body := strings.TrimSpace(f.inputs[key])
	t := f.findThread(id)
	var tc thread
	if t != nil {
		tc = *t
	}
	f.mu.Unlock()
	if body == "" || t == nil {
		f.mu.Lock()
		f.focus = key
		f.mu.Unlock()
		return
	}
	f.act("Reply", func(ctx context.Context, h host, p *pr) error {
		if err := h.Reply(ctx, p, &tc, body); err != nil {
			return err
		}
		f.mu.Lock()
		f.inputs[key], f.focus = "", ""
		f.mu.Unlock()
		return nil
	}, "Reply posted")
}

func (f *vcsExt) resolve(id string, on bool) {
	f.mu.Lock()
	t := f.findThread(id)
	var tc thread
	if t != nil {
		tc = *t
		t.Resolved = on // at once; the reload confirms it
	}
	f.mu.Unlock()
	if t == nil {
		return
	}
	done := "Resolved"
	if !on {
		done = "Unresolved"
	}
	f.act("Resolve", func(ctx context.Context, h host, p *pr) error { return h.Resolve(ctx, p, &tc, on) }, done)
}

func (f *vcsExt) checkout(n int) {
	f.mu.Lock()
	r := f.remote()
	var p *pr
	for i := range f.list {
		if f.list[i].Num == n {
			p = &f.list[i]
		}
	}
	if f.cur != nil && f.cur.Num == n {
		p = f.cur
	}
	f.mu.Unlock()
	if p == nil {
		return
	}
	var argv []string
	if r.Kind == "github" {
		if _, err := exec.LookPath("gh"); err == nil {
			argv = []string{"gh", "pr", "checkout", strconv.Itoa(n)}
		}
	} else if _, err := exec.LookPath("glab"); err == nil {
		argv = []string{"glab", "mr", "checkout", strconv.Itoa(n)}
	}
	if argv == nil {
		ref := "pull/" + strconv.Itoa(n) + "/head"
		if r.Kind == "gitlab" {
			ref = "merge-requests/" + strconv.Itoa(n) + "/head"
		}
		br := p.Head
		if br == "" {
			br = "pr-" + strconv.Itoa(n)
		}
		argv = []string{"sh", "-c", "git fetch " + shq(r.Name) + " " + shq(ref+":"+br) + " && git checkout " + shq(br)}
	}
	_, err := f.ext.OpenTerminal(flintext.TerminalSpec{Label: "checkout " + strconv.Itoa(n), Detail: strings.Join(argv, " "),
		Program: flintext.Program{Argv: argv}, Reveal: flintext.Reveal("show")})
	if err != nil {
		f.toast("Check out failed: "+errText(err), true)
	}
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (f *vcsExt) confirm(title, detail, yesLabel string, yes func()) {
	f.openQuick(flintext.QuickPick(title).Items(
		flintext.NewQuickItem("yes", yesLabel).Detail(detail),
		flintext.NewQuickItem("no", "Cancel")), func(ev flintext.QuickEvent) {
		if ev.Kind == "accept" && len(ev.IDs) > 0 && ev.IDs[0] == "yes" {
			go yes()
		}
	})
}

func (f *vcsExt) openQuick(s *flintext.QuickStep, on func(flintext.QuickEvent)) {
	q, err := f.ext.Quick(s)
	if err != nil {
		return
	}
	f.mu.Lock()
	f.quick[q] = on
	f.mu.Unlock()
}

func (f *vcsExt) QuickEvent(ext *flintext.Ext, ev flintext.QuickEvent) {
	f.mu.Lock()
	on := f.quick[ev.Q]
	if ev.Kind == "accept" || ev.Kind == "cancel" || ev.Kind == "hide" {
		delete(f.quick, ev.Q)
	}
	f.mu.Unlock()
	if on != nil {
		on(ev)
	}
}

// ---------------- the diff ----------------

// revs: the merge base and the head of the PR. flint checks that git has them (git-data runs git
// outside the sandbox); missing ones are fetched in a terminal tab, as the user
func (f *vcsExt) revs(p *pr, path string) (string, string, error) {
	f.mu.Lock()
	h, r := f.h, f.remote()
	f.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	mb, err := h.MergeBase(ctx, p)
	cancel()
	if err != nil || mb == "" {
		return "", "", fmt.Errorf("no merge base: %v", errText(err))
	}
	var st string
	for _, fl := range p.Files {
		if fl.Path == path {
			st = fl.Status
		}
	}
	// a revision is here when flint can show the file at it (on the side where the file exists)
	have := func(rev string) bool {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err := f.ext.GitShow(ctx, rev, path)
		if err != nil {
			f.ext.Logf("git-show %s %s: %v", rev, path, err)
		}
		return err == nil
	}
	ready := func() bool {
		if st != "D" && !have(p.HeadSHA) {
			return false
		}
		if st != "A" && !have(mb) {
			return false
		}
		return true
	}
	if ready() {
		return mb, p.HeadSHA, nil
	}
	argv := append([]string{"git", "fetch", "--no-tags", r.Name}, h.FetchRefs(p)...)
	f.toast("Fetching "+f.w.Num+strconv.Itoa(p.Num)+"'s commits in a terminal tab…", false)
	if _, err := f.ext.OpenTerminal(flintext.TerminalSpec{Label: "fetch " + f.w.Num + strconv.Itoa(p.Num),
		Detail: strings.Join(argv, " "), Program: flintext.Program{Argv: argv}, Reveal: flintext.Reveal("show")}); err != nil {
		return "", "", fmt.Errorf("could not fetch: %v", errText(err))
	}
	for i := 0; i < 120; i++ {
		time.Sleep(time.Second)
		if ready() {
			return mb, p.HeadSHA, nil
		}
	}
	return "", "", fmt.Errorf("the commits did not arrive (see the fetch tab)")
}

func (f *vcsExt) openDiff(path string) {
	f.mu.Lock()
	p := f.cur
	f.mu.Unlock()
	if p == nil || !p.Loaded {
		return
	}
	f.toast("Opening "+filepath.Base(path)+"…", false)
	rev1, rev2, err := f.revs(p, path)
	if err != nil {
		f.toast("Could not get the revisions: "+errText(err), true)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err = f.ext.GitDiffOpen(ctx, rev1, rev2, path)
	cancel()
	if err != nil {
		f.toast("Could not open the diff: "+errText(err), true)
		return
	}
	f.mu.Lock()
	f.diffs[diffKey{rev1, rev2, path}] = true
	f.mu.Unlock()
	f.pushNotes()
}

// pushNotes: each diff view opened for the current PR gets its threads and pending comments
func (f *vcsExt) pushNotes() {
	f.mu.Lock()
	p := f.cur
	if p == nil {
		f.mu.Unlock()
		return
	}
	type rec struct {
		side, state, key, text string
		line                   int
	}
	byPath := map[string][]rec{}
	for _, t := range p.Threads {
		if t.Path == "" || t.Line == 0 || len(t.Comments) == 0 {
			continue
		}
		st := "open"
		if t.Resolved {
			st = "resolved"
		}
		c := t.Comments[0]
		txt := c.Author + ": " + firstLine(c.Body)
		if n := len(t.Comments); n > 1 {
			txt += fmt.Sprintf("  (%d)", n)
		}
		byPath[t.Path] = append(byPath[t.Path], rec{t.Side, st, "t:" + t.ID, txt, t.Line})
	}
	for i, c := range f.pending[p.Num] {
		byPath[c.Path] = append(byPath[c.Path], rec{c.Side, "pending", "p:" + strconv.Itoa(i), "pending: " + firstLine(c.Body), c.Line})
	}
	keys := make([]diffKey, 0, len(f.diffs))
	for k := range f.diffs {
		keys = append(keys, k)
	}
	f.mu.Unlock()
	for _, k := range keys {
		rs := byPath[k.path]
		var b strings.Builder
		b.WriteString(k.path)
		for _, r := range rs {
			key := clipBytes(r.key, 64)
			text := clipUTF8(strings.ReplaceAll(strings.ReplaceAll(r.text, "\n", " "), "\r", " "), 200)
			fmt.Fprintf(&b, "%s %d %s %d %d\n%s%s", r.side, r.line, r.state, len(key), len(text), key, text)
		}
		body := []byte(b.String())
		if _, err := f.ext.Request("diff-notes", body, k.rev1, k.rev2, strconv.Itoa(len(k.path)),
			strconv.Itoa(len(rs)), strconv.Itoa(len(body))); err != nil {
			f.ext.Logf("diff-notes: %v", err)
		}
	}
}

// onDiffNote: a thread's note was clicked in the diff: the PR tab shows it
func (f *vcsExt) onDiffNote(key string) {
	f.mu.Lock()
	n := f.curNum
	if strings.HasPrefix(key, "t:") {
		id := key[2:]
		if t := f.findThread(id); t != nil {
			f.selFile, f.jump = t.Path, id
			f.focus = "reply:" + id
		}
	}
	f.tab, f.pageName = "files", "pr"
	f.mu.Unlock()
	if n > 0 {
		f.ensurePage(f.titleOf())
	}
	f.redraw()
}

func (f *vcsExt) titleOf() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cur == nil {
		return "Pull request"
	}
	return f.w.Num + strconv.Itoa(f.cur.Num) + " " + clip(f.cur.Title, 40)
}

// onDiffComment: Alt+C (or the +) on lines of a diff opened here: the line composer in the PR tab.
// "0 diff-comment REV1 REV2 SIDE L1 L2 PATH" (the path to the end of the line)
func (f *vcsExt) onDiffComment(ev flintext.Event) {
	a := ev.Args
	if len(a) < 6 {
		return
	}
	side := a[2]
	l1, _ := strconv.Atoi(a[3])
	l2, _ := strconv.Atoi(a[4])
	path := strings.Join(a[5:], " ")
	if path == "" || l2 == 0 {
		return
	}
	if l1 == 0 || l1 > l2 {
		l1 = l2
	}
	f.mu.Lock()
	nc := &newComment{Path: path, Side: side, Line: l2}
	if l1 < l2 {
		nc.StartLine = l1
	}
	f.line, f.selFile, f.tab, f.pageName, f.focus = nc, path, "files", "pr", "line"
	f.inputs["line"] = ""
	f.dirtyAll()
	f.mu.Unlock()
	f.ensurePage(f.titleOf())
}

// onDiffCommentText: a comment written in the diff's own box (feature diff-compose):
// "0 diff-comment-text REV1 REV2 SIDE L1 L2 single|review BASE64 PATH": it joins the pending review, or is
// posted at once, and the page stays where it is
func (f *vcsExt) onDiffCommentText(ev flintext.Event) {
	a := ev.Args
	if len(a) < 8 {
		return
	}
	l1, _ := strconv.Atoi(a[3])
	l2, _ := strconv.Atoi(a[4])
	raw, err := base64.StdEncoding.DecodeString(a[6])
	body := strings.TrimSpace(string(raw))
	path := strings.Join(a[7:], " ")
	if err != nil || body == "" || path == "" || l2 == 0 {
		return
	}
	if l1 == 0 || l1 > l2 {
		l1 = l2
	}
	c := newComment{Path: path, Side: a[2], Line: l2, Body: body}
	if l1 < l2 {
		c.StartLine = l1
	}
	f.mu.Lock()
	// the diff is one this pull request's page opened
	if f.cur == nil || !f.diffs[diffKey{a[0], a[1], path}] {
		f.mu.Unlock()
		f.toast("That diff is not of the "+f.wordPR()+" shown: the comment was not added", true)
		return
	}
	if a[5] != "single" {
		f.pending[f.curNum] = append(f.pending[f.curNum], c)
		f.dirtyAll()
		f.mu.Unlock()
		f.pushNotes()
		f.toast("Added to your review: submit it with Approve ▾", false)
		f.redraw()
		return
	}
	f.mu.Unlock()
	f.act("Comment", func(ctx context.Context, h host, p *pr) error {
		return h.Review(ctx, p, "comment", "", []newComment{c})
	}, "Comment posted")
}

func (f *vcsExt) lineDone(single bool) {
	f.mu.Lock()
	nc := f.line
	body := strings.TrimSpace(f.inputs["line"])
	if nc == nil || body == "" {
		f.mu.Unlock()
		return
	}
	c := *nc
	c.Body = body
	if !single {
		f.pending[f.curNum] = append(f.pending[f.curNum], c)
		f.line, f.focus, f.inputs["line"] = nil, "", ""
		f.dirtyAll()
		f.mu.Unlock()
		f.pushNotes()
		f.toast("Added to your review: submit it with Approve ▾", false)
		return
	}
	f.mu.Unlock()
	f.act("Comment", func(ctx context.Context, h host, p *pr) error {
		if err := h.Review(ctx, p, "comment", "", []newComment{c}); err != nil {
			return err
		}
		f.mu.Lock()
		f.line, f.focus, f.inputs["line"] = nil, "", ""
		f.mu.Unlock()
		return nil
	}, "Comment posted")
}

// ---------------- views ----------------

func (f *vcsExt) ViewOpen(ext *flintext.Ext, open flintext.ViewOpen) {
	if open.Name != "vcs" {
		return
	}
	f.mu.Lock()
	f.side.view = open.View
	f.side.dirty = true
	f.mu.Unlock()
	f.refreshNow()
	f.redraw()
}

func (f *vcsExt) ViewEvent(ext *flintext.Ext, view flintext.View, ev flintext.RetainedEvent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if view == f.side.view && ev.Kind == "visible" {
		f.sideVisible = ev.On
		if ev.On && time.Since(f.listAt) > 20*time.Second {
			f.kickLocked()
		}
	}
}

func isTextarea(k string) bool {
	return k == "comment" || k == "summary" || k == "line" || strings.HasPrefix(k, "reply:")
}

func (f *vcsExt) View(ext *flintext.Ext, view flintext.View, ev flintext.ViewEvent) {
	f.mu.Lock()
	var s *surface
	isPage := false
	switch view {
	case f.side.view:
		s = &f.side
	case f.page.view:
		s, isPage = &f.page, true
	default:
		f.mu.Unlock()
		return
	}
	var act string
	switch ev.Kind {
	case "size":
		s.w, s.h = ev.Width, ev.Height
		s.dirty = true
	case "metrics":
		s.m = ev.Metrics
		s.dirty = true
	case "hover":
		s.mx, s.my = ev.X, ev.Y
		if h := findHit(s.hits, ev.X, ev.Y); h != s.hover {
			s.hover = h
			s.dirty = true
		}
	case "leave":
		s.mx, s.my = -1, -1
		if s.hover != "" {
			s.hover = ""
			s.dirty = true
		}
	case "click":
		act = findHit(s.hits, ev.X, ev.Y)
		if isPage && !strings.HasPrefix(act, "focus:") && !strings.HasPrefix(act, "clear:") {
			keep := act == "pop" || strings.HasPrefix(act, "kind:") || strings.HasPrefix(act, "method:") ||
				strings.HasPrefix(act, "toggle:") || act == "" && f.menu != ""
			if !keep {
				f.focus = ""
			}
			// a click outside an open popover closes it
			if act == "" && f.menu != "" {
				f.menu = ""
			}
		}
		s.dirty = true
	case "wheel":
		if !isPage {
			v := minf(f.scroll["side"]+ev.DY, f.scrollMax["side"])
			f.scroll["side"] = maxf(v, 0)
			s.dirty = true
		}
		if isPage {
			if key := f.scrollKeyAt(ev.X, ev.Y); key != "" {
				v := f.scroll[key] + ev.DY
				if v > f.scrollMax[key] {
					v = f.scrollMax[key]
				}
				if v < 0 {
					v = 0
				}
				f.scroll[key] = v
				s.dirty = true
			}
		}
	case "closed":
		if isPage {
			m := f.page.m
			f.page = surface{m: m, mx: -1, my: -1}
			f.focus, f.menu = "", ""
			f.side.dirty = true
		}
	case "text", "paste":
		if isPage && f.focus != "" {
			t := strings.ReplaceAll(ev.Text, "\r", "")
			if !isTextarea(f.focus) {
				t = strings.ReplaceAll(t, "\n", " ")
			}
			f.inputs[f.focus] += t
			s.dirty = true
		}
	case "key":
		if isPage && f.focus != "" {
			cmd := strings.Contains(ev.Mods, "super") || strings.Contains(ev.Mods, "ctrl")
			switch ev.Key {
			case "Backspace":
				r := []rune(f.inputs[f.focus])
				if len(r) > 0 {
					f.inputs[f.focus] = string(r[:len(r)-1])
				}
			case "Escape":
				switch {
				case f.focus == "line":
					f.line, f.focus = nil, ""
				case f.menu != "":
					f.menu, f.focus = "", ""
				default:
					f.focus = ""
				}
			case "Return":
				if isTextarea(f.focus) && !cmd {
					f.inputs[f.focus] += "\n"
					break
				}
				switch {
				case f.focus == "comment":
					act = "submitcomment"
				case f.focus == "summary":
					act = "submitreview"
				case f.focus == "line":
					act = "lineadd"
				case strings.HasPrefix(f.focus, "reply:"):
					act = "reply:" + f.focus[6:]
				}
			}
			s.dirty = true
		} else if isPage && ev.Key == "Escape" && f.menu != "" {
			f.menu = ""
			s.dirty = true
		}
	}
	f.mu.Unlock()
	if act != "" {
		if isPage {
			go f.pageAction(act)
		} else {
			go f.sideAction(act)
		}
	}
	f.redraw()
}

func (f *vcsExt) scrollKeyAt(x, y float64) string {
	for i := len(f.scrollBoxes) - 1; i >= 0; i-- {
		b := f.scrollBoxes[i]
		if x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h {
			return b.key
		}
	}
	return ""
}

func (f *vcsExt) ViewCopy(ext *flintext.Ext, view flintext.View, cut bool) (string, bool) {
	return "", false
}

// ---------------- drawing ----------------

func (f *vcsExt) redraw() {
	select {
	case f.drawReq <- struct{}{}:
	default:
	}
}

func (f *vcsExt) dirtyAll() {
	f.side.dirty = true
	f.page.dirty = true
}

func (f *vcsExt) drawer() {
	for range f.drawReq {
		f.mu.Lock()
		var sideP, pageP *flintext.Picture
		sv, pv := f.side.view, f.page.view
		if sv != 0 && f.side.dirty && f.side.w > 0 {
			u := newUI(f.side.m, f.side.mx, f.side.my, "", nil)
			f.drawSidebar(u, f.side.w, f.side.h)
			f.side.hits, f.side.dirty, f.side.spin = u.hits, false, u.spun
			f.side.hover = findHit(u.hits, f.side.mx, f.side.my)
			sideP = u.p
		}
		if pv != 0 && f.page.dirty && f.page.w > 0 {
			u := newUI(f.page.m, f.page.mx, f.page.my, f.focus, f.inputs)
			f.scrollBoxes = f.scrollBoxes[:0]
			f.drawPage(u, f.page.w, f.page.h)
			f.page.hits, f.page.dirty, f.page.spin = u.hits, false, u.spun
			f.page.hover = findHit(u.hits, f.page.mx, f.page.my)
			pageP = u.p
		}
		sideHits, pageHits := f.side.hits, f.page.hits
		f.mu.Unlock()
		if sideP != nil {
			if err := f.draw(sv, sideP, sideHits); err != nil {
				f.ext.Logf("draw sidebar: %v", err)
			}
		}
		if pageP != nil {
			if err := f.draw(pv, pageP, pageHits); err != nil {
				f.ext.Logf("draw page: %v", err)
			}
		}
	}
}

func (f *vcsExt) draw(v flintext.View, p *flintext.Picture, hits []hit) error {
	body := mdShapes(append([]byte(nil), p.Bytes()...))
	for _, h := range hits {
		if strings.HasPrefix(h.act, "focus:") {
			continue
		}
		body = append(body, "hand "+num(h.x)+" "+num(h.y)+" "+num(h.w)+" "+num(h.h)+"\n"...)
	}
	_, err := f.ext.Request("draw", body, itoa(int64(v)), itoa(int64(len(body))))
	return err
}

// ---------------- small things ----------------

func num(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
func itoa(n int64) string  { return strconv.FormatInt(n, 10) }

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	if err == errNoToken {
		return "not signed in"
	}
	return firstLine(err.Error())
}

func ago(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + " min ago"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d.Hours())) + " h ago"
	case d < 30*24*time.Hour:
		return strconv.Itoa(int(d.Hours()/24)) + " d ago"
	}
	return t.Format("2 Jan 2006")
}

func sortedThreads(ts []thread) []thread {
	out := append([]thread(nil), ts...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	return out
}

func timeSince(t time.Time) float64 { return time.Since(t).Seconds() }

// ---------------- checks ----------------

func (f *vcsExt) checkAt(i int) (check, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cur == nil || i < 0 || i >= len(f.cur.Checks) {
		return check{}, false
	}
	return f.cur.Checks[i], true
}

// openLog: a check's log, read from the host into a file of the state folder and opened in an
// editor tab at its end; the row shows a spinner while it is read
func (f *vcsExt) openLog(i int) {
	c, ok := f.checkAt(i)
	if !ok || c.ID == 0 {
		return
	}
	k := checkKey(c)
	f.mu.Lock()
	if f.logFor == k {
		f.mu.Unlock()
		return
	}
	f.logFor = k
	t, have := f.logs[k]
	h := f.h
	f.dirtyAll()
	f.mu.Unlock()
	f.redraw()
	var err error
	if !have || c.State == "pending" {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		t, err = h.JobLog(ctx, c)
		cancel()
	}
	f.mu.Lock()
	if f.logFor == k {
		f.logFor = ""
	}
	if err == nil {
		f.logs[k] = t
	}
	f.dirtyAll()
	f.mu.Unlock()
	f.redraw()
	if err != nil {
		msg := errText(err)
		if strings.Contains(msg, "404") || strings.Contains(msg, "BlobNotFound") {
			msg = "the host has no log for it (it did not run, or the log expired)"
		}
		f.toast(c.Name+": "+clip(msg, 160), true)
		return
	}
	dir := filepath.Join(stateDir(), "logs")
	os.MkdirAll(dir, 0o700)
	name := strings.Map(func(r rune) rune {
		if r == '/' || r == ' ' || r == ':' {
			return '-'
		}
		return r
	}, c.Name)
	p := filepath.Join(dir, name+"-"+strconv.FormatInt(c.ID, 10)+".log")
	if err := os.WriteFile(p, []byte(strings.Join(cleanLog(t), "\n")+"\n"), 0o600); err != nil {
		f.toast("Could not write the log: "+err.Error(), true)
		return
	}
	if _, err := f.ext.Open(p, flintext.Pos{Line: 1 << 20, Col: 1}); err != nil {
		f.toast("Could not open the log: "+errText(err), true)
	}
}

func (f *vcsExt) rerun(i int, scope string) {
	c, ok := f.checkAt(i)
	if !ok {
		return
	}
	done := map[string]string{"job": "Re-running " + c.Name, "failed": "Re-running the failed jobs", "all": "Re-running everything"}[scope]
	f.mu.Lock()
	delete(f.logs, checkKey(c))
	f.mu.Unlock()
	f.act("Re-run", func(ctx context.Context, h host, p *pr) error { return h.Rerun(ctx, c, scope) }, done)
}

// rerunAllFailed: each run (workflow run, pipeline) with a failed job re-runs its failed jobs
func (f *vcsExt) rerunAllFailed() {
	f.mu.Lock()
	var runs []check
	seen := map[int64]bool{}
	if f.cur != nil {
		for _, c := range f.cur.Checks {
			if c.State == "fail" && c.RunID > 0 && !seen[c.RunID] {
				seen[c.RunID] = true
				runs = append(runs, c)
			}
		}
	}
	f.mu.Unlock()
	if len(runs) == 0 {
		f.toast("No failed job here can be re-run", true)
		return
	}
	f.act("Re-run", func(ctx context.Context, h host, p *pr) error {
		for _, c := range runs {
			if err := h.Rerun(ctx, c, "failed"); err != nil {
				return err
			}
		}
		return nil
	}, fmt.Sprintf("Re-running the failed jobs of %d run(s)", len(runs)))
}

func timeNow() time.Time { return time.Now() }

// ---------------- tokens in flint's keychain ----------------

// secretKey: tok.KIND.HOST.LOGIN, in the characters flint's secrets take
func secretKey(r remote, login string) string {
	k := "tok." + r.Kind + "." + r.Host + "." + login
	k = strings.ToLower(k)
	return strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-' {
			return c
		}
		return '_'
	}, clipBytes(k, 64))
}

func clipBytes(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// storedAccounts: the tokens flint keeps for this host, from its keychain
func (f *vcsExt) storedAccounts(r remote) []account {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	keys, err := f.ext.SecretKeysContext(ctx)
	if err != nil {
		f.ext.Logf("secrets: %v", err)
		return nil
	}
	prefix := secretKey(r, "")
	var out []account
	for _, k := range keys {
		if !strings.HasPrefix(k, prefix) || len(k) == len(prefix) {
			continue
		}
		v, ok, err := f.ext.SecretGetContext(ctx, k)
		if err != nil || !ok || len(v) == 0 {
			continue
		}
		// the login is in the value's first line (the key is lowercased): "LOGIN\nTOKEN"
		login, tok := k[len(prefix):], string(v)
		if i := strings.IndexByte(tok, '\n'); i >= 0 {
			login, tok = tok[:i], tok[i+1:]
		}
		out = append(out, account{Login: login, Source: "flint", token: strings.TrimSpace(tok)})
	}
	return out
}

func (f *vcsExt) keepToken(r remote, login, tok string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	err := f.ext.SecretSetContext(ctx, secretKey(r, login), []byte(login+"\n"+strings.TrimSpace(tok)))
	if err != nil {
		// no keychain: a file only the user can read
		return saveToken(r.Kind, r.Host, login, tok)
	}
	return nil
}

func (f *vcsExt) ghUsersOf(r remote) []string {
	us, _ := ghUsers(r.Host)
	return us
}

// importGh: gh's tokens live in the keychain, which the sandbox keeps from extensions. A terminal tab
// (the user, unconfined) has gh write each account's token into the state folder; they are moved
// into flint's keychain and the files deleted. The tokens never show on screen.
func (f *vcsExt) importGh() {
	f.mu.Lock()
	r := f.remote()
	f.mu.Unlock()
	users := f.ghUsersOf(r)
	if len(users) == 0 {
		f.toast("gh has no accounts for "+r.Host, true)
		return
	}
	dir := filepath.Join(stateDir(), "import")
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		f.toast("Could not prepare the import: "+err.Error(), true)
		return
	}
	var b strings.Builder
	b.WriteString("umask 077; ")
	for _, u := range users {
		fmt.Fprintf(&b, "gh auth token --hostname %s --user %s > %s && ", shq(r.Host), shq(u), shq(filepath.Join(dir, u)))
	}
	fmt.Fprintf(&b, "echo 'flint: %d gh account(s) handed over; this tab can be closed'", len(users))
	argv := []string{"sh", "-c", b.String()}
	if _, err := f.ext.OpenTerminal(flintext.TerminalSpec{Label: "import gh accounts",
		Detail: "gh auth token for " + strings.Join(users, ", "), Program: flintext.Program{Argv: argv},
		Reveal: flintext.Reveal("show")}); err != nil {
		f.toast("Could not open a terminal: "+errText(err), true)
		return
	}
	go func() {
		got := 0
		for i := 0; i < 60 && got < len(users); i++ {
			time.Sleep(500 * time.Millisecond)
			got = 0
			for _, u := range users {
				if st, err := os.Stat(filepath.Join(dir, u)); err == nil && st.Size() > 0 {
					got++
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
		n := 0
		for _, u := range users {
			p := filepath.Join(dir, u)
			b, err := os.ReadFile(p)
			os.Remove(p)
			if err != nil || len(strings.TrimSpace(string(b))) == 0 {
				continue
			}
			if f.keepToken(r, u, string(b)) == nil {
				n++
			}
		}
		os.RemoveAll(dir)
		if n == 0 {
			f.toast("No gh account came through", true)
			return
		}
		f.toast(fmt.Sprintf("Imported %d gh account(s)", n), false)
		f.connect()
	}()
}

// clipUTF8: at most n bytes, cut at a character's start
func clipUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xc0 == 0x80 {
		n--
	}
	return s[:n]
}
