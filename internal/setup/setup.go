// Package setup is gh nibfin setup: it gives the current gh account, or an
// organization the caller administers, its own Nibfin App and Nibfin Worker
// (Proposal R5.80–R5.86). The App is created from a GitHub App manifest and
// installed on all repositories; the Worker is deployed into the caller's
// Cloudflare account from the attested Nibfin image. The App's key and
// webhook secret go only into Worker secrets (R1.17). Once the Worker is
// ready, setup records its URL and the App's public identifiers in the
// caller's own secret gist, where other commands find the Worker (R5.89). A
// run again fills in only what is missing (R5.85).
package setup

import (
	"context"
	"errors"
	"maps"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/image"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// Params are the inputs of setup. Exactly one of Terminal and Interact is
// set by the caller; neither is serialised.
type Params struct {
	// Org makes the App and the Worker the organization's; the caller must
	// be its active admin.
	Org string `json:"org,omitempty"`
	// Terminal attaches wrangler's login to this TTY and receives the
	// notices.
	Terminal *op.Terminal `json:"-"`
	// Interact receives the Cloudflare sign-in and the GitHub pages as
	// structured steps.
	Interact op.Interactor `json:"-"`
}

// New is the entry point of setup.
func New(p Params) op.Operation { return &setup{p: p} }

// latestImage resolves the attested image; tests replace it.
var latestImage = image.Latest

// Item ids of the plan and the read-back.
const (
	idOwner     = "owner"
	idImage     = "image"
	idLogin     = "login:" + providerCloudflare
	idSubdomain = "subdomain"
	idWorker    = "worker"
	idApp       = "app"
	idSecrets   = "secrets"
	idHook      = "hook"
	idInstall   = "install"
	idRecord    = "record"
)

// What Apply did to an item, which the read-back reports as its state.
const (
	stateNoChange      = "No change needed"
	stateCreated       = "created"
	stateUpdated       = "updated"
	stateSignedIn      = "signed in for this run; nothing stored"
	stateInstallOpened = "install page opened"
	stateManualInstall = "manual install needed"
	hiddenDetail       = " (secret not readable from GitHub; re-written to the Worker's value)"
)

type setup struct {
	p     Params
	gh    restClient
	owner owner
	host  podmanHost
	ref   string
	steps map[string]op.Step

	// Apply's state, which ReadBack reads; nothing of it is persisted on
	// this host.
	box       box
	cf        *cloudflare
	token     string
	subdomain string
	url       string
	vars      map[string]string
	slugOK    bool
	// scriptExists is whether the Worker script existed before this run
	// deployed it.
	scriptExists bool
	// awaitInstall is set once the install page opened: Apply then waits
	// for the installation after the record is written.
	awaitInstall bool
	outcome      map[string]string
	notes        []string

	// The Worker record: the caller's user id, the record gist and the
	// owner's record read in Plan, the App data verified in Apply, and the
	// record Apply meant to hold.
	callerID int64
	gist     *recordGist
	prior    *record
	app      recordApp
	want     *record
}

func (s *setup) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "setup", Steps: []op.Step{}, Confirm: true}
	if s.p.Terminal == nil && s.p.Interact == nil {
		return plan, op.Errorf(op.CodeInvalidArgument, "setup needs a terminal or an interactor")
	}
	op.Checking(ctx, "gh account")
	gh, err := newGitHub()
	if err != nil {
		return plan, err
	}
	s.gh = gh
	o, err := readOwner(ctx, gh, s.p.Org)
	if err != nil {
		return plan, err
	}
	s.owner = o
	ownerStep := op.Step{ID: idOwner, Action: "set up for account", Target: o.Login, Detail: "the current gh account", Current: "signed in", Next: "signed in", NoChange: true}
	if o.org() {
		ownerStep.Action, ownerStep.Detail, ownerStep.Current, ownerStep.Next = "set up for organization", "you are an active admin", "admin", "admin"
	}
	plan.Steps = append(plan.Steps, ownerStep)
	op.Checked(ctx, ownerStep)

	// The record is read before anything else is checked, so a gh login
	// without the gist scope stops here, before any write.
	op.Checking(ctx, "Nibfin Worker record in your gists")
	recordStep, err := s.planRecord(ctx)
	if err != nil {
		return plan, err
	}

	h, ref, imageStep, err := prepareImage(ctx, "setup runs wrangler", "setup")
	if err != nil {
		return plan, err
	}
	s.host, s.ref = h, ref
	plan.Steps = append(plan.Steps, imageStep)
	op.Checked(ctx, imageStep)

	plan.Steps = append(plan.Steps, laterSteps(o)...)
	plan.Steps = append(plan.Steps, recordStep)
	s.steps = map[string]op.Step{}
	for _, st := range plan.Steps {
		s.steps[st.ID] = st
	}
	plan.Notes = []string{
		signInNote(),
		"Items already in place are left as they are and read back as \"No change needed\".",
		"When the Cloudflare login sees several accounts, set " + accountEnv + " to the one the Worker goes to.",
		"Once the Worker is ready, its URL and the App's slug, id and client id are recorded in your own secret gist \"" + recordDescription() + "\", file " + recordFile(o.ID) + ". It holds no key, secret or token; gh nibfin init and other commands read it with your gh login instead of signing in to Cloudflare.",
	}
	return plan, nil
}

