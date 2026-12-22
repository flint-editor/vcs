package main

// What the pages show, the same for GitHub and GitLab: a host answers in these types, and the pages
// pick their words from Host.Words (pull request #, merge request !).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"
)

type check struct {
	Name, State, URL string // State: pass fail pending skip
	Result           string // the host's word: success failure cancelled timed_out in_progress queued ...
	Group            string // the workflow (GitHub Actions), the app, or the pipeline stage (GitLab)
	Summary          string // the check's title or summary line
	ID               int64  // an Actions job's or a GitLab job's id: logs and re-run; 0 for others
	RunID            int64  // its workflow run (GitHub) or pipeline (GitLab)
	Started, Ended   time.Time
}

type comment struct {
	ID, Author, Body string
	When             time.Time
	Kind             string // comment review event
	State            string // a review's: APPROVED CHANGES_REQUESTED COMMENTED
}

type thread struct {
	ID       string
	Path     string
	Line     int
	Side     string // old new
	Resolved bool
	Outdated bool
	Comments []comment
}

type commit struct {
	SHA, Msg, Author string
	When             time.Time
}

type file struct {
	Path, Old string
	Add, Del  int
	Status    string // M A D R
}

type reviewer struct {
	Login, State string // APPROVED CHANGES_REQUESTED PENDING COMMENTED
}

// pr: one pull or merge request; the list's rows fill the first fields only
type pr struct {
	Num            int
	NodeID         string
	Title, Body    string
	Author         string
	Head, Base     string
	HeadSHA        string
	BaseSHA        string
	StartSHA       string // GitLab's diff_refs start_sha
	State          string // open draft merged closed
	URL            string
	Updated        time.Time
	Created        time.Time
	ChecksState    string // pass fail pending ""
	ChecksPass     int
	ChecksTotal    int
	Checks         []check
	Decision       string // APPROVED CHANGES_REQUESTED REVIEW_REQUIRED ""
	Approvals      int
	Required       int
	Reviewers      []reviewer
	Threads        []thread
	Unresolved     int
	ThreadCount    int
	Timeline       []comment
	Commits        []commit
	Files          []file
	Mergeable      string // clean conflict blocked unknown
	MergeNote      string
	Labels         []string
	Assignees      []string
	Milestone      string
	Pipeline       string // GitLab: the head pipeline's status
	SameRepo       bool
	Loaded         bool
	MergeMethods   []string // the methods the repository allows, in the host's words
	ApprovedByMe   bool
	PendingAt      time.Time
	ChecksLoadedAt time.Time
}

// newComment: a line comment waiting in the pending review, or posted at once
type newComment struct {
	Path      string
	Side      string // old new
	Line      int
	StartLine int // 0: one line
	Body      string
}

type filterKind string

const (
	fReview   filterKind = "review"
	fMine     filterKind = "mine"
	fAssigned filterKind = "assigned"
	fAll      filterKind = "all"
)

type words struct {
	Host, PR, PRs, Num, Thread, Threads, Checks, Resolve string
}

type host interface {
	Words() words
	Me(ctx context.Context) (string, error)
	CanSee(ctx context.Context) error // the repository opens with this account
	List(ctx context.Context, f filterKind, state string) ([]pr, error)
	Load(ctx context.Context, n int) (*pr, error)
	Comment(ctx context.Context, p *pr, body string) error
	Review(ctx context.Context, p *pr, event, body string, cs []newComment) error // event: approve changes comment
	Reply(ctx context.Context, p *pr, t *thread, body string) error
	Resolve(ctx context.Context, p *pr, t *thread, resolved bool) error
	Merge(ctx context.Context, p *pr, method string, deleteBranch, whenReady bool) error
	Close(ctx context.Context, p *pr) error
	Reopen(ctx context.Context, p *pr) error
	SetDraft(ctx context.Context, p *pr, draft bool) error
	UpdateBranch(ctx context.Context, p *pr) error // the base's new commits into the head
	RequestReviewers(ctx context.Context, p *pr, logins []string) error
	EditTitle(ctx context.Context, p *pr, title string) error
	JobLog(ctx context.Context, c check) (string, error)    // the job's log (its end matters)
	Rerun(ctx context.Context, c check, scope string) error // scope: job failed all (failed, all: c's run)
	FetchRefs(p *pr) []string                               // git fetch's refspecs that bring the PR's base and head here
	MergeBase(ctx context.Context, p *pr) (string, error)
	WebURL(p *pr) string
}

