package setup

import (
	"context"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is what upgrade needs from the Worker side (Proposal R5.38,
// R5.40, R5.89, R5.92, R5.93): the Workers recorded in the caller's gist,
// the build each Worker reports, whether the caller owns it, the App
// permissions this version needs, and the redeploy of a Worker that is
// behind.

// Records are the Worker records in the caller's record gist.
type Records struct {
	Workers []RecordedWorker
	// Invalid names each record file that cannot be used.
	Invalid []string
}

// RecordedWorker is one Worker and its owner.
type RecordedWorker struct {
	w worker
	o owner
	// slug is the App slug the record names, "" when unknown.
	slug string
}

// URL is the Worker's URL.
func (rw RecordedWorker) URL() string { return rw.w.base }

// OwnerID is the id of the account or organization that owns the Worker.
func (rw RecordedWorker) OwnerID() int64 { return rw.o.ID }

// OwnerLogin is its login.
func (rw RecordedWorker) OwnerLogin() string { return rw.o.Login }

// Org reports whether an organization owns it.
func (rw RecordedWorker) Org() bool { return rw.o.org() }

// ListRecords reads every record file of the caller's record gist. No gist,
// or a gist without record files, is an empty list; a gh login that cannot
// read gists is scope_missing; any other GitHub error keeps its code.
func ListRecords(ctx context.Context, gh RESTClient) (Records, error) {
	callerID, err := gistScope(ctx, gh)
	if err != nil {
		return Records{}, err
	}
	g, err := findRecordGist(ctx, gh, callerID)
	if err != nil || g == nil {
		return Records{}, err
	}
	good, bad, err := readRecords(ctx, gh, g)
	if err != nil {
		return Records{}, err
	}
	token, err := ghToken()
	if err != nil {
		return Records{}, err
	}
	var out Records
	for _, r := range good {
		out.Workers = append(out.Workers, RecordedWorker{
			w:    worker{base: r.WorkerURL, token: token},
			o:    owner{Login: r.Owner.Login, ID: r.Owner.ID, Type: r.Owner.Type},
			slug: r.App.Slug,
		})
	}
	for _, b := range bad {
		out.Invalid = append(out.Invalid, b.Error())
	}
	return out, nil
}

// WorkerAt is the Worker at url, which this host's nibfin-host settings
// name, with its owner read from GitHub by the id the URL carries.
func WorkerAt(ctx context.Context, gh RESTClient, url string) (RecordedWorker, error) {
	id, ok := workerOwnerOf(url)
	if !ok {
		return RecordedWorker{}, op.Errorf(op.CodeWorkerMissing, "this host's nibfin-host settings name the Worker %q, which is not a Nibfin Worker URL", url)
	}
	var a ghAccount
	if err := gh.DoWithContext(ctx, http.MethodGet, "user/"+strconv.FormatInt(id, 10), nil, &a); err != nil {
		return RecordedWorker{}, ghFailed(ctx, err, "read the owner of the Nibfin Worker "+url)
	}
	if !loginPattern.MatchString(a.Login) || a.ID != id || (a.Type != typeUser && a.Type != typeOrg) {
		return RecordedWorker{}, op.Errorf(op.CodeGitHubAPIFailed, "GitHub returned the %s %q (id %d) for the owner %d of the Nibfin Worker %s", a.Type, a.Login, a.ID, id, url)
	}
	token, err := ghToken()
	if err != nil {
		return RecordedWorker{}, err
	}
	return RecordedWorker{w: worker{base: url, token: token}, o: owner{Login: a.Login, ID: a.ID, Type: a.Type}}, nil
}

// buildPattern is a full nibfin-core commit.
var buildPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Build is the nibfin-core commit the Worker reports at GET /live, which
// needs no credential; "" when it reports none.
func (rw RecordedWorker) Build(ctx context.Context) (string, error) {
	var r struct {
		Build *string `json:"build"`
	}
	if err := rw.w.send(ctx, http.MethodGet, "/live", "", nil, &r); err != nil {
		return "", err
	}
	if r.Build == nil || !buildPattern.MatchString(*r.Build) {
		return "", nil
	}
	return *r.Build, nil
}

// Access is the caller's access to a Worker's App, from GET /app/status.
type Access struct {
	// Owner is true when the Worker answered: the caller is its owner or an
	// admin of the organization that owns it. A member gets 403.
	Owner bool
	// Key is the App key's state; Slug the App's slug when reported.
	Key       string
	Slug      string
	Installed bool
	// Permissions and Events are what the installation approved, nil
	// when not reported.
	Permissions map[string]string
	Events      []string
}

// Access reads GET /app/status with the gh token. The Worker answers
// NOT_OWNER or NOT_ADMIN (403) to anyone else, which is an answer, so the
// request is sent once.
func (rw RecordedWorker) Access(ctx context.Context) (Access, error) {
	var st appStatus
	err := rw.w.send(ghretry.Once(ctx), http.MethodGet, "/app/status", rw.w.token, nil, &st)
	if f := failureOf(err); f != nil && f.status == http.StatusForbidden && (f.code == "NOT_OWNER" || f.code == "NOT_ADMIN") {
		return Access{}, nil
	}
	if err != nil {
		return Access{}, err
	}
	if err := st.valid(); err != nil {
		return Access{}, op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/app/status: %v", rw.w.base, err)
	}
	a := Access{Owner: true, Key: st.Key, Permissions: st.Permissions, Events: st.Events}
	if st.Installed != nil {
		a.Installed = *st.Installed
	}
	if st.App != nil {
		a.Slug = st.App.Slug
	}
	if a.Slug == "" {
		a.Slug = rw.slug
	}
	return a, nil
}

// Gaps is what this version's App lacks (Proposal R5.40).
type Gaps struct {
	// App are the permissions and events the App itself does not ask for;
	// only the owner can add them, in the App settings (there is no API).
	App []string
	// Install are those the App asks for but the installation has not
	// approved.
	Install []string
	// Unknown says why a side could not be compared, "" when both were.
	Unknown string
	// Settings is the App's Permissions & events page; Approve is the page
	// that lists the installations to approve.
	Settings, Approve string
}

// level orders permission levels: a higher one satisfies a lower one.
var level = map[string]int{"read": 1, "write": 2, "admin": 3}

// missing lists what have lacks of appPermissions and appEvents, sorted.
func missing(perms map[string]string, events []string) []string {
	var out []string
	for k, want := range appPermissions {
		if level[perms[k]] < level[want] {
			out = append(out, k+": "+want)
		}
	}
	for _, e := range appEvents {
		if !slices.Contains(events, e) {
			out = append(out, "event "+e)
		}
	}
	sort.Strings(out)
	return out
}

// installations is the owner's page of installed Apps, where an update's
// new permissions are approved.
func (o owner) installations() string {
	if o.org() {
		return "https://github.com/organizations/" + o.Login + "/settings/installations"
	}
	return "https://github.com/settings/installations"
}

// Gaps compares the App (GET /apps/{slug}, public) and the installation
// (from a) with what this version asks for. A side that is not reported is
// named in Unknown.
func (rw RecordedWorker) Gaps(ctx context.Context, gh RESTClient, a Access) (Gaps, error) {
	g := Gaps{Approve: rw.o.installations()}
	if a.Slug == "" {
		g.Unknown = "the Nibfin Worker reports no App; run gh nibfin setup"
		if rw.o.org() {
			g.Unknown += " --org " + rw.o.Login
		}
		return g, nil
	}
	g.Settings = rw.o.appSettings(a.Slug) + "/permissions"
	app, found, err := readApp(ctx, gh, a.Slug)
	if err != nil {
		return g, err
	}
	var unknown []string
	if !found || app.Permissions == nil || app.Events == nil {
		unknown = append(unknown, "GitHub does not report the App's permissions")
	} else {
		g.App = missing(app.Permissions, app.Events)
	}
	switch {
	case !a.Installed:
		unknown = append(unknown, "the App is not installed; run gh nibfin setup")
	case a.Permissions == nil || a.Events == nil:
		unknown = append(unknown, "the Nibfin Worker does not report the installation's permissions")
	default:
		have := missing(a.Permissions, a.Events)
		for _, m := range have {
			if !slices.Contains(g.App, m) {
				g.Install = append(g.Install, m)
			}
		}
	}
	g.Unknown = strings.Join(unknown, "; ")
	return g, nil
}

// Redeployer redeploys Workers from the image in one container, signed in
// to Cloudflare once: with the API token of the environment, or with one
// device approval (Proposal R5.92). It never creates a Worker.
type Redeployer struct {
	// Ref is the image; Name the container's name.
	Ref, Name string
	Terminal  *op.Terminal
	Interact  op.Interactor

	host podmanHost
	box  box
	cf   *cloudflare
}

// LoginStep is the Cloudflare sign-in item of a redeploy.
func LoginStep() op.Step {
	s := loginStep()
	if envToken() == "" {
		s.Detail = "one device approval in the Nibfin image container, only to redeploy; signed in for this run only, nothing stored"
	}
	return s
}

// Present reports whether the image is in local storage. A stopped podman
// machine stops here, before any write.
func (r *Redeployer) Present(ctx context.Context) (bool, error) {
	if r.host == nil {
		h, err := detectHost(ctx)
		if err != nil {
			return false, err
		}
		if h.NeedsStart() {
			return false, op.Errorf(op.CodeMachineStopped, "%s is stopped, and upgrade redeploys the Nibfin Worker with wrangler in the Nibfin image there; start it (podman machine start) and run gh nibfin upgrade again", h.Describe())
		}
		r.host = h
	}
	return imagePresent(ctx, r.host, r.Ref), nil
}

// Pull pulls the image when it is missing.
func (r *Redeployer) Pull(ctx context.Context) error {
	if _, err := r.Present(ctx); err != nil {
		return err
	}
	return op.PullImage(ctx, r.host.Podman, r.Ref, "to redeploy the Nibfin Worker", op.PullMissing)
}

// SignIn starts the container and signs in to Cloudflare. Close removes
// the container.
func (r *Redeployer) SignIn(ctx context.Context) error {
	if err := r.Pull(ctx); err != nil {
		return err
	}
	b, err := startBox(ctx, r.host, r.Ref, r.Name)
	if err != nil {
		return err
	}
	r.box = b
	cf, err := signIn(ctx, b, r.Terminal, r.Interact)
	r.cf = cf
	return err
}

// Close removes the container.
func (r *Redeployer) Close(ctx context.Context) {
	if r.box != nil {
		r.box.remove(ctx)
		r.box = nil
	}
}

// redeployCodeUpdate limits how long Cloudflare may keep the Worker's
// Durable Object, which answers GET /live, on the old code after a redeploy.
// By default an active object can keep it for up to 300 seconds, longer than
// upgrade's read-back waits for the new build. The delay must stay well below
// that wait (buildWait in package upgrade). wrangler does not carry it over to
// later deploys.
const redeployCodeUpdate = "--durable-objects-code-update-mode=deferred 30s"

// Deploy redeploys the Worker of rw from the image with the vars it has, so
// its secrets and settings are kept, and has its Durable Object move to the
// new code within the redeployCodeUpdate delay. A Worker missing from the
// Cloudflare account is worker_missing: upgrade never creates one.
func (r *Redeployer) Deploy(ctx context.Context, rw RecordedWorker) error {
	if r.cf == nil {
		return op.Errorf(op.CodeNotApplied, "upgrade did not sign in to Cloudflare")
	}
	sc, err := r.cf.readScript(ctx, rw.o.workerName())
	if err != nil {
		return err
	}
	if !sc.exists {
		return op.Errorf(op.CodeWorkerMissing, "the Cloudflare account %s has no Worker %s; sign in to the account that holds it (set %s) and run gh nibfin upgrade again", r.cf.account, rw.o.workerName(), accountEnv)
	}
	return deployWorker(ctx, r.box, r.cf, rw.o.workerName(), maps.Clone(sc.vars), nil, redeployCodeUpdate)
}
