package main

// GitHub: GraphQL for the lists, a pull request and every action, REST for deleting a branch.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type github struct {
	r  remote
	c  *client
	me string
}

func newGitHub(r remote, token string) *github {
	return &github{r: r, c: newClient(r.API, token, "Authorization")}
}

func (g *github) Words() words {
	return words{Host: "GitHub", PR: "pull request", PRs: "Pull requests", Num: "#", Thread: "conversation",
		Threads: "conversations", Checks: "Checks", Resolve: "Resolve conversation"}
}

func (g *github) graphqlURL() string {
	if g.r.Host == "github.com" {
		return "https://api.github.com/graphql"
	}
	return "https://" + g.r.Host + "/api/graphql"
}

type gqlErr struct {
	Message string `json:"message"`
}

func (g *github) gql(ctx context.Context, query string, vars map[string]any, out any) error {
	var res struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlErr        `json:"errors"`
	}
	if err := g.c.do(ctx, "POST", g.graphqlURL(), map[string]any{"query": query, "variables": vars}, &res); err != nil {
		return err
	}
	if len(res.Errors) > 0 {
		msgs := make([]string, 0, len(res.Errors))
		for _, e := range res.Errors {
			msgs = append(msgs, e.Message)
		}
		return errors.New(strings.Join(msgs, "; "))
	}
	if out != nil {
		return json.Unmarshal(res.Data, out)
	}
	return nil
}

func (g *github) Me(ctx context.Context) (string, error) {
	if g.me != "" {
		return g.me, nil
	}
	var out struct {
		Viewer struct{ Login string } `json:"viewer"`
	}
	if err := g.gql(ctx, `query{viewer{login}}`, nil, &out); err != nil {
		return "", err
	}
	g.me = out.Viewer.Login
	return g.me, nil
}

func (g *github) CanSee(ctx context.Context) error {
	return g.c.do(ctx, "GET", "/repos/"+g.r.Owner+"/"+g.r.Repo, nil, nil)
}

type ghActor struct {
	Login string `json:"login"`
}

func (a *ghActor) name() string {
	if a == nil || a.Login == "" {
		return "ghost"
	}
	return a.Login
}

type ghRollup struct {
	State    string `json:"state"`
	Contexts struct {
		Nodes []struct {
			Typename   string `json:"__typename"`
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			DetailsURL string `json:"detailsUrl"`
			Context    string `json:"context"`
			State      string `json:"state"`
			TargetURL  string `json:"targetUrl"`
			DatabaseID int64  `json:"databaseId"`
			Title      string `json:"title"`
			Summary    string `json:"summary"`
			StartedAt  string `json:"startedAt"`
			EndedAt    string `json:"completedAt"`
			Desc       string `json:"description"`
			CheckSuite *struct {
				App *struct {
					Name string `json:"name"`
				} `json:"app"`
				WorkflowRun *struct {
					DatabaseID int64 `json:"databaseId"`
					Workflow   struct {
						Name string `json:"name"`
					} `json:"workflow"`
				} `json:"workflowRun"`
			} `json:"checkSuite"`
		} `json:"nodes"`
	} `json:"contexts"`
}

func rollupState(s string) string {
	switch s {
	case "SUCCESS":
		return "pass"
	case "FAILURE", "ERROR":
		return "fail"
	case "PENDING", "EXPECTED":
		return "pending"
	}
	return ""
}

const ghListFields = `number title isDraft state url updatedAt author{login} headRefName baseRefName reviewDecision
  last: commits(last:1){nodes{commit{statusCheckRollup{state}}}}
  reviewThreads(first:100){totalCount nodes{isResolved}}`

