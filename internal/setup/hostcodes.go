package setup

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is hosting (Proposal R5.97, R5.99): an installation's admin
// creates a one-time host registration code, lists the hosts registered in
// the installation and revokes one (nibfin-core src/worker/README.md). The
// CLI and the Dashboard call the same operations.

// hostNamePattern is the host name the Worker accepts.
var hostNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// RegisteredHost is one host registered to a Worker, as GET /hosts lists it.
// UserID and Login are the account that registered it, or that created the
// code it registered with.
type RegisteredHost struct {
	UserID int64  `json:"userId"`
	Name   string `json:"name"`
	Login  string `json:"login"`
	// Code is true for a host registered with a registration code.
	Code      bool   `json:"code"`
	Online    bool   `json:"online"`
	CreatedAt string `json:"createdAt"`
	// Repos are the repositories a station registered with a code that names
	// them is limited to; none for any other station.
	Repos []string `json:"repos,omitempty"`
}

// ID is <user id>:<name>, which names the host to revoke.
func (h RegisteredHost) ID() string { return strconv.FormatInt(h.UserID, 10) + ":" + h.Name }

// how is how the host registered: with a code or with a gh login.
func (h RegisteredHost) how() string {
	if h.Code {
		return "code"
	}
	return "gh"
}

func onlineWord(online bool) string {
	if online {
		return "online"
	}
	return "offline"
}

// Line describes the host after its id: who registered it, how, whether it
// is connected and when it was created.
func (h RegisteredHost) Line() string {
	line := h.Login + ", " + h.how() + ", " + onlineWord(h.Online) + ", created " + h.CreatedAt
	if len(h.Repos) > 0 {
		line += ", repositories " + strings.Join(h.Repos, ", ")
	}
	return line
}

// plainWord reports whether s has no space or control character, so it can
// go to a terminal or a command line as it is.
func plainWord(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(c rune) bool { return unicode.IsSpace(c) || !unicode.IsPrint(c) })
}

// maxRegistrationCode bounds the registration code the Worker may return.
const maxRegistrationCode = 256

// newCode is the Worker's answer to a creation: repos are the repositories it
// limited the code to.
type newCode struct {
	Code      string   `json:"code"`
	ExpiresAt string   `json:"expires_at"`
	Repos     []string `json:"repos"`
}

// createCode is POST /hosts/codes, limited to repos when there are any. A lost
// answer leaves only a code nobody has seen, which expires unused, so it is
// retried like any other call.
func (w ownerWorker) createCode(ctx context.Context, repos []string) (newCode, error) {
	var body any
	if len(repos) > 0 {
		body = map[string][]string{"repos": repos}
	}
	var r newCode
	if err := w.send(ctx, http.MethodPost, "/hosts/codes", body, &r); err != nil {
		return newCode{}, err
	}
	if _, err := time.Parse(time.RFC3339, r.ExpiresAt); err != nil || !plainWord(r.Code) || len(r.Code) > maxRegistrationCode {
		return newCode{}, op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/hosts/codes returned no usable code and expiry", w.base)
	}
	// A Worker that does not limit the code answers an ordinary one, which
	// must not be handed out as limited.
	if len(repos) > 0 && !sameRepos(repos, r.Repos) {
		return newCode{}, op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/hosts/codes did not confirm the named repositories; it may not support codes with named repositories yet. The code is not shown and expires unused", w.base)
	}
	return r, nil
}

// hosts is GET /hosts, every host registered to the Worker.
func (w ownerWorker) hosts(ctx context.Context) ([]RegisteredHost, error) {
	var r struct {
		Hosts *[]struct {
			UserID    int64  `json:"user_id"`
			Name      string `json:"name"`
			Login     string `json:"login"`
			Code      *bool  `json:"code"`
			Online    *bool  `json:"online"`
			CreatedAt string `json:"created_at"`
			// Repos is given only for a limited station.
			Repos []string `json:"repos"`
		} `json:"hosts"`
	}
	if err := w.call(ctx, http.MethodGet, "/hosts", &r); err != nil {
		return nil, err
	}
	if r.Hosts == nil {
		return nil, op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/hosts returned no list of hosts", w.base)
	}
	out := []RegisteredHost{}
	for _, h := range *r.Hosts {
		_, err := time.Parse(time.RFC3339, h.CreatedAt)
		badRepo := slices.ContainsFunc(h.Repos, func(r string) bool { return !op.ValidRepo(r) })
		if h.UserID <= 0 || !hostNamePattern.MatchString(h.Name) || !plainWord(h.Login) || h.Code == nil || h.Online == nil || err != nil || badRepo {
			return nil, op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/hosts returned a host it cannot have registered: %d:%q", w.base, h.UserID, h.Name)
		}
		out = append(out, RegisteredHost{UserID: h.UserID, Name: h.Name, Login: h.Login, Code: *h.Code, Online: *h.Online, CreatedAt: h.CreatedAt, Repos: h.Repos})
	}
	return out, nil
}

