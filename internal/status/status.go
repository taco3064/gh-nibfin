// Package status is the status operation of the shared operation layer: a
// read-only report of the runner host, nibfin-host, the providers' logins,
// the Nibfin Workers and the Issues Nibfin works on. Labels and comments are
// reported as GitHub returns them, jobs as nibfin-host and the Worker return
// them, and the repair state of a pending Issue as the Nibfin Worker reads it
// by Core's reader rule; nothing is diagnosed or repaired. It lives outside
// internal/op because image and setup import op.
package status

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/image"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/repair"
	ws "github.com/taco3064/gh-nibfin/internal/setup"
)

// Tests replace these.
var (
	latestImage = image.Latest
	// newREST returns a client for host that carries the current gh login;
	// only go-gh handles its token.
	newREST = func(host string) (ws.RESTClient, error) {
		return api.NewRESTClient(api.ClientOptions{Host: host, Transport: ghretry.Transport(nil)})
	}
	defaultHost = auth.DefaultHost
)

const (
	perPage = 100
	// maxResults is the most a search returns.
	maxResults = 1000
)

// New is the entry point of status. An empty Repo is the person view: the
// current gh user's open scope or request Issues across repositories. A Repo,
// HOST/OWNER/REPO, is the repository view.
func New(p op.RepoParams) op.Operation { return &status{p: p} }

type status struct {
	p op.RepoParams
}

// LatestImage is the latest attested image, or why it is unknown.
type LatestImage struct {
	Ref   string    `json:"ref,omitempty"`
	Error *op.Error `json:"error,omitempty"`
}

// Issue is one open Issue as read.
type Issue struct {
	Number  int      `json:"number"`
	Title   string   `json:"title"`
	URL     string   `json:"url"`
	Labels  []string `json:"labels"`
	Pause   bool     `json:"pause"`
	Pending bool     `json:"pending"`
	// PendingComment links the pending comment of the account that added
	// the pending label last.
	PendingComment      string    `json:"pendingComment,omitempty"`
	PendingCommentError *op.Error `json:"pendingCommentError,omitempty"`
	// Repair is the repair state of a pending Issue whose events and
	// comments were read: what Core's repair stage says about the stop.
	Repair *Repair `json:"repair,omitempty"`
	// NeedsPerson are the parts of a repair decision Core applied without
	// them, left for a person (R4.51), while Core's choice comment lists
	// them.
	NeedsPerson *NeedsPerson `json:"needsPerson,omitempty"`
	// CreatedAt is GitHub's creation time of the Issue (RFC 3339).
	CreatedAt string `json:"createdAt"`
	// BlockedBy is every Issue GitHub lists as blocking this one, open and
	// closed, in any repository; BlockedByError says why it is not known.
	BlockedBy      []Blocker `json:"blockedBy"`
	BlockedByError *op.Error `json:"blockedByError,omitempty"`
	// Runs are the Actions runs that name the Issue, which the public Live
	// Worker reads (Proposal R9.44) into the same schema; status reads no
	// Actions runs and returns Runs empty. RunsError says why some may be
	// missing; RunsTruncated that a scan reached GitHub's 1,000-run window.
	Runs          []Run     `json:"runs"`
	RunsError     *op.Error `json:"runsError,omitempty"`
	RunsTruncated bool      `json:"runsTruncated,omitempty"`
	// Jobs are the Issue's Nibfin jobs, newest first: this host's running and
	// held jobs and the Worker's records of the last 24 hours. JobsError says
	// why records may be missing. Jobs is absent until it is read.
	Jobs      []IssueJob `json:"jobs,omitzero"`
	JobsError *op.Error  `json:"jobsError,omitempty"`

	// comments is GitHub's comment count, which says whether a choice
	// comment can exist; it is not printed.
	comments int
}

// NeedsPerson is what Core's choice comment lists under "Not applied":
// the parts of a decision on a repair record that Core did not apply
// itself (such as a label, CI or closing the Issue) and leaves for a
// person.
type NeedsPerson struct {
	// Comment links Core's choice comment.
	Comment string `json:"comment"`
	// Items are the parts, one line each, as Core wrote them.
	Items []string `json:"items"`
}

