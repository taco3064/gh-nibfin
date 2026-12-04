package op

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// RunnerRemoveParams are the inputs of runner remove. Count 0 removes all of
// the provider's runners on the host.
type RunnerRemoveParams struct {
	Provider    string `json:"provider"`
	Count       int    `json:"count"`
	DeleteLogin bool   `json:"deleteLogin"`
}

const (
	actRemoveRunner  = "remove runner"
	actRemoveRunners = "remove runners"
	actDeleteVolume  = "delete volume"
	actKeepVolume    = "keep volume"

	// nibfinLabel is the custom label every nibfin Job is routed by, besides
	// its own nibfin-<user>-<provider> label.
	nibfinLabel = "nibfin"
)

// workersFn sets r to the resolved slot directory $1 and defines the shell
// function workers, which prints the pid of each Runner.Worker process of
// that slot: a Job running on the runner. The runner-host scripts that wait
// for a slot's Jobs begin with it.
const workersFn = `r=$(cd -P -- "$1" 2>/dev/null && pwd -P) || r=$1
workers() {
  for p in /proc/[0-9]*; do
    e=$(readlink "$p/exe" 2>/dev/null) || continue
    case $e in
    "$r"/*/Runner.Worker|"$r"/*/"Runner.Worker (deleted)") printf '%s\n' "${p#/proc/}" ;;
    esac
  done
}
`

// waitWorkers waits for every Runner.Worker of the slot (see workersFn):
// each one found is waited for until it exits, then the slot is scanned
// again, until a scan finds none.
const waitWorkers = `w=$(workers)
while [ -n "$w" ]; do
  for p in $w; do
    tail --pid="$p" -f /dev/null || exit 1
  done
  w=$(workers)
done
`

// The runner-host scripts of runner remove. They are constants; only data
// travels as their arguments.
const (
	// drainScript returns once no Job runs on the runner in the slot $1. It
	// stops nothing: the runner can still finish a Job GitHub gives it
	// before its registration is deleted.
	drainScript = workersFn + waitWorkers
	// stopScript stops the runner in the slot $1 (unit $3 in the unit
	// directory $2) once no Job runs on it: the service is stopped right
	// after a scan finds no Runner.Worker.
	stopScript = workersFn + waitWorkers + `if [ -e "$2/$3" ]; then
  systemctl --user disable --now "$3"
fi
`
	// purgeScript deletes the slot $2 in the runner directory $1 and its
	// unit in the unit directory $3. It refuses anything but a
	// <provider>-<n> slot in a .../nibfin/runners directory.
	purgeScript = `no() { echo "refusing to remove $1" >&2; exit 2; }
case $1 in /*/nibfin/runners) ;; *) no "$1" ;; esac
case $1 in */../*|*/./*) no "$1" ;; esac
case $3 in /*) ;; *) no "$3" ;; esac
case $2 in [a-z]*-[1-9]*) ;; *) no "$2" ;; esac
case ${2%-*} in *[!a-z]*) no "$2" ;; esac
case ${2##*-} in *[!0-9]*) no "$2" ;; esac
rm -rf -- "$1/$2" || exit 1
rm -f -- "$3/nibfin-runner-$2.service" || exit 1
systemctl --user daemon-reload
`
)

// Slot classes, in removal order.
const (
	classStale = "stale"
	// classLocal is a slot whose GitHub runner list needs admin of its
	// repository: it is removed from the host only.
	classLocal = "local"
	classIdle  = "idle"
	classBusy  = "busy"
)

type runnerRemove struct {
	p    RunnerRemoveParams
	prov provider
	host runnerHost
	// removed are the slots Apply acted on, for ReadBack.
	removed []slotState
	// deleteVolume is true when the applied plan deletes the login volume.
	deleteVolume bool
	// removeEntry is true when the applied plan removes the autostart
	// entry once no runner remains on the host.
	removeEntry bool
	// removeHook is true when the applied plan removes the job-started hook
	// once no runner remains on the host; hookDir is its directory.
	removeHook bool
	hookDir    string
}

// remoteRunner is a GitHub runner of a repository.
type remoteRunner struct {
	ghRunner
	repo   string
	client github
}

// slotState is a slot joined with its GitHub registration.
type slotState struct {
	runners.Runner
	// name is the name the slot is or would be registered under.
	name string
	// gh is its registration, nil when GitHub lists none.
	gh *remoteRunner
	// local is set when GitHub's runner list of the slot's repository was
	// not read because the gh login is not admin there; localRepo names
	// that repository. Such a slot is removed from the host only.
	local     bool
	localRepo string
}

// busy reports whether GitHub reports the runner running a Job. An offline
// runner is not asked to show a worker.
func (s slotState) busy() bool { return s.gh != nil && s.gh.Busy && s.gh.Status != "offline" }

func (s slotState) class() string {
	switch {
	case !s.Complete():
		return classStale
	case s.local:
		return classLocal
	case s.gh == nil || !s.gh.hasCustomLabel(nibfinLabel):
		return classStale
	case s.busy():
		return classBusy
	}
	return classIdle
}