// planRecord checks the gist scope, reads the owner's record and returns
// the record item. A record that cannot be used is rewritten by Apply.
func (s *setup) planRecord(ctx context.Context) (op.Step, error) {
	callerID, err := gistScope(ctx, s.gh)
	if err != nil {
		return op.Step{}, err
	}
	s.callerID = callerID
	current := "absent"
	if s.gist, err = findRecordGist(ctx, s.gh, callerID); err != nil {
		return op.Step{}, err
	}
	if s.gist != nil {
		s.prior, err = readRecord(ctx, s.gh, s.gist, s.owner)
		var bad *invalidRecord
		switch {
		case errors.As(err, &bad):
			current = "not usable; rewritten"
		case err != nil:
			return op.Step{}, err
		case s.prior != nil:
			current = "present"
		}
	}
	return op.Step{ID: idRecord, Action: "record in your secret gist", Target: "Nibfin Worker record", Detail: "gist \"" + recordDescription() + "\", file " + recordFile(s.owner.ID) + ": Worker URL, App slug, id and client id; no key or secret", Current: current, Next: "present", AfterStart: true}, nil
}

func presence(has bool) string {
	if has {
		return "present"
	}
	return "absent"
}

// signInNote says how this run signs in to Cloudflare.
func signInNote() string {
	if envToken() != "" {
		return "The Cloudflare API token in " + tokenEnv + " is used in the Nibfin image container, with no device approval; it is never stored on this host and ends with the run."
	}
	return "Every run asks for one Cloudflare device approval in the Nibfin image container; the sign-in ends with the run and nothing is stored. With " + tokenEnv + " set, its API token is used instead, with no device approval."
}

// loginStep is the Cloudflare sign-in item.
func loginStep() op.Step {
	detail := "device approval in the Nibfin image container, every run; signed in for this run only, nothing stored"
	if envToken() != "" {
		detail = "API token from the environment (" + tokenEnv + "); no device approval; nothing stored"
	}
	return op.Step{ID: idLogin, Action: "sign in to", Target: "Cloudflare", Detail: detail, Next: "signed in for this run"}
}

// laterSteps are the items known only after the Cloudflare sign-in, which
// happens in Apply: the Dashboard streams interactive steps only then.
func laterSteps(o owner) []op.Step {
	return []op.Step{
		loginStep(),
		{ID: idSubdomain, Action: "check or create", Target: "workers.dev subdomain", Detail: "checked after the Cloudflare sign-in; created if missing", Next: "present", AfterStart: true},
		{ID: idWorker, Action: "check or deploy", Target: "Nibfin Worker " + o.workerName(), Detail: "checked after the Cloudflare sign-in; deployed from the image if missing or out of date, and before any App is created", Next: "deployed", AfterStart: true},
		{ID: idApp, Action: "check or create", Target: "Nibfin App", Detail: "the Worker holds its usable key; created from a manifest with one Create click if there is none", Next: "usable", AfterStart: true},
		{ID: idSecrets, Action: "check or write", Target: "Worker secrets", Detail: secretKey + " and " + secretWebhook + "; written if missing", Next: "present", AfterStart: true},
		{ID: idHook, Action: "check or sync", Target: "App webhook", Detail: "points at the Worker's /webhook with the Worker's secret; fixed through the Worker if not", Next: "matches the Worker", AfterStart: true},
		{ID: idInstall, Action: "check or open", Target: "App installation", Detail: "installed on all repositories; the install page opens if not", Next: "installed", AfterStart: true},
	}
}

