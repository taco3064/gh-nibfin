// Package setup is gh nibfin setup: it gives the current gh account, or an
// organization the caller administers, its own Nibfin App and Nibfin Worker
// (Proposal R5.80–R5.86). The App is created from a GitHub App manifest and
// installed on all repositories; the Worker is deployed into the caller's
// Cloudflare account from the attested Nibfin image. The App's key and
// webhook secret go only into Worker secrets (R1.17). A run again fills in
// only what is missing (R5.85).
package setup

import (
	"context"
	"maps"

	"github.com/taco3064/gh-nibfin/internal/image"
	"github.com/taco3064/gh-nibfin/internal/op"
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

	// Apply's state, which ReadBack reads; nothing of it is persisted.
	box       box
	cf        *cloudflare
	token     string
	subdomain string
	url       string
	vars      map[string]string
	slugOK    bool
	outcome   map[string]string
	notes     []string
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

	op.Checking(ctx, "Nibfin image")
	ref, err := latestImage(ctx)
	if err != nil {
		return plan, err
	}
	s.ref = ref
	op.Checking(ctx, "host")
	h, err := detectHost(ctx)
	if err != nil {
		return plan, err
	}
	if h.NeedsStart() {
		return plan, op.Errorf(op.CodeMachineStopped, "%s is stopped, and setup runs wrangler in the Nibfin image there; start it (podman machine start) and run gh nibfin setup again", h.Describe())
	}
	s.host = h
	present := imagePresent(ctx, h, ref)
	imageStep := op.Step{ID: idImage, Action: "pull image", Target: ref, Detail: h.Describe(), Current: presence(present), Next: "present", NoChange: present}
	plan.Steps = append(plan.Steps, imageStep)
	op.Checked(ctx, imageStep)

	plan.Steps = append(plan.Steps, laterSteps(o)...)
	s.steps = map[string]op.Step{}
	for _, st := range plan.Steps {
		s.steps[st.ID] = st
	}
	plan.Notes = []string{
		"Every run asks for one Cloudflare device approval in the Nibfin image container; the sign-in ends with the run and nothing is stored.",
		"Items already in place are left as they are and read back as \"No change needed\".",
		"When the Cloudflare login sees several accounts, set " + accountEnv + " to the one the Worker goes to.",
	}
	return plan, nil
}

func presence(has bool) string {
	if has {
		return "present"
	}
	return "absent"
}

// laterSteps are the items known only after the Cloudflare sign-in, which
// happens in Apply: the Dashboard streams interactive steps only then.
func laterSteps(o owner) []op.Step {
	return []op.Step{
		{ID: idLogin, Action: "sign in to", Target: "Cloudflare", Detail: "device approval in the Nibfin image container, every run; signed in for this run only, nothing stored", Next: "signed in for this run"},
		{ID: idSubdomain, Action: "check or create", Target: "workers.dev subdomain", Detail: "checked after the Cloudflare sign-in; created if missing", Next: "present", AfterStart: true},
		{ID: idWorker, Action: "check or deploy", Target: "Nibfin Worker " + o.workerName(), Detail: "checked after the Cloudflare sign-in; deployed from the image if missing or out of date", Next: "deployed", AfterStart: true},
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
	b, err := startBox(ctx, s.host, s.ref, "nibfin-setup-"+s.owner.id())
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
	if sc.exists && sc.vars[varClientID] != "" {
		return s.existing(ctx, sc)
	}
	return s.missing(ctx)
}

// signIn runs the Cloudflare device login, reads its token and picks the
// account.
func (s *setup) signIn(ctx context.Context) error {
	if err := s.cfLogin(ctx); err != nil {
		return err
	}
	t, err := s.cfToken(ctx)
	if err != nil {
		return err
	}
	s.cf = &cloudflare{token: t}
	return s.cf.pickAccount(ctx)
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
	return s.create(ctx, notice)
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
	return s.create(ctx, "")
}

// create creates the App and deploys the Worker with its key and webhook
// secret at once, so the key exists only in memory for a few seconds.
// notice, when set, is shown with the create page, before any Create click.
func (s *setup) create(ctx context.Context, notice string) error {
	batch := op.StartAll(ctx, []op.Step{s.steps[idApp], s.steps[idWorker], s.steps[idSecrets]})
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
	err = s.deploy(ctx, vars, map[string]string{secretKey: c.PEM, secretWebhook: secret})
	if err != nil {
		err = op.Errorf(op.Code(err), "%v. The new App %s has no key anywhere now: delete it at %s (Advanced → Delete GitHub App), then run gh nibfin setup again", err, c.Slug, s.owner.appSettings(c.Slug))
	}
	batch.Close(err)
	if err != nil {
		return err
	}
	s.vars, s.slugOK = vars, true
	for _, id := range []string{idApp, idWorker, idSecrets} {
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
	// setup does not wait for the install: the step ends here and the
	// read-back reports the installation.
	if s.p.Terminal == nil {
		s.p.Interact.Step(op.LoginStep{Provider: providerGitHub, Kind: op.StepSucceeded, Message: "the install page opened; choose All repositories, then click Install"})
	}
	s.outcome[idInstall] = stateInstallOpened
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
		s.notes = append(s.notes, "The Nibfin App is installed on selected repositories only, as you chose; it reaches only those repositories.")
		checks.Set(step, true, "installed on selected repositories", "")
		return
	}
	checks.Set(step, true, s.state(idInstall, "installed on all repositories"), "")
}