// revokeHost is DELETE /hosts/{user id}/{name}; a host the Worker does not
// know is already revoked.
func (w ownerWorker) revokeHost(ctx context.Context, userID int64, name string) error {
	var r struct {
		State string `json:"state"`
	}
	path := "/hosts/" + strconv.FormatInt(userID, 10) + "/" + url.PathEscape(name)
	err := w.call(ctx, http.MethodDelete, path, &r)
	if f := nibfinapp.FailureOf(err); f != nil && f.Status == http.StatusNotFound && f.Code == "HOST_NOT_FOUND" {
		return nil
	}
	if err != nil {
		return err
	}
	if r.State != "revoked" {
		return op.Errorf(op.CodeWorkerError, "Nibfin Worker %s%s answered the state %q", w.base, path, r.State)
	}
	return nil
}

// HostCodeParams are the inputs of station code.
type HostCodeParams struct {
	// Org is the organization whose installation is meant, which the caller
	// is an admin of; "" is the caller's own account.
	Org string `json:"org,omitempty"`
	// Repos limit the code to these repositories. Only the command line sets
	// them, so the Dashboard's request has no such field.
	Repos []string `json:"-"`
}

// HostListParams are the inputs of station list.
type HostListParams struct {
	Org string `json:"org,omitempty"`
}

// HostRevokeParams are the inputs of station revoke.
type HostRevokeParams struct {
	Org string `json:"org,omitempty"`
	// Host is <user id>:<name>, as station list shows it.
	Host string `json:"station"`
}

// ownerWorker is the installation the admin commands act on: its URL at the
// Worker, base, and the App user token's account.
type ownerWorker struct {
	base string
	// path is the installation's prefix of every endpoint.
	path string
	gh   RESTClient
}

// call sends one request under the installation with the App user token,
// authorizing again without a person when it is refused.
func (w ownerWorker) call(ctx context.Context, method, path string, out any) error {
	return w.send(ctx, method, path, nil, out)
}

// send is call with a request body; a nil body sends none.
func (w ownerWorker) send(ctx context.Context, method, path string, body, out any) error {
	_, err := appauth.With(ctx, w.gh, appauth.IO{}, func(token string) error {
		return nibfinapp.Send(ctx, method, w.path+path, token, body, out)
	})
	return err
}

// ownedInstallation finds the App's installation on the caller's account, or
// on the organization org. The Worker itself checks that the caller is its
// admin.
func ownedInstallation(ctx context.Context, org string) (ownerWorker, error) {
	gh, err := newGitHub()
	if err != nil {
		return ownerWorker{}, err
	}
	account := org
	if account == "" {
		if account, _, err = ReadUser(ctx, gh); err != nil {
			return ownerWorker{}, err
		}
	} else if !loginPattern.MatchString(account) {
		return ownerWorker{}, op.Errorf(op.CodeInvalidArgument, "--org %q is not an organization login", org)
	}
	op.Checking(ctx, "installation of the Nibfin App")
	var in nibfinapp.Installation
	if _, err := appauth.With(ctx, gh, appauth.IO{}, func(token string) (err error) {
		in, err = nibfinapp.Installed(ctx, token, account)
		return err
	}); err != nil {
		return ownerWorker{}, err
	}
	if !in.Installed {
		return ownerWorker{}, op.Errorf(op.CodeAppNotInstalled, "the Nibfin App is not installed on %s; install it at %s", account, nibfinapp.InstallURL())
	}
	path := "/installations/" + strconv.FormatInt(in.ID, 10)
	return ownerWorker{base: nibfinapp.Current().WorkerURL + path, path: path, gh: gh}, nil
}