// removeEnv is what runner remove learns from the host and GitHub.
type removeEnv struct {
	inv *runners.Inventory
	// all are the host's slots, mine the provider's, in slot order.
	all, mine []slotState
	// lists are the GitHub runners of each repository asked whose list the
	// gh login can read (it is admin there).
	lists map[string][]ghRunner
	// local are the repositories asked whose runner list needs admin, which
	// the gh login is not there; their lists are not read.
	local map[string]bool
	// clients are the GitHub clients by host.
	clients map[string]github
	// users are the GitHub User IDs of the gh login by host, read for the
	// hosts of repositories whose runner list is read.
	users map[string]int64
	// hook is true when the job-started hook directory exists.
	hook bool
}

func (r *runnerRemove) validate() error {
	p, ok := lookupProvider(r.p.Provider)
	if !ok {
		return Errorf(CodeInvalidArgument, "unknown provider %q; use claude or codex", r.p.Provider)
	}
	if r.p.Count < 0 {
		return Errorf(CodeInvalidArgument, "count must be at least 1, got %d", r.p.Count)
	}
	r.prov = p
	return nil
}

func (r *runnerRemove) detect(ctx context.Context) error {
	if r.host != nil {
		return nil
	}
	h, err := detectHost(ctx)
	if err != nil {
		return err
	}
	r.host = h
	return nil
}

func (r *runnerRemove) Plan(ctx context.Context) (Plan, error) {
	plan := Plan{Operation: "runner remove", Steps: []Step{}, Confirm: true}
	if err := r.validate(); err != nil {
		return plan, err
	}
	Checking(ctx, "host")
	if err := r.detect(ctx); err != nil {
		return plan, err
	}
	where := r.host.Describe()
	Checking(ctx, "autostart entry")
	as, err := r.host.Autostart(ctx)
	if err != nil {
		return plan, autostartError(ctx, err)
	}
	if r.host.NeedsStart() {
		// Nothing can be asked of a stopped machine; Apply derives the
		// slots after the start.
		n := "all"
		if r.p.Count > 0 {
			n = fmt.Sprintf("×%d", r.p.Count)
		}
		plan.Steps = append(plan.Steps,
			hostStep(where, true),
			Step{ID: "runners", Action: actRemoveRunners, Target: r.prov.name + " " + n, Detail: "slots chosen after start", Next: "absent", AfterStart: true},
		)
		if r.p.DeleteLogin {
			v := r.volumeStep(actDeleteVolume)
			v.Detail, v.Next, v.AfterStart = "if no "+r.prov.name+" runner remains", "absent", true
			plan.Steps = append(plan.Steps, v)
		}
		if as.Present {
			steps := r.entrySteps(as, "if no runner remains on the host")
			steps[0].AfterStart = true
			plan.Steps = append(plan.Steps, steps...)
		}
		Checked(ctx, plan.Steps...)
		return plan, nil
	}
	env, err := r.load(ctx, nil)
	if err != nil {
		return plan, err
	}
	var steps []Step
	plan.Repo, steps, err = r.steps(ctx, env, as)
	if err != nil {
		return plan, err
	}
	plan.Steps = append(append(plan.Steps, hostStep(where, false)), steps...)
	plan.ReadOnly = len(plan.Changes()) == 0
	var chosen []slotState
	for _, st := range plan.Changes() {
		if s, ok := find(env.mine, st.Target); ok && st.Action == actRemoveRunner {
			chosen = append(chosen, s)
		}
	}
	plan.Notes = localNotes(chosen)
	Checked(ctx, plan.Steps...)
	return plan, nil
}

// The item steps of runner remove.
func removeSlotStep(slot string) Step {
	return Step{ID: "runner:" + slot, Action: actRemoveRunner, Target: slot}
}

func (r *runnerRemove) volumeStep(action string) Step {
	return Step{ID: "volume:" + r.prov.volume(), Action: action, Target: r.prov.volume()}
}

func keepWSLStep() Step {
	return Step{ID: "wslconfig", Action: actKeepWSLConfig, Target: host.WSLConfig}
}

// load discovers the slots and joins them with GitHub. Besides the
// repositories of the configured slots, extra repositories are asked too.
// It stops at the first read that fails.
func (r *runnerRemove) load(ctx context.Context, extra []string) (*removeEnv, error) {
	env, pr, repos, err := r.loadHost(ctx, extra)
	if err != nil {
		return nil, err
	}
	if env.hook, err = hookPresent(ctx, r.host, CodeRunnerRemoveFailed, runners.HookDir(env.inv)); err != nil {
		return nil, err
	}
	for _, repo := range repos {
		if err := env.loadRepo(ctx, repo); err != nil {
			return nil, err
		}
	}
	env.join(pr, repos, r.prov.name)
	return env, nil
}

// loadHost reads the host's slots and probe, and names the repositories to
// ask, sorted: extra and those of the configured slots.
func (r *runnerRemove) loadHost(ctx context.Context, extra []string) (*removeEnv, hostProbe, []string, error) {
	inv, err := listRunners(ctx, r.host)
	if err != nil {
		return nil, hostProbe{}, nil, err
	}
	pr, err := probeHost(ctx, r.host, CodeRunnerRemoveFailed)
	if err != nil {
		return nil, hostProbe{}, nil, err
	}
	seen := map[string]bool{}
	var repos []string
	for _, repo := range extra {
		if repo != "" && !seen[strings.ToLower(repo)] {
			seen[strings.ToLower(repo)] = true
			repos = append(repos, repo)
		}
	}
	for _, s := range inv.Runners {
		if s.Repo != "" && !seen[strings.ToLower(s.Repo)] {
			seen[strings.ToLower(s.Repo)] = true
			repos = append(repos, s.Repo)
		}
	}
	sort.Strings(repos)
	env := &removeEnv{inv: inv, lists: map[string][]ghRunner{}, local: map[string]bool{}, clients: map[string]github{}, users: map[string]int64{}}
	return env, pr, repos, nil
}

