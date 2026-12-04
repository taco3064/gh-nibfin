package setup

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// ghHost is the GitHub host setup works on: GitHub Apps from a manifest and
// the Nibfin Worker exist only for github.com.
const ghHost = "github.com"

// restClient is the part of go-gh's api.RESTClient setup uses. It carries the
// current gh login; the token never leaves it. RequestWithContext is used
// where the response headers matter (the login's scopes).
type restClient interface {
	DoWithContext(ctx context.Context, method, path string, body io.Reader, response any) error
	RequestWithContext(ctx context.Context, method, path string, body io.Reader) (*http.Response, error)
}

// Tests replace these.
var (
	newGitHub = func() (restClient, error) {
		c, err := api.NewRESTClient(api.ClientOptions{Host: ghHost, Transport: ghretry.Transport(nil)})
		if err != nil {
			return nil, op.Errorf(op.CodeAuthUnavailable, "cannot use the gh login for %s: %v", ghHost, err)
		}
		return c, nil
	}
	// ghToken is the gh login's token, which setup sends only to the Worker
	// URL it builds itself.
	ghToken = func() (string, error) {
		t, _ := auth.TokenForHost(ghHost)
		if t == "" {
			return "", op.Errorf(op.CodeAuthUnavailable, "gh is not logged in to %s; run gh auth login", ghHost)
		}
		return t, nil
	}
)

var (
	// loginPattern is a GitHub user or organization login.
	loginPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	// slugPattern is a GitHub App slug.
	slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// ghAccount is a user or organization as the REST API answers it.
type ghAccount struct {
	Login string `json:"login"`
	ID    int64  `json:"id"`
	// Type is User or Organization, where GitHub reports it.
	Type string `json:"type"`
}

// ghApp is a GitHub App as GET /apps/{slug} and the manifest conversion
// answer it.
type ghApp struct {
	ID       int64     `json:"id"`
	Slug     string    `json:"slug"`
	ClientID string    `json:"client_id"`
	Owner    ghAccount `json:"owner"`
	// Permissions and Events are what the App asks for; installations
	// approve them separately.
	Permissions map[string]string `json:"permissions"`
	Events      []string          `json:"events"`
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

// owner is the account or organization that owns the Nibfin App and Worker.
type owner struct {
	Login string
	ID    int64
	// Type is the Worker's NIBFIN_OWNER_TYPE: User or Organization.
	Type string
}

func (o owner) org() bool { return o.Type == typeOrg }

const (
	typeUser = "User"
	typeOrg  = "Organization"
)

// readOwner is the current gh account, or the organization org when the
// account is its active admin. A refusal comes before any write.
func readOwner(ctx context.Context, gh restClient, org string) (owner, error) {
	return readOrg(ctx, gh, org, true)
}

// readOrg is readOwner; with admin false any active member of org will do,
// as for a host that registers with the organization's Worker.
func readOrg(ctx context.Context, gh restClient, org string, admin bool) (owner, error) {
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
		if !admin {
			return owner{}, op.Errorf(op.CodeNotOrgMember, "%s is not a member of the organization %s; runner add --org needs an active member of it", u.Login, org)
		}
		return owner{}, op.Errorf(op.CodeNotOrgAdmin, "%s is not a member of the organization %s; setup --org needs an active admin of it", u.Login, org)
	case http.StatusForbidden:
		return owner{}, op.Errorf(op.CodeScopeMissing, "the gh login cannot read your membership of %s; run gh auth refresh -s read:org and try again", org)
	default:
		return owner{}, ghFailed(ctx, err, "read your membership of "+org)
	}
	if !admin && m.State != "active" {
		return owner{}, op.Errorf(op.CodeNotOrgMember, "%s is a %s member of the organization %s, not an active one; accept the invitation first", u.Login, m.State, org)
	}
	if admin && (m.State != "active" || m.Role != "admin") {
		return owner{}, op.Errorf(op.CodeNotOrgAdmin, "%s is a %s %s of the organization %s, not an active admin; only an active admin can run setup --org", u.Login, m.State, m.Role, org)
	}
	if !loginPattern.MatchString(o.Login) || o.ID <= 0 {
		return owner{}, op.Errorf(op.CodeGitHubAPIFailed, "GitHub returned the organization %q (id %d), which is not a valid login", o.Login, o.ID)
	}
	return owner{Login: o.Login, ID: o.ID, Type: typeOrg}, nil
}

func (o owner) id() string { return strconv.FormatInt(o.ID, 10) }

// workerName is the Worker's script name. It uses the owner's id, so it
// stays the same across renames and a user's and an organization's Worker in
// one Cloudflare account never collide. A test profile's Worker carries the
// profile's suffix, beside the owner's other Worker.
func (o owner) workerName() string { return "nibfin-" + o.id() + profile.Suffix() }

// maxAppName is the longest name GitHub allows for an App.
const maxAppName = 34

// appName is the App name the manifest proposes. A test profile's App ends in
// " <profile>". A login too long for GitHub's limit gives way to the id.
func (o owner) appName() string {
	end := ""
	if p := profile.Name(); p != "" {
		end = " " + p
	}
	if n := "Nibfin " + o.Login + end; len(n) <= maxAppName {
		return n
	}
	return "Nibfin " + o.id() + end
}

// defaultSlug is the slug GitHub gives an App called appName: lowercase,
// with spaces turned into hyphens.
func (o owner) defaultSlug() string {
	return strings.ToLower(strings.ReplaceAll(o.appName(), " ", "-"))
}

// appsList is the owner's GitHub App settings list.
func (o owner) appsList() string {
	if o.org() {
		return "https://github.com/organizations/" + o.Login + "/settings/apps"
	}
	return "https://github.com/settings/apps"
}

// appSettings is one App's settings page in the owner's list.
func (o owner) appSettings(slug string) string { return o.appsList() + "/" + slug }

// newAppURL is the page a manifest form is posted to.
func (o owner) newAppURL() string { return o.appsList() + "/new" }

// installURL is an App's install page.
func installURL(slug string) string { return "https://github.com/apps/" + slug + "/installations/new" }

// readApp reads the App slug names. found is false for a 404 or a 403,
// which leave the slug unknown; neither proves the App was deleted.
func readApp(ctx context.Context, gh restClient, slug string) (a ghApp, found bool, err error) {
	if !slugPattern.MatchString(slug) {
		return ghApp{}, false, nil
	}
	err = gh.DoWithContext(ctx, http.MethodGet, "apps/"+slug, nil, &a)
	switch httpStatus(err) {
	case 0:
		if err != nil {
			return ghApp{}, false, ghFailed(ctx, err, "read the GitHub App "+slug)
		}
		return a, true, nil
	case http.StatusNotFound, http.StatusForbidden:
		return ghApp{}, false, nil
	}
	return ghApp{}, false, ghFailed(ctx, err, "read the GitHub App "+slug)
}

// verifyApp reports whether slug still names the App whose client id is
// clientID. Only a verified slug is used for a link or as proof that the
// App exists.
func verifyApp(ctx context.Context, gh restClient, slug, clientID string) (bool, error) {
	if clientID == "" {
		return false, nil
	}
	a, found, err := readApp(ctx, gh, slug)
	if err != nil || !found {
		return false, err
	}
	return a.ClientID == clientID, nil
}

// conversion is the answer of the manifest code conversion. pem and
// webhook_secret stay in memory only.
type conversion struct {
	ghApp
	PEM           string `json:"pem"`
	WebhookSecret string `json:"webhook_secret"`
}

var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)