// Blocker is an Issue that blocks another, as GitHub lists it.
type Blocker struct {
	// Repo is OWNER/REPO.
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	// State is GitHub's OPEN or CLOSED.
	State string `json:"state"`
	URL   string `json:"url"`
}

// Run is one Actions run whose title names an Issue.
type Run struct {
	// Repo is the OWNER/REPO the run belongs to.
	Repo string `json:"repo"`
	// Name is the run's title (display_title).
	Name string `json:"name"`
	// Workflow is the workflow's name.
	Workflow   string  `json:"workflow"`
	Status     string  `json:"status"`
	Conclusion *string `json:"conclusion"`
	CreatedAt  string  `json:"createdAt"`
	URL        string  `json:"url"`
}

// NibfinRepo is a repository of the current gh account that uses Nibfin: one
// registered with a Worker status read (Proposal R5.50).
type NibfinRepo struct {
	// Repo is OWNER/REPO.
	Repo       string `json:"repo"`
	URL        string `json:"url"`
	Visibility string `json:"visibility"`
	// Permission is the account's permission as GitHub names it; nil when
	// GitHub returns none.
	Permission *string `json:"permission"`
}

// RepoIssues is one repository of the person view.
type RepoIssues struct {
	Repo   string  `json:"repo"`
	Issues []Issue `json:"issues"`
	// Permission is the current gh account's permission on Repo as GitHub
	// names it; nil when unknown, with PermissionError when unread.
	Permission      *string   `json:"permission"`
	PermissionError *op.Error `json:"permissionError,omitempty"`
}

func (s *status) Plan(context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "status", Repo: s.p.Repo, Steps: []op.Step{}, ReadOnly: true}
	if s.p.Repo != "" {
		if _, err := splitRepo(s.p.Repo); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// Apply does nothing: status only reads.
func (s *status) Apply(context.Context, op.Plan) error { return nil }

func (s *status) ReadBack(ctx context.Context, _ op.Plan) (op.Result, error) {
	var parts []string
	var host string
	if s.p.Repo != "" {
		var err error
		if parts, err = splitRepo(s.p.Repo); err != nil {
			return nil, err
		}
		host = parts[0]
	}
	lim := findLimited(ctx)
	if lim.Found {
		return s.readLimited(ctx, lim), nil
	}
	if s.p.Repo == "" {
		if host, _ = defaultHost(); host == "" {
			return nil, lim.Explain(op.Errorf(op.CodeAuthUnavailable, "gh has no default host; run gh auth login"))
		}
	}
	c, err := newREST(host)
	if err != nil {
		return nil, lim.Explain(op.Errorf(op.CodeAuthUnavailable, "cannot use the gh login for %s: %v", host, err))
	}
	r := &reader{c: c, host: host}
	rt := userRoute(ctx)

	var view builder
	var pr *progress
	var github func(wait func() *op.HostReport)
	if s.p.Repo == "" {
		d := &personRead{ghHost: host, nr: rt.report}
		pr = newProgress(ctx, d.result, "host", "latestImage", "nibfin", "user", "repos", "pendingComment", "blockedBy", "permission", "nibfinRepos", "jobs")
		github = func(wait func() *op.HostReport) { r.person(ctx, d, pr, rt, wait) }
		view = func(h *op.HostReport, l *LatestImage) op.Result { return d.result(h, l) }
	} else {
		d := &repoRead{repo: s.p.Repo, nr: rt.report}
		pr = newProgress(ctx, d.result, "host", "latestImage", "nibfin", "issues", "pendingComment", "blockedBy", "permission", "registered", "lastJob", "nibfinRepos", "jobs")
		repo := parts[1] + "/" + parts[2]
		github = func(wait func() *op.HostReport) { r.repoView(ctx, repo, d, pr, rt, wait) }
		view = func(h *op.HostReport, l *LatestImage) op.Result { return d.result(h, l) }
	}

	// The host and the latest image are read beside the GitHub reads, which
	// stay serial in this goroutine; only the jobs wait for the host.
	var hr op.HostReport
	var latest LatestImage
	hostDone := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		defer close(hostDone)
		hr = rt.probe.Report(ctx)
		pr.setHost(hr)
	}()
	go func() {
		defer wg.Done()
		if ref, err := latestImage(ctx); err != nil {
			latest.Error = op.AsError(err)
		} else {
			latest.Ref = ref
		}
		pr.setLatest(latest)
	}()
	github(func() *op.HostReport { <-hostDone; return &hr })
	wg.Wait()
	return view(&hr, &latest), nil
}