// loadRepo reads the gh login's permissions on repo and, when it is admin
// there, the repository's GitHub runners.
func (env *removeEnv) loadRepo(ctx context.Context, repo string) error {
	h := repoHost(repo)
	gh, ok := env.clients[h]
	if !ok {
		var err error
		if gh, err = newGitHub(h); err != nil {
			return err
		}
		env.clients[h] = gh
	}
	// GitHub's runner endpoints need admin, as runner add's route
	// does: a collaborator's runners came through the request route.
	Checking(ctx, "permissions on "+repo)
	perms, err := gh.RepoPermissions(ctx, repo)
	if err != nil {
		return err
	}
	if !perms.Admin {
		env.local[repo] = true
		return nil
	}
	// A slot without a .runner name is looked up by the names runner add
	// gives it, which need the gh login's User ID (match).
	if _, ok := env.users[h]; !ok {
		user, err := gh.User(ctx)
		if err != nil {
			return err
		}
		env.users[h] = user.ID
	}
	Checking(ctx, "GitHub Runners of "+repo)
	list, err := gh.ListRunners(ctx, repo)
	if err != nil {
		return err
	}
	env.lists[repo] = list
	return nil
}

// join matches the host's slots with the GitHub runners read.
func (env *removeEnv) join(pr hostProbe, repos []string, prov string) {
	for _, s := range env.inv.Runners {
		st := env.match(s, pr, repos)
		env.all = append(env.all, st)
		if s.Provider == prov {
			env.mine = append(env.mine, st)
		}
	}
}

// match finds the slot's registration by name. A slot with a .runner name
// matches that name. A slot without one matches the name runner add gives
// it on this host for the gh login (runnerName) or, failing that, the name
// it gave before names carried the User ID (legacyRunnerName); such a match
// counts only when the registration carries the login's own nibfin-<User ID>
// label, so a same-named registration of another account on a shared host
// is never taken for this slot's. A slot that names its repository is looked
// up only there.
func (env *removeEnv) match(s runners.Runner, pr hostProbe, repos []string) slotState {
	st := slotState{Runner: s, name: s.Name}
	if s.Repo != "" {
		repos = []string{s.Repo}
	}
	if st.name != "" {
		for _, repo := range repos {
			for _, g := range env.lists[repo] {
				if strings.EqualFold(g.Name, st.name) {
					st.gh = &remoteRunner{ghRunner: g, repo: repo, client: env.clients[repoHost(repo)]}
					return st
				}
			}
		}
	} else {
		// st.name stays the name it would be registered under, for a slot
		// found nowhere. Without the login's User ID, as for a repository
		// whose list needs admin, that name is not known and stays empty:
		// the name without the User ID may be another account's runner.
		for _, repo := range repos {
			h := repoHost(repo)
			user, ok := env.users[h]
			if !ok {
				continue
			}
			names := []string{}
			if n, err := pr.runnerName(s.Slot, user); err == nil {
				names = append(names, n)
				st.name = n
			}
			if n, err := pr.legacyRunnerName(s.Slot); err == nil {
				names = append(names, n)
			}
			for _, n := range names {
				for _, g := range env.lists[repo] {
					if strings.EqualFold(g.Name, n) && runnerHasLabel(g, runnerLabels(false, user)[0]) {
						st.name = g.Name
						st.gh = &remoteRunner{ghRunner: g, repo: repo, client: env.clients[h]}
						return st
					}
				}
			}
		}
	}
	// Not found in a list read: it may be registered in a repository whose
	// list needs admin.
	for _, repo := range repos {
		if env.local[repo] {
			st.local, st.localRepo = true, repo
			break
		}
	}
	return st
}

// listed returns the runner GitHub lists in repo with the id and name.
func (env *removeEnv) listed(repo string, id int64, name string) (ghRunner, bool) {
	for _, g := range env.lists[repo] {
		if g.ID == id && strings.EqualFold(g.Name, name) {
			return g, true
		}
	}
	return ghRunner{}, false
}

// runnerHasLabel reports whether the runner carries the label name.
func runnerHasLabel(g ghRunner, name string) bool {
	for _, l := range g.Labels {
		if strings.EqualFold(l.Name, name) {
			return true
		}
	}
	return false
}

// pick returns n slots: stale first, then local, idle and busy, in slot order
// within each class.
func pick(slots []slotState, n int) []slotState {
	var out []slotState
	for _, c := range []string{classStale, classLocal, classIdle, classBusy} {
		for _, s := range slots {
			if s.class() == c {
				out = append(out, s)
			}
		}
	}
	return out[:n]
}

