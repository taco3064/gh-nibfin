package status

import (
	"context"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// This file is status of a station limited to named repositories. Its system
// user needs no gh sign-in, so status reads the host, the latest image and the
// Worker's build, and nothing with a GitHub account, also when gh has one.
// Its host key may not read the Worker's queue.

// findLimited looks for that station; tests replace it.
var findLimited = op.FindLimitedStation

const (
	limitedNote   = "This station serves named repositories, so Issues, registrations, repository permissions and the Worker's queue are not read here, whether or not gh is signed in. To see your own, run gh nibfin status with a GitHub sign-in under a system user without such a station."
	limitedUnread = "not read on a station of named repositories, where gh nibfin status uses no GitHub account"
)

// notRead marks a part that was not read, so that an empty value is never
// taken for none.
func notRead() *op.Error {
	return op.AsError(op.Errorf(op.CodeAuthUnavailable, limitedUnread))
}

// limitedRoute is the route of the limited station lim.
func limitedRoute(ctx context.Context, lim op.LimitedStation) *routing {
	rt := &routing{report: NibfinReport{Path: PathWorker, Source: SourceHost, Note: limitedNote, Limited: true},
		probe: probeHost(ctx, lim.User), installation: lim.Installation}
	rt.report.Host, rt.report.HostError = rt.probe.State()
	return rt
}

// limitedWorker is the Worker entry of a limited station.
func (rt *routing) limitedWorker(w nibfinWorker) {
	rt.report.Workers = []WorkerReport{{URL: w.URL(), Installation: rt.installation,
		Repos: []Registration{}, ReposError: notRead(), QueueError: notRead(), StatusError: notRead()}}
}

// readLimited is the Result of either view for a limited station.
func (s *status) readLimited(ctx context.Context, lim op.LimitedStation) op.Result {
	rt := limitedRoute(ctx, lim)
	rt.readWorkers(ctx)
	hr := rt.probe.Report(ctx)
	var latest LatestImage
	if ref, err := latestImage(ctx); err != nil {
		latest.Error = op.AsError(err)
	} else {
		latest.Ref = ref
	}
	if s.p.Repo != "" {
		d := repoRead{repo: s.p.Repo, nr: rt.report,
			listed: true, issues: []Issue{}, issuesErr: notRead(),
			permRead: true, permErr: notRead(),
			regRead: true, regErr: notRead(),
			lastRead: true, lastErr: notRead(),
			reposRead: true, repos: []NibfinRepo{}, reposErr: notRead()}
		return d.result(&hr, &latest)
	}
	host, _ := defaultHost()
	if host == "" {
		host = workerGitHub
	}
	d := personRead{ghHost: host, nr: rt.report,
		userRead: true, userErr: notRead(),
		listed: true, repos: []RepoIssues{}, issuesErr: notRead(),
		reposRead: true, nibfin: []NibfinRepo{}, nibfinErr: notRead()}
	return d.result(&hr, &latest)
}