// repoView reads the GitHub part of the repository view into d, the
// sections the page shows first before the others: the Workers, the Issues,
// then the registration, the last job and the Issues' jobs.
func (r *reader) repoView(ctx context.Context, repo string, d *repoRead, pr *progress, rt *routing, wait func() *op.HostReport) {
	rt.readWorkers(ctx)
	d.nr = rt.report
	pr.step(d.clone, "nibfin")
	issues, err := r.repoIssues(ctx, repo)
	if err != nil {
		d.issuesErr = op.AsError(err)
		issues = []Issue{}
	}
	d.issues, d.listed = issues, true
	pr.step(d.clone, "issues")

	for i := range issues {
		issues[i] = r.withPending(ctx, repo, issues[i])
	}
	pr.step(d.clone, "pendingComment")

	g := newGroup(repo, issues)
	r.issueGraph(ctx, []*repoGroup{g})
	d.perm, d.permErr, d.permRead = g.perm, g.permErr, true
	pr.step(d.clone, "blockedBy", "permission")

	d.registration(repo)
	pr.step(d.clone, "registered")
	d.last, d.lastErr = lastJob(&d.nr, repo)
	d.lastRead = true
	pr.step(d.clone, "lastJob")
	d.repos, d.reposErr = r.registeredRepos(ctx, &d.nr)
	d.reposRead = true
	pr.step(d.clone, "nibfinRepos")
	fillJobs(&d.nr, wait(), []*repoGroup{g})
	pr.step(d.clone, "jobs")
}

// splitRepo checks HOST/OWNER/REPO.
func splitRepo(repo string) ([]string, error) {
	parts := strings.Split(repo, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return nil, op.Errorf(op.CodeInvalidRepo, "repository %q is not HOST/OWNER/REPO", repo)
	}
	return parts, nil
}

// reader reads one GitHub host. Repositories are OWNER/REPO on that host.
type reader struct {
	c    ws.RESTClient
	host string

	gql    graphQL
	gqlErr *op.Error
}

func (r *reader) get(ctx context.Context, p string, out any) error {
	return r.c.DoWithContext(ctx, http.MethodGet, p, nil, out)
}