// entrySteps remove the autostart entry and, on a WSL machine, say that
// .wslconfig stays as it is.
func (r *runnerRemove) entrySteps(as host.Autostart, detail string) []Step {
	s := autostartStep(actRemoveAutostart, as)
	s.Detail, s.Current, s.Next = detail, "present", "absent"
	steps := []Step{s}
	if r.host.WSL() {
		k := keepWSLStep()
		k.Detail, k.NoChange = keepWSLConfig, true
		steps = append(steps, k)
	}
	return steps
}

func (r *runnerRemove) steps(ctx context.Context, env *removeEnv, as host.Autostart) (string, []Step, error) {
	where := r.host.Describe()
	k := len(env.mine)
	if r.p.Count > k {
		return "", nil, Errorf(CodeInvalidArgument, "only %d %s runners on %s", k, r.prov.name, where)
	}
	// The removal of the last runner on the host takes the autostart
	// entry with it; a rerun finishes an interrupted one.
	n := r.p.Count
	if n == 0 {
		n = k
	}
	lastGoes := as.Present && len(env.all)-n == 0
	if lastGoes {
		needed, err := r.profileNeedsEntry(ctx)
		if err != nil {
			return "", nil, err
		}
		lastGoes = !needed
	}
	// The job-started hook goes with the last runner too, on every host:
	// unlike the autostart entry, it exists on a local Linux host.
	hookGoes := env.hook && len(env.all)-n == 0
	if k == 0 && !r.p.DeleteLogin {
		if lastGoes || hookGoes {
			steps := []Step{}
			if lastGoes {
				steps = append(steps, r.entrySteps(as, "no runner remains on "+where)...)
			}
			if hookGoes {
				steps = append(steps, removeHookStep(runners.HookDir(env.inv), where))
			}
			return "", steps, nil
		}
		return "", nil, Errorf(CodeNoRunners, "no %s runners on %s", r.prov.name, where)
	}
	steps := []Step{}
	repos := map[string]string{}
	for _, s := range pick(env.mine, n) {
		st := removeSlotStep(s.Slot)
		st.Detail, st.Current, st.Next = s.detail(), s.condition(), "absent"
		steps = append(steps, st)
		repo := s.Repo
		switch {
		case s.gh != nil:
			repo = s.gh.repo
		case s.local:
			repo = s.localRepo
		}
		if repo != "" {
			repos[strings.ToLower(repo)] = repo
		}
	}
	if r.p.DeleteLogin {
		has, err := volumeExists(ctx, r.host, r.prov.volume())
		if err != nil {
			return "", nil, err
		}
		keep := r.volumeStep(actKeepVolume)
		keep.NoChange, keep.Current, keep.Next = true, presence(has), presence(has)
		switch {
		case !has:
			keep.Detail = "no such volume"
			steps = append(steps, keep)
		case k > n:
			keep.Detail = fmt.Sprintf("%d %s runners remain", k-n, r.prov.name)
			steps = append(steps, keep)
		default:
			del := r.volumeStep(actDeleteVolume)
			del.Detail, del.Current, del.Next = where, "present", "absent"
			steps = append(steps, del)
		}
	}
	if lastGoes {
		steps = append(steps, r.entrySteps(as, "no runner remains on "+where)...)
	}
	if hookGoes {
		steps = append(steps, removeHookStep(runners.HookDir(env.inv), where))
	}
	repo := ""
	if len(repos) == 1 {
		for _, v := range repos {
			repo = v
		}
	}
	return repo, steps, nil
}

// condition names a slot's class and registration.
func (s slotState) condition() string {
	reg := "not registered"
	switch {
	case s.gh != nil:
		reg = "registered as " + s.gh.Name + " in " + s.gh.repo
	case s.local:
		reg = "GitHub not read (needs admin of " + s.localRepo + ")"
	}
	return s.class() + ", " + reg
}

func (s slotState) detail() string {
	name := s.name
	if name == "" {
		name = s.Slot
	}
	if s.local {
		return name + ", local only: waits for a running Job to end; the GitHub registration stays"
	}
	if s.gh == nil {
		name += " (not registered)"
	}
	d := strings.TrimSpace(name) + ", " + s.class()
	if s.busy() {
		d += ": waits for its Job to end"
	}
	return d
}

// localNotes tell, per repository, that the GitHub registration of the
// local slots stays and who removes it.
func localNotes(slots []slotState) []string {
	var repos []string
	names := map[string][]string{}
	for _, s := range slots {
		if !s.local {
			continue
		}
		if _, ok := names[s.localRepo]; !ok {
			repos = append(repos, s.localRepo)
		}
		name := s.name
		if name == "" {
			name = s.Slot
		}
		names[s.localRepo] = append(names[s.localRepo], name)
	}
	var notes []string
	for _, repo := range repos {
		notes = append(notes, fmt.Sprintf("The GitHub registration of %s in %s stays: you are not admin of %s. Its owner removes it under Settings → Actions → Runners (%s). GitHub also removes a runner that has been offline for more than 14 days.",
			strings.Join(names[repo], ", "), repo, repo, runnersSettingsURL(repo)))
	}
	return notes
}

// runnersSettingsURL is the repository's Settings → Actions → Runners page.
func runnersSettingsURL(repo string) string {
	return "https://" + repo + "/settings/actions/runners"
}

