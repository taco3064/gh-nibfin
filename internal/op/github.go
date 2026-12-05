package op

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
)

// github is the part of the GitHub REST API that status and upgrade use for
// Actions runners. Repositories are HOST/OWNER/REPO; the client acts with the
// current gh login of that host, whose token only go-gh handles.
type github interface {
	// User returns the id and login of the authenticated user.
	User(ctx context.Context) (ghUser, error)
	// RepoPermissions returns the gh login's permissions on repo; none
	// for a repository the login cannot see.
	RepoPermissions(ctx context.Context, repo string) (repoPerms, error)
	ListRunners(ctx context.Context, repo string) ([]ghRunner, error)
	// SetCustomLabels replaces every custom label of the runner id with
	// labels; it needs admin of repo.
	SetCustomLabels(ctx context.Context, repo string, id int64, labels []string) error
}

type ghRunner struct {
	ID     int64     `json:"id"`
	Name   string    `json:"name"`
	Status string    `json:"status"`
	Busy   bool      `json:"busy"`
	Labels []ghLabel `json:"labels"`
}

// ghLabel is a runner label; Type is "read-only" or "custom".
type ghLabel struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// newGitHub returns the client for a host; tests replace it.
var newGitHub = func(host string) (github, error) {
	c, err := api.NewRESTClient(api.ClientOptions{Host: host, Transport: ghretry.Transport(nil)})
	if err != nil {
		return nil, Errorf(CodeGitHubAPIFailed, "cannot use the gh login for %s: %v", host, err)
	}
	return restGitHub{c}, nil
}

type restGitHub struct{ c *api.RESTClient }

// repoPath turns HOST/OWNER/REPO into the API path repos/OWNER/REPO.
func repoPath(repo string) string {
	_, rest, _ := strings.Cut(repo, "/")
	return "repos/" + rest
}

func repoHost(repo string) string {
	h, _, _ := strings.Cut(repo, "/")
	return h
}

func apiError(what string, err error) error {
	if err == nil {
		return nil
	}
	var h *api.HTTPError
	if errors.As(err, &h) {
		msg := h.Message
		if msg == "" {
			msg = http.StatusText(h.StatusCode)
		}
		return Errorf(CodeGitHubAPIFailed, "%s: HTTP %d: %s", what, h.StatusCode, msg)
	}
	return Errorf(CodeGitHubAPIFailed, "%s: %v", what, err)
}

func (g restGitHub) User(ctx context.Context) (ghUser, error) {
	var u ghUser
	if err := g.c.DoWithContext(ctx, http.MethodGet, "user", nil, &u); err != nil {
		return u, apiError("get the gh login's user", err)
	}
	if u.ID == 0 || u.Login == "" {
		return u, Errorf(CodeGitHubAPIFailed, "get the gh login's user: no user id or login")
	}
	return u, nil
}

func (g restGitHub) ListRunners(ctx context.Context, repo string) ([]ghRunner, error) {
	var all []ghRunner
	for page := 1; ; page++ {
		var r struct {
			Total   int        `json:"total_count"`
			Runners []ghRunner `json:"runners"`
		}
		p := fmt.Sprintf("%s/actions/runners?per_page=100&page=%d", repoPath(repo), page)
		if err := g.c.DoWithContext(ctx, http.MethodGet, p, nil, &r); err != nil {
			return nil, apiError("list the runners of "+repo, err)
		}
		all = append(all, r.Runners...)
		if len(r.Runners) < 100 || len(all) >= r.Total {
			return all, nil
		}
	}
}

// SetCustomLabels replaces every custom label of the runner id with labels
// (PUT .../labels); GitHub keeps its read-only labels.
func (g restGitHub) SetCustomLabels(ctx context.Context, repo string, id int64, labels []string) error {
	body, err := json.Marshal(map[string][]string{"labels": labels})
	if err != nil {
		return Errorf(CodeGitHubAPIFailed, "set the labels of runner %d in %s: %v", id, repo, err)
	}
	var out json.RawMessage
	err = g.c.DoWithContext(ctx, http.MethodPut, fmt.Sprintf("%s/actions/runners/%d/labels", repoPath(repo), id), bytes.NewReader(body), &out)
	return apiError(fmt.Sprintf("set the labels of runner %d in %s", id, repo), err)
}

func notFound(err error) bool {
	var h *api.HTTPError
	return errors.As(err, &h) && h.StatusCode == http.StatusNotFound
}
