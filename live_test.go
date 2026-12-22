//go:build live

package main

// Live checks against a real host: go test -tags live -run Live -v . (FORGE_DIR: a clone to read the
// remote from, FORGE_PR: a pull request number). Reads only.

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestLiveAccountsAndRead(t *testing.T) {
	dir := os.Getenv("FORGE_DIR")
	rs := remotesOf(dir, nil)
	if len(rs) == 0 {
		t.Fatalf("no remotes in %s", dir)
	}
	r := rs[0]
	t.Logf("remote %s %s %s/%s api %s", r.Name, r.Kind, r.Owner, r.Repo, r.API)
	accts := accountsFor(r.Kind, r.Host)
	var h host
	for _, a := range accts {
		g := newGitHub(r, a.token)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		me, err := g.Me(ctx)
		see := g.CanSee(ctx)
		cancel()
		t.Logf("account %s active=%v me=%q err=%v cansee=%v", a.label(), a.Active, me, err, see)
		if err == nil && see == nil && h == nil {
			h = g
		}
	}
	if h == nil {
		t.Fatal("no account can see the repo")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for _, st := range []string{"Open", "Merged"} {
		l, err := h.List(ctx, fAll, st)
		if err != nil {
			t.Fatalf("list %s: %v", st, err)
		}
		t.Logf("%s: %d", st, len(l))
		for i, p := range l {
			if i < 3 {
				t.Logf("  #%d %q %s→%s checks=%s threads=%d/%d %s", p.Num, p.Title, p.Head, p.Base, p.ChecksState, p.Unresolved, p.ThreadCount, p.State)
			}
		}
	}
	n, _ := strconv.Atoi(os.Getenv("FORGE_PR"))
	if n == 0 {
		return
	}
	p, err := h.Load(ctx, n)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	t.Logf("#%d %q state=%s head=%s base=%s merge=%s %q methods=%v", p.Num, p.Title, p.State, p.HeadSHA[:7], p.BaseSHA[:7], p.Mergeable, p.MergeNote, p.MergeMethods)
	t.Logf("checks %d/%d %s; reviewers %v; threads %d; timeline %d; commits %d; files %d", p.ChecksPass, p.ChecksTotal, p.ChecksState, p.Reviewers, len(p.Threads), len(p.Timeline), len(p.Commits), len(p.Files))
	for _, f := range p.Files {
		t.Logf("  %s %s +%d -%d", f.Status, f.Path, f.Add, f.Del)
	}
	t.Logf("fetch %v", h.FetchRefs(p))
}