func (r *runnerRemove) Apply(ctx context.Context, plan Plan) error {
	if err := r.validate(); err != nil {
		return err
	}
	if err := r.detect(ctx); err != nil {
		return err
	}
	steps := plan.Changes()
	var env *removeEnv
	var err error
	if len(steps) > 0 && steps[0].Action == actStart {
		if err := Track(ctx, steps[0], func() error {
			if err := r.host.Start(ctx); err != nil {
				return hostError(err)
			}
			return nil
		}); err != nil {
			return err
		}
		if env, err = r.load(ctx, nil); err != nil {
			return err
		}
		as, err := r.host.Autostart(ctx)
		if err != nil {
			return autostartError(ctx, err)
		}
		if _, steps, err = r.steps(ctx, env, as); err != nil {
			return err
		}
		steps = Changes(steps)
	} else if env, err = r.load(ctx, nil); err != nil {
		return err
	}

	slotRE := regexp.MustCompile(`^` + regexp.QuoteMeta(r.prov.name) + `-[1-9][0-9]{0,5}$`)
	var chosen []slotState
	items := map[string]Step{}
	var volume, entry, hook Step
	for _, s := range steps {
		switch {
		case s.Action == actRemoveRunner && slotRE.MatchString(s.Target):
			st, ok := find(env.mine, s.Target)
			if !ok {
				return Errorf(CodeInvalidArgument, "runner %s is no longer on %s; plan again", s.Target, r.host.Describe())
			}
			chosen = append(chosen, st)
			items[s.Target] = s
		case s.Action == actDeleteVolume && s.Target == r.prov.volume():
			r.deleteVolume, volume = true, s
		case s.Action == actKeepVolume && s.Target == r.prov.volume():
		case s.Action == actRemoveAutostart:
			r.removeEntry, entry = true, s
		case s.Action == actRemoveHook && s.Target == runners.HookDir(env.inv):
			r.removeHook, r.hookDir, hook = true, s.Target, s
		case s.Action == actKeepWSLConfig && s.Target == host.WSLConfig:
		default:
			return Errorf(CodeInvalidArgument, "unknown runner remove step %q %q", s.Action, s.Target)
		}
	}

	// Each slot is one item, from the removal of its labels to the
	// removal of its files. A failed item fails alone: the others go on,
	// and Apply returns the first item's error. Only a cancelled command
	// stops the items not finished yet.
	b := &Batch{ctx: ctx}
	var first error
	failed := map[string]bool{}
	fail := func(s slotState, err error) bool {
		b.Fail(items[s.Slot].ID, err)
		if ctx.Err() != nil {
			b.Abort(err)
			return true
		}
		failed[s.Slot] = true
		if first == nil {
			first = err
		}
		return false
	}
	// Without its custom labels a runner takes no new nibfin Job.
	for _, s := range chosen {
		b.Start(items[s.Slot])
		if s.gh != nil && s.gh.customLabels() {
			if err := s.gh.client.RemoveCustomLabels(ctx, s.gh.repo, s.gh.ID); err != nil {
				// It is read back as still on the host.
				r.removed = append(r.removed, s)
				if fail(s, err) {
					return err
				}
			}
		}
	}
	if len(chosen) > 0 {
		// Read GitHub again: a Job may have started meanwhile.
		if env, err = r.load(ctx, nil); err != nil {
			b.Abort(err)
			return err
		}
	}
	var now []slotState
	for _, busy := range []bool{false, true} {
		for _, c := range chosen {
			if failed[c.Slot] {
				continue
			}
			s, ok := find(env.mine, c.Slot)
			if !ok {
				s = c
			}
			if s.gh == nil && c.gh != nil {
				// A slot without a .runner name matched its registration
				// by its own nibfin-<User ID> label, which removing the
				// custom labels took away: it is still that registration
				// while GitHub lists the same id under the same name.
				if g, ok := env.listed(c.gh.repo, c.gh.ID, c.gh.Name); ok {
					s.name = g.Name
					s.gh = &remoteRunner{ghRunner: g, repo: c.gh.repo, client: c.gh.client}
				}
			}
			if s.busy() == busy {
				now = append(now, s)
			}
		}
	}
	for _, s := range now {
		if err := r.removeSlot(ctx, env.inv, s, items[s.Slot]); err != nil {
			if fail(s, err) {
				return err
			}
			continue
		}
		b.Done(items[s.Slot].ID)
	}
	// The volume, the autostart entry and the hook go only when no runner
	// remains, which a failed item rules out.
	if first != nil {
		return first
	}
	if r.deleteVolume {
		if err := Track(ctx, volume, func() error { return r.removeVolume(ctx) }); err != nil {
			return err
		}
	}
	if r.removeEntry {
		if err := Track(ctx, entry, func() error { return r.removeAutostart(ctx) }); err != nil {
			return err
		}
	}
	if r.removeHook {
		return Track(ctx, hook, func() error { return r.removeHookDir(ctx) })
	}
	return nil
}

// removeHookDir removes the job-started hook when no runner of any
// provider remains on the host: the slots are purged, so no .env names it.
func (r *runnerRemove) removeHookDir(ctx context.Context) error {
	inv, err := listRunners(ctx, r.host)
	if err != nil {
		return err
	}
	if len(inv.Runners) > 0 {
		return nil
	}
	_, _, err = hostScript(ctx, r.host, CodeRunnerRemoveFailed, "remove the job-started hook", hookRemoveScript, nil, "", runners.HookDir(inv))
	return err
}

