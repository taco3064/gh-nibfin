package setup

import (
	"context"
	"io"
	"net/http"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// statusClient remembers the HTTP status of the last failed call, which
// op.Errorf drops when it formats the cause.
type statusClient struct {
	RESTClient
	status int
}

func (c *statusClient) DoWithContext(ctx context.Context, method, path string, body io.Reader, response any) error {
	err := c.RESTClient.DoWithContext(ctx, method, path, body, response)
	if err != nil {
		c.status = httpStatus(err)
	}
	return err
}

// OwnerCheck reads the gh account in use for the MCP command relay (Proposal
// R14.15, R5.22). It tells a missing or refused login apart from a GitHub
// failure: only a gh login that cannot be used (no token, or GitHub answers
// 401) is auth_unavailable. A network error, a 5xx, a rate limit or an
// invalid answer is github_api_failed, and an ended context is cancelled;
// they say nothing about the login. Caller and ReadUser keep their own codes.
func OwnerCheck(ctx context.Context) (login string, id int64, err error) {
	gh, err := newGitHub()
	if err != nil {
		return "", 0, err
	}
	sc := &statusClient{RESTClient: gh}
	login, id, err = ReadUser(ctx, sc)
	if err != nil && op.Code(err) == op.CodeGitHubAPIFailed && sc.status == http.StatusUnauthorized {
		return "", 0, op.Errorf(op.CodeAuthUnavailable, "GitHub refused the gh login (401): %v", err)
	}
	return login, id, err
}