func (s *setup) Apply(ctx context.Context, _ op.Plan) error {
	if s.host == nil || s.steps == nil {
		return op.Errorf(op.CodeInvalidArgument, "setup applies only a plan it made")
	}
	s.outcome = map[string]string{}
	if st := s.steps[idImage]; !st.NoChange {
		err := op.Track(ctx, st, func() error {
			return op.PullImage(ctx, s.host.Podman, s.ref, "for gh nibfin setup", op.PullMissing)
		})
		if err != nil {
			return err
		}
	}
	token, err := ghToken()
	if err != nil {
		return err
	}
	s.token = token
	b, err := startBox(ctx, s.host, s.ref, "nibfin-setup-"+s.owner.id()+profile.Suffix())
	if err != nil {
		return err
	}
	s.box = b
	defer b.remove(ctx)

	if err := op.Track(ctx, s.steps[idLogin], func() error { return s.signIn(ctx) }); err != nil {
		return err
	}
	s.outcome[idLogin] = stateSignedIn
	if err := op.Track(ctx, s.steps[idSubdomain], func() error { return s.ensureSubdomain(ctx) }); err != nil {
		return err
	}
	op.Checking(ctx, "Nibfin Worker "+s.owner.workerName())
	sc, err := s.cf.readScript(ctx, s.owner.workerName())
	if err != nil {
		op.Failed(ctx, s.steps[idWorker], err)
		return err
	}
	s.scriptExists = sc.exists
	if sc.exists && sc.vars[varClientID] != "" {
		err = s.existing(ctx, sc)
	} else {
		err = s.missing(ctx)
	}
	if err != nil {
		return err
	}
	// The record is written before the wait, so it never waits on the
	// person (R5.89).
	if err := s.record(ctx); err != nil {
		if s.awaitInstall {
			// The GitHub install step closes with the error that ended Apply.
			s.failed(providerGitHub, err)
		}
		return err
	}
	if s.awaitInstall {
		return s.waitInstalled(ctx)
	}
	return nil
}

// signIn runs the Cloudflare device login, reads its token and picks the
// account.
func (s *setup) signIn(ctx context.Context) error {
	cf, err := signIn(ctx, s.box, s.p.Terminal, s.p.Interact)
	if cf != nil {
		s.cf = cf
	}
	return err
}

// ensureSubdomain finds the account's workers.dev subdomain and creates it
// when there is none.
func (s *setup) ensureSubdomain(ctx context.Context) error {
	sub, err := s.cf.subdomain(ctx)
	if err != nil {
		return err
	}
	s.outcome[idSubdomain] = stateNoChange
	if sub == "" {
		if sub, err = s.cf.createSubdomain(ctx, subdomainCandidates(s.owner.Login)); err != nil {
			return err
		}
		s.outcome[idSubdomain] = stateCreated
	}
	if !subdomainPattern.MatchString(sub) {
		return op.Errorf(op.CodeCloudflareAPIFailed, "Cloudflare returned the workers.dev subdomain %q", sub)
	}
	s.subdomain = sub
	s.url = workerURL(s.owner.workerName(), sub)
	return nil
}

func (s *setup) worker() worker { return worker{base: s.url, token: s.token} }

// ownerVars are the Worker vars that name the owner.
func (s *setup) ownerVars() map[string]string {
	return map[string]string{varOwner: s.owner.Login, varOwnerID: s.owner.id(), varOwnerType: s.owner.Type}
}

