package setup

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file lets other commands use the Nibfin App and Worker setup made
// (Proposal R5.36, R5.89): they recognise a setup account, find its Worker
// in the record setup wrote into the caller's secret gist, and call the
// Worker's owner endpoints. No Cloudflare sign-in is needed for that.

// GitHubHost is the only host with a Nibfin App and Worker.
const GitHubHost = ghHost

// RESTClient is the part of go-gh's api.RESTClient the lookup uses.
type RESTClient = restClient

// Account is the current gh user as the lookup knows them.
type Account struct{ o owner }

// Login is the account's login.
func (a Account) Login() string { return a.o.Login }

// ID is the account's id.
func (a Account) ID() int64 { return a.o.ID }

// WorkerName is the account's Worker script name, nibfin-<user id> with the
// selected profile's suffix.
func (a Account) WorkerName() string { return a.o.workerName() }

// AppName is the default name of the account's App, which SetupAccount
// looks for.
func (a Account) AppName() string { return a.o.appName() }

// SetupAccount reads the current gh user and reports whether setup has run
// for them: an App under the default slug (Nibfin <login>) exists and the
// user owns it. GitHub answers GET /apps/{slug} for a public App without a
// credential, so not found means no App under that slug (renamed, deleted or
// never created). Any other read error is returned with its code.
func SetupAccount(ctx context.Context, gh RESTClient) (Account, bool, error) {
	o, err := readOwner(ctx, gh, "")
	if err != nil {
		return Account{}, false, err
	}
	a, found, err := readApp(ctx, gh, o.defaultSlug())
	if err != nil {
		return Account{o}, false, err
	}
	return Account{o}, found && a.Owner.ID == o.ID, nil
}

// InstallURL is the install page of the App slug.
func InstallURL(slug string) string { return installURL(slug) }

// prepareImage resolves the attested image and the host and returns the
// image item. A stopped podman machine stops here, before any write: what
// says what runs in the image, and command which command to run again.
func prepareImage(ctx context.Context, what, command string) (podmanHost, string, op.Step, error) {
	op.Checking(ctx, "Nibfin image")
	ref, err := latestImage(ctx)
	if err != nil {
		return nil, "", op.Step{}, err
	}
	op.Checking(ctx, "host")
	h, err := detectHost(ctx)
	if err != nil {
		return nil, "", op.Step{}, err
	}
	if h.NeedsStart() {
		return nil, "", op.Step{}, op.Errorf(op.CodeMachineStopped, "%s is stopped, and %s in the Nibfin image there; start it (podman machine start) and run gh nibfin %s again", h.Describe(), what, command)
	}
	present := imagePresent(ctx, h, ref)
	st := op.Step{ID: idImage, Action: "pull image", Target: ref, Detail: h.Describe(), Current: presence(present), Next: "present", NoChange: present}
	return h, ref, st, nil
}

// Finder finds the account's Nibfin Worker for a command other than setup,
// from the Worker record setup wrote into the caller's secret gist (R5.89).
// It reads GitHub with the gh login only: no image, container or
// Cloudflare sign-in (R5.36), and it never creates or deploys anything.
type Finder struct {
	Account Account
}

// Step is the Worker item.
func (f *Finder) Step() op.Step {
	return op.Step{ID: idWorker, Action: "find", Target: "Nibfin Worker " + f.Account.WorkerName(), Detail: "from your secret gist record; never created here", Next: "found"}
}

// Find reads the record for the account from the caller's record gist and
// returns its Worker. A missing gist or file, or a record that cannot be
// used, is worker_missing; a gh login without the gist scope is
// scope_missing.
func (f *Finder) Find(ctx context.Context, gh RESTClient) (Worker, error) {
	o := f.Account.o
	callerID, err := gistScope(ctx, gh)
	if err != nil {
		return Worker{}, err
	}
	token, err := ghToken()
	if err != nil {
		return Worker{}, err
	}
	g, err := findRecordGist(ctx, gh, callerID)
	if err != nil {
		return Worker{}, err
	}
	var r *record
	if g != nil {
		if r, err = readRecord(ctx, gh, g, o); err != nil {
			var bad *invalidRecord
			if errors.As(err, &bad) {
				return Worker{}, op.Errorf(op.CodeWorkerMissing, "%v; run gh nibfin setup again to rewrite it", bad)
			}
			return Worker{}, err
		}
	}
	if r == nil {
		return Worker{}, recordMissing(o)
	}
	return Worker{w: worker{base: r.WorkerURL, token: token}}, nil
}

// recordMissing is worker_missing for an owner without a record in the
// caller's gists. An organization's record is written by the admin who ran
// setup --org, into that admin's own gist.
func recordMissing(o owner) error {
	if o.org() {
		return op.Errorf(op.CodeWorkerMissing, "no Nibfin Worker record for the organization %s in your gists; ask an admin of %s for the Nibfin Worker URL", o.Login, o.Login)
	}
	return op.Errorf(op.CodeWorkerMissing, "no Nibfin Worker record for %s in your gists; run gh nibfin setup first", o.Login)
}

// Worker is one found Nibfin Worker. It calls the owner endpoints with the
// gh token, which goes only to the Worker's URL.
type Worker struct{ w worker }

// URL is the Worker's workers.dev URL.
func (w Worker) URL() string { return w.w.base }

// AppSlug is the App slug the Worker reports (R5.88). When there is none,
// why says so: the key is not usable, or the Worker is older and does not
// report its App.
func (w Worker) AppSlug(ctx context.Context) (slug, why string, err error) {
	st, err := w.w.status(ctx)
	if err != nil {
		return "", "", err
	}
	switch {
	case st.Key != keyUsable:
		return "", "the Nibfin Worker's App key is " + st.Key + "; run gh nibfin setup", nil
	case st.App == nil:
		return "", "the Nibfin Worker does not report its App; run gh nibfin setup to update it", nil
	}
	return st.App.Slug, "", nil
}

// Repos are the repositories registered with the Worker, as OWNER/NAME.
func (w Worker) Repos(ctx context.Context) ([]string, error) {
	var r struct {
		Repos []struct {
			Repo string `json:"repo"`
		} `json:"repos"`
	}
	if err := w.w.call(ctx, http.MethodGet, "/repos", &r); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(r.Repos))
	for _, x := range r.Repos {
		out = append(out, x.Repo)
	}
	return out, nil
}

// Register registers OWNER/NAME with the Worker (PUT /repos/{owner}/{name}).
// Registering again overwrites the same entry.
func (w Worker) Register(ctx context.Context, owner, name string) error {
	var r struct {
		State string `json:"state"`
		Repo  string `json:"repo"`
	}
	if err := w.w.call(ctx, http.MethodPut, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name), &r); err != nil {
		return err
	}
	if r.State != "registered" || !strings.EqualFold(r.Repo, owner+"/"+name) {
		return op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/repos answered the state %q for %q", w.w.base, r.State, r.Repo)
	}
	return nil
}

// GitHub is a client for github.com with the current gh login.
func GitHub() (RESTClient, error) { return newGitHub() }
