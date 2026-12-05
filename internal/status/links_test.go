package status

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// fakeGraph answers the GraphQL documents status sends from an in-memory
// model, the way go-gh does: data is unmarshalled, then errors are returned
// as *api.GraphQLError. A repository it has no model of has WRITE
// permission and Issues without blockers.
type fakeGraph struct {
	t       *testing.T
	repos   map[string]*graphRepo // "owner/name", lower case
	missing map[string]bool       // repositories GitHub reports as NOT_FOUND
	// fail is returned for every blocker query.
	fail    error
	queries []string
	hosts   []string
	flight  *inFlight
}

type graphRepo struct {
	perm     any // string or nil
	blockers map[int][]map[string]any
	missing  map[int]bool // Issues GitHub reports as NOT_FOUND
}

func newFakeGraph(t *testing.T) *fakeGraph {
	return &fakeGraph{t: t, repos: map[string]*graphRepo{}, missing: map[string]bool{}}
}

func (f *fakeGraph) repo(name string, perm any) *graphRepo {
	r := &graphRepo{perm: perm, blockers: map[int][]map[string]any{}, missing: map[int]bool{}}
	f.repos[strings.ToLower(name)] = r
	return r
}

func blocker(repo string, n int, state string) map[string]any {
	return map[string]any{"number": n, "title": fmt.Sprintf("Blocker %d", n), "state": state,
		"url": fmt.Sprintf("https://github.com/%s/issues/%d", repo, n), "repository": map[string]any{"nameWithOwner": repo}}
}

var (
	repoAliasRE  = regexp.MustCompile(`(r\d+): repository\(owner: \$(\w+), name: \$(\w+)\) \{`)
	issueAliasRE = regexp.MustCompile(`(i\d+): issue\(number: (\d+)\)`)
	issueNumRE   = regexp.MustCompile(`issue\(number: (\d+)\)`)
)

// page returns the connection of list from cursor "c<offset>".
func page(list []map[string]any, cursor any, size int) map[string]any {
	off := 0
	if c, ok := cursor.(string); ok && c != "" {
		off, _ = strconv.Atoi(strings.TrimPrefix(c, "c"))
	}
	end := min(off+size, len(list))
	nodes := list[off:end]
	if nodes == nil {
		nodes = []map[string]any{}
	}
	return map[string]any{"pageInfo": map[string]any{"hasNextPage": end < len(list), "endCursor": fmt.Sprintf("c%d", end)}, "nodes": nodes}
}

func (f *fakeGraph) model(owner, name string) *graphRepo {
	if r := f.repos[strings.ToLower(owner+"/"+name)]; r != nil {
		return r
	}
	return &graphRepo{perm: "WRITE", blockers: map[int][]map[string]any{}, missing: map[int]bool{}}
}

func (f *fakeGraph) DoWithContext(_ context.Context, query string, vars map[string]any, resp any) error {
	defer f.flight.enter()()
	f.queries = append(f.queries, query)
	if strings.HasPrefix(query, "mutation") {
		f.t.Errorf("status sent a mutation")
		return fmt.Errorf("write")
	}
	data := map[string]any{}
	var errs []api.GraphQLErrorItem
	switch {
	case f.fail != nil:
		return f.fail
	case strings.HasPrefix(query, "query($o: String!"):
		r := f.model(vars["o"].(string), vars["n"].(string))
		n, _ := strconv.Atoi(issueNumRE.FindStringSubmatch(query)[1])
		data["repository"] = map[string]any{"issue": map[string]any{"blockedBy": page(r.blockers[n], vars["c"], 100)}}
	default:
		locs := repoAliasRE.FindAllStringSubmatchIndex(query, -1)
		for k, loc := range locs {
			alias := query[loc[2]:loc[3]]
			owner, name := vars[query[loc[4]:loc[5]]].(string), vars[query[loc[6]:loc[7]]].(string)
			end := len(query)
			if k+1 < len(locs) {
				end = locs[k+1][0]
			}
			if f.missing[strings.ToLower(owner+"/"+name)] {
				data[alias] = nil
				errs = append(errs, api.GraphQLErrorItem{Type: "NOT_FOUND", Path: []any{alias}, Message: "Could not resolve to a Repository with the name '" + owner + "/" + name + "'."})
				continue
			}
			r := f.model(owner, name)
			rd := map[string]any{"viewerPermission": r.perm}
			for _, m := range issueAliasRE.FindAllStringSubmatch(query[loc[1]:end], -1) {
				n, _ := strconv.Atoi(m[2])
				if r.missing[n] {
					rd[m[1]] = nil
					errs = append(errs, api.GraphQLErrorItem{Type: "NOT_FOUND", Path: []any{alias, m[1]}, Message: fmt.Sprintf("Could not resolve to an issue with the number of %d.", n)})
					continue
				}
				rd[m[1]] = map[string]any{"blockedBy": page(r.blockers[n], nil, 100)}
			}
			data[alias] = rd
		}
	}
	b, err := json.Marshal(data)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := json.Unmarshal(b, resp); err != nil {
		f.t.Fatal(err)
	}
	if len(errs) > 0 {
		return &api.GraphQLError{Errors: errs}
	}
	return nil
}

func personRoutes(items ...any) map[string]any {
	return map[string]any{searchPath(1): map[string]any{"total_count": len(items), "items": items}}
}

func issueByNumber(t *testing.T, repos []RepoIssues, repo string, n int) Issue {
	t.Helper()
	for _, r := range repos {
		if r.Repo != repo {
			continue
		}
		for _, is := range r.Issues {
			if is.Number == n {
				return is
			}
		}
	}
	t.Fatalf("%s#%d not listed", repo, n)
	return Issue{}
}