// installation is the installation id of w.
func (w ownerWorker) installation() string { return strings.TrimPrefix(w.path, "/installations/") }

const idHostCode = "host-code"

type hostCode struct {
	p    HostCodeParams
	w    ownerWorker
	code string
	// expires is the code's expiry as the Worker answered it.
	expires string
	// repos are the repositories to name, and after Apply those names as the
	// Worker spells them; userID is the caller's, which the shown code then
	// carries.
	repos  []string
	userID int64
}

// HostCode is gh nibfin station code: it creates a one-time registration code
// on the owner's Worker and shows it in its result, and nowhere else.
func HostCode(p HostCodeParams) op.Operation { return &hostCode{p: p} }

func (c *hostCode) step() op.Step {
	detail := "one-time, valid for one hour; it is shown once and gh nibfin stores it nowhere"
	if len(c.repos) > 0 {
		detail += limitedDetail(c.repos)
	}
	return op.Step{ID: idHostCode, Action: "create registration code", Target: c.w.base,
		Detail: detail, Current: "none", Next: "created"}
}

func (c *hostCode) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "station code", Steps: []op.Step{}, Confirm: true}
	var err error
	if c.repos, err = namedRepos(c.p.Repos); err != nil {
		return plan, err
	}
	if c.w, err = ownedInstallation(ctx, c.p.Org); err != nil {
		return plan, err
	}
	if len(c.repos) > 0 {
		if err = c.w.checkRegistered(ctx, c.repos); err != nil {
			return plan, err
		}
		if _, c.userID, err = ReadUser(ctx, c.w.gh); err != nil {
			return plan, err
		}
	}
	plan.Steps = append(plan.Steps, c.step())
	op.Checked(ctx, plan.Steps...)
	return plan, nil
}

func (c *hostCode) Apply(ctx context.Context, _ op.Plan) error {
	return op.Track(ctx, c.step(), func() error {
		r, err := c.w.createCode(ctx, c.repos)
		if err != nil {
			return err
		}
		c.code, c.expires = r.Code, r.ExpiresAt
		if len(c.repos) > 0 {
			c.repos = r.Repos
		}
		return nil
	})
}

// ReadBack is the Worker's answer to the creation: the Worker keeps only the
// code's hash, so there is nothing else to read.
func (c *hostCode) ReadBack(context.Context, op.Plan) (op.Result, error) {
	if c.code == "" {
		return nil, op.Errorf(op.CodeNotApplied, "no registration code was created")
	}
	var checks op.Checks
	checks.Set(c.step(), true, "created, expires "+c.expires, "")
	// The operator enters only the code, so it names its installation, and a
	// code with named repositories the user id its station belongs to.
	code := c.w.installation() + "."
	if len(c.repos) > 0 {
		code += strconv.FormatInt(c.userID, 10) + "."
	}
	code += c.code
	r := op.Result{"worker": c.w.base, "code": code, "expiresAt": c.expires}
	notes := []string{
		"Registration code (one-time, expires " + c.expires + "): " + code,
		"On the hosting operator's machine: gh nibfin station add claude --code " + code,
	}
	if len(c.repos) > 0 {
		r["repos"] = c.repos
		notes = append(notes, "Run it as a system user that has no other station; the customer then signs in there with gh nibfin login claude.")
	}
	return checks.Fill(r, notes, nil), nil
}

type hostList struct {
	p HostListParams
	w ownerWorker
	// hosts are what Plan read.
	hosts []RegisteredHost
}

// HostList is gh nibfin station list: every station registered to
// the owner's Worker. It only reads.
func HostList(p HostListParams) op.Operation { return &hostList{p: p} }

func hostReadStep(h RegisteredHost) op.Step {
	return op.Step{ID: "host:" + h.ID(), Action: "read station", Target: h.ID()}
}

func (l *hostList) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "station list", Steps: []op.Step{}, ReadOnly: true}
	var err error
	if l.w, err = ownedInstallation(ctx, l.p.Org); err != nil {
		return plan, err
	}
	op.Checking(ctx, "stations of the Nibfin Worker")
	if l.hosts, err = l.w.hosts(ctx); err != nil {
		return plan, err
	}
	for _, h := range l.hosts {
		plan.Steps = append(plan.Steps, hostReadStep(h))
	}
	op.Checked(ctx, plan.Steps...)
	return plan, nil
}