// ---------------- the remote ----------------

type remote struct {
	Kind  string // github gitlab
	Host  string // github.com, gitlab.example.com
	Owner string // GitHub owner; GitLab namespace (may hold slashes)
	Repo  string
	Name  string // the remote's name
	API   string // https://api.github.com, https://HOST/api/v4
}

func (r remote) slug() string { return r.Owner + "/" + r.Repo }

// parseRemoteURL: git@host:owner/repo.git, ssh://git@host/owner/repo, https://host/owner/repo.git
func parseRemoteURL(u string) (hostname, path string, ok bool) {
	u = strings.TrimSpace(u)
	if u == "" {
		return "", "", false
	}
	if i := strings.Index(u, "://"); i >= 0 {
		pu, err := url.Parse(u)
		if err != nil {
			return "", "", false
		}
		hostname, path = pu.Hostname(), strings.Trim(pu.Path, "/")
	} else if at := strings.Index(u, "@"); at >= 0 && strings.Contains(u[at:], ":") {
		rest := u[at+1:]
		c := strings.Index(rest, ":")
		hostname, path = rest[:c], strings.Trim(rest[c+1:], "/")
	} else {
		return "", "", false
	}
	path = strings.TrimSuffix(path, ".git")
	return hostname, path, hostname != "" && strings.Contains(path, "/")
}

// readRemotes: the project's remotes from .git/config (a worktree's .git file is followed)
func readRemotes(project string) (map[string]string, error) {
	gitDir := filepath.Join(project, ".git")
	if b, err := os.ReadFile(gitDir); err == nil && bytes.HasPrefix(b, []byte("gitdir:")) {
		gd := strings.TrimSpace(string(b[7:]))
		if !filepath.IsAbs(gd) {
			gd = filepath.Join(project, gd)
		}
		// a worktree: its config is the common dir's
		if c, err := os.ReadFile(filepath.Join(gd, "commondir")); err == nil {
			cd := strings.TrimSpace(string(c))
			if !filepath.IsAbs(cd) {
				cd = filepath.Join(gd, cd)
			}
			gd = cd
		}
		gitDir = gd
	}
	b, err := os.ReadFile(filepath.Join(gitDir, "config"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	cur := ""
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if strings.HasPrefix(ln, "[") {
			cur = ""
			if strings.HasPrefix(ln, `[remote "`) && strings.HasSuffix(ln, `"]`) {
				cur = ln[9 : len(ln)-2]
			}
			continue
		}
		if cur != "" && strings.HasPrefix(ln, "url") {
			if eq := strings.Index(ln, "="); eq > 0 && strings.TrimSpace(ln[:eq]) == "url" {
				if _, seen := out[cur]; !seen {
					out[cur] = strings.TrimSpace(ln[eq+1:])
				}
			}
		}
	}
	return out, nil
}

// kindOf: github for github.com and hosts named like it, gitlab for gitlab.com and hosts with gitlab
// in their name, or as [forge] hosts in the settings say
func kindOf(hostname string, gitlabHosts []string) string {
	h := strings.ToLower(hostname)
	for _, g := range gitlabHosts {
		if strings.EqualFold(strings.TrimSpace(g), h) {
			return "gitlab"
		}
	}
	for _, g := range strings.Split(os.Getenv("FLINT_FORGE_GITHUB_HOSTS"), ",") {
		if strings.EqualFold(strings.TrimSpace(g), h) {
			return "github"
		}
	}
	// signed in with gh (GitHub Enterprise Server) or glab (self-managed GitLab)
	for _, g := range ghHosts() {
		if strings.EqualFold(g, h) {
			return "github"
		}
	}
	for _, g := range glabHosts() {
		if strings.EqualFold(g, h) {
			return "gitlab"
		}
	}
	switch {
	case h == "github.com" || strings.HasSuffix(h, ".github.com") || strings.Contains(h, "github"):
		return "github"
	case strings.Contains(h, "gitlab"):
		return "gitlab"
	}
	return ""
}

func remotesOf(project string, gitlabHosts []string) []remote {
	m, err := readRemotes(project)
	if err != nil {
		return nil
	}
	var out []remote
	order := []string{"origin", "upstream"}
	for name := range m {
		if name != "origin" && name != "upstream" {
			order = append(order, name)
		}
	}
	seen := map[string]bool{}
	for _, name := range order {
		u, ok := m[name]
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		h, p, ok := parseRemoteURL(u)
		if !ok {
			continue
		}
		k := kindOf(h, gitlabHosts)
		if k == "" {
			continue
		}
		i := strings.LastIndex(p, "/")
		r := remote{Kind: k, Host: h, Owner: p[:i], Repo: p[i+1:], Name: name}
		if k == "github" {
			r.API = "https://api.github.com"
			if h != "github.com" {
				r.API = "https://" + h + "/api/v3"
			}
		} else {
			r.API = "https://" + h + "/api/v4"
		}
		out = append(out, r)
	}
	return out
}

// ---------------- tokens ----------------

var errNoToken = errors.New("not signed in")

func stateDir() string {
	if s := os.Getenv("FLINT_STATE"); s != "" {
		return s
	}
	// flint gives an extension its state folder as HOME
	if s := os.Getenv("HOME"); strings.Contains(s, "/flint/extensions/") {
		return s
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".local", "state", "flint-forge")
	}
	return ""
}

