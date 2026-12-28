package setup

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is a registration code limited to repositories (Proposal R5.99):
// the station that registers with it runs every job of those repositories and
// no others.

// namedRepos checks the repositories given for a code. Names that differ only
// in case are one repository.
func namedRepos(given []string) ([]string, error) {
	var out []string
	for _, r := range given {
		if !op.ValidRepo(r) {
			return nil, op.Errorf(op.CodeInvalidArgument, "--repo %q is not OWNER/REPO", r)
		}
		if !slices.ContainsFunc(out, func(x string) bool { return strings.EqualFold(x, r) }) {
			out = append(out, r)
		}
	}
	return out, nil
}

// checkRegistered refuses, before the plan is confirmed, a repository the
// caller has not registered in this installation. When the Worker's list is
// incomplete and does not hold the installation, its own check at creation
// decides.
func (w ownerWorker) checkRegistered(ctx context.Context, repos []string) error {
	op.Checking(ctx, "your registered repositories")
	var list []nibfinapp.UserInstallation
	var complete bool
	if _, err := appauth.With(ctx, w.gh, appauth.IO{}, func(token string) (err error) {
		list, complete, err = nibfinapp.Installations(ctx, token)
		return err
	}); err != nil {
		return err
	}
	var registered []string
	i := slices.IndexFunc(list, func(x nibfinapp.UserInstallation) bool { return strconv.FormatInt(x.ID, 10) == w.installation() })
	switch {
	case i >= 0:
		registered = list[i].Repos
	case !complete:
		return nil
	}
	for _, r := range repos {
		if !slices.ContainsFunc(registered, func(x string) bool { return strings.EqualFold(x, r) }) {
			return op.Errorf(op.CodeInvalidArgument, "%s is not a repository you registered in this installation; register it first with gh nibfin init -R %s", r, r)
		}
	}
	return nil
}

// sameRepos reports whether got names the repositories asked for, without
// regard to case and order: the Worker answers with GitHub's own spelling.
func sameRepos(asked, got []string) bool {
	if len(asked) != len(got) {
		return false
	}
	return !slices.ContainsFunc(asked, func(a string) bool {
		return !slices.ContainsFunc(got, func(g string) bool { return op.ValidRepo(g) && strings.EqualFold(a, g) })
	})
}

// limitedDetail tells the admin what a code with named repositories does.
func limitedDetail(repos []string) string {
	return "; limited to " + strings.Join(repos, ", ") + ": the station will run all their jobs, and once it is registered their agent jobs go only to such stations and wait while these are offline"
}