func (l *hostList) Apply(context.Context, op.Plan) error { return nil }

// ReadBack reports the hosts Plan read, one confirmed item each.
func (l *hostList) ReadBack(context.Context, op.Plan) (op.Result, error) {
	var checks op.Checks
	for _, h := range l.hosts {
		checks.Set(hostReadStep(h), true, h.Line(), "")
	}
	notes := []string{}
	if len(l.hosts) == 0 {
		notes = append(notes, "No station is registered with "+l.w.base+".")
	}
	return checks.Fill(op.Result{"worker": l.w.base, "hosts": l.hosts}, notes, nil), nil
}

const idHostRevoke = "host-revoke"

type hostRevoke struct {
	p      HostRevokeParams
	w      ownerWorker
	userID int64
	name   string
}

// HostRevoke is gh nibfin station revoke: the station's key stops working.
func HostRevoke(p HostRevokeParams) op.Operation { return &hostRevoke{p: p} }

// parseHost splits <user id>:<name>.
func parseHost(s string) (int64, string, error) {
	id, name, ok := strings.Cut(s, ":")
	n, err := strconv.ParseInt(id, 10, 64)
	if !ok || err != nil || n <= 0 || strconv.FormatInt(n, 10) != id || !hostNamePattern.MatchString(name) {
		return 0, "", op.Errorf(op.CodeInvalidArgument, "the station %q is not <user id>:<name> as gh nibfin station list shows it", s)
	}
	return n, name, nil
}

func (x *hostRevoke) step() op.Step {
	return op.Step{ID: idHostRevoke, Action: "revoke station", Target: x.p.Host, Next: "absent"}
}

// find reads the host list and returns the host to revoke, nil when the
// Worker has none.
func (x *hostRevoke) find(ctx context.Context) (*RegisteredHost, error) {
	op.Checking(ctx, "stations of the Nibfin Worker")
	hosts, err := x.w.hosts(ctx)
	if err != nil {
		return nil, err
	}
	for _, h := range hosts {
		if h.UserID == x.userID && h.Name == x.name {
			return &h, nil
		}
	}
	return nil, nil
}

func (x *hostRevoke) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "station revoke", Steps: []op.Step{}, Confirm: true}
	var err error
	if x.userID, x.name, err = parseHost(x.p.Host); err != nil {
		return plan, err
	}
	if x.w, err = ownedInstallation(ctx, x.p.Org); err != nil {
		return plan, err
	}
	h, err := x.find(ctx)
	if err != nil {
		return plan, err
	}
	s := x.step()
	s.Detail = "of the Nibfin Worker " + x.w.base
	if h == nil {
		s.Current, s.NoChange = "absent", true
	} else {
		s.Current = "registered"
		s.Detail += ": " + h.Login + ", " + h.how() + ", " + onlineWord(h.Online) + "; its key stops working and its unfinished jobs are queued again"
	}
	plan.Steps = append(plan.Steps, s)
	op.Checked(ctx, s)
	return plan, nil
}

func (x *hostRevoke) Apply(ctx context.Context, plan op.Plan) error {
	for _, s := range plan.Changes() {
		if err := op.Track(ctx, s, func() error { return x.w.revokeHost(ctx, x.userID, x.name) }); err != nil {
			return err
		}
	}
	return nil
}

func (x *hostRevoke) ReadBack(ctx context.Context, plan op.Plan) (op.Result, error) {
	var checks op.Checks
	checks.Expect(plan.Steps...)
	r := op.Result{"worker": x.w.base, "host": x.p.Host}
	h, err := x.find(ctx)
	if err != nil {
		return checks.Fill(r, nil, err), err
	}
	state := "absent"
	if h != nil {
		state = "registered"
	}
	checks.Set(x.step(), h == nil, state, "the Worker still lists the station")
	checks.Fill(r, nil, nil)
	if h != nil {
		return r, op.Errorf(op.CodeNotApplied, "the Nibfin Worker %s still lists the station %s", x.w.base, x.p.Host)
	}
	return r, nil
}
