package setup

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file lets other commands use the Nibfin App and Worker setup made
// (Proposal R5.36, R5.89): they recognise a setup account, find its Worker
// by a Cloudflare sign-in in the image container on every run, and call the
// Worker's owner endpoints. Nothing about the Worker or the App is stored.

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

// WorkerName is the account's Worker script name, nibfin-<user id>.
func (a Account) WorkerName() string { return a.o.workerName() }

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

// Finder finds the account's Nibfin Worker for a command other than setup.
// It never creates a subdomain or deploys anything. Exactly one of Terminal
// and Interact is set, as for setup.
type Finder struct {
	Account  Account
	Terminal *op.Terminal
	Interact op.Interactor
	// Command is the command that looks the Worker up, used in messages.
	Command string

	host podmanHost
	ref  string
}

// Prepare resolves the image and the host and returns the image item: pull
// when the image is not in local storage.
func (f *Finder) Prepare(ctx context.Context) (op.Step, error) {
	if f.Terminal == nil && f.Interact == nil {
		return op.Step{}, op.Errorf(op.CodeInvalidArgument, "%s needs a terminal or an interactor for the Cloudflare sign-in", f.Command)
	}
	h, ref, st, err := prepareImage(ctx, "gh nibfin "+f.Command+" signs in to Cloudflare", f.Command)
	if err != nil {
		return op.Step{}, err
	}
	f.host, f.ref = h, ref
	return st, nil
}

// Pull pulls the image of the image item st.
func (f *Finder) Pull(ctx context.Context, st op.Step) error {
	return op.Track(ctx, st, func() error {
		return op.PullImage(ctx, f.host.Podman, f.ref, "for gh nibfin "+f.Command, op.PullMissing)
	})
}

// ImagePresent reports whether the image is in local storage.
func (f *Finder) ImagePresent(ctx context.Context) bool { return imagePresent(ctx, f.host, f.ref) }

// Steps are the sign-in item and the Worker item; both are known only
// after the sign-in, in Apply.
func (f *Finder) Steps() []op.Step {
	return []op.Step{
		{ID: idLogin, Action: "sign in to", Target: "Cloudflare", Detail: "device approval in the Nibfin image container, every run; signed in for this run only, nothing stored", Next: "signed in for this run"},
		{ID: idWorker, Action: "find", Target: "Nibfin Worker " + f.Account.WorkerName(), Detail: "found after the Cloudflare sign-in by your user id; never created here", Next: "found", AfterStart: true},
	}
}

// Find starts the container name, signs in to Cloudflare (the sign-in
// item) and finds the Worker on the account's workers.dev subdomain (the
// Worker item). The container is removed before Find returns, so the
// Cloudflare login ends with it. A missing subdomain or Worker, or a Worker
// without an App, is worker_missing.
func (f *Finder) Find(ctx context.Context, name string) (Worker, error) {
	steps := f.Steps()
	token, err := ghToken()
	if err != nil {
		return Worker{}, err
	}
	b, err := startBox(ctx, f.host, f.ref, name)
	if err != nil {
		return Worker{}, err
	}
	defer b.remove(ctx)
	var cf *cloudflare
	if err := op.Track(ctx, steps[0], func() error {
		var err error
		cf, err = signIn(ctx, b, f.Terminal, f.Interact)
		return err
	}); err != nil {
		return Worker{}, err
	}
	var w Worker
	err = op.Track(ctx, steps[1], func() error {
		var err error
		w, err = f.read(ctx, cf, token)
		return err
	})
	return w, err
}

func (f *Finder) read(ctx context.Context, cf *cloudflare, token string) (Worker, error) {
	name := f.Account.WorkerName()
	missing := op.Errorf(op.CodeWorkerMissing, "the current account has no Nibfin Worker %s in this Cloudflare account; run gh nibfin setup first (or set %s)", name, accountEnv)
	sub, err := cf.subdomain(ctx)
	if err != nil {
		return Worker{}, err
	}
	if sub == "" {
		return Worker{}, missing
	}
	if !subdomainPattern.MatchString(sub) {
		return Worker{}, op.Errorf(op.CodeCloudflareAPIFailed, "Cloudflare returned the workers.dev subdomain %q", sub)
	}
	sc, err := cf.readScript(ctx, name)
	if err != nil {
		return Worker{}, err
	}
	if !sc.exists || sc.vars[varClientID] == "" {
		return Worker{}, missing
	}
	return Worker{w: worker{base: workerURL(name, sub), token: token}}, nil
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