// existing handles a Worker that records an App: it fills in a missing
// webhook secret and stale owner vars, then asks the Worker for its key,
// the webhook and the installation.
func (s *setup) existing(ctx context.Context, sc script) error {
	vars := maps.Clone(sc.vars)
	s.outcome[idSecrets] = stateNoChange
	if !sc.secrets[secretWebhook] {
		err := op.Track(ctx, s.steps[idSecrets], func() error { return s.putSecret(ctx, secretWebhook, randomHex(32)) })
		if err != nil {
			return err
		}
		s.outcome[idSecrets] = stateUpdated
	}
	s.outcome[idWorker] = stateNoChange
	want := s.ownerVars()
	stale := false
	for k, v := range want {
		if vars[k] != v {
			stale = true
			vars[k] = v
		}
	}
	if stale {
		if err := op.Track(ctx, s.steps[idWorker], func() error { return s.deploy(ctx, vars, nil) }); err != nil {
			return err
		}
		s.outcome[idWorker] = stateUpdated
	}
	s.vars = vars
	op.Checking(ctx, "Nibfin App through the Worker")
	st, err := s.worker().status(ctx)
	if err != nil {
		op.Failed(ctx, s.steps[idApp], err)
		return err
	}
	clientID, slug := vars[varClientID], vars[varSlug]
	if st.Key == keyUsable {
		if st.App != nil {
			s.app = recordApp{Slug: st.App.Slug, ID: st.App.ID}
		}
		s.outcome[idApp] = stateNoChange
		if err := s.syncHook(ctx, st); err != nil {
			return err
		}
		return s.ensureInstalled(ctx, st)
	}
	ok, err := verifyApp(ctx, s.gh, slug, clientID)
	if err != nil {
		op.Failed(ctx, s.steps[idApp], err)
		return err
	}
	if ok {
		err := s.keyLost(slug, "the Nibfin Worker no longer holds a usable private key ("+st.Key+")")
		op.Failed(ctx, s.steps[idApp], err)
		return err
	}
	// The recorded App is not found by its slug: it may be deleted or
	// renamed, so the person decides before anything is created.
	notice := "The Nibfin Worker records the App with client id " + clientID
	if slug != "" {
		notice += " (last known slug " + slug + ")"
	}
	notice += ", but its key is not usable and setup cannot find that App by its slug. If this App still exists under another name, close GitHub's create page without clicking Create, delete that App in your App settings (" + s.owner.appsList() + "), and run gh nibfin setup again."
	s.notes = append(s.notes, notice)
	return s.create(ctx, vars, notice)
}

// record writes the Worker record once the Worker is ready. The App's slug
// and id go in only when verified: from the manifest conversion, from the
// Worker's /app/status, or from GitHub's App whose client id matches. The
// gist is looked up again, so a gist a concurrent run created since Plan is
// updated instead of a second one being created.
func (s *setup) record(ctx context.Context) error {
	step := s.steps[idRecord]
	app := s.app
	app.ClientID = s.vars[varClientID]
	if app.Slug == "" {
		a, found, err := readApp(ctx, s.gh, s.vars[varSlug])
		if err != nil {
			op.Failed(ctx, step, err)
			return err
		}
		if found && a.ClientID == app.ClientID && a.ID > 0 {
			app.Slug, app.ID = a.Slug, a.ID
		}
	}
	want := newRecord(s.owner, s.url, app)
	s.want = &want
	g, cur, err := s.readOwnRecord(ctx)
	if err != nil {
		op.Failed(ctx, step, err)
		return err
	}
	if cur != nil && *cur == want {
		s.gist, s.outcome[idRecord] = g, stateNoChange
		return nil
	}
	state := stateCreated
	if cur != nil {
		state = stateUpdated
	}
	return op.Track(ctx, step, func() error {
		g, err := writeRecord(ctx, s.gh, g, s.owner, want)
		if err != nil {
			return err
		}
		s.gist, s.outcome[idRecord] = g, state
		return nil
	})
}