func base(repo string) string {
	owner, name, _ := strings.Cut(repo, "/")
	return "repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

// apiErr keeps go-gh's status and message; a token never appears in either.
func apiErr(code, what string, err error) *op.Error {
	var h *api.HTTPError
	if errors.As(err, &h) {
		msg := h.Message
		if msg == "" {
			msg = http.StatusText(h.StatusCode)
		}
		return op.AsError(op.Errorf(code, "%s: HTTP %d: %s", what, h.StatusCode, msg))
	}
	if op.Code(err) != "" {
		return op.AsError(err)
	}
	return op.AsError(op.Errorf(code, "%s: %v", what, err))
}

type labelJSON struct {
	Name string `json:"name"`
}

type issueJSON struct {
	Number        int         `json:"number"`
	Title         string      `json:"title"`
	HTMLURL       string      `json:"html_url"`
	RepositoryURL string      `json:"repository_url"`
	Labels        []labelJSON `json:"labels"`
	PullRequest   *struct{}   `json:"pull_request"`
	CreatedAt     string      `json:"created_at"`
	Comments      int         `json:"comments"`
}

func toIssue(j issueJSON) Issue {
	is := Issue{Number: j.Number, Title: j.Title, URL: j.HTMLURL, Labels: []string{},
		CreatedAt: j.CreatedAt, BlockedBy: []Blocker{}, Runs: []Run{}, comments: j.Comments}
	for _, l := range j.Labels {
		is.Labels = append(is.Labels, l.Name)
		is.Pause = is.Pause || strings.EqualFold(l.Name, "pause")
		is.Pending = is.Pending || strings.EqualFold(l.Name, "pending")
	}
	return is
}

// person reads the person view into d: the open scope or request Issues
// assigned to the current gh user, found by GitHub's search (label:scope,request
// matches either label) and grouped by repository.
// The Workers are read first, then the Issues and their other sections, and
// the Issues' jobs last. The user is the one routing read, when it read one.
func (r *reader) person(ctx context.Context, d *personRead, pr *progress, rt *routing, wait func() *op.HostReport) {
	rt.readWorkers(ctx)
	d.nr = rt.report
	pr.step(d.clone, "nibfin")
	if rt.callerOK {
		d.user = rt.caller.Login
	} else {
		var user struct {
			Login string `json:"login"`
		}
		if err := r.get(ctx, "user", &user); err != nil {
			d.userErr = apiErr(op.CodeGitHubAPIFailed, "get the gh login's user", err)
		} else {
			d.user = user.Login
		}
	}
	d.userRead = true
	pr.step(d.clone, "user")

	items, truncated, err := r.search(ctx)
	if err != nil {
		d.issuesErr = err
	}
	byRepo := map[string][]Issue{}
	for _, it := range items {
		repo, ok := repoOfURL(it.RepositoryURL)
		if !ok {
			continue
		}
		byRepo[repo] = append(byRepo[repo], toIssue(it))
	}
	names := make([]string, 0, len(byRepo))
	for n := range byRepo {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	repos := []RepoIssues{}
	var groups []*repoGroup
	for _, n := range names {
		issues := byRepo[n]
		sort.SliceStable(issues, func(i, j int) bool { return issues[i].Number < issues[j].Number })
		repos = append(repos, RepoIssues{Repo: n, Issues: issues})
		groups = append(groups, newGroup(n, issues))
	}
	d.repos, d.truncated, d.listed = repos, truncated, true
	pr.step(d.clone, "repos")

	for _, rp := range repos {
		for i := range rp.Issues {
			rp.Issues[i] = r.withPending(ctx, rp.Repo, rp.Issues[i])
		}
	}
	pr.step(d.clone, "pendingComment")

	r.issueGraph(ctx, groups)
	for i, g := range groups {
		repos[i].Permission, repos[i].PermissionError = g.perm, g.permErr
	}
	pr.step(d.clone, "blockedBy", "permission")

	d.nibfin, d.nibfinErr = r.registeredRepos(ctx, &d.nr)
	d.reposRead = true
	pr.step(d.clone, "nibfinRepos")
	fillJobs(&d.nr, wait(), groups)
	pr.step(d.clone, "jobs")
}

// registeredRepos are the repositories registered with the Workers n read
// that the gh login can read, with its permission (Proposal R5.46, R5.50).
// Registrations name github.com repositories, so another host has none. A
// repository the login cannot see (404) is left out.
func (r *reader) registeredRepos(ctx context.Context, n *NibfinReport) ([]NibfinRepo, *op.Error) {
	out := []NibfinRepo{}
	names, rerr := n.registered()
	if !strings.EqualFold(r.host, workerGitHub) {
		return out, rerr
	}
	for _, name := range names {
		var j struct {
			FullName    string `json:"full_name"`
			HTMLURL     string `json:"html_url"`
			Visibility  string `json:"visibility"`
			Permissions *struct {
				Admin    bool `json:"admin"`
				Maintain bool `json:"maintain"`
				Push     bool `json:"push"`
				Triage   bool `json:"triage"`
				Pull     bool `json:"pull"`
			} `json:"permissions"`
		}
		if err := r.get(ctx, base(name), &j); err != nil {
			var h *api.HTTPError
			if errors.As(err, &h) && h.StatusCode == http.StatusNotFound {
				continue
			}
			if rerr == nil {
				rerr = apiErr(op.CodeGitHubAPIFailed, "read the registered repository "+name, err)
			}
			continue
		}
		repo := j.FullName
		if !op.ValidRepo(repo) {
			repo = name
		}
		nr := NibfinRepo{Repo: repo, URL: j.HTMLURL, Visibility: strings.ToUpper(j.Visibility)}
		if p := j.Permissions; p != nil {
			var perm string
			switch {
			case p.Admin:
				perm = "ADMIN"
			case p.Maintain:
				perm = "MAINTAIN"
			case p.Push:
				perm = "WRITE"
			case p.Triage:
				perm = "TRIAGE"
			case p.Pull:
				perm = "READ"
			}
			if perm != "" {
				nr.Permission = &perm
			}
		}
		out = append(out, nr)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Repo) < strings.ToLower(out[j].Repo) })
	return out, rerr
}

