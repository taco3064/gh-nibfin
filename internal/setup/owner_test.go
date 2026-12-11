package setup

import (
	"context"
	"errors"
	"io"
	"net/url"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// stubUser answers GET /user with the account, or fails with err.
type stubUser struct {
	err  error
	user ghAccount
}

func (s stubUser) DoWithContext(_ context.Context, _, _ string, _ io.Reader, out any) error {
	if s.err != nil {
		return s.err
	}
	*(out.(*ghAccount)) = s.user
	return nil
}

func httpFailure(status int) error {
	u, _ := url.Parse("https://api.github.com/user")
	return &api.HTTPError{StatusCode: status, RequestURL: u, Message: "failed"}
}

func TestOwnerCheck(t *testing.T) {
	old := newGitHub
	t.Cleanup(func() { newGitHub = old })
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		gh   RESTClient
		make error
		want string
		id   int64
	}{
		{name: "the account", ctx: context.Background(), gh: stubUser{user: ghAccount{Login: "octo", ID: 42}}, id: 42},
		{name: "no gh login", ctx: context.Background(), make: op.Errorf(op.CodeAuthUnavailable, "no token"), want: op.CodeAuthUnavailable},
		{name: "a refused token", ctx: context.Background(), gh: stubUser{err: httpFailure(401)}, want: op.CodeAuthUnavailable},
		{name: "a server error", ctx: context.Background(), gh: stubUser{err: httpFailure(502)}, want: op.CodeGitHubAPIFailed},
		{name: "a rate limit", ctx: context.Background(), gh: stubUser{err: httpFailure(403)}, want: op.CodeGitHubAPIFailed},
		{name: "a network error", ctx: context.Background(), gh: stubUser{err: errors.New("connection reset")}, want: op.CodeGitHubAPIFailed},
		{name: "an invalid account", ctx: context.Background(), gh: stubUser{user: ghAccount{Login: "not valid", ID: 1}}, want: op.CodeGitHubAPIFailed},
		{name: "an ended context", ctx: cancelled, gh: stubUser{err: errors.New("context canceled")}, want: op.CodeCancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newGitHub = func() (RESTClient, error) { return tc.gh, tc.make }
			login, id, err := OwnerCheck(tc.ctx)
			if op.Code(err) != tc.want || id != tc.id || (err == nil && login != "octo") {
				t.Errorf("OwnerCheck = %q %d %v, want code %q", login, id, err, tc.want)
			}
		})
	}
	// Caller keeps its codes: a 401 is still github_api_failed.
	newGitHub = func() (RESTClient, error) { return stubUser{err: httpFailure(401)}, nil }
	if _, err := (HostSide{}).Caller(context.Background()); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("Caller on a 401: %v", err)
	}
}
