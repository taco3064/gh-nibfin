package setup

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is hosting (Proposal R5.97, R5.99): the Worker's owner creates a
// one-time host registration code, lists the hosts registered to the Worker
// and revokes one, and a hosting operator registers a host with such a code
// (nibfin-core src/worker/README.md). The CLI and the Dashboard call the
// same operations.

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
	return h.Login + ", " + h.how() + ", " + onlineWord(h.Online) + ", created " + h.CreatedAt
}

// plainWord reports whether s has no space or control character, so it can
// go to a terminal or a command line as it is.
func plainWord(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(c rune) bool { return unicode.IsSpace(c) || !unicode.IsPrint(c) })
}

// unsupported explains a Worker too old to have the registration code
// endpoints, which answers them as unknown routes; any other error stays.
func unsupported(err error) error {
	if f := failureOf(err); f != nil && (f.status == http.StatusNotFound || f.status == http.StatusMethodNotAllowed) {
		return op.Errorf(op.CodeWorkerError, "%w; this Worker does not support registration codes yet: run gh nibfin upgrade", err)
	}
	return err
}

// maxRegistrationCode bounds the registration code the Worker may return.
const maxRegistrationCode = 256

// createCode is POST /hosts/codes. A lost answer leaves only a code nobody
// has seen, which expires unused, so it is retried like any other call.
func (w worker) createCode(ctx context.Context) (code, expiresAt string, err error) {
	var r struct {
		Code      string `json:"code"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := w.call(ctx, http.MethodPost, "/hosts/codes", &r); err != nil {
		return "", "", unsupported(err)
	}
	if _, err := time.Parse(time.RFC3339, r.ExpiresAt); err != nil || !plainWord(r.Code) || len(r.Code) > maxRegistrationCode {
		return "", "", op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/hosts/codes returned no usable code and expiry", w.base)
	}
	return r.Code, r.ExpiresAt, nil
}

// hosts is GET /hosts, every host registered to the Worker.
func (w worker) hosts(ctx context.Context) ([]RegisteredHost, error) {
	var r struct {
		Hosts *[]struct {
			UserID    int64  `json:"user_id"`
			Name      string `json:"name"`
			Login     string `json:"login"`
			Code      *bool  `json:"code"`
			Online    *bool  `json:"online"`
			CreatedAt string `json:"created_at"`
		} `json:"hosts"`
	}
	if err := w.call(ctx, http.MethodGet, "/hosts", &r); err != nil {
		return nil, unsupported(err)
	}
	if r.Hosts == nil {
		return nil, op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/hosts returned no list of hosts", w.base)
	}
	out := []RegisteredHost{}
	for _, h := range *r.Hosts {
		_, err := time.Parse(time.RFC3339, h.CreatedAt)
		if h.UserID <= 0 || !hostNamePattern.MatchString(h.Name) || !plainWord(h.Login) || h.Code == nil || h.Online == nil || err != nil {
			return nil, op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/hosts returned a host it cannot have registered: %d:%q", w.base, h.UserID, h.Name)
		}
		out = append(out, RegisteredHost{UserID: h.UserID, Name: h.Name, Login: h.Login, Code: *h.Code, Online: *h.Online, CreatedAt: h.CreatedAt})
	}
	return out, nil
}

// revokeHost is DELETE /hosts/{user id}/{name}; a host the Worker does not
// know is already revoked.
func (w worker) revokeHost(ctx context.Context, userID int64, name string) error {
	var r struct {
		State string `json:"state"`
	}
	path := "/hosts/" + strconv.FormatInt(userID, 10) + "/" + url.PathEscape(name)
	err := w.call(ctx, http.MethodDelete, path, &r)
	if f := failureOf(err); f != nil && f.status == http.StatusNotFound && f.code == "HOST_NOT_FOUND" {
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

// HostingWorker is the customer's Worker a hosting operator registers this
// host with. It holds no gh token, so none can reach that Worker, and url
// must be a Nibfin Worker URL of the selected set.
func (HostSide) HostingWorker(url string) (op.HostingWorker, error) {
	id, ok := workerOwnerOf(url)
	if !ok {
		// The value is not echoed: it may be the code given as the URL.
		return nil, op.Errorf(op.CodeInvalidArgument, "--worker is not a Nibfin Worker URL (%s)", workerURLForm("<owner id>"))
	}
	return hostingWorker{w: worker{base: url}, owner: id}, nil
}

type hostingWorker struct {
	w     worker
	owner int64
}

func (h hostingWorker) URL() string { return h.w.base }

func (h hostingWorker) OwnerID() int64 { return h.owner }

func (h hostingWorker) KeyValid(ctx context.Context, key string) (bool, error) {
	return hostWorker{w: h.w}.KeyValid(ctx, key)
}

// CheckInWithCode is POST /hosts {name, code} without any credential. The
// code works once, so the request is sent once; no error carries the code.
func (h hostingWorker) CheckInWithCode(ctx context.Context, name, code string) (string, error) {
	var r struct {
		Key string `json:"key"`
	}
	err := h.w.send(ghretry.Once(ctx), http.MethodPost, "/hosts", "", map[string]string{"name": name, "code": code}, &r)
	if err != nil {
		remedy := ""
		if f := failureOf(err); f != nil {
			switch f.code {
			case "HOST_CODE_INVALID":
				remedy = "the code is unknown, spent or expired; ask the Worker's owner for a new one (gh nibfin host code)"
			case "HOST_NAME_TAKEN":
				remedy = "the Worker already has a host named " + name + " for the code's creator; ask the owner to revoke it (gh nibfin host revoke) or check gh nibfin host list"
			case "GH_TOKEN_MISSING":
				remedy = "this Worker does not accept registration codes yet; ask its owner to run gh nibfin upgrade"
			}
		}
		msg := maskCredential(err.Error(), code)
		if remedy != "" {
			msg += "; " + remedy
		}
		return "", op.Errorf(op.Code(err), "%s", msg)
	}
	if !usableKey(r.Key) {
		return "", op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/hosts returned no usable host key", h.w.base)
	}
	return r.Key, nil
}

// HostCodeParams are the inputs of host code.
type HostCodeParams struct {
	// Org is the organization whose Worker is meant, which the caller is an
	// active admin of; "" is the caller's own Worker.
	Org string `json:"org,omitempty"`
}

// HostListParams are the inputs of host list.
type HostListParams struct {
	Org string `json:"org,omitempty"`
}

// HostRevokeParams are the inputs of host revoke.
type HostRevokeParams struct {
	Org string `json:"org,omitempty"`
	// Host is <user id>:<name>, as host list shows it.
	Host string `json:"host"`
}

// ownedWorker is the Worker the owner commands act on: the caller's own, or
// with org the organization's, from the caller's gist record.
func ownedWorker(ctx context.Context, org string) (worker, error) {
	op.Checking(ctx, "Nibfin Worker")
	gh, err := newGitHub()
	if err != nil {
		return worker{}, err
	}
	o, err := readOwner(ctx, gh, org)
	if op.Code(err) == op.CodeNotOrgAdmin {
		return worker{}, op.Errorf(op.CodeNotOrgAdmin, "you are not an active admin of the organization %s; only an active admin manages the hosts of its Nibfin Worker", org)
	}
	if err != nil {
		return worker{}, err
	}
	w, err := (&Finder{Account: Account{o}}).Find(ctx, gh)
	return w.w, err
}

const idHostCode = "host-code"

type hostCode struct {
	p    HostCodeParams
	w    worker
	code string
	// expires is the code's expiry as the Worker answered it.
	expires string
}

// HostCode is gh nibfin host code: it creates a one-time registration code
// on the owner's Worker and shows it in its result, and nowhere else.
func HostCode(p HostCodeParams) op.Operation { return &hostCode{p: p} }

func (c *hostCode) step() op.Step {
	return op.Step{ID: idHostCode, Action: "create registration code", Target: c.w.base,
		Detail: "one-time, valid for one hour; it is shown once and gh nibfin stores it nowhere", Current: "none", Next: "created"}
}

func (c *hostCode) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "host code", Steps: []op.Step{}, Confirm: true}
	var err error
	if c.w, err = ownedWorker(ctx, c.p.Org); err != nil {
		return plan, err
	}
	plan.Steps = append(plan.Steps, c.step())
	op.Checked(ctx, plan.Steps...)
	return plan, nil
}

func (c *hostCode) Apply(ctx context.Context, _ op.Plan) error {
	return op.Track(ctx, c.step(), func() error {
		var err error
		c.code, c.expires, err = c.w.createCode(ctx)
		return err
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
	r := op.Result{"worker": c.w.base, "code": c.code, "expiresAt": c.expires}
	return checks.Fill(r, []string{
		"Registration code (one-time, expires " + c.expires + "): " + c.code,
		"On the hosting operator's host: gh nibfin runner add --worker " + c.w.base + " --code " + c.code,
	}, nil), nil
}

type hostList struct {
	p HostListParams
	w worker
	// hosts are what Plan read.
	hosts []RegisteredHost
}

// HostList is gh nibfin host list: every host registered to the owner's
// Worker. It only reads.
func HostList(p HostListParams) op.Operation { return &hostList{p: p} }

func hostReadStep(h RegisteredHost) op.Step {
	return op.Step{ID: "host:" + h.ID(), Action: "read host", Target: h.ID()}
}

func (l *hostList) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "host list", Steps: []op.Step{}, ReadOnly: true}
	var err error
	if l.w, err = ownedWorker(ctx, l.p.Org); err != nil {
		return plan, err
	}
	op.Checking(ctx, "hosts of the Nibfin Worker")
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
		notes = append(notes, "No host is registered with "+l.w.base+".")
	}
	return checks.Fill(op.Result{"worker": l.w.base, "hosts": l.hosts}, notes, nil), nil
}

const idHostRevoke = "host-revoke"

type hostRevoke struct {
	p      HostRevokeParams
	w      worker
	userID int64
	name   string
}

// HostRevoke is gh nibfin host revoke: the host's key stops working.
func HostRevoke(p HostRevokeParams) op.Operation { return &hostRevoke{p: p} }

// parseHost splits <user id>:<name>.
func parseHost(s string) (int64, string, error) {
	id, name, ok := strings.Cut(s, ":")
	n, err := strconv.ParseInt(id, 10, 64)
	if !ok || err != nil || n <= 0 || strconv.FormatInt(n, 10) != id || !hostNamePattern.MatchString(name) {
		return 0, "", op.Errorf(op.CodeInvalidArgument, "the host %q is not <user id>:<name> as gh nibfin host list shows it", s)
	}
	return n, name, nil
}

func (x *hostRevoke) step() op.Step {
	return op.Step{ID: idHostRevoke, Action: "revoke host", Target: x.p.Host, Next: "absent"}
}

// find reads the host list and returns the host to revoke, nil when the
// Worker has none.
func (x *hostRevoke) find(ctx context.Context) (*RegisteredHost, error) {
	op.Checking(ctx, "hosts of the Nibfin Worker")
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
	plan := op.Plan{Operation: "host revoke", Steps: []op.Step{}, Confirm: true}
	var err error
	if x.userID, x.name, err = parseHost(x.p.Host); err != nil {
		return plan, err
	}
	if x.w, err = ownedWorker(ctx, x.p.Org); err != nil {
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
	checks.Set(x.step(), h == nil, state, "the Worker still lists the host")
	checks.Fill(r, nil, nil)
	if h != nil {
		return r, op.Errorf(op.CodeNotApplied, "the Nibfin Worker %s still lists the host %s", x.w.base, x.p.Host)
	}
	return r, nil
}