// readOwnRecord finds the record gist and reads the owner's record from it.
// A record that cannot be used reads as nil, since setup rewrites it.
func (s *setup) readOwnRecord(ctx context.Context) (*recordGist, *record, error) {
	g, err := findRecordGist(ctx, s.gh, s.callerID)
	if err != nil || g == nil {
		return nil, nil, err
	}
	r, err := readRecord(ctx, s.gh, g, s.owner)
	var bad *invalidRecord
	if errors.As(err, &bad) {
		return g, nil, nil
	}
	return g, r, err
}

// readBackRecord confirms that the owner's record holds what Apply meant.
func (s *setup) readBackRecord(ctx context.Context, checks *op.Checks, r op.Result) error {
	g, cur, err := s.readOwnRecord(ctx)
	if err != nil {
		return err
	}
	read := "absent"
	if g != nil {
		r["record"] = map[string]string{"gist": g.name()}
		if len(g.others) > 0 {
			s.notes = append(s.notes, "More gists carry the description \""+recordDescription()+"\": "+strings.Join(g.others, ", ")+". Nibfin reads only the oldest, "+g.name()+"; you can delete the others.")
		}
	}
	ok := cur != nil && *cur == *s.want
	switch {
	case ok:
		read = s.state(idRecord, "present")
	case cur != nil:
		read = "different"
	}
	checks.Set(s.steps[idRecord], ok, read, "the Nibfin Worker record in your gist is "+read+"; run gh nibfin setup again")
	return nil
}

// keyLost is app_key_lost for the App slug.
func (s *setup) keyLost(slug, why string) error {
	return op.Errorf(op.CodeAppKeyLost, "%s, and the key cannot be restored. Delete the App at %s (Advanced → Delete GitHub App), then run gh nibfin setup again", why, s.owner.appSettings(slug))
}

// missing handles a Worker that is absent or records no App. An App under
// the default slug that this owner owns has no key anywhere, so creating
// another one is refused.
func (s *setup) missing(ctx context.Context) error {
	op.Checking(ctx, "Nibfin App "+s.owner.defaultSlug())
	a, found, err := readApp(ctx, s.gh, s.owner.defaultSlug())
	if err != nil {
		op.Failed(ctx, s.steps[idApp], err)
		return err
	}
	if found && a.Owner.ID == s.owner.ID {
		err := s.keyLost(a.Slug, "the Nibfin App "+a.Slug+" exists but no Nibfin Worker holds its private key")
		op.Failed(ctx, s.steps[idApp], err)
		return err
	}
	return s.create(ctx, s.ownerVars(), "")
}

// create deploys the Worker code first, with only the vars it is given and
// no secrets, so a Cloudflare account that refuses Workers deploys stops
// setup before any App exists on GitHub. Only then does it create the App
// and deploy the Worker again with the App's vars, its key and webhook
// secret, so the key exists only in memory for a few seconds. pre are the
// vars of the first deploy: the owner vars, plus the vars of an App the
// Worker records, so a redo that never reached the Create click takes the
// same path again. notice, when set, is shown with the create page, before
// any Create click.
func (s *setup) create(ctx context.Context, pre map[string]string, notice string) error {
	err := op.Track(ctx, s.steps[idWorker], func() error {
		err := s.deploy(ctx, pre, nil)
		if err != nil && op.Code(err) == op.CodeWorkerDeployFailed {
			err = op.Errorf(op.CodeWorkerDeployFailed, "%v. No App was created: fix the Cloudflare problem it names (for example, verify the email address of your Cloudflare account), then run gh nibfin setup again", err)
		}
		return err
	})
	if err != nil {
		return err
	}
	s.outcome[idWorker] = stateCreated
	if s.scriptExists {
		s.outcome[idWorker] = stateUpdated
	}
	batch := op.StartAll(ctx, []op.Step{s.steps[idApp], s.steps[idSecrets]})
	c, err := s.createApp(ctx, s.url+"/webhook", notice)
	if err != nil {
		batch.Close(err)
		return err
	}
	secret, fromGitHub := c.WebhookSecret, c.WebhookSecret != ""
	if !fromGitHub {
		secret = randomHex(32)
	}
	vars := s.ownerVars()
	vars[varClientID], vars[varSlug] = c.ClientID, c.Slug
	secrets := map[string]string{secretKey: c.PEM, secretWebhook: secret}
	err = s.deploy(ctx, vars, secrets)
	if op.Code(err) == op.CodeWorkerDeployFailed {
		// The key is still only in memory: one immediate retry before it
		// is dropped, since the App cannot get it back.
		err = s.deploy(ctx, vars, secrets)
	}
	if err != nil {
		err = op.Errorf(op.Code(err), "%v. The new App %s has no key anywhere now: delete it at %s (Advanced → Delete GitHub App), then run gh nibfin setup again", err, c.Slug, s.owner.appSettings(c.Slug))
	}
	batch.Close(err)
	if err != nil {
		return err
	}
	s.vars, s.slugOK = vars, true
	s.app = recordApp{Slug: c.Slug, ID: c.ID}
	for _, id := range []string{idApp, idSecrets} {
		s.outcome[id] = stateCreated
	}
	// GitHub created the webhook from the manifest with the Worker's URL;
	// only a secret GitHub did not issue needs the Worker's sync.
	s.outcome[idHook] = stateCreated
	if !fromGitHub {
		if err := op.Track(ctx, s.steps[idHook], func() error { return s.worker().sync(ctx) }); err != nil {
			return err
		}
	}
	return op.Track(ctx, s.steps[idInstall], func() error {
		s.openInstall(c.Slug)
		return nil
	})
}

