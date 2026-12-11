package nibfinapp

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is the Worker's endpoints gh nibfin calls (nibfin-core
// src/worker/README.md). Every endpoint but the account-wide reads and /live
// is under /installations/{installation id}. Each answer is checked before it
// is returned, and no error carries a credential.

var (
	loginPattern   = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})(?:\[bot\])?$`)
	versionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// under is path under the installation id.
func under(id int64, path string) string {
	return "/installations/" + strconv.FormatInt(id, 10) + path
}

func badAnswer(path, why string) error {
	return op.Errorf(op.CodeWorkerError, "Nibfin Worker %s%s: unexpected answer: %s", Current().WorkerURL, path, why)
}

// UserInstallation is one installation of GET /installations: one the user has
// a registered repository or a host in.
type UserInstallation struct {
	ID    int64
	Login string
	// Type is User or Organization.
	Type  string
	Repos []string
	Hosts []string
}

// Installations reads the user's installations. complete is false when GitHub
// listed more than the Worker reads.
func Installations(ctx context.Context, token string) (list []UserInstallation, complete bool, err error) {
	var r struct {
		Installations *[]struct {
			ID      int64 `json:"id"`
			Account struct {
				Login string `json:"login"`
				Type  string `json:"type"`
			} `json:"account"`
			Repos []string `json:"repos"`
			Hosts []string `json:"hosts"`
		} `json:"installations"`
		Complete bool `json:"complete"`
	}
	const path = "/installations"
	if err := Send(ctx, http.MethodGet, path, token, nil, &r); err != nil {
		return nil, false, err
	}
	if r.Installations == nil {
		return nil, false, badAnswer(path, "it has no list of installations")
	}
	list = []UserInstallation{}
	for _, x := range *r.Installations {
		if x.ID <= 0 || !loginPattern.MatchString(x.Account.Login) {
			return nil, false, badAnswer(path, "an installation without a valid id and account")
		}
		in := UserInstallation{ID: x.ID, Login: x.Account.Login, Type: x.Account.Type, Repos: []string{}, Hosts: x.Hosts}
		for _, repo := range x.Repos {
			if op.ValidRepo(repo) {
				in.Repos = append(in.Repos, repo)
			}
		}
		list = append(list, in)
	}
	return list, r.Complete, nil
}

// InstalledRepo reads whether the App's installation covers repo (OWNER/REPO)
// and the user can access it; id is that installation's, set only when it
// does.
func InstalledRepo(ctx context.Context, token, repo string) (id int64, covered bool, err error) {
	path := "/installed?repo=" + url.QueryEscape(repo)
	var r struct {
		Installed    *bool `json:"installed"`
		Installation *struct {
			ID int64 `json:"id"`
		} `json:"installation"`
		Repos []string `json:"repos"`
	}
	if err := Send(ctx, http.MethodGet, path, token, nil, &r); err != nil {
		return 0, false, err
	}
	switch {
	case r.Installed == nil:
		return 0, false, badAnswer(path, "it does not say whether the App is installed")
	case !*r.Installed:
		return 0, false, nil
	case r.Installation == nil || r.Installation.ID <= 0:
		return 0, false, badAnswer(path, "it has no installation id")
	}
	for _, x := range r.Repos {
		if strings.EqualFold(x, repo) {
			return r.Installation.ID, true, nil
		}
	}
	return 0, false, nil
}

// RegisterRepo records that the user uses Nibfin in owner/name; registering
// again changes nothing.
func RegisterRepo(ctx context.Context, token string, id int64, owner, name string) error {
	path := under(id, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name))
	var r struct {
		State string `json:"state"`
	}
	if err := Send(ctx, http.MethodPut, path, token, nil, &r); err != nil {
		return err
	}
	if r.State != "registered" {
		return badAnswer(path, "the repository is not registered")
	}
	return nil
}

// Repos are the user's own registrations in the installation.
func Repos(ctx context.Context, token string, id int64) ([]string, error) {
	path := under(id, "/repos")
	var r struct {
		Repos *[]struct {
			Repo string `json:"repo"`
		} `json:"repos"`
	}
	if err := Send(ctx, http.MethodGet, path, token, nil, &r); err != nil {
		return nil, err
	}
	if r.Repos == nil {
		return nil, badAnswer(path, "it has no list of repositories")
	}
	out := []string{}
	for _, x := range *r.Repos {
		if op.ValidRepo(x.Repo) {
			out = append(out, x.Repo)
		}
	}
	return out, nil
}

// hostKey checks the key of a registration.
func hostKey(path, key string) (string, error) {
	if key == "" || strings.ContainsFunc(key, func(c rune) bool { return unicode.IsSpace(c) || !unicode.IsPrint(c) }) {
		return "", badAnswer(path, "it has no host key")
	}
	return key, nil
}

// RegisterHost registers the host name for the user in the installation and
// returns its new key; a key the host had before stops working.
func RegisterHost(ctx context.Context, token string, id int64, name string) (string, error) {
	path := under(id, "/hosts")
	var r struct {
		Key string `json:"key"`
	}
	if err := Send(ctx, http.MethodPost, path, token, map[string]string{"name": name}, &r); err != nil {
		return "", err
	}
	return hostKey(path, r.Key)
}

// RegisterHostWithCode registers the host name with a one-time registration
// code of the installation's admin. It is sent once: the code is spent by
// whatever the Worker accepted.
func RegisterHostWithCode(ctx context.Context, id int64, name, code string) (string, error) {
	path := under(id, "/hosts")
	var r struct {
		Key string `json:"key"`
	}
	err := Send(ghretry.Once(ctx), http.MethodPost, path, "", map[string]string{"name": name, "code": code}, &r)
	if f := FailureOf(err); f != nil {
		f.msg = MaskCredential(f.msg, code)
	}
	if err != nil {
		return "", err
	}
	return hostKey(path, r.Key)
}

// KeyValid reports whether the Worker accepts the host key of the
// installation. A host registered with a code may not read /status, and the
// Worker says so only to a key it accepts.
func KeyValid(ctx context.Context, id int64, key string) (bool, error) {
	var r struct{}
	err := Send(ghretry.Once(ctx), http.MethodGet, under(id, "/status"), key, nil, &r)
	switch f := FailureOf(err); {
	case err == nil:
		return true, nil
	case f != nil && f.Status == http.StatusForbidden && f.Code == "HOST_NOT_ALLOWED":
		return true, nil
	case f != nil && f.Status == http.StatusUnauthorized && f.Code == "HOST_KEY_INVALID":
		return false, nil
	}
	return false, err
}

// RevokeSelf revokes the host key of the installation; a key the Worker no
// longer accepts counts as revoked.
func RevokeSelf(ctx context.Context, id int64, key string) error {
	var r struct{}
	err := Send(ctx, http.MethodDelete, under(id, "/hosts/self"), key, nil, &r)
	if f := FailureOf(err); f != nil && f.Status == http.StatusUnauthorized {
		return nil
	}
	return err
}

// Build is the nibfin-core commit the Worker was built from, "" when it
// reports none (GET /live, which needs no credential).
func Build(ctx context.Context) (string, error) {
	var r struct {
		Build *string `json:"build"`
	}
	if err := Send(ctx, http.MethodGet, "/live", "", nil, &r); err != nil {
		return "", err
	}
	if r.Build == nil {
		return "", nil
	}
	if !versionPattern.MatchString(*r.Build) {
		return "", badAnswer("/live", "build is not a commit")
	}
	return *r.Build, nil
}
