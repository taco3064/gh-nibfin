package op

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"
)

// restGitHub is a GitHub host's REST API with the current gh login of that
// host, whose token only go-gh handles. Repositories are HOST/OWNER/REPO.
type restGitHub struct{ c *api.RESTClient }

// repoPath turns HOST/OWNER/REPO into the API path repos/OWNER/REPO.
func repoPath(repo string) string {
	_, rest, _ := strings.Cut(repo, "/")
	return "repos/" + rest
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