// syncHook has the Worker set the App's webhook URL and secret when they
// differ, are absent, or when GitHub hides the secret so no difference can
// be seen; a sync that writes the values the App already has changes
// nothing.
func (s *setup) syncHook(ctx context.Context, st appStatus) error {
	h := st.Hook
	if h.URLMatches && h.Secret == secretMatch {
		s.outcome[idHook] = stateNoChange
		return nil
	}
	if err := op.Track(ctx, s.steps[idHook], func() error { return s.worker().sync(ctx) }); err != nil {
		return err
	}
	s.outcome[idHook] = stateUpdated
	if h.URLMatches && h.Secret == secretHidden {
		s.outcome[idHook] = stateNoChange + hiddenDetail
	}
	return nil
}

// ensureInstalled reopens the install page of an App that is not
// installed, only through a slug verified against the recorded client id.
func (s *setup) ensureInstalled(ctx context.Context, st appStatus) error {
	if *st.Installed {
		s.outcome[idInstall] = stateNoChange
		return nil
	}
	ok, err := verifyApp(ctx, s.gh, s.vars[varSlug], s.vars[varClientID])
	if err != nil {
		op.Failed(ctx, s.steps[idInstall], err)
		return err
	}
	s.slugOK = ok
	if !ok {
		s.outcome[idInstall] = stateManualInstall
		return nil
	}
	return op.Track(ctx, s.steps[idInstall], func() error {
		s.openInstall(s.vars[varSlug])
		return nil
	})
}

func (s *setup) openInstall(slug string) {
	s.show(providerGitHub, installURL(slug), "Install the Nibfin App: choose All repositories, then click Install")
	// Apply waits for the installation once the record is written; the
	// GitHub step closes when that wait ends.
	s.outcome[idInstall] = stateInstallOpened
	s.awaitInstall = true
}

// state is the read-back state of a confirmed item: what Apply did, or
// read when Apply did not reach it.
func (s *setup) state(id, read string) string {
	if v := s.outcome[id]; v != "" {
		return v
	}
	return read
}