func tokenFile(kind, hostname string) string {
	d := stateDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "tokens", kind+"-"+strings.ReplaceAll(hostname, "/", "_"))
}

// account: one way to call a host as someone: a token flint keeps, the environment's, or one of gh's
// accounts (gh keeps several per host: --user picks one) or glab's
type account struct {
	Login  string // "" until asked (an environment token)
	Source string // flint GH_TOKEN gh glab ...
	Active bool   // gh's active account for the host
	token  string
}

func (a account) label() string {
	l := a.Login
	if l == "" {
		l = "token"
	}
	return l + " (" + a.Source + ")"
}

// realHome: the user's home from the password database: flint points HOME elsewhere for extensions
func realHome() string {
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return u.HomeDir
	}
	h, _ := os.UserHomeDir()
	return h
}

// ghConfigDir: where gh keeps hosts.yml, as gh looks: GH_CONFIG_DIR, XDG_CONFIG_HOME/gh, ~/.config/gh
func ghConfigDir() string {
	var cands []string
	if d := os.Getenv("GH_CONFIG_DIR"); d != "" {
		cands = append(cands, d)
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		cands = append(cands, filepath.Join(x, "gh"))
	}
	def := filepath.Join(realHome(), ".config", "gh")
	cands = append(cands, def)
	for _, c := range cands {
		if _, err := os.Stat(filepath.Join(c, "hosts.yml")); err == nil {
			return c
		}
	}
	return def
}

// ghUsers: the accounts gh knows for a host, from hosts.yml (users: and the active user:)
func ghUsers(hostname string) (users []string, active string) {
	b, err := os.ReadFile(filepath.Join(ghConfigDir(), "hosts.yml"))
	if err != nil {
		return nil, ""
	}
	in, inUsers := false, false
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		indent := len(ln) - len(strings.TrimLeft(ln, " "))
		t := strings.TrimSpace(ln)
		if indent == 0 {
			in = strings.TrimSuffix(t, ":") == hostname
			inUsers = false
			continue
		}
		if !in {
			continue
		}
		if indent <= 4 {
			inUsers = t == "users:"
			if strings.HasPrefix(t, "user:") {
				active = strings.TrimSpace(t[5:])
			}
			continue
		}
		if inUsers && indent <= 8 && strings.HasSuffix(t, ":") {
			users = append(users, strings.TrimSuffix(t, ":"))
		}
	}
	if len(users) == 0 && active != "" {
		users = []string{active}
	}
	return users, active
}

