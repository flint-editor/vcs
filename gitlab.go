package main

// GitLab (gitlab.com or self-hosted): REST v4. A pending review is held by the extension and posted
// as discussions when it is submitted; "request changes" posts the summary as a note, since GitLab's
// REST API has no such review state.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type gitlab struct {
	r      remote
	c      *client
	me     string
	meID   int
	method string // the project's merge method: merge rebase_merge ff
}

func newGitLab(r remote, token string) *gitlab {
	return &gitlab{r: r, c: newClient(r.API, token, "PRIVATE-TOKEN")}
}

func (g *gitlab) Words() words {
	return words{Host: "GitLab", PR: "merge request", PRs: "Merge requests", Num: "!", Thread: "thread",
		Threads: "threads", Checks: "Pipeline", Resolve: "Resolve thread"}
}

func (g *gitlab) proj() string { return "/projects/" + url.PathEscape(g.r.slug()) }

type glUser struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}

func (u *glUser) name() string {
	if u == nil || u.Username == "" {
		return "ghost"
	}
	return u.Username
}

func (g *gitlab) Me(ctx context.Context) (string, error) {
	if g.me != "" {
		return g.me, nil
	}
	var u glUser
	if err := g.c.do(ctx, "GET", "/user", nil, &u); err != nil {
		return "", err
	}
	g.me, g.meID = u.Username, u.ID
	return g.me, nil
}

func (g *gitlab) CanSee(ctx context.Context) error {
	return g.c.do(ctx, "GET", g.proj(), nil, nil)
}