// convert exchanges the manifest flow's code for the App's credentials. The
// code works once, so the request is sent once.
func convert(ctx context.Context, gh restClient, code string, o owner) (conversion, error) {
	if !codePattern.MatchString(code) {
		return conversion{}, op.Errorf(op.CodeAppManifestFailed, "GitHub's callback carried a malformed code")
	}
	var c conversion
	if err := gh.DoWithContext(ghretry.Once(ctx), http.MethodPost, "app-manifests/"+code+"/conversions", nil, &c); err != nil {
		if ctx.Err() != nil {
			return conversion{}, op.Errorf(op.CodeCancelled, "cancelled")
		}
		return conversion{}, op.Errorf(op.CodeAppManifestFailed, "convert the App manifest code: %v", err)
	}
	switch {
	case c.ClientID == "" || c.PEM == "":
		return conversion{}, op.Errorf(op.CodeAppManifestFailed, "the manifest conversion returned no client id or key")
	case !slugPattern.MatchString(c.Slug):
		return conversion{}, op.Errorf(op.CodeAppManifestFailed, "the manifest conversion returned the slug %q", c.Slug)
	case c.Owner.ID != o.ID:
		return conversion{}, op.Errorf(op.CodeAppManifestFailed, "the new App %s belongs to %s, not to %s", c.Slug, c.Owner.Login, o.Login)
	}
	return c, nil
}