// ReadBack reads every item again: the subdomain, the Worker's vars and
// secret names from Cloudflare, then the key, the webhook and the
// installation from the Worker. The items read so far are returned also
// with an error.
func (s *setup) ReadBack(ctx context.Context, plan op.Plan) (op.Result, error) {
	var checks op.Checks
	checks.Expect(plan.Steps...)
	r := op.Result{}
	fail := func(err error) (op.Result, error) { return checks.Fill(r, s.notes, err), err }
	step := func(id string) op.Step { return s.steps[id] }

	checks.Set(step(idOwner), true, step(idOwner).Current, "")
	if s.host != nil {
		has := imagePresent(ctx, s.host, s.ref)
		checks.Set(step(idImage), has, presence(has), "the image is not in local storage")
	}
	if s.cf == nil {
		return fail(op.Errorf(op.CodeNotApplied, "setup did not sign in to Cloudflare"))
	}
	checks.Set(step(idLogin), true, stateSignedIn, "")
	r["workerUrl"] = s.url
	if s.want != nil {
		if err := s.readBackRecord(ctx, &checks, r); err != nil {
			return fail(err)
		}
	}

	sub, err := s.cf.subdomain(ctx)
	if err != nil {
		return fail(err)
	}
	checks.Set(step(idSubdomain), sub != "" && sub == s.subdomain, s.state(idSubdomain, presence(sub != "")), "the account has no workers.dev subdomain "+s.subdomain)
	sc, err := s.cf.readScript(ctx, s.owner.workerName())
	if err != nil {
		return fail(err)
	}
	match := sc.exists
	for _, k := range []string{varOwner, varOwnerID, varOwnerType, varClientID} {
		if sc.vars[k] != s.vars[k] {
			match = false
		}
	}
	workerRead := "absent"
	if sc.exists {
		workerRead = "deployed with other settings"
	}
	if match {
		workerRead = s.state(idWorker, "deployed")
	}
	checks.Set(step(idWorker), match, workerRead, "the Worker "+s.owner.workerName()+" is "+workerRead)
	both := sc.secrets[secretKey] && sc.secrets[secretWebhook]
	secretsRead := "missing"
	if both {
		secretsRead = s.state(idSecrets, "present")
	}
	checks.Set(step(idSecrets), both, secretsRead, "the Worker lacks "+secretKey+" or "+secretWebhook)

	app := map[string]any{"clientId": s.vars[varClientID]}
	r["app"] = app
	st, err := s.worker().status(ctx)
	if err != nil {
		return fail(err)
	}
	usable := st.Key == keyUsable
	checks.Set(step(idApp), usable, s.state(idApp, "key "+st.Key), "the Worker's key is "+st.Key)
	if !usable {
		return checks.Fill(r, s.notes, nil), nil
	}
	h := st.Hook
	hookOK := h.URLMatches && (h.Secret == secretMatch || h.Secret == secretHidden)
	hookRead := "URL matches; secret " + h.Secret
	if !h.URLMatches {
		hookRead = "URL " + h.URL + "; secret " + h.Secret
	}
	if hookOK {
		hookRead = s.state(idHook, hookRead)
	}
	checks.Set(step(idHook), hookOK, hookRead, "the App's webhook does not match the Worker: "+hookRead)

	if !s.slugOK {
		ok, err := verifyApp(ctx, s.gh, s.vars[varSlug], s.vars[varClientID])
		if err != nil {
			return fail(err)
		}
		s.slugOK = ok
	}
	if s.slugOK {
		app["slug"], app["url"] = s.vars[varSlug], s.owner.appSettings(s.vars[varSlug])
	}
	s.readInstall(&checks, st)
	return checks.Fill(r, s.notes, nil), nil
}

// readInstall sets the install item from the Worker's status.
func (s *setup) readInstall(checks *op.Checks, st appStatus) {
	step := s.steps[idInstall]
	if !*st.Installed {
		reason := "install the App from " + s.owner.appsList() + ": choose the App → Install App → All repositories; then run gh nibfin setup again"
		if s.slugOK {
			reason = "finish installing the App at " + installURL(s.vars[varSlug]) + ": choose All repositories, then Install; then run gh nibfin setup again"
		}
		checks.Set(step, false, s.state(idInstall, "not installed"), reason)
		return
	}
	if st.RepositorySelection == "selected" {
		s.notes = append(s.notes, "The Nibfin App is installed on selected repositories only and reaches only those repositories. "+allRepositoriesHint(s.owner)+".")
		checks.Set(step, true, "installed on selected repositories", "")
		return
	}
	checks.Set(step, true, s.state(idInstall, "installed on all repositories"), "")
}