type ghListPR struct {
	Number         int      `json:"number"`
	Title          string   `json:"title"`
	IsDraft        bool     `json:"isDraft"`
	State          string   `json:"state"`
	URL            string   `json:"url"`
	UpdatedAt      string   `json:"updatedAt"`
	Author         *ghActor `json:"author"`
	HeadRefName    string   `json:"headRefName"`
	BaseRefName    string   `json:"baseRefName"`
	ReviewDecision string   `json:"reviewDecision"`
	Last           struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup *ghRollup `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"last"`
	ReviewThreads struct {
		TotalCount int `json:"totalCount"`
		Nodes      []struct {
			IsResolved bool `json:"isResolved"`
		} `json:"nodes"`
	} `json:"reviewThreads"`
}

func ghState(state string, draft bool) string {
	switch state {
	case "MERGED":
		return "merged"
	case "CLOSED":
		return "closed"
	}
	if draft {
		return "draft"
	}
	return "open"
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func (lp ghListPR) toPR() pr {
	p := pr{Num: lp.Number, Title: lp.Title, State: ghState(lp.State, lp.IsDraft), URL: lp.URL,
		Updated: parseTime(lp.UpdatedAt), Author: lp.Author.name(), Head: lp.HeadRefName, Base: lp.BaseRefName,
		Decision: lp.ReviewDecision, ThreadCount: lp.ReviewThreads.TotalCount}
	for _, t := range lp.ReviewThreads.Nodes {
		if !t.IsResolved {
			p.Unresolved++
		}
	}
	if len(lp.Last.Nodes) > 0 && lp.Last.Nodes[0].Commit.StatusCheckRollup != nil {
		p.ChecksState = rollupState(lp.Last.Nodes[0].Commit.StatusCheckRollup.State)
	}
	return p
}

func (g *github) List(ctx context.Context, f filterKind, state string) ([]pr, error) {
	q := "repo:" + g.r.slug() + " is:pr"
	switch state {
	case "Draft":
		q += " is:open draft:true"
	case "Merged":
		q += " is:merged"
	case "Closed":
		q += " is:closed is:unmerged"
	default:
		q += " is:open"
	}
	switch f {
	case fReview:
		q += " review-requested:@me"
	case fMine:
		q += " author:@me"
	case fAssigned:
		q += " assignee:@me"
	}
	q += " sort:updated-desc"
	var out struct {
		Search struct {
			Nodes []ghListPR `json:"nodes"`
		} `json:"search"`
	}
	err := g.gql(ctx, `query($q:String!){search(query:$q,type:ISSUE,first:50){nodes{... on PullRequest{`+ghListFields+`}}}}`,
		map[string]any{"q": q}, &out)
	if err != nil {
		return nil, err
	}
	list := make([]pr, 0, len(out.Search.Nodes))
	for _, n := range out.Search.Nodes {
		if n.Number == 0 {
			continue
		}
		list = append(list, n.toPR())
	}
	return list, nil
}

const ghPRQuery = `query($o:String!,$r:String!,$n:Int!){repository(owner:$o,name:$r){
 mergeCommitAllowed squashMergeAllowed rebaseMergeAllowed
 pullRequest(number:$n){
  id number title body url state isDraft createdAt updatedAt author{login}
  headRefName baseRefName headRefOid baseRefOid isCrossRepository
  mergeable mergeStateStatus reviewDecision viewerDidAuthor
  labels(first:20){nodes{name}} assignees(first:10){nodes{login}} milestone{title}
  reviewRequests(first:20){nodes{requestedReviewer{__typename ... on User{login} ... on Team{name}}}}
  latestOpinionatedReviews(first:30){nodes{author{login} state}}
  commits(last:100){totalCount nodes{commit{oid messageHeadline committedDate author{name user{login}}}}}
  last: commits(last:1){nodes{commit{statusCheckRollup{state contexts(first:100){nodes{__typename
    ... on CheckRun{databaseId name status conclusion detailsUrl title summary startedAt completedAt checkSuite{app{name} workflowRun{databaseId workflow{name}}}} ... on StatusContext{context state targetUrl description createdAt}}}}}}}
  reviewThreads(first:100){nodes{id isResolved isOutdated path line originalLine diffSide
    comments(first:50){nodes{id author{login} body createdAt}}}}
  comments(first:100){nodes{id author{login} body createdAt}}
  reviews(first:50){nodes{id author{login} state body submittedAt}}
  files(first:100){nodes{path additions deletions changeType}}
 }}}`

func (g *github) Load(ctx context.Context, n int) (*pr, error) {
	var out struct {
		Repository struct {
			MergeCommitAllowed bool `json:"mergeCommitAllowed"`
			SquashMergeAllowed bool `json:"squashMergeAllowed"`
			RebaseMergeAllowed bool `json:"rebaseMergeAllowed"`
			PullRequest        *struct {
				ID                string   `json:"id"`
				Number            int      `json:"number"`
				Title             string   `json:"title"`
				Body              string   `json:"body"`
				URL               string   `json:"url"`
				State             string   `json:"state"`
				IsDraft           bool     `json:"isDraft"`
				CreatedAt         string   `json:"createdAt"`
				UpdatedAt         string   `json:"updatedAt"`
				Author            *ghActor `json:"author"`
				HeadRefName       string   `json:"headRefName"`
				BaseRefName       string   `json:"baseRefName"`
				HeadRefOid        string   `json:"headRefOid"`
				BaseRefOid        string   `json:"baseRefOid"`
				IsCrossRepository bool     `json:"isCrossRepository"`
				Mergeable         string   `json:"mergeable"`
				MergeStateStatus  string   `json:"mergeStateStatus"`
				ReviewDecision    string   `json:"reviewDecision"`
				Labels            struct {
					Nodes []struct{ Name string } `json:"nodes"`
				} `json:"labels"`
				Assignees struct {
					Nodes []ghActor `json:"nodes"`
				} `json:"assignees"`
				Milestone      *struct{ Title string } `json:"milestone"`
				ReviewRequests struct {
					Nodes []struct {
						RequestedReviewer struct {
							Login string `json:"login"`
							Name  string `json:"name"`
						} `json:"requestedReviewer"`
					} `json:"nodes"`
				} `json:"reviewRequests"`
				Latest struct {
					Nodes []struct {
						Author *ghActor `json:"author"`
						State  string   `json:"state"`
					} `json:"nodes"`
				} `json:"latestOpinionatedReviews"`
				Commits struct {
					TotalCount int `json:"totalCount"`
					Nodes      []struct {
						Commit struct {
							Oid             string `json:"oid"`
							MessageHeadline string `json:"messageHeadline"`
							CommittedDate   string `json:"committedDate"`
							Author          struct {
								Name string   `json:"name"`
								User *ghActor `json:"user"`
							} `json:"author"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
				Last struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup *ghRollup `json:"statusCheckRollup"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"last"`
				ReviewThreads struct {
					Nodes []struct {
						ID           string `json:"id"`
						IsResolved   bool   `json:"isResolved"`
						IsOutdated   bool   `json:"isOutdated"`
						Path         string `json:"path"`
						Line         *int   `json:"line"`
						OriginalLine *int   `json:"originalLine"`
						DiffSide     string `json:"diffSide"`
						Comments     struct {
							Nodes []struct {
								ID        string   `json:"id"`
								Author    *ghActor `json:"author"`
								Body      string   `json:"body"`
								CreatedAt string   `json:"createdAt"`
							} `json:"nodes"`
						} `json:"comments"`
					} `json:"nodes"`
				} `json:"reviewThreads"`
				Comments struct {
					Nodes []struct {
						ID        string   `json:"id"`
						Author    *ghActor `json:"author"`
						Body      string   `json:"body"`
						CreatedAt string   `json:"createdAt"`
					} `json:"nodes"`
				} `json:"comments"`
				Reviews struct {
					Nodes []struct {
						ID          string   `json:"id"`
						Author      *ghActor `json:"author"`
						State       string   `json:"state"`
						Body        string   `json:"body"`
						SubmittedAt string   `json:"submittedAt"`
					} `json:"nodes"`
				} `json:"reviews"`
				Files struct {
					Nodes []struct {
						Path       string `json:"path"`
						Additions  int    `json:"additions"`
						Deletions  int    `json:"deletions"`
						ChangeType string `json:"changeType"`
					} `json:"nodes"`
				} `json:"files"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	err := g.gql(ctx, ghPRQuery, map[string]any{"o": g.r.Owner, "r": g.r.Repo, "n": n}, &out)
	if err != nil {
		return nil, err
	}
	q := out.Repository.PullRequest
	if q == nil {
		return nil, fmt.Errorf("no pull request #%d", n)
	}
	me, _ := g.Me(ctx)
	p := &pr{Num: q.Number, NodeID: q.ID, Title: q.Title, Body: q.Body, URL: q.URL, State: ghState(q.State, q.IsDraft),
		Created: parseTime(q.CreatedAt), Updated: parseTime(q.UpdatedAt), Author: q.Author.name(),
		Head: q.HeadRefName, Base: q.BaseRefName, HeadSHA: q.HeadRefOid, BaseSHA: q.BaseRefOid,
		Decision: q.ReviewDecision, SameRepo: !q.IsCrossRepository, Loaded: true}
	if q.Milestone != nil {
		p.Milestone = q.Milestone.Title
	}
	for _, l := range q.Labels.Nodes {
		p.Labels = append(p.Labels, l.Name)
	}
	for _, a := range q.Assignees.Nodes {
		p.Assignees = append(p.Assignees, a.Login)
	}
	if out.Repository.MergeCommitAllowed {
		p.MergeMethods = append(p.MergeMethods, "Merge commit")
	}
	if out.Repository.SquashMergeAllowed {
		p.MergeMethods = append(p.MergeMethods, "Squash and merge")
	}
	if out.Repository.RebaseMergeAllowed {
		p.MergeMethods = append(p.MergeMethods, "Rebase and merge")
	}
	// reviewers: the latest opinion of each, then those asked who have not answered
	seen := map[string]bool{}
	for _, r := range q.Latest.Nodes {
		login := r.Author.name()
		seen[login] = true
		p.Reviewers = append(p.Reviewers, reviewer{login, r.State})
		if r.State == "APPROVED" {
			p.Approvals++
			if login == me {
				p.ApprovedByMe = true
			}
		}
	}
	for _, rr := range q.ReviewRequests.Nodes {
		name := rr.RequestedReviewer.Login
		if name == "" {
			name = rr.RequestedReviewer.Name
		}
		if name != "" && !seen[name] {
			p.Reviewers = append(p.Reviewers, reviewer{name, "PENDING"})
		}
	}
	for _, c := range q.Commits.Nodes {
		a := c.Commit.Author.Name
		if c.Commit.Author.User != nil {
			a = c.Commit.Author.User.Login
		}
		p.Commits = append(p.Commits, commit{c.Commit.Oid, c.Commit.MessageHeadline, a, parseTime(c.Commit.CommittedDate)})
	}
	if len(q.Last.Nodes) > 0 && q.Last.Nodes[0].Commit.StatusCheckRollup != nil {
		ro := q.Last.Nodes[0].Commit.StatusCheckRollup
		p.ChecksState = rollupState(ro.State)
		for _, c := range ro.Contexts.Nodes {
			ch := check{}
			if c.Typename == "CheckRun" {
				ch.Name, ch.URL = c.Name, c.DetailsURL
				ch.Result = strings.ToLower(c.Conclusion)
				if c.Status != "COMPLETED" {
					ch.Result = strings.ToLower(c.Status)
				}
				ch.Summary = firstLine(c.Title)
				if ch.Summary == "" {
					ch.Summary = firstLine(c.Summary)
				}
				ch.Started, ch.Ended = parseTime(c.StartedAt), parseTime(c.EndedAt)
				if cs := c.CheckSuite; cs != nil {
					if cs.WorkflowRun != nil {
						ch.Group = cs.WorkflowRun.Workflow.Name
						ch.ID = c.DatabaseID // an Actions job: logs and re-run
						ch.RunID = cs.WorkflowRun.DatabaseID
					} else if cs.App != nil {
						ch.Group = cs.App.Name
					}
				}
				switch {
				case c.Status != "COMPLETED":
					ch.State = "pending"
				case c.Conclusion == "SUCCESS":
					ch.State = "pass"
				case c.Conclusion == "SKIPPED" || c.Conclusion == "NEUTRAL":
					ch.State = "skip"
				default:
					ch.State = "fail"
				}
			} else {
				ch.Name, ch.URL = c.Context, c.TargetURL
				ch.State = rollupState(c.State)
				ch.Result, ch.Summary, ch.Group = strings.ToLower(c.State), firstLine(c.Desc), "Statuses"
			}
			p.Checks = append(p.Checks, ch)
			if ch.State != "skip" {
				p.ChecksTotal++
				if ch.State == "pass" {
					p.ChecksPass++
				}
			}
		}
	}
	for _, t := range q.ReviewThreads.Nodes {
		th := thread{ID: t.ID, Path: t.Path, Resolved: t.IsResolved, Outdated: t.IsOutdated, Side: "new"}
		if t.DiffSide == "LEFT" {
			th.Side = "old"
		}
		if t.Line != nil {
			th.Line = *t.Line
		} else if t.OriginalLine != nil {
			th.Line = *t.OriginalLine
		}
		for _, c := range t.Comments.Nodes {
			th.Comments = append(th.Comments, comment{ID: c.ID, Author: c.Author.name(), Body: c.Body,
				When: parseTime(c.CreatedAt), Kind: "comment"})
		}
		p.Threads = append(p.Threads, th)
		p.ThreadCount++
		if !th.Resolved {
			p.Unresolved++
		}
	}
	for _, c := range q.Comments.Nodes {
		p.Timeline = append(p.Timeline, comment{ID: c.ID, Author: c.Author.name(), Body: c.Body,
			When: parseTime(c.CreatedAt), Kind: "comment"})
	}
	for _, r := range q.Reviews.Nodes {
		if r.State == "PENDING" {
			continue
		}
		if r.State == "COMMENTED" && strings.TrimSpace(r.Body) == "" {
			continue // a review that is only line comments: its threads show them
		}
		p.Timeline = append(p.Timeline, comment{ID: r.ID, Author: r.Author.name(), Body: r.Body,
			When: parseTime(r.SubmittedAt), Kind: "review", State: r.State})
	}
	sort.SliceStable(p.Timeline, func(i, j int) bool { return p.Timeline[i].When.Before(p.Timeline[j].When) })
	for _, f := range q.Files.Nodes {
		st := "M"
		switch f.ChangeType {
		case "ADDED":
			st = "A"
		case "DELETED":
			st = "D"
		case "RENAMED", "COPIED":
			st = "R"
		}
		p.Files = append(p.Files, file{Path: f.Path, Add: f.Additions, Del: f.Deletions, Status: st})
	}
	switch {
	case p.State == "merged" || p.State == "closed":
		p.Mergeable = "done"
	case q.Mergeable == "CONFLICTING":
		p.Mergeable, p.MergeNote = "conflict", "Conflicts with "+p.Base
	case q.Mergeable == "UNKNOWN":
		p.Mergeable, p.MergeNote = "unknown", "GitHub is still checking for conflicts"
	default:
		p.Mergeable = "clean"
		switch q.MergeStateStatus {
		case "BLOCKED":
			p.Mergeable, p.MergeNote = "blocked", "Branch protection blocks the merge"
		case "BEHIND":
			p.MergeNote = "Behind " + p.Base
		case "UNSTABLE":
			p.MergeNote = "Some checks are not passing"
		case "DIRTY":
			p.Mergeable, p.MergeNote = "conflict", "Conflicts with "+p.Base
		default:
			p.MergeNote = "No conflicts with " + p.Base
		}
	}
	return p, nil
}

func (g *github) Comment(ctx context.Context, p *pr, body string) error {
	return g.gql(ctx, `mutation($id:ID!,$b:String!){addComment(input:{subjectId:$id,body:$b}){clientMutationId}}`,
		map[string]any{"id": p.NodeID, "b": body}, nil)
}

func (g *github) Review(ctx context.Context, p *pr, event, body string, cs []newComment) error {
	ev := map[string]string{"approve": "APPROVE", "changes": "REQUEST_CHANGES", "comment": "COMMENT"}[event]
	if ev == "" {
		return errors.New("unknown review")
	}
	threads := make([]map[string]any, 0, len(cs))
	for _, c := range cs {
		side := "RIGHT"
		if c.Side == "old" {
			side = "LEFT"
		}
		t := map[string]any{"path": c.Path, "line": c.Line, "side": side, "body": c.Body}
		if c.StartLine > 0 && c.StartLine < c.Line {
			t["startLine"], t["startSide"] = c.StartLine, side
		}
		threads = append(threads, t)
	}
	in := map[string]any{"pullRequestId": p.NodeID, "event": ev, "threads": threads}
	if body != "" {
		in["body"] = body
	}
	return g.gql(ctx, `mutation($in:AddPullRequestReviewInput!){addPullRequestReview(input:$in){clientMutationId}}`,
		map[string]any{"in": in}, nil)
}

func (g *github) Reply(ctx context.Context, p *pr, t *thread, body string) error {
	return g.gql(ctx, `mutation($id:ID!,$b:String!){addPullRequestReviewThreadReply(input:{pullRequestReviewThreadId:$id,body:$b}){clientMutationId}}`,
		map[string]any{"id": t.ID, "b": body}, nil)
}

func (g *github) Resolve(ctx context.Context, p *pr, t *thread, resolved bool) error {
	m := "resolveReviewThread"
	if !resolved {
		m = "unresolveReviewThread"
	}
	return g.gql(ctx, `mutation($id:ID!){`+m+`(input:{threadId:$id}){clientMutationId}}`, map[string]any{"id": t.ID}, nil)
}

func (g *github) Merge(ctx context.Context, p *pr, method string, deleteBranch, whenReady bool) error {
	m := map[string]string{"Merge commit": "MERGE", "Squash and merge": "SQUASH", "Rebase and merge": "REBASE"}[method]
	if m == "" {
		m = "MERGE"
	}
	if whenReady {
		err := g.gql(ctx, `mutation($id:ID!,$m:PullRequestMergeMethod!){enablePullRequestAutoMerge(input:{pullRequestId:$id,mergeMethod:$m}){clientMutationId}}`,
			map[string]any{"id": p.NodeID, "m": m}, nil)
		return err
	}
	err := g.gql(ctx, `mutation($id:ID!,$m:PullRequestMergeMethod!,$sha:GitObjectID){mergePullRequest(input:{pullRequestId:$id,mergeMethod:$m,expectedHeadOid:$sha}){clientMutationId}}`,
		map[string]any{"id": p.NodeID, "m": m, "sha": p.HeadSHA}, nil)
	if err != nil {
		return err
	}
	if deleteBranch && p.SameRepo && p.Head != "" {
		path := "/repos/" + g.r.Owner + "/" + g.r.Repo + "/git/refs/heads/" + escapeRef(p.Head)
		if derr := g.c.do(ctx, "DELETE", path, nil, nil); derr != nil {
			return fmt.Errorf("merged; deleting %s failed: %v", p.Head, derr)
		}
	}
	return nil
}

func escapeRef(ref string) string {
	parts := strings.Split(ref, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

func (g *github) Close(ctx context.Context, p *pr) error {
	return g.gql(ctx, `mutation($id:ID!){closePullRequest(input:{pullRequestId:$id}){clientMutationId}}`,
		map[string]any{"id": p.NodeID}, nil)
}

func (g *github) Reopen(ctx context.Context, p *pr) error {
	return g.gql(ctx, `mutation($id:ID!){reopenPullRequest(input:{pullRequestId:$id}){clientMutationId}}`,
		map[string]any{"id": p.NodeID}, nil)
}

func (g *github) SetDraft(ctx context.Context, p *pr, draft bool) error {
	m := "markPullRequestReadyForReview"
	if draft {
		m = "convertPullRequestToDraft"
	}
	return g.gql(ctx, `mutation($id:ID!){`+m+`(input:{pullRequestId:$id}){clientMutationId}}`, map[string]any{"id": p.NodeID}, nil)
}

func (g *github) UpdateBranch(ctx context.Context, p *pr) error {
	return g.gql(ctx, `mutation($id:ID!,$sha:GitObjectID){updatePullRequestBranch(input:{pullRequestId:$id,expectedHeadOid:$sha}){clientMutationId}}`,
		map[string]any{"id": p.NodeID, "sha": p.HeadSHA}, nil)
}

func (g *github) RequestReviewers(ctx context.Context, p *pr, logins []string) error {
	var users, teams []string
	for _, l := range logins {
		if i := strings.Index(l, "/"); i > 0 { // org/team
			teams = append(teams, l[i+1:])
		} else {
			users = append(users, l)
		}
	}
	in := map[string]any{"reviewers": users}
	if len(teams) > 0 {
		in["team_reviewers"] = teams
	}
	return g.c.do(ctx, "POST", "/repos/"+g.r.Owner+"/"+g.r.Repo+"/pulls/"+strconv.Itoa(p.Num)+"/requested_reviewers", in, nil)
}

func (g *github) EditTitle(ctx context.Context, p *pr, title string) error {
	return g.c.do(ctx, "PATCH", "/repos/"+g.r.Owner+"/"+g.r.Repo+"/pulls/"+strconv.Itoa(p.Num), map[string]any{"title": title}, nil)
}

func (g *github) JobLog(ctx context.Context, c check) (string, error) {
	if c.ID == 0 {
		return "", errors.New("no log: not a GitHub Actions job")
	}
	var s string
	err := g.c.doText(ctx, "/repos/"+g.r.Owner+"/"+g.r.Repo+"/actions/jobs/"+strconv.FormatInt(c.ID, 10)+"/logs", &s)
	return s, err
}

func (g *github) Rerun(ctx context.Context, c check, scope string) error {
	base := "/repos/" + g.r.Owner + "/" + g.r.Repo + "/actions/"
	switch scope {
	case "failed", "all":
		if c.RunID == 0 {
			return errors.New("only GitHub Actions runs re-run from here")
		}
		v := "/rerun-failed-jobs"
		if scope == "all" {
			v = "/rerun"
		}
		return g.c.do(ctx, "POST", base+"runs/"+strconv.FormatInt(c.RunID, 10)+v, map[string]any{}, nil)
	}
	if c.ID == 0 {
		return errors.New("only GitHub Actions jobs re-run from here")
	}
	return g.c.do(ctx, "POST", base+"jobs/"+strconv.FormatInt(c.ID, 10)+"/rerun", map[string]any{}, nil)
}

func (g *github) MergeBase(ctx context.Context, p *pr) (string, error) {
	var out struct {
		MergeBase struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	err := g.c.do(ctx, "GET", "/repos/"+g.r.Owner+"/"+g.r.Repo+"/compare/"+p.BaseSHA+"..."+p.HeadSHA+"?per_page=1", nil, &out)
	if err != nil {
		return "", err
	}
	return out.MergeBase.SHA, nil
}

func (g *github) FetchRefs(p *pr) []string {
	n := strconv.Itoa(p.Num)
	return []string{"+refs/pull/" + n + "/head:refs/flint/pr/" + n + "/head",
		"+refs/heads/" + p.Base + ":refs/flint/pr/" + n + "/base"}
}

func (g *github) WebURL(p *pr) string {
	if p != nil && p.URL != "" {
		return p.URL
	}
	return "https://" + g.r.Host + "/" + g.r.slug() + "/pulls"
}