// search pages through GitHub's issue search, up to its 1,000 results.
func (r *reader) search(ctx context.Context) ([]issueJSON, bool, *op.Error) {
	var all []issueJSON
	total := 0
	for page := 1; len(all) < maxResults; page++ {
		q := url.Values{
			"q":        {"is:issue is:open label:scope,request assignee:@me"},
			"per_page": {fmt.Sprint(perPage)},
			"page":     {fmt.Sprint(page)},
		}
		var body struct {
			TotalCount int         `json:"total_count"`
			Items      []issueJSON `json:"items"`
		}
		if err := r.get(ctx, "search/issues?"+q.Encode(), &body); err != nil {
			return all, total > len(all), apiErr(op.CodeGitHubAPIFailed, "search the open scope or request Issues assigned to you", err)
		}
		total = body.TotalCount
		all = append(all, body.Items...)
		if len(body.Items) < perPage {
			break
		}
	}
	return all, total > len(all), nil
}

// repoOfURL takes OWNER/REPO from an API repository URL, which ends in
// /repos/OWNER/REPO.
func repoOfURL(s string) (string, bool) {
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	n := len(segs)
	if n < 3 || segs[n-3] != "repos" || segs[n-2] == "" || segs[n-1] == "" {
		return "", false
	}
	return segs[n-2] + "/" + segs[n-1], true
}

// repoIssues lists every open Issue of repo, without its pending comment;
// the Issues list includes PRs, which are skipped.
func (r *reader) repoIssues(ctx context.Context, repo string) ([]Issue, error) {
	out := []Issue{}
	for page := 1; ; page++ {
		var items []issueJSON
		p := fmt.Sprintf("%s/issues?state=open&per_page=%d&page=%d", base(repo), perPage, page)
		if err := r.get(ctx, p, &items); err != nil {
			return nil, apiErr(op.CodeGitHubAPIFailed, "list the open Issues of "+repo, err)
		}
		for _, it := range items {
			if it.PullRequest == nil {
				out = append(out, toIssue(it))
			}
		}
		if len(items) < perPage {
			return out, nil
		}
	}
}

// withPending reads what an Issue waits on. For a pending Issue the Nibfin
// Worker reads the exclusion state with the Nibfin App user token (R5.20,
// R9.52): the comment that explains the stop and the repair record that
// covers it; a failed read is PendingCommentError and no Repair.
//
// For every Issue, pending or not, it reports the parts Core's choice comment
// leaves for a person (NeedsPerson), read with the gh login. An Issue without
// pending is read only when it has comments, and a failed read of the choice
// comment shows nothing.
func (r *reader) withPending(ctx context.Context, repo string, is Issue) Issue {
	if !is.Pending && is.comments == 0 {
		return is
	}
	choice, err := repair.ReadChoice(ctx, r.get, fmt.Sprintf("%s/issues/%d", base(repo), is.Number))
	if err == nil {
		is.NeedsPerson = needsPerson(choice)
	}
	if !is.Pending {
		return is
	}
	if !strings.EqualFold(r.host, workerGitHub) {
		is.PendingCommentError = op.AsError(op.Errorf(op.CodeWorkerMissing, "the repair state is read by the Nibfin Worker, which serves only repositories on %s", workerGitHub))
		return is
	}
	e, err := sharedWorker().Exclusion(ctx, repo, is.Number)
	if err != nil {
		is.PendingCommentError = op.AsError(err)
		return is
	}
	// pending was removed since the Issue was listed.
	if !e.Pending {
		return is
	}
	if e.Cause != nil {
		is.PendingComment = e.Cause.URL
	}
	is.Repair = toRepair(e)
	is.Repair.Job = r.runJob(ctx, repo, e)
	return is
}

// needsPerson is what Core's choice comment leaves for a person: its Not
// applied parts while it is applying or applied; nil without such parts.
func needsPerson(choice *repair.Comment) *NeedsPerson {
	if choice == nil {
		return nil
	}
	ch, ok := repair.ParseChoice(choice.Body)
	if !ok || (ch.Status != repair.ChoiceApplying && ch.Status != repair.ChoiceApplied) || len(ch.NotApplied) == 0 {
		return nil
	}
	return &NeedsPerson{Comment: choice.URL, Items: ch.NotApplied}
}
