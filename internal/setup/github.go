package setup

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// GitHubHost is the only host with the Nibfin App and Worker.
const GitHubHost = "github.com"

// RESTClient is the part of go-gh's api.RESTClient setup uses. It carries the
// current gh login; the token never leaves it.
type RESTClient interface {
	DoWithContext(ctx context.Context, method, path string, body io.Reader, response any) error
}

// newGitHub is replaced by tests.
var newGitHub = func() (RESTClient, error) {
	c, err := api.NewRESTClient(api.ClientOptions{Host: GitHubHost, Transport: ghretry.Transport(nil)})
	if err != nil {
		return nil, op.Errorf(op.CodeAuthUnavailable, "cannot use the gh login for %s: %v", GitHubHost, err)
	}
	return c, nil
}

// GitHub is a client for github.com with the current gh login.
func GitHub() (RESTClient, error) { return newGitHub() }

// loginPattern is a GitHub user or organization login.
var loginPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

// ghAccount is a user or organization as the REST API answers it.
type ghAccount struct {
	Login string `json:"login"`
	ID    int64  `json:"id"`
}

// httpStatus is the HTTP status go-gh kept in err, 0 when it has none.
func httpStatus(err error) int {
	var h *api.HTTPError
	if errors.As(err, &h) {
		return h.StatusCode
	}
	return 0
}

func ghFailed(ctx context.Context, err error, what string) error {
	if ctx.Err() != nil {
		return op.Errorf(op.CodeCancelled, "cancelled")
	}
	return op.Errorf(op.CodeGitHubAPIFailed, "%s: %v", what, err)
}

// owner is the account or organization setup installs the App for.
type owner struct {
	Login string
	ID    int64
	// Type is User or Organization.
	Type string
}

func (o owner) org() bool { return o.Type == typeOrg }

const (
	typeUser = "User"
	typeOrg  = "Organization"
)

// ReadUser is the current gh user.
func ReadUser(ctx context.Context, gh RESTClient) (login string, id int64, err error) {
	o, err := readOwner(ctx, gh, "")
	return o.Login, o.ID, err
}

// readOwner is the current gh account, or the organization org when the
// account is its active admin, since only an admin can install the App
// there. A refusal comes before any write.
func readOwner(ctx context.Context, gh RESTClient, org string) (owner, error) {
	var u ghAccount
	if err := gh.DoWithContext(ctx, http.MethodGet, "user", nil, &u); err != nil {
		return owner{}, ghFailed(ctx, err, "read the gh account")
	}
	if !loginPattern.MatchString(u.Login) || u.ID <= 0 {
		return owner{}, op.Errorf(op.CodeGitHubAPIFailed, "GitHub returned the account %q (id %d), which is not a valid login", u.Login, u.ID)
	}
	if org == "" {
		return owner{Login: u.Login, ID: u.ID, Type: typeUser}, nil
	}
	if !loginPattern.MatchString(org) {
		return owner{}, op.Errorf(op.CodeInvalidArgument, "--org %q is not an organization login", org)
	}
	var o ghAccount
	if err := gh.DoWithContext(ctx, http.MethodGet, "orgs/"+org, nil, &o); err != nil {
		if httpStatus(err) == http.StatusNotFound {
			return owner{}, op.Errorf(op.CodeNotFound, "organization %s was not found", org)
		}
		return owner{}, ghFailed(ctx, err, "read the organization "+org)
	}
	var m struct {
		State string `json:"state"`
		Role  string `json:"role"`
	}
	err := gh.DoWithContext(ctx, http.MethodGet, "user/memberships/orgs/"+org, nil, &m)
	switch httpStatus(err) {
	case 0:
		if err != nil {
			return owner{}, ghFailed(ctx, err, "read your membership of "+org)
		}
	case http.StatusNotFound:
		return owner{}, op.Errorf(op.CodeNotOrgAdmin, "%s is not a member of the organization %s; setup --org needs an active admin of it", u.Login, org)
	case http.StatusForbidden:
		return owner{}, op.Errorf(op.CodeScopeMissing, "the gh login cannot read your membership of %s; run gh auth refresh -s read:org and try again", org)
	default:
		return owner{}, ghFailed(ctx, err, "read your membership of "+org)
	}
	if m.State != "active" || m.Role != "admin" {
		return owner{}, op.Errorf(op.CodeNotOrgAdmin, "%s is a %s %s of the organization %s, not an active admin; only an active admin can run setup --org", u.Login, m.State, m.Role, org)
	}
	if !loginPattern.MatchString(o.Login) || o.ID <= 0 {
		return owner{}, op.Errorf(op.CodeGitHubAPIFailed, "GitHub returned the organization %q (id %d), which is not a valid login", o.Login, o.ID)
	}
	return owner{Login: o.Login, ID: o.ID, Type: typeOrg}, nil
}
