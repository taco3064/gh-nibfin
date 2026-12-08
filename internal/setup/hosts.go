package setup

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// This file is what runner add and runner remove need from the Worker side
// (Proposal R5.29, R5.32, R5.89, R5.91): the current gh user, the Worker a
// host registers with, and the Worker's host endpoints (nibfin-core
// src/worker/README.md). It implements op.NibfinSide; hostcodes.go adds the
// hosting Worker of the registration code form.

// HostSide implements op.NibfinSide; internal/cmd sets op.Nibfin to it.
type HostSide struct{}

// Caller reads the current gh user and whether setup has run for them.
func (HostSide) Caller(ctx context.Context) (op.Caller, error) {
	gh, err := newGitHub()
	if err != nil {
		return op.Caller{}, err
	}
	a, setUp, err := SetupAccount(ctx, gh)
	if err != nil {
		return op.Caller{}, err
	}
	return op.Caller{Login: a.Login(), ID: a.ID(), SetupAccount: setUp, AppName: a.AppName()}, nil
}

// Image is the latest attested image.
func (HostSide) Image(ctx context.Context) (string, error) { return latestImage(ctx) }

// workerURLPattern is a Nibfin Worker URL of the selected set:
// https://nibfin-<owner id>.<subdomain>.workers.dev, with exactly the
// profile's suffix after the id when there is one. A URL of another set does
// not match, because the gh token is sent to a URL that does.
func workerURLPattern() *regexp.Regexp {
	return regexp.MustCompile(`^https://nibfin-([1-9][0-9]{0,18})` + regexp.QuoteMeta(profile.Suffix()) + `\.([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)\.workers\.dev$`)
}

// workerURLForm is the selected set's Worker URL form with id for the owner
// id, for messages.
func workerURLForm(id string) string {
	return "https://nibfin-" + id + profile.Suffix() + ".<subdomain>.workers.dev"
}

// workerOwnerOf is the owner id a Worker URL names, false when raw is not
// a Nibfin Worker URL. Tests replace it to accept their local Worker.
var workerOwnerOf = func(raw string) (int64, bool) {
	m := workerURLPattern().FindStringSubmatch(raw)
	if m == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	return id, err == nil
}

// Worker finds the Worker a host registers with. Without Org it is the one
// this host's settings name, else the caller's own from their gist record.
// With Org it is the organization's, which the caller must be an active
// member of: from the caller's own record for it, else the URL --worker
// gives, else the one this host's settings name. The gh token goes only to
// a Worker URL of the selected set (workerURLPattern).
func (HostSide) Worker(ctx context.Context, q op.WorkerQuery) (op.HostWorker, error) {
	if q.URL != "" {
		if _, ok := workerOwnerOf(q.URL); !ok || q.Org == "" {
			return nil, op.Errorf(op.CodeInvalidArgument, "--worker %q is not a Nibfin Worker URL (%s) given with --org", q.URL, workerURLForm("<organization id>"))
		}
	}
	token, err := ghToken()
	if err != nil {
		return nil, err
	}
	if q.Org == "" && q.Saved != "" {
		if _, ok := workerOwnerOf(q.Saved); !ok {
			return nil, op.Errorf(op.CodeWorkerMissing, "this host's nibfin-host settings name the Worker %q, which is not a Nibfin Worker URL; remove this host's Runners (gh nibfin runner remove) and add them again", q.Saved)
		}
		return hostWorker{w: worker{base: q.Saved, token: token}}, nil
	}
	gh, err := newGitHub()
	if err != nil {
		return nil, err
	}
	if q.Org == "" {
		o, err := readOwner(ctx, gh, "")
		if err != nil {
			return nil, err
		}
		w, err := (&Finder{Account: Account{o}}).Find(ctx, gh)
		if err != nil {
			return nil, err
		}
		return hostWorker{w: w.w}, nil
	}
	o, err := readOrg(ctx, gh, q.Org, false)
	if err != nil {
		return nil, err
	}
	r, err := ownRecord(ctx, gh, o)
	if err != nil && (q.URL == "" || op.Code(err) != op.CodeScopeMissing && op.Code(err) != op.CodeWorkerMissing) {
		return nil, err
	}
	switch {
	case r != nil:
		return hostWorker{w: worker{base: r.WorkerURL, token: token}}, nil
	case q.URL != "":
		if !workerURLOK(q.URL, o) {
			return nil, op.Errorf(op.CodeInvalidArgument, "--worker %s is not the Nibfin Worker of %s: its URL is https://%s.<subdomain>.workers.dev", q.URL, o.Login, o.workerName())
		}
		return hostWorker{w: worker{base: q.URL, token: token}}, nil
	case q.Saved != "" && workerURLOK(q.Saved, o):
		return hostWorker{w: worker{base: q.Saved, token: token}}, nil
	}
	return nil, recordMissing(o)
}

