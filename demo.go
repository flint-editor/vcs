package main

// A host with sample data, for looking at the pages without an account: on when the extension's
// state folder holds a file named demo. Actions change the sample in memory.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func demoOn() bool {
	_, err := os.Stat(filepath.Join(stateDir(), "demo"))
	return err == nil
}

type demoHost struct {
	kind string
	prs  map[int]*pr
}

func newDemo(kind string) *demoHost {
	dh := newDemoData(kind)
	// a second line "HEAD BASE PATH LINE" points #482 at real commits, for flint's diff tab
	if b, err := os.ReadFile(filepath.Join(stateDir(), "demo")); err == nil {
		ls := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(ls) > 1 {
			if f := strings.Fields(ls[1]); len(f) == 4 {
				p := dh.prs[482]
				p.HeadSHA, p.BaseSHA = f[0], f[1]
				ln, _ := strconv.Atoi(f[3])
				p.Files = append([]file{{Path: f[2], Add: 11, Del: 5, Status: "M"}}, p.Files...)
				p.Threads = append([]thread{{ID: "real", Path: f[2], Line: ln, Side: "new", Comments: []comment{
					{Author: "rl", Body: "Why 5 workers here and 8 locally?", When: time.Now().Add(-time.Hour)}}}}, p.Threads...)
				p.ThreadCount++
				p.Unresolved++
			}
		}
	}
	return dh
}

func newDemoData(kind string) *demoHost {
	now := time.Now()
	h := func(d float64) time.Time { return now.Add(-time.Duration(d * float64(time.Hour))) }
	p := &pr{Num: 482, NodeID: "n482", Title: "Add rate limiting to /v2", Author: "shubham076", Head: "feat/rate-limit",
		Base: "main", HeadSHA: "4f1c2aa9e0b1", BaseSHA: "9a0b77c1d2e3", State: "open", URL: "https://example.invalid/pr/482",
		Created: h(26), Updated: h(0.7), ChecksState: "fail", Decision: "APPROVED", Approvals: 1, Required: 1, SameRepo: true,
		Body:   demoBody,
		Labels: []string{"api", "perf"}, Assignees: []string{"shubham076"}, Milestone: "v2.4", Mergeable: "clean",
		MergeNote: "No conflicts with main", Loaded: true,
		MergeMethods: []string{"Merge commit", "Squash and merge", "Rebase and merge"},
		Reviewers:    []reviewer{{"mk", "APPROVED"}, {"rl", "PENDING"}}}
	p.Checks = []check{
		{Name: "test", State: "pass", Result: "success", Group: "ci", ID: 11, RunID: 900, Started: h(3), Ended: h(2.9)},
		{Name: "lint", State: "pass", Result: "success", Group: "ci", ID: 12, RunID: 900, Started: h(3), Ended: h(2.98)},
		{Name: "e2e (macos)", State: "fail", Result: "failure", Group: "ci", ID: 13, RunID: 900, Summary: "Process completed with exit code 1", Started: h(3), Ended: h(2.8)},
		{Name: "build", State: "pending", Result: "in_progress", Group: "release", ID: 14, RunID: 901, Started: h(0.1)},
		{Name: "CodeQL", State: "pass", Result: "success", Group: "GitHub Code Scanning", Summary: "No new alerts"},
	}
	for _, c := range p.Checks {
		if c.State != "skip" {
			p.ChecksTotal++
			if c.State == "pass" {
				p.ChecksPass++
			}
		}
	}
	p.Threads = []thread{
		{ID: "t1", Path: "internal/limit/bucket.go", Line: 42, Side: "new", Comments: []comment{
			{Author: "rl", Body: "A zero limit used to mean no limit. Is clamping to 1 intended?", When: h(2)},
			{Author: "shubham076", Body: "Yes, 0 was a footgun in prod. I will note it in the changelog.", When: h(1)}}},
		{ID: "t2", Path: "internal/limit/middleware.go", Line: 18, Side: "new", Resolved: true, Comments: []comment{
			{Author: "mk", Body: "Retry-After should be whole seconds.", When: h(5)}}},
		{ID: "t3", Path: "internal/limit/bucket.go", Line: 77, Side: "new", Comments: []comment{
			{Author: "mk", Body: "refill() under the lock: fine for now, but worth a benchmark.", When: h(1.5)}}},
	}
	p.ThreadCount, p.Unresolved = 3, 2
	p.Timeline = []comment{{Author: "mk", Kind: "review", State: "APPROVED", When: h(3)}}
	p.Commits = []commit{{"a1b2c3d4", "limit: token bucket", "shubham076", h(25)}, {"b2c3d4e5", "limit: middleware on /v2", "shubham076", h(20)},
		{"c3d4e5f6", "limit: tests", "shubham076", h(9)}, {"4f1c2aa9", "changelog", "shubham076", h(1)}}
	p.Files = []file{{Path: "internal/limit/bucket.go", Add: 18, Del: 3, Status: "M"}, {Path: "internal/limit/middleware.go", Add: 41, Status: "A"},
		{Path: "internal/limit/bucket_test.go", Add: 66, Status: "A"}, {Path: "internal/config/config.go", Add: 6, Del: 1, Status: "M"},
		{Path: "CHANGELOG.md", Add: 3, Status: "M"}}
	q := &pr{Num: 479, Title: "Move session store to Redis cluster", Author: "mk", Head: "mk/redis-cluster", Base: "main", State: "open",
		Updated: h(4), ChecksState: "pending", Decision: "REVIEW_REQUIRED", ThreadCount: 3, Loaded: false}
	r := &pr{Num: 476, Title: "Fix N+1 in invoices endpoint", Author: "rl", Head: "rl/invoice-n1", Base: "main", State: "open",
		Updated: h(7), ChecksState: "fail", Decision: "CHANGES_REQUESTED", Unresolved: 4, ThreadCount: 9}
	s := &pr{Num: 471, Title: "OpenAPI: document webhook retries", Author: "ap", Head: "ap/webhook-docs", Base: "main", State: "draft",
		Updated: h(30), ChecksState: "pass", ThreadCount: 1}
	return &demoHost{kind: kind, prs: map[int]*pr{482: p, 479: q, 476: r, 471: s}}
}