// ghHosts: hosts gh is signed in to (github.com and GitHub Enterprise Server hosts)
func ghHosts() []string {
	b, err := os.ReadFile(filepath.Join(ghConfigDir(), "hosts.yml"))
	if err != nil {
		return nil
	}
	var out []string
	for _, ln := range strings.Split(string(b), "\n") {
		if ln != "" && ln[0] != ' ' && ln[0] != '#' && strings.HasSuffix(strings.TrimSpace(ln), ":") {
			out = append(out, strings.TrimSuffix(strings.TrimSpace(ln), ":"))
		}
	}
	return out
}

// glabHosts: hosts glab knows (gitlab.com and self-managed GitLab), from its config's hosts:
func glabHosts() []string {
	home := realHome()
	var paths []string
	if d := os.Getenv("GLAB_CONFIG_DIR"); d != "" {
		paths = append(paths, filepath.Join(d, "config.yml"))
	}
	paths = append(paths, filepath.Join(home, ".config", "glab-cli", "config.yml"),
		filepath.Join(home, "Library", "Application Support", "glab-cli", "config.yml"))
	var out []string
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		in := false
		for _, ln := range strings.Split(string(b), "\n") {
			t := strings.TrimSpace(ln)
			indent := len(ln) - len(strings.TrimLeft(ln, " "))
			if indent == 0 {
				in = t == "hosts:"
				continue
			}
			if in && indent <= 4 && strings.HasSuffix(t, ":") && !strings.HasPrefix(t, "#") {
				out = append(out, strings.TrimSuffix(t, ":"))
			}
		}
	}
	return out
}

// lastRunErr: why the last gh or glab call gave nothing, for the log
var lastRunErr string

func runOut(name string, args ...string) string {
	p, err := exec.LookPath(name)
	if err != nil {
		lastRunErr = name + ": " + err.Error()
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	c := exec.CommandContext(ctx, p, args...)
	c.Stderr = &stderr
	// gh and glab find their config and keyring under the real home
	c.Env = append(os.Environ(), "HOME="+realHome(), "GH_CONFIG_DIR="+ghConfigDir())
	out, err := c.Output()
	if err != nil {
		lastRunErr = name + ": " + err.Error() + ": " + strings.TrimSpace(stderr.String())
		return ""
	}
	return string(bytes.TrimSpace(out))
}

// accountsFor: every account that can call the host, flint's own tokens first
func accountsFor(kind, hostname string, stored []account) []account {
	out := append([]account(nil), stored...)
	// tokens given to flint: tokens/KIND-HOST (one) and tokens/KIND-HOST@LOGIN (several)
	if f := tokenFile(kind, hostname); f != "" {
		if b, err := os.ReadFile(f); err == nil && len(bytes.TrimSpace(b)) > 0 {
			out = append(out, account{Source: "flint", token: string(bytes.TrimSpace(b))})
		}
		if ms, _ := filepath.Glob(f + "@*"); len(ms) > 0 {
			for _, m := range ms {
				if b, err := os.ReadFile(m); err == nil && len(bytes.TrimSpace(b)) > 0 {
					out = append(out, account{Login: m[strings.LastIndex(m, "@")+1:], Source: "flint", token: string(bytes.TrimSpace(b))})
				}
			}
		}
	}
	if kind == "github" {
		if hostname == "github.com" {
			for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
				if v := os.Getenv(k); v != "" {
					out = append(out, account{Source: k, token: v})
					break
				}
			}
		} else {
			for _, k := range []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
				if v := os.Getenv(k); v != "" {
					out = append(out, account{Source: k, token: v})
					break
				}
			}
		}
		users, active := ghUsers(hostname)
		for _, u := range users {
			if t := runOut("gh", "auth", "token", "--hostname", hostname, "--user", u); t != "" {
				out = append(out, account{Login: u, Source: "gh", Active: u == active, token: t})
			}
		}
		if len(users) == 0 {
			if t := runOut("gh", "auth", "token", "--hostname", hostname); t != "" {
				out = append(out, account{Source: "gh", Active: true, token: t})
			}
		}
		return out
	}
	for _, k := range []string{"GITLAB_TOKEN", "GL_TOKEN"} {
		if v := os.Getenv(k); v != "" {
			out = append(out, account{Source: k, token: v})
			break
		}
	}
	if t := runOut("glab", "config", "get", "token", "--host", hostname); t != "" {
		out = append(out, account{Source: "glab", Active: true, token: t})
	}
	return out
}