// ownRecord reads o's record from the caller's gist. A missing record is
// nil; one that cannot be used is worker_missing.
func ownRecord(ctx context.Context, gh restClient, o owner) (*record, error) {
	callerID, err := gistScope(ctx, gh)
	if err != nil {
		return nil, err
	}
	g, err := findRecordGist(ctx, gh, callerID)
	if err != nil || g == nil {
		return nil, err
	}
	r, err := readRecord(ctx, gh, g, o)
	var bad *invalidRecord
	if errors.As(err, &bad) {
		return nil, op.Errorf(op.CodeWorkerMissing, "%v; ask whoever ran gh nibfin setup --org %s to run it again", bad, o.Login)
	}
	return r, err
}

// hostWorker is the Worker a host registers with. Registering sends the gh
// token; the host key alone authorizes the host's own endpoints.
type hostWorker struct{ w worker }

func (h hostWorker) URL() string { return h.w.base }

// maxHostKey bounds the host key the Worker may return.
const maxHostKey = 4096

// usableKey reports whether k can be kept as a host key and sent in a header.
func usableKey(k string) bool {
	return k != "" && len(k) <= maxHostKey && !strings.ContainsFunc(k, func(c rune) bool { return c <= ' ' || c == 0x7f })
}

// CheckIn is POST /hosts {name}. The host id is <user id>:<name>, so a host
// already registered gets a new key and its old one stops.
func (h hostWorker) CheckIn(ctx context.Context, name string) (string, error) {
	var r struct {
		Host string `json:"host"`
		Key  string `json:"key"`
	}
	if err := h.w.send(ctx, http.MethodPost, "/hosts", h.w.token, map[string]string{"name": name}, &r); err != nil {
		return "", err
	}
	if !usableKey(r.Key) {
		return "", op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/hosts returned no usable host key", h.w.base)
	}
	return r.Key, nil
}

// refused reports whether err is the Worker refusing a host key (401 HOST_KEY_INVALID).
func refused(err error) bool {
	f := failureOf(err)
	return f != nil && f.status == http.StatusUnauthorized
}

// KeyValid is GET /status with the key: 200 accepts it, 401 refuses it. The
// key of a host registered with a code gets 403 HOST_NOT_ALLOWED there: the
// Worker knows it and only closes the route to it, so it is accepted too. It
// is sent once, since a refusal is an answer.
func (h hostWorker) KeyValid(ctx context.Context, key string) (bool, error) {
	var r map[string]any
	err := h.w.send(ghretry.Once(ctx), http.MethodGet, "/status", key, nil, &r)
	if refused(err) {
		return false, nil
	}
	if f := failureOf(err); f != nil && f.status == http.StatusForbidden && f.code == "HOST_NOT_ALLOWED" {
		return true, nil
	}
	return err == nil, err
}

// Revoke is DELETE /hosts/self with the key; the Worker requeues the
// host's unfinished jobs. A key it does not know is already revoked.
func (h hostWorker) Revoke(ctx context.Context, key string) error {
	var r struct {
		State string `json:"state"`
	}
	err := h.w.send(ghretry.Once(ctx), http.MethodDelete, "/hosts/self", key, nil, &r)
	switch {
	case refused(err):
		return nil
	case err != nil:
		return err
	case r.State != "revoked":
		return op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/hosts/self answered the state %q", h.w.base, r.State)
	}
	return nil
}