// profileNeedsEntry reports whether a test profile's nibfin-host, of any
// user, needs the autostart entry. Removing the Actions runners, which no
// profile has, must not take the entry from it (Proposal R5.16).
// Instances without a profile do not count on this path.
func (r *runnerRemove) profileNeedsEntry(ctx context.Context) (bool, error) {
	inv, err := readHosts(ctx, r.host)
	if err != nil {
		return false, err
	}
	for _, h := range inv.Hosts {
		if h.Profile != "" && h.NeedsAutostart() {
			return true, nil
		}
	}
	return false, nil
}

// removeAutostart removes the autostart entry when no runner of any
// provider remains on the host and no profile's nibfin-host needs it.
func (r *runnerRemove) removeAutostart(ctx context.Context) error {
	inv, err := listRunners(ctx, r.host)
	if err != nil {
		return err
	}
	if len(inv.Runners) > 0 {
		return nil
	}
	if needed, err := r.profileNeedsEntry(ctx); err != nil || needed {
		return err
	}
	if err := r.host.RemoveAutostart(ctx); err != nil {
		return autostartError(ctx, err)
	}
	return nil
}

func find(slots []slotState, slot string) (slotState, bool) {
	for _, s := range slots {
		if s.Slot == slot {
			return s, true
		}
	}
	return slotState{}, false
}

// removeWaitInterval paces the re-reads of a runner whose delete GitHub
// refuses because it runs a Job no worker on the host shows yet.
const removeWaitInterval = 15 * time.Second