// the account chosen for a host, kept across runs
func choiceFile() string {
	if d := stateDir(); d != "" {
		return filepath.Join(d, "accounts")
	}
	return ""
}

func chosenAccount(hostname string) string {
	b, err := os.ReadFile(choiceFile())
	if err != nil {
		return ""
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if f := strings.Fields(ln); len(f) == 2 && f[0] == hostname {
			return f[1]
		}
	}
	return ""
}

func chooseAccount(hostname, login string) {
	p := choiceFile()
	if p == "" {
		return
	}
	var keep []string
	if b, err := os.ReadFile(p); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			if f := strings.Fields(ln); len(f) == 2 && f[0] != hostname {
				keep = append(keep, ln)
			}
		}
	}
	if login != "" {
		keep = append(keep, hostname+" "+login)
	}
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte(strings.Join(keep, "\n")+"\n"), 0o600)
}

func saveToken(kind, hostname, login, token string) error {
	f := tokenFile(kind, hostname)
	if f == "" {
		return errors.New("no state folder")
	}
	if login != "" {
		f += "@" + login
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	return os.WriteFile(f, []byte(strings.TrimSpace(token)+"\n"), 0o600)
}

// forgetToken: flint's own tokens for the host (gh's and glab's are theirs to sign out of)
func forgetToken(kind, hostname, login string) {
	f := tokenFile(kind, hostname)
	if f == "" {
		return
	}
	if login == "" {
		os.Remove(f)
		return
	}
	os.Remove(f + "@" + login)
}

// ---------------- HTTP ----------------

type client struct {
	base   string
	token  string
	header string // Authorization or PRIVATE-TOKEN
	http   *http.Client
}

type apiError struct {
	Status int
	Msg    string
}

func (e *apiError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

func (c *client) do(ctx context.Context, method, path string, in any, out any) error {
	if c.token == "" {
		return errNoToken
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	u := path
	if !strings.HasPrefix(path, "http") {
		u = c.base + path
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if c.header == "PRIVATE-TOKEN" {
		req.Header.Set("PRIVATE-TOKEN", c.token)
	} else {
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "flint-forge")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	rb, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var m struct {
			Message string `json:"message"`
			Error   string `json:"error"`
		}
		json.Unmarshal(rb, &m)
		msg := m.Message
		if msg == "" {
			msg = m.Error
		}
		if msg == "" {
			// GitLab: {"message": {"field": ["..."]}}
			var mm struct {
				Message any `json:"message"`
			}
			if json.Unmarshal(rb, &mm) == nil && mm.Message != nil {
				msg = fmt.Sprint(mm.Message)
			}
		}
		if res.StatusCode == 401 {
			return &apiError{401, "the token was refused (401): sign in again"}
		}
		return &apiError{res.StatusCode, strings.TrimSpace(fmt.Sprintf("%d %s", res.StatusCode, msg))}
	}
	if out != nil && len(rb) > 0 {
		return json.Unmarshal(rb, out)
	}
	return nil
}

// doText: a GET whose answer is text (a job's log); redirects are followed with the token dropped
func (c *client) doText(ctx context.Context, path string, out *string) error {
	if c.token == "" {
		return errNoToken
	}
	u := path
	if !strings.HasPrefix(path, "http") {
		u = c.base + path
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err
	}
	if c.header == "PRIVATE-TOKEN" {
		req.Header.Set("PRIVATE-TOKEN", c.token)
	} else {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("User-Agent", "flint-forge")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	// the end of a long log is what matters: keep the last 256 KiB
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return &apiError{res.StatusCode, fmt.Sprintf("%d %s", res.StatusCode, firstLine(string(b)))}
	}
	if len(b) > 256<<10 {
		b = b[len(b)-256<<10:]
	}
	*out = string(b)
	return nil
}

func newClient(base, token, header string) *client {
	return &client{base: strings.TrimRight(base, "/"), token: token, header: header,
		http: &http.Client{Timeout: 30 * time.Second}}
}