func (d *demoHost) Words() words {
	if d.kind == "gitlab" {
		return (&gitlab{}).Words()
	}
	return (&github{}).Words()
}
func (d *demoHost) Me(ctx context.Context) (string, error) { return "shubham076", nil } // the page uses f.me
func (d *demoHost) CanSee(ctx context.Context) error       { return nil }
func (d *demoHost) List(ctx context.Context, f filterKind, state string) ([]pr, error) {
	var out []pr
	for _, n := range []int{482, 479, 476, 471} {
		p := d.prs[n]
		want := map[string]string{"Open": "open", "Draft": "draft", "Merged": "merged", "Closed": "closed"}[state]
		if p.State != want && !(state == "Open" && p.State == "draft") {
			continue
		}
		if f == fMine && p.Author != "shubham076" || f == fReview && p.Author == "shubham076" {
			continue
		}
		c := *p
		out = append(out, c)
	}
	return out, nil
}
func (d *demoHost) Load(ctx context.Context, n int) (*pr, error) {
	p, ok := d.prs[n]
	if !ok {
		return nil, errors.New("no such pull request")
	}
	c := *p
	c.Loaded = true
	if c.MergeMethods == nil {
		c.MergeMethods = []string{"Merge commit", "Squash and merge"}
	}
	return &c, nil
}
func (d *demoHost) Comment(ctx context.Context, p *pr, body string) error {
	d.prs[p.Num].Timeline = append(d.prs[p.Num].Timeline, comment{Author: "shubham076", Body: body, When: time.Now(), Kind: "comment"})
	return nil
}
func (d *demoHost) Review(ctx context.Context, p *pr, event, body string, cs []newComment) error {
	q := d.prs[p.Num]
	for i, c := range cs {
		q.Threads = append(q.Threads, thread{ID: "n" + strconv.Itoa(len(q.Threads)+i), Path: c.Path, Line: c.Line, Side: c.Side,
			Comments: []comment{{Author: "shubham076", Body: c.Body, When: time.Now()}}})
		q.Unresolved++
		q.ThreadCount++
	}
	st := map[string]string{"approve": "APPROVED", "changes": "CHANGES_REQUESTED", "comment": "COMMENTED"}[event]
	q.Timeline = append(q.Timeline, comment{Author: "shubham076", Body: body, When: time.Now(), Kind: "review", State: st})
	return nil
}
func (d *demoHost) Reply(ctx context.Context, p *pr, t *thread, body string) error {
	q := d.prs[p.Num]
	for i := range q.Threads {
		if q.Threads[i].ID == t.ID {
			q.Threads[i].Comments = append(q.Threads[i].Comments, comment{Author: "shubham076", Body: body, When: time.Now()})
		}
	}
	return nil
}
func (d *demoHost) Resolve(ctx context.Context, p *pr, t *thread, resolved bool) error {
	q := d.prs[p.Num]
	for i := range q.Threads {
		if q.Threads[i].ID == t.ID && q.Threads[i].Resolved != resolved {
			q.Threads[i].Resolved = resolved
			if resolved {
				q.Unresolved--
			} else {
				q.Unresolved++
			}
		}
	}
	return nil
}
func (d *demoHost) Merge(ctx context.Context, p *pr, method string, del, ready bool) error {
	d.prs[p.Num].State = "merged"
	return nil
}
func (d *demoHost) Close(ctx context.Context, p *pr) error  { d.prs[p.Num].State = "closed"; return nil }
func (d *demoHost) Reopen(ctx context.Context, p *pr) error { d.prs[p.Num].State = "open"; return nil }
func (d *demoHost) SetDraft(ctx context.Context, p *pr, draft bool) error {
	if draft {
		d.prs[p.Num].State = "draft"
	} else {
		d.prs[p.Num].State = "open"
	}
	return nil
}
func (d *demoHost) UpdateBranch(ctx context.Context, p *pr) error { return nil }
func (d *demoHost) RequestReviewers(ctx context.Context, p *pr, ls []string) error {
	for _, l := range ls {
		d.prs[p.Num].Reviewers = append(d.prs[p.Num].Reviewers, reviewer{l, "PENDING"})
	}
	return nil
}
func (d *demoHost) EditTitle(ctx context.Context, p *pr, t string) error {
	d.prs[p.Num].Title = t
	return nil
}
func (d *demoHost) JobLog(ctx context.Context, c check) (string, error) {
	return "2026-12-22T06:03:34.1234567Z ##[group]Run go test ./e2e/...\n=== RUN   TestRateLimit\n    limit_test.go:88: got 200, want 429\n--- FAIL: TestRateLimit (0.31s)\nFAIL\nFAIL\tacme/api/e2e\t2.114s\n##[error]Process completed with exit code 1.", nil
}
func (d *demoHost) Rerun(ctx context.Context, c check, scope string) error { return nil }
func (d *demoHost) MergeBase(ctx context.Context, p *pr) (string, error)   { return p.BaseSHA, nil }
func (d *demoHost) FetchRefs(p *pr) []string                               { return []string{"x:y", "a:b"} }
func (d *demoHost) WebURL(p *pr) string                                    { return "https://example.invalid" }

// demoBody: #482's description, with every kind of Markdown a description holds
const demoBody = "Adds a token-bucket limiter in front of every /v2 route. Limits come from `config.RateLimit` and a 429 carries `Retry-After`.\n\n" +
	"## Why the limiter reads `config.RateLimit`\nThe gateway picks the `bucket` from the route's `group` and the caller's key.\n\n" +
	"| Setting | What it does |\n|---|---|\n| `rate` → `burst` | `{\"rate\": 50, \"burst\": 100}`: the default for a route that names no group of its own |\n" +
	"| `key` on every request | `{}` |\n| HTTP `Retry-After` (throttled calls) | `whole seconds` |\n\n" +
	"So every throttled call answers **`429`** (\"Too Many Requests\"), and a ~~zero~~ limit never applies. See [the docs](https://example.invalid/docs) or https://example.invalid/x.\n\n" +
	"```json\n{ \"rateLimit\": { \"rate\": 50 },\n  \"burst\": 100 }\n```\n\n" +
	"### Test plan\n- [x] unit tests\n- [ ] a load test against staging\n  - nested item with `code`\n1. first\n2. second\n\n> quoted **text** here\n\n---\nDone. <!-- hidden -->"