// removeWaitSleep waits d or until ctx ends; tests replace it.
var removeWaitSleep = func(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// removeSlot removes one slot, its item being step. A registered slot is
// drained, deleted on GitHub, then stopped and purged: its service keeps
// running until GitHub accepts the delete, so a Job GitHub gives it in the
// meantime runs to its end. A slot without a registration, or a local one,
// is stopped once no Job runs on it, then purged. The registration goes
// before the files, so an interrupted run leaves a slot the next run finds.
func (r *runnerRemove) removeSlot(ctx context.Context, inv *runners.Inventory, s slotState, step Step) error {
	r.removed = append(r.removed, s)
	if s.gh != nil {
		if err := r.deleteRegistration(ctx, inv, s, step); err != nil {
			return err
		}
	}
	if _, _, err := hostScript(ctx, r.host, CodeRunnerRemoveFailed, "stop "+s.Slot, stopScript, nil, "",
		inv.SlotDir(s.Slot), inv.UnitDir, runners.UnitName(s.Slot)); err != nil {
		return err
	}
	_, _, err := hostScript(ctx, r.host, CodeRunnerRemoveFailed, "remove the files of "+s.Slot, purgeScript, nil, "",
		inv.Dir, s.Slot, inv.UnitDir)
	return err
}

// deleteRegistration deletes the slot's GitHub registration once its Job
// ends. Each round waits for the slot's workers on the host, then asks
// GitHub to delete it. While GitHub refuses because the runner runs a Job,
// the runner is read again: it is done when GitHub lists it no more, fails
// when GitHub reports it offline, and otherwise is asked again after
// removeWaitInterval. The wait ends on what is read, never on elapsed time.
func (r *runnerRemove) deleteRegistration(ctx context.Context, inv *runners.Inventory, s slotState, step Step) error {
	g := s.gh
	waiting := false
	wait := func() {
		if !waiting {
			waiting = true
			Waiting(ctx, step, "waiting for its Job to end: "+g.Name+" in "+g.repo)
		}
	}
	if s.busy() {
		wait()
	}
	for {
		if _, _, err := hostScript(ctx, r.host, CodeRunnerRemoveFailed, "wait for the Jobs of "+s.Slot, drainScript, nil, "",
			inv.SlotDir(s.Slot)); err != nil {
			return err
		}
		err := g.client.DeleteRunner(ctx, g.repo, g.ID)
		if err == nil {
			return nil
		}
		if !errors.Is(err, errRunningJob) {
			return err
		}
		wait()
		list, lerr := g.client.ListRunners(ctx, g.repo)
		if lerr != nil {
			return Errorf(CodeGitHubAPIFailed, "wait for the Job of %s: %w", g.Name, lerr)
		}
		var now *ghRunner
		for i := range list {
			if list[i].ID == g.ID {
				now = &list[i]
				break
			}
		}
		if now == nil {
			// Gone from GitHub: nothing is left to delete.
			return nil
		}
		if now.Status == "offline" {
			return Errorf(CodeGitHubAPIFailed, "GitHub reports %s offline while its Job still runs; run gh nibfin runner remove again once it is back or its Job is resolved: %w", g.Name, err)
		}
		if serr := removeWaitSleep(ctx, removeWaitInterval); serr != nil {
			return Errorf(CodeCancelled, "wait for the Job of %s: %w", g.Name, serr)
		}
	}
}

// ReadBackAfterApplyError reports whether a failed Apply acted on any slot:
// the read-back then shows the slots removed, those left and the remaining
// count.
func (r *runnerRemove) ReadBackAfterApplyError() bool { return len(r.removed) > 0 }

// removeVolume deletes the login volume when no runner of the provider
// remains. A volume still in use is kept: podman refuses it.
func (r *runnerRemove) removeVolume(ctx context.Context) error {
	inv, err := listRunners(ctx, r.host)
	if err != nil {
		return err
	}
	if len(inv.Of(r.prov.name)) > 0 {
		return nil
	}
	has, err := volumeExists(ctx, r.host, r.prov.volume())
	if err != nil || !has {
		return err
	}
	code, stderr, err := quiet(ctx, r.host, "volume", "rm", r.prov.volume())
	if err != nil {
		return err
	}
	if code != 0 {
		return Errorf(CodePodmanFailed, "podman volume rm %s exited with status %d: %s", r.prov.volume(), code, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// unread is the reason of an item whose read failed with err.
func unread(err error) string {
	e := AsError(err)
	return "could not be read: " + e.Code + ": " + e.Error()
}

// ReadBack reads every item back on its own: the host, each removed slot on
// the host and on GitHub, the login volume, the autostart entry, .wslconfig
// and the job-started hook. A failed read marks only the items that need it
// not confirmed, with its error; only a stopped host ends the read-back
// early. The error returned is that of the first item not confirmed.
func (r *runnerRemove) ReadBack(ctx context.Context, plan Plan) (Result, error) {
	if err := r.validate(); err != nil {
		return nil, err
	}
	if err := r.detect(ctx); err != nil {
		return nil, err
	}
	where := r.host.Describe()
	var checks Checks
	hs := hostStep(where, false)
	checks.Expect(hs)
	for _, s := range r.removed {
		checks.Expect(removeSlotStep(s.Slot))
	}
	vs := r.volumeStep(actKeepVolume)
	if r.deleteVolume {
		vs = r.volumeStep(actDeleteVolume)
	}
	if r.p.DeleteLogin {
		checks.Expect(vs)
	}
	var es Step
	if r.removeEntry {
		es = Step{ID: "autostart", Action: actRemoveAutostart}
		if s, ok := findStep(plan.Steps, actRemoveAutostart); ok {
			es.Target = s.Target
		}
		checks.Expect(es)
		if r.host.WSL() {
			checks.Expect(keepWSLStep())
		}
	}
	var hs0 Step
	if r.removeHook {
		hs0 = Step{ID: "hook", Action: actRemoveHook, Target: r.hookDir}
		checks.Expect(hs0)
	}
	res := Result{"host": where, "provider": r.prov.name}
	notes := localNotes(r.removed)
	if r.host.NeedsStart() {
		// Nothing else can be read from a stopped machine.
		checks.Set(hs, false, "stopped", where+" is not running")
		err := Errorf(CodePodmanFailed, "%s is not running", where)
		return checks.Fill(res, notes, err), err
	}
	checks.Set(hs, true, "running", "")
	// first is the error of the first item not confirmed, in item order.
	var first error
	fail := func(err error) {
		if first == nil {
			first = err
		}
	}

	// The inventory, then each repository's GitHub runners on its own.
	var extra []string
	for _, s := range r.removed {
		switch {
		case s.gh != nil:
			extra = append(extra, s.gh.repo)
		case s.local:
			extra = append(extra, s.localRepo)
		}
	}
	env, pr, repos, invErr := r.loadHost(ctx, extra)
	ghErr := map[string]error{}
	if invErr == nil {
		for _, repo := range repos {
			if err := env.loadRepo(ctx, repo); err != nil {
				ghErr[repo] = err
			}
		}
		env.join(pr, repos, r.prov.name)
		routes := map[string]string{}
		for repo := range env.lists {
			routes[repo] = routeAdmin
		}
		for repo := range env.local {
			routes[repo] = routeRequest
		}
		res["routes"] = routes
		states := []RunnerState{}
		for _, s := range env.all {
			st := RunnerState{Runner: s.Runner}
			if s.gh != nil {
				st.Listed, st.Status, st.Busy = true, s.gh.Status, s.gh.Busy
			}
			states = append(states, st)
		}
		res["remaining"], res["runners"] = len(env.mine), states
	}

	// Each removed slot.
	removed := []string{}
	var left []string
	// mismatch is true when the first slot not confirmed is still there,
	// rather than unread.
	var slotErr error
	mismatch := false
	for _, s := range r.removed {
		removed = append(removed, s.Slot)
		step := removeSlotStep(s.Slot)
		if invErr != nil {
			checks.Set(step, false, "", unread(invErr))
			if slotErr == nil && !mismatch {
				slotErr = invErr
			}
			continue
		}
		_, onHost := env.inv.Find(s.Slot)
		listed := false
		var repoErr error
		if s.gh != nil {
			repoErr = ghErr[s.gh.repo]
			for _, g := range env.lists[s.gh.repo] {
				listed = listed || strings.EqualFold(g.Name, s.gh.Name)
			}
		}
		// state is what was read back; why is the reason it is not confirmed.
		// A local slot's registration is not read: it needs admin, and the
		// repository's owner removes it.
		why, state := "", "absent"
		switch {
		case onHost && listed:
			why, state = "still on the host and on GitHub", "on the host and on GitHub"
		case onHost:
			why, state = "still on the host", "on the host"
		case repoErr != nil:
			checks.Set(step, false, "absent from the host; GitHub registration not read", unread(repoErr))
			if slotErr == nil && !mismatch {
				slotErr = repoErr
			}
			continue
		case listed:
			why, state = "still registered on GitHub", "registered on GitHub"
		case s.local:
			state = "absent from the host; GitHub registration not read (needs admin of " + s.localRepo + ")"
		}
		if why != "" {
			left = append(left, s.Slot+" ("+why+")")
			if slotErr == nil {
				mismatch = true
			}
		}
		checks.Set(step, why == "", state, why)
	}
	res["removed"] = removed
	if mismatch {
		slotErr = Errorf(CodeNotApplied, "runners not removed: %s", strings.Join(left, ", "))
	}
	if slotErr != nil {
		fail(slotErr)
	}

	// The login volume. Without --delete-login it only fills login.
	has, volErr := volumeExists(ctx, r.host, r.prov.volume())
	remaining := 0
	if invErr == nil {
		remaining = len(env.mine)
	}
	login := map[string]string{"volume": "absent", "reason": "no such volume"}
	switch {
	case volErr != nil:
		login = map[string]string{"volume": "unknown", "reason": unread(volErr)}
	case has && !r.p.DeleteLogin:
		login = map[string]string{"volume": "kept", "reason": "--delete-login was not given"}
	case has && invErr != nil:
		login = map[string]string{"volume": "kept", "reason": "the remaining " + r.prov.name + " runners " + unread(invErr)}
	case has && remaining > 0:
		login = map[string]string{"volume": "kept", "reason": fmt.Sprintf("%d %s runners remain", remaining, r.prov.name)}
	case has:
		login = map[string]string{"volume": "kept", "reason": "no " + r.prov.name + " runner remains, but the volume was not deleted"}
	case r.deleteVolume:
		login = map[string]string{"volume": "deleted", "reason": "no " + r.prov.name + " runner remains"}
	}
	res["login"] = login
	if r.p.DeleteLogin {
		switch {
		case volErr != nil:
			checks.Set(vs, false, "", login["reason"])
			fail(volErr)
		case r.deleteVolume && has && invErr != nil:
			checks.Set(vs, false, "present", "present, and the remaining "+r.prov.name+" runners "+unread(invErr))
			fail(invErr)
		case r.deleteVolume && has && remaining == 0:
			checks.Set(vs, false, login["volume"]+": "+login["reason"], login["reason"])
			fail(Errorf(CodeNotApplied, "%s still exists after runner remove", r.prov.volume()))
		default:
			checks.Set(vs, true, login["volume"]+": "+login["reason"], "")
		}
	}

	// The autostart entry and .wslconfig. Without the entry's removal the
	// entry only fills autostart.
	as, asErr := r.host.Autostart(ctx)
	if asErr != nil {
		asErr = autostartError(ctx, asErr)
	} else {
		res["autostart"] = map[string]any{"kind": as.Kind, "name": as.Name, "present": as.Present}
	}
	if r.removeEntry {
		if es.Target == "" && asErr == nil {
			es.Target = entryName(as)
		}
		switch {
		case asErr != nil:
			checks.Set(es, false, "", unread(asErr))
			fail(asErr)
		case !as.Present:
			checks.Set(es, true, "absent", "")
		case invErr != nil:
			checks.Set(es, false, "present", "present, and the runners on the host "+unread(invErr))
			fail(invErr)
		case len(env.all) > 0:
			checks.Set(es, true, fmt.Sprintf("present: %d runners remain on the host", len(env.all)), "")
		default:
			switch needed, err := r.profileNeedsEntry(ctx); {
			case err != nil:
				checks.Set(es, false, "present", "present, and the nibfin-hosts on the host "+unread(err))
				fail(err)
			case needed:
				checks.Set(es, true, "present: a nibfin-host remains on the host", "")
			default:
				checks.Set(es, false, "present", "still present after runner remove")
				fail(Errorf(CodeNotApplied, "the autostart %s is still present after runner remove", entryName(as)))
			}
		}
		if r.host.WSL() {
			// Nothing is read: .wslconfig stays as it is.
			res["wslconfig"] = keepWSLConfig
			checks.Set(keepWSLStep(), true, keepWSLConfig, "")
		}
	}

	// The job-started hook.
	if r.removeHook {
		dir := r.hookDir
		if invErr == nil {
			dir = runners.HookDir(env.inv)
		}
		present, err := hookPresent(ctx, r.host, CodeRunnerRemoveFailed, dir)
		switch {
		case err != nil:
			checks.Set(hs0, false, "", unread(err))
			fail(err)
		case !present:
			res["hook"] = "absent"
			checks.Set(hs0, true, "absent", "")
		case invErr != nil:
			res["hook"] = "present"
			checks.Set(hs0, false, "present", "present, and the runners on the host "+unread(invErr))
			fail(invErr)
		case len(env.all) > 0:
			state := fmt.Sprintf("present: %d runners remain on the host", len(env.all))
			res["hook"] = state
			checks.Set(hs0, true, state, "")
		default:
			res["hook"] = "present"
			checks.Set(hs0, false, "present", "still present after runner remove")
			fail(Errorf(CodeNotApplied, "the job-started hook %s is still present after runner remove", r.hookDir))
		}
	}
	checks.Fill(res, notes, nil)
	return res, first
}