type glMR struct {
	IID           int      `json:"iid"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	State         string   `json:"state"`
	Draft         bool     `json:"draft"`
	WebURL        string   `json:"web_url"`
	UpdatedAt     string   `json:"updated_at"`
	CreatedAt     string   `json:"created_at"`
	Author        *glUser  `json:"author"`
	SourceBranch  string   `json:"source_branch"`
	TargetBranch  string   `json:"target_branch"`
	SHA           string   `json:"sha"`
	SourceProject int      `json:"source_project_id"`
	TargetProject int      `json:"target_project_id"`
	Labels        []string `json:"labels"`
	Assignees     []glUser `json:"assignees"`
	Reviewers     []glUser `json:"reviewers"`
	Milestone     *struct {
		Title string `json:"title"`
	} `json:"milestone"`
	DetailedStatus string `json:"detailed_merge_status"`
	HasConflicts   bool   `json:"has_conflicts"`
	DiffRefs       *struct {
		BaseSHA  string `json:"base_sha"`
		HeadSHA  string `json:"head_sha"`
		StartSHA string `json:"start_sha"`
	} `json:"diff_refs"`
	HeadPipeline *struct {
		ID     int    `json:"id"`
		Status string `json:"status"`
	} `json:"head_pipeline"`
	BlockingResolved bool `json:"blocking_discussions_resolved"`
}

func glState(s string, draft bool) string {
	switch s {
	case "merged":
		return "merged"
	case "closed", "locked":
		return "closed"
	}
	if draft {
		return "draft"
	}
	return "open"
}

func pipeState(s string) string {
	switch s {
	case "success":
		return "pass"
	case "failed", "canceled":
		return "fail"
	case "skipped", "manual":
		return "skip"
	case "":
		return ""
	}
	return "pending"
}

func (m glMR) toPR() pr {
	p := pr{Num: m.IID, Title: m.Title, Body: m.Description, State: glState(m.State, m.Draft), URL: m.WebURL,
		Updated: parseTime(m.UpdatedAt), Created: parseTime(m.CreatedAt), Author: m.Author.name(),
		Head: m.SourceBranch, Base: m.TargetBranch, HeadSHA: m.SHA, Labels: m.Labels,
		SameRepo: m.SourceProject == m.TargetProject}
	if m.HeadPipeline != nil {
		p.Pipeline = m.HeadPipeline.Status
		p.ChecksState = pipeState(m.HeadPipeline.Status)
	}
	return p
}

func (g *gitlab) List(ctx context.Context, f filterKind, state string) ([]pr, error) {
	me, err := g.Me(ctx)
	if err != nil {
		return nil, err
	}
	v := url.Values{"per_page": {"50"}, "order_by": {"updated_at"}, "scope": {"all"}}
	switch state {
	case "Draft":
		v.Set("state", "opened")
		v.Set("wip", "yes")
	case "Merged":
		v.Set("state", "merged")
	case "Closed":
		v.Set("state", "closed")
	default:
		v.Set("state", "opened")
	}
	switch f {
	case fReview:
		v.Set("reviewer_username", me)
	case fMine:
		v.Set("author_username", me)
	case fAssigned:
		v.Set("assignee_username", me)
	}
	var ms []glMR
	if err := g.c.do(ctx, "GET", g.proj()+"/merge_requests?"+v.Encode(), nil, &ms); err != nil {
		return nil, err
	}
	out := make([]pr, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.toPR())
	}
	return out, nil
}

type glNote struct {
	ID         int     `json:"id"`
	Body       string  `json:"body"`
	Author     *glUser `json:"author"`
	CreatedAt  string  `json:"created_at"`
	System     bool    `json:"system"`
	Resolvable bool    `json:"resolvable"`
	Resolved   bool    `json:"resolved"`
	Position   *struct {
		NewPath string `json:"new_path"`
		OldPath string `json:"old_path"`
		NewLine *int   `json:"new_line"`
		OldLine *int   `json:"old_line"`
	} `json:"position"`
}

type glDiscussion struct {
	ID    string   `json:"id"`
	Notes []glNote `json:"notes"`
}

func (g *gitlab) Load(ctx context.Context, n int) (*pr, error) {
	me, _ := g.Me(ctx)
	var m glMR
	base := g.proj() + "/merge_requests/" + strconv.Itoa(n)
	if err := g.c.do(ctx, "GET", base, nil, &m); err != nil {
		return nil, err
	}
	p := m.toPR()
	p.Loaded = true
	if m.DiffRefs != nil {
		p.BaseSHA, p.HeadSHA, p.StartSHA = m.DiffRefs.BaseSHA, m.DiffRefs.HeadSHA, m.DiffRefs.StartSHA
	}
	if m.Milestone != nil {
		p.Milestone = m.Milestone.Title
	}
	for _, a := range m.Assignees {
		p.Assignees = append(p.Assignees, a.Username)
	}
	// the project's merge method
	if g.method == "" {
		var pj struct {
			MergeMethod string `json:"merge_method"`
		}
		if g.c.do(ctx, "GET", g.proj(), nil, &pj) == nil {
			g.method = pj.MergeMethod
		}
	}
	switch g.method {
	case "ff":
		p.MergeMethods = []string{"Fast-forward"}
	case "rebase_merge":
		p.MergeMethods = []string{"Semi-linear merge"}
	default:
		p.MergeMethods = []string{"Merge commit"}
	}
	p.MergeMethods = append(p.MergeMethods, "Squash commits")
	// approvals
	var ap struct {
		ApprovalsRequired int `json:"approvals_required"`
		ApprovalsLeft     int `json:"approvals_left"`
		ApprovedBy        []struct {
			User glUser `json:"user"`
		} `json:"approved_by"`
	}
	if g.c.do(ctx, "GET", base+"/approvals", nil, &ap) == nil {
		p.Required = ap.ApprovalsRequired
		p.Approvals = len(ap.ApprovedBy)
		seen := map[string]bool{}
		for _, a := range ap.ApprovedBy {
			p.Reviewers = append(p.Reviewers, reviewer{a.User.Username, "APPROVED"})
			seen[a.User.Username] = true
			if a.User.Username == me {
				p.ApprovedByMe = true
			}
		}
		for _, r := range m.Reviewers {
			if !seen[r.Username] {
				p.Reviewers = append(p.Reviewers, reviewer{r.Username, "PENDING"})
			}
		}
		switch {
		case p.Required > 0 && ap.ApprovalsLeft == 0:
			p.Decision = "APPROVED"
		case p.Required == 0 && p.Approvals > 0:
			p.Decision = "APPROVED"
		case ap.ApprovalsLeft > 0:
			p.Decision = "REVIEW_REQUIRED"
		}
	}
	// discussions: line threads, and the conversation's notes
	for page := 1; page <= 5; page++ {
		var ds []glDiscussion
		if err := g.c.do(ctx, "GET", base+"/discussions?per_page=100&page="+strconv.Itoa(page), nil, &ds); err != nil {
			break
		}
		for _, d := range ds {
			if len(d.Notes) == 0 {
				continue
			}
			first := d.Notes[0]
			if first.System {
				if strings.HasPrefix(first.Body, "approved") {
					p.Timeline = append(p.Timeline, comment{ID: strconv.Itoa(first.ID), Author: first.Author.name(),
						When: parseTime(first.CreatedAt), Kind: "review", State: "APPROVED"})
				}
				continue
			}
			if first.Position != nil || first.Resolvable {
				t := thread{ID: d.ID, Resolved: first.Resolved, Side: "new"}
				if first.Position != nil {
					t.Path = first.Position.NewPath
					if first.Position.NewLine != nil {
						t.Line = *first.Position.NewLine
					} else if first.Position.OldLine != nil {
						t.Line, t.Side, t.Path = *first.Position.OldLine, "old", first.Position.OldPath
					}
				}
				for _, nt := range d.Notes {
					if nt.System {
						continue
					}
					t.Comments = append(t.Comments, comment{ID: strconv.Itoa(nt.ID), Author: nt.Author.name(),
						Body: nt.Body, When: parseTime(nt.CreatedAt), Kind: "comment"})
				}
				if first.Resolvable {
					p.ThreadCount++
					if !t.Resolved {
						p.Unresolved++
					}
				}
				p.Threads = append(p.Threads, t)
				continue
			}
			for _, nt := range d.Notes {
				if nt.System {
					continue
				}
				p.Timeline = append(p.Timeline, comment{ID: strconv.Itoa(nt.ID), Author: nt.Author.name(),
					Body: nt.Body, When: parseTime(nt.CreatedAt), Kind: "comment"})
			}
		}
		if len(ds) < 100 {
			break
		}
	}
	sort.SliceStable(p.Timeline, func(i, j int) bool { return p.Timeline[i].When.Before(p.Timeline[j].When) })
	// commits
	var cs []struct {
		ID         string `json:"id"`
		Title      string `json:"title"`
		AuthorName string `json:"author_name"`
		CreatedAt  string `json:"created_at"`
	}
	if g.c.do(ctx, "GET", base+"/commits?per_page=100", nil, &cs) == nil {
		for i := len(cs) - 1; i >= 0; i-- { // oldest first, as GitHub's
			c := cs[i]
			p.Commits = append(p.Commits, commit{c.ID, c.Title, c.AuthorName, parseTime(c.CreatedAt)})
		}
	}
	// files
	var fs []struct {
		NewPath string `json:"new_path"`
		OldPath string `json:"old_path"`
		New     bool   `json:"new_file"`
		Deleted bool   `json:"deleted_file"`
		Renamed bool   `json:"renamed_file"`
		Diff    string `json:"diff"`
	}
	if g.c.do(ctx, "GET", base+"/diffs?per_page=100", nil, &fs) == nil {
		for _, f := range fs {
			fl := file{Path: f.NewPath, Old: f.OldPath, Status: "M"}
			switch {
			case f.New:
				fl.Status = "A"
			case f.Deleted:
				fl.Status, fl.Path = "D", f.OldPath
			case f.Renamed:
				fl.Status = "R"
			}
			for _, ln := range strings.Split(f.Diff, "\n") {
				switch {
				case strings.HasPrefix(ln, "+"):
					fl.Add++
				case strings.HasPrefix(ln, "-"):
					fl.Del++
				}
			}
			p.Files = append(p.Files, fl)
		}
	}
	// the pipeline's jobs
	if m.HeadPipeline != nil {
		var jobs []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			Stage      string `json:"stage"`
			Status     string `json:"status"`
			WebURL     string `json:"web_url"`
			StartedAt  string `json:"started_at"`
			FinishedAt string `json:"finished_at"`
			Failure    string `json:"failure_reason"`
			AllowFail  bool   `json:"allow_failure"`
		}
		if g.c.do(ctx, "GET", g.proj()+"/pipelines/"+strconv.Itoa(m.HeadPipeline.ID)+"/jobs?per_page=100", nil, &jobs) == nil {
			for _, j := range jobs {
				st := pipeState(j.Status)
				ck := check{Name: j.Name, State: st, URL: j.WebURL, Result: j.Status, Group: j.Stage, ID: j.ID, RunID: int64(m.HeadPipeline.ID),
					Started: parseTime(j.StartedAt), Ended: parseTime(j.FinishedAt)}
				if j.Failure != "" {
					ck.Summary = strings.ReplaceAll(j.Failure, "_", " ")
				}
				if j.AllowFail && st == "fail" {
					ck.Summary = strings.TrimSpace("allowed to fail " + ck.Summary)
				}
				p.Checks = append(p.Checks, ck)
				if st != "skip" {
					p.ChecksTotal++
					if st == "pass" {
						p.ChecksPass++
					}
				}
			}
		}
	}
	switch {
	case p.State == "merged" || p.State == "closed":
		p.Mergeable = "done"
	case m.HasConflicts:
		p.Mergeable, p.MergeNote = "conflict", "Conflicts with "+p.Base
	case m.DetailedStatus == "mergeable":
		p.Mergeable, p.MergeNote = "clean", "Ready to merge"
	case m.DetailedStatus == "checking" || m.DetailedStatus == "unchecked" || m.DetailedStatus == "preparing":
		p.Mergeable, p.MergeNote = "unknown", "GitLab is still checking"
	case m.DetailedStatus == "":
		p.Mergeable = "unknown"
	default:
		p.Mergeable, p.MergeNote = "blocked", strings.ReplaceAll(m.DetailedStatus, "_", " ")
	}
	return &p, nil
}

func (g *gitlab) Comment(ctx context.Context, p *pr, body string) error {
	return g.c.do(ctx, "POST", g.proj()+"/merge_requests/"+strconv.Itoa(p.Num)+"/notes", map[string]any{"body": body}, nil)
}

func (g *gitlab) lineComment(ctx context.Context, p *pr, c newComment) error {
	pos := map[string]any{"position_type": "text", "base_sha": p.BaseSHA, "start_sha": p.StartSHA, "head_sha": p.HeadSHA,
		"new_path": c.Path, "old_path": c.Path}
	if c.Side == "old" {
		pos["old_line"] = c.Line
	} else {
		pos["new_line"] = c.Line
	}
	return g.c.do(ctx, "POST", g.proj()+"/merge_requests/"+strconv.Itoa(p.Num)+"/discussions",
		map[string]any{"body": c.Body, "position": pos}, nil)
}

func (g *gitlab) Review(ctx context.Context, p *pr, event, body string, cs []newComment) error {
	base := g.proj() + "/merge_requests/" + strconv.Itoa(p.Num)
	for i, c := range cs {
		if err := g.lineComment(ctx, p, c); err != nil {
			return fmt.Errorf("comment %d of %d: %v", i+1, len(cs), err)
		}
	}
	switch event {
	case "approve":
		if body != "" {
			if err := g.Comment(ctx, p, body); err != nil {
				return err
			}
		}
		return g.c.do(ctx, "POST", base+"/approve", map[string]any{"sha": p.HeadSHA}, nil)
	case "changes":
		if body == "" {
			body = "Changes requested."
		}
		return g.Comment(ctx, p, "**Changes requested**\n\n"+body)
	case "comment":
		if body != "" {
			return g.Comment(ctx, p, body)
		}
		return nil
	}
	return errors.New("unknown review")
}

func (g *gitlab) Reply(ctx context.Context, p *pr, t *thread, body string) error {
	return g.c.do(ctx, "POST", g.proj()+"/merge_requests/"+strconv.Itoa(p.Num)+"/discussions/"+t.ID+"/notes",
		map[string]any{"body": body}, nil)
}

func (g *gitlab) Resolve(ctx context.Context, p *pr, t *thread, resolved bool) error {
	return g.c.do(ctx, "PUT", g.proj()+"/merge_requests/"+strconv.Itoa(p.Num)+"/discussions/"+t.ID+
		"?resolved="+strconv.FormatBool(resolved), nil, nil)
}

func (g *gitlab) Merge(ctx context.Context, p *pr, method string, deleteBranch, whenReady bool) error {
	in := map[string]any{"should_remove_source_branch": deleteBranch, "sha": p.HeadSHA,
		"squash": method == "Squash commits"}
	if whenReady {
		in["merge_when_pipeline_succeeds"] = true
		in["auto_merge"] = true
	}
	return g.c.do(ctx, "PUT", g.proj()+"/merge_requests/"+strconv.Itoa(p.Num)+"/merge", in, nil)
}

func (g *gitlab) Close(ctx context.Context, p *pr) error {
	return g.c.do(ctx, "PUT", g.proj()+"/merge_requests/"+strconv.Itoa(p.Num), map[string]any{"state_event": "close"}, nil)
}

func (g *gitlab) Reopen(ctx context.Context, p *pr) error {
	return g.c.do(ctx, "PUT", g.proj()+"/merge_requests/"+strconv.Itoa(p.Num), map[string]any{"state_event": "reopen"}, nil)
}

// SetDraft: GitLab's draft state is the title's "Draft:" prefix
func (g *gitlab) SetDraft(ctx context.Context, p *pr, draft bool) error {
	t := p.Title
	for _, pre := range []string{"Draft:", "[Draft]", "(Draft)", "WIP:", "[WIP]"} {
		if strings.HasPrefix(strings.TrimSpace(t), pre) {
			t = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t), pre))
		}
	}
	if draft {
		t = "Draft: " + t
	}
	return g.EditTitle(ctx, p, t)
}

func (g *gitlab) UpdateBranch(ctx context.Context, p *pr) error {
	return g.c.do(ctx, "PUT", g.proj()+"/merge_requests/"+strconv.Itoa(p.Num)+"/rebase", nil, nil)
}

func (g *gitlab) RequestReviewers(ctx context.Context, p *pr, logins []string) error {
	// the reviewers already there stay; GitLab takes ids
	var cur glMR
	base := g.proj() + "/merge_requests/" + strconv.Itoa(p.Num)
	if err := g.c.do(ctx, "GET", base, nil, &cur); err != nil {
		return err
	}
	ids := []int{}
	for _, r := range cur.Reviewers {
		ids = append(ids, r.ID)
	}
	for _, l := range logins {
		var us []glUser
		if err := g.c.do(ctx, "GET", "/users?username="+url.QueryEscape(l), nil, &us); err != nil {
			return err
		}
		if len(us) == 0 {
			return fmt.Errorf("no user %s", l)
		}
		ids = append(ids, us[0].ID)
	}
	return g.c.do(ctx, "PUT", base, map[string]any{"reviewer_ids": ids}, nil)
}

func (g *gitlab) EditTitle(ctx context.Context, p *pr, title string) error {
	return g.c.do(ctx, "PUT", g.proj()+"/merge_requests/"+strconv.Itoa(p.Num), map[string]any{"title": title}, nil)
}

func (g *gitlab) JobLog(ctx context.Context, c check) (string, error) {
	var s string
	err := g.c.doText(ctx, g.proj()+"/jobs/"+strconv.FormatInt(c.ID, 10)+"/trace", &s)
	return s, err
}

func (g *gitlab) Rerun(ctx context.Context, c check, scope string) error {
	switch scope {
	case "failed":
		// GitLab's pipeline retry runs its failed and cancelled jobs again
		return g.c.do(ctx, "POST", g.proj()+"/pipelines/"+strconv.FormatInt(c.RunID, 10)+"/retry", nil, nil)
	case "all":
		// a new pipeline for the branch
		var pl struct {
			Ref string `json:"ref"`
		}
		if err := g.c.do(ctx, "GET", g.proj()+"/pipelines/"+strconv.FormatInt(c.RunID, 10), nil, &pl); err != nil {
			return err
		}
		return g.c.do(ctx, "POST", g.proj()+"/pipeline", map[string]any{"ref": pl.Ref}, nil)
	}
	return g.c.do(ctx, "POST", g.proj()+"/jobs/"+strconv.FormatInt(c.ID, 10)+"/retry", nil, nil)
}

// MergeBase: GitLab's diff_refs base_sha is the merge base the diff is drawn from
func (g *gitlab) MergeBase(ctx context.Context, p *pr) (string, error) {
	if p.BaseSHA == "" {
		return "", errors.New("no diff refs yet")
	}
	return p.BaseSHA, nil
}

func (g *gitlab) FetchRefs(p *pr) []string {
	n := strconv.Itoa(p.Num)
	return []string{"+refs/merge-requests/" + n + "/head:refs/flint/mr/" + n + "/head",
		"+refs/heads/" + p.Base + ":refs/flint/mr/" + n + "/base"}
}

func (g *gitlab) WebURL(p *pr) string {
	if p != nil && p.URL != "" {
		return p.URL
	}
	return "https://" + g.r.Host + "/" + g.r.slug() + "/-/merge_requests"
}

var _ = time.Now
