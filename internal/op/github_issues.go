package op

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
)

// ghUser is the authenticated user.
type ghUser struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

// repoPerms are the current gh login's permissions on a repository.
type repoPerms struct {
	Admin bool `json:"admin"`
	Push  bool `json:"push"`
}

// ghComment is an Issue comment.
type ghComment struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
}

func (g restGitHub) RepoPermissions(ctx context.Context, repo string) (repoPerms, error) {
	var r struct {
		Permissions repoPerms `json:"permissions"`
	}
	err := g.c.DoWithContext(ctx, http.MethodGet, repoPath(repo), nil, &r)
	if notFound(err) {
		// GitHub hides a repository the login cannot see: it has no
		// permissions there.
		return repoPerms{}, nil
	}
	return r.Permissions, apiError("read the permissions on "+repo, err)
}

// CreateCommentID comments once and returns the comment's id: after a failed
// send it re-reads the comments updated since just before the first send and
// sends again only when none has this body (R4.38). The id is that of the
// comment created, or of the one the re-read found.
func (g restGitHub) CreateCommentID(ctx context.Context, repo string, number int, body string) (int64, error) {
	in, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return 0, Errorf(CodeGitHubAPIFailed, "encode the request: %v", err)
	}
	var id int64
	path := fmt.Sprintf("%s/issues/%d/comments", repoPath(repo), number)
	since := sinceParam(now())
	err = ghretry.Do(ctx, http.MethodPost, path, func(ctx context.Context) error {
		var out ghComment
		err := g.c.DoWithContext(ctx, http.MethodPost, path, bytes.NewReader(in), &out)
		id = out.ID
		return err
	}, func(ctx context.Context) (bool, error) {
		var found []ghComment
		if err := g.c.DoWithContext(ctx, http.MethodGet, path+"?per_page=100&since="+since, nil, &found); err != nil {
			return false, err
		}
		for _, f := range found {
			if sameText(f.Body, body) {
				id = f.ID
				return true, nil
			}
		}
		return false, nil
	})
	return id, apiError(fmt.Sprintf("comment on %s#%d", repo, number), err)
}

// sameText compares two bodies as GitHub stores them, with CRLF as LF.
func sameText(a, b string) bool {
	return strings.ReplaceAll(a, "\r\n", "\n") == strings.ReplaceAll(b, "\r\n", "\n")
}

// now is the clock of the re-read window; tests replace it.
var now = time.Now

// sinceParam is a since query value a minute before t, which allows for
// clock skew between this host and GitHub.
func sinceParam(t time.Time) string {
	return url.QueryEscape(t.Add(-time.Minute).UTC().Format(time.RFC3339))
}