func TestBlockers(t *testing.T) {
	var items []any
	for i := 1; i <= 60; i++ {
		items = append(items, item("a/one", i))
	}
	items = append(items, item("b/two", 7))
	fx := setup(t, personRoutes(items...))
	one := fx.graph.repo("a/one", "TRIAGE")
	one.blockers[1] = []map[string]any{blocker("a/one", 2, "OPEN"), blocker("x/other", 9, "CLOSED")}
	var many []map[string]any
	for i := 0; i < 130; i++ {
		many = append(many, blocker("x/other", 100+i, "OPEN"))
	}
	one.blockers[55] = many
	one.missing[3] = true
	fx.graph.repo("b/two", nil)

	res := run(t, "")
	repos := res["repos"].([]RepoIssues)
	is1 := issueByNumber(t, repos, "a/one", 1)
	want := []Blocker{
		{Repo: "a/one", Number: 2, Title: "Blocker 2", State: "OPEN", URL: "https://github.com/a/one/issues/2"},
		{Repo: "x/other", Number: 9, Title: "Blocker 9", State: "CLOSED", URL: "https://github.com/x/other/issues/9"},
	}
	if !reflect.DeepEqual(is1.BlockedBy, want) || is1.BlockedByError != nil {
		t.Errorf("#1 = %+v, %v", is1.BlockedBy, is1.BlockedByError)
	}
	if is55 := issueByNumber(t, repos, "a/one", 55); len(is55.BlockedBy) != 130 || is55.BlockedBy[129].Number != 229 || is55.BlockedByError != nil {
		t.Errorf("#55 = %d blockers, %v", len(is55.BlockedBy), is55.BlockedByError)
	}
	is3 := issueByNumber(t, repos, "a/one", 3)
	if is3.BlockedByError == nil || is3.BlockedByError.Code != op.CodeGitHubAPIFailed || !strings.Contains(is3.BlockedByError.Error(), "a/one#3") {
		t.Errorf("#3 = %+v", is3)
	}
	if is4 := issueByNumber(t, repos, "a/one", 4); is4.BlockedByError != nil || is4.BlockedBy == nil || len(is4.BlockedBy) != 0 {
		t.Errorf("#4 = %+v", is4)
	}
	if *repos[0].Permission != "TRIAGE" || repos[0].PermissionError != nil || repos[1].Permission != nil || repos[1].PermissionError != nil {
		t.Errorf("permissions = %v %v / %v %v", repos[0].Permission, repos[0].PermissionError, repos[1].Permission, repos[1].PermissionError)
	}
	// 61 Issues: two batch queries, one follow-up page, no query per Issue.
	if n := len(fx.graph.queries); n != 3 {
		t.Errorf("%d blocker queries:\n%s", n, strings.Join(fx.graph.queries, "\n"))
	}
	if !reflect.DeepEqual(fx.graph.hosts, []string{"github.com"}) {
		t.Errorf("graph hosts = %v", fx.graph.hosts)
	}

	b, _ := json.Marshal(issueByNumber(t, repos, "a/one", 4))
	if !strings.Contains(string(b), `"blockedBy":[]`) || !strings.Contains(string(b), `"runs":[]`) {
		t.Errorf("json = %s", b)
	}
}

func TestBlockersFailures(t *testing.T) {
	// A whole query failing is every Issue's and the repository's error.
	fx := setup(t, personRoutes(item("a/one", 1), item("a/one", 2)))
	fx.graph.fail = &api.HTTPError{StatusCode: 502, Message: "Bad Gateway"}
	repos := run(t, "")["repos"].([]RepoIssues)
	for _, is := range repos[0].Issues {
		if is.BlockedByError == nil || !strings.Contains(is.BlockedByError.Error(), "Bad Gateway") {
			t.Errorf("issue = %+v", is)
		}
	}
	if repos[0].PermissionError == nil || repos[0].Permission != nil {
		t.Errorf("permission = %v %v", repos[0].Permission, repos[0].PermissionError)
	}

	// A repository GitHub cannot resolve.
	fx = setup(t, personRoutes(item("a/one", 1)))
	fx.graph.missing["a/one"] = true
	repos = run(t, "")["repos"].([]RepoIssues)
	if e := repos[0].PermissionError; e == nil || !strings.Contains(e.Error(), "Could not resolve") || repos[0].Issues[0].BlockedByError == nil {
		t.Errorf("repo = %+v", repos[0])
	}
}

func TestPermissionRepoView(t *testing.T) {
	// No open Issues: the permission is still read.
	routes := repoRoutes()
	routes["repos/o/r/issues?state=open&per_page=100&page=1"] = []any{}
	fx := setup(t, routes)
	fx.graph.repo("o/r", "ADMIN")
	res := run(t, "github.com/o/r")
	if p := res["permission"].(*string); p == nil || *p != "ADMIN" || res["permissionError"] != nil {
		t.Errorf("permission = %v %v", res["permission"], res["permissionError"])
	}

	// A failed Issue list: the same.
	routes["repos/o/r/issues?state=open&per_page=100&page=1"] = &api.HTTPError{StatusCode: 500}
	fx = setup(t, routes)
	fx.graph.repo("o/r", "READ")
	if p := run(t, "github.com/o/r")["permission"].(*string); p == nil || *p != "READ" {
		t.Errorf("permission = %v", p)
	}

	// A failed read.
	fx = setup(t, routes)
	fx.graph.fail = fmt.Errorf("connection reset")
	res = run(t, "github.com/o/r")
	if res["permission"].(*string) != nil || res["permissionError"].(*op.Error).Code != op.CodeGitHubAPIFailed {
		t.Errorf("permission = %v %v", res["permission"], res["permissionError"])
	}
}
