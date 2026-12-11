package op

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// This file is the machine's resource budget (Proposal R5.26, R5.28, R5.79,
// R6.2, R6.3) and the count of concurrent jobs that follows it. On Linux the
// budget is a systemd user slice that every station of the system user
// shares; on Windows and macOS it is the podman machine, whose size is only
// checked and hinted.

const (
	gib = int64(1) << 30
	// jobMemory is the memory one concurrent job is counted with.
	jobMemory = 2 * gib
	// minReserve is the least memory the default budget leaves to the host.
	minReserve = 4 * gib
	// sliceName has no "-", which systemd would read as nesting.
	sliceName = "nibfin.slice"
	// The settings fields that tell nibfin-host about the slice and the
	// container limits.
	fieldCgroupSlice     = "cgroupSlice"
	fieldCgroupPath      = "cgroupPath"
	fieldContainerLimits = "containerLimits"
)

// cgroupRoot is where the cgroup tree is mounted; tests replace it.
var cgroupRoot = "/sys/fs/cgroup"

// The scripts of the slice. $1 is the instance key, which they do not use,
// and only data travels as the other arguments.
const (
	// nfSliceScript writes stdin as the slice's unit file and starts the
	// slice. $2 is its MemoryMax in bytes, or infinity: set-property applies
	// it at once to a slice that is already active, without stopping what
	// runs in it, and replaces a value an earlier run set that way.
	nfSliceScript = `set -e
d="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
mkdir -p "$d"
cat > "$d/nibfin.slice.tmp"
mv -f "$d/nibfin.slice.tmp" "$d/nibfin.slice"
systemctl --user daemon-reload
systemctl --user start nibfin.slice
systemctl --user set-property --runtime nibfin.slice "MemoryMax=$2" MemorySwapMax=0 CPUWeight=20
`
	// nfSliceRemoveScript removes the slice's unit file and stops it.
	nfSliceRemoveScript = `set -e
rm -f "${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/nibfin.slice"
systemctl --user daemon-reload
# An inactive slice is no longer loaded once its file is gone, and stopping a
# unit that is not loaded fails.
if systemctl --user is-active --quiet nibfin.slice; then systemctl --user stop nibfin.slice; fi
`
	// nfSliceMemoryScript prints the memory use and limit of the cgroup $2,
	// each as "?" when its file cannot be read.
	nfSliceMemoryScript = `for f in current max; do
v=$(cat "$2/memory.$f" 2>/dev/null) || v="?"
echo "$f ${v:-?}"
done
`
	// nfCgroupScript says whether the cgroup $2 exists.
	nfCgroupScript = `if [ -d "$2" ]; then echo present; else echo absent; fi
`
)

// budgetChoice is what the user chose as the memory budget. The zero value
// is automatic: the total memory less a reserve.
type budgetChoice struct {
	dedicated bool
	bytes     int64
}

// String is the choice as the slice's comment keeps it.
func (c budgetChoice) String() string {
	switch {
	case c.dedicated:
		return "dedicated"
	case c.bytes > 0:
		return strconv.FormatInt(c.bytes, 10)
	}
	return "auto"
}

var memorySize = regexp.MustCompile(`^([0-9]+)([KMGTkmgt]?)$`)

// parseMemory reads --memory: auto, or a number of bytes with an optional
// binary K, M, G or T suffix, at least one job's memory.
func parseMemory(s string) (budgetChoice, error) {
	if s == "auto" {
		return budgetChoice{}, nil
	}
	bad := Errorf(CodeInvalidArgument, "--memory is auto or a size of at least 2G, such as 12G, not %q", s)
	m := memorySize.FindStringSubmatch(s)
	if m == nil {
		return budgetChoice{}, bad
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	shift := 0
	if m[2] != "" {
		shift = 10 * (1 + strings.Index("KMGT", strings.ToUpper(m[2])))
	}
	if err != nil || n > math.MaxInt64>>shift || n<<shift < jobMemory {
		return budgetChoice{}, bad
	}
	return budgetChoice{bytes: n << shift}, nil
}

func reserve(total int64) int64 { return max(minReserve, total/4) }

// budgetBytes is the memory the choice leaves to Nibfin on a Linux host with
// total memory. The automatic budget is never below one job's memory.
func (c budgetChoice) budgetBytes(total int64) int64 {
	switch {
	case c.dedicated:
		return total
	case c.bytes > 0:
		return c.bytes
	}
	return max(total-reserve(total), jobMemory)
}

// defaultCount is the automatic number of concurrent jobs: one per 2 GiB of
// the budget, less the verification jobs, from 1 to 64.
func defaultCount(budget int64, verification int) int {
	return int(min(max(budget/jobMemory-int64(verification), 1), runners.MaxSlots))
}

// verificationCount is the number of verification jobs of a station: the one
// this run sets, else the stored one, else the default.
func verificationCount(set *runners.HostSettings, override *int) int {
	if override != nil {
		return *override
	}
	if set != nil {
		if n, has, ok := set.VerificationSlots(); has && ok {
			return n
		}
	}
	return runners.DefaultVerificationSlots
}

// sliceText is the unit file of the slice. The comment keeps the choice,
// which every station of the user shares.
func sliceText(c budgetChoice, total int64) string {
	limit := ""
	if !c.dedicated {
		limit = "MemoryMax=" + strconv.FormatInt(c.budgetBytes(total), 10) + "\n"
	}
	return "# gh-nibfin: memory=" + c.String() + "\n" +
		"[Unit]\n" +
		"Description=Nibfin stations' resource budget\n" +
		"[Slice]\n" +
		limit +
		"MemorySwapMax=0\n" +
		"CPUWeight=20\n"
}

// storedChoice is the choice the slice's comment keeps; automatic without
// one.
func storedChoice(text string) budgetChoice {
	for _, line := range strings.Split(text, "\n") {
		v, ok := strings.CutPrefix(strings.TrimSpace(line), "# gh-nibfin: memory=")
		if !ok {
			continue
		}
		if v == "dedicated" {
			return budgetChoice{dedicated: true}
		}
		if c, err := parseMemory(v); err == nil {
			return c
		}
	}
	return budgetChoice{}
}

func gibText(n int64) string { return fmt.Sprintf("%.1f GiB", float64(n)/float64(gib)) }

// describeSlice names the memory limit of a choice.
func describeSlice(c budgetChoice, total int64) string {
	if c.dedicated {
		return "no memory limit (dedicated)"
	}
	s := gibText(c.budgetBytes(total))
	if c.bytes == 0 {
		return s + " (automatic)"
	}
	return s
}

// budgetPlan is the budget of one run on one machine.
type budgetPlan struct {
	local, wsl bool
	// total is the memory of the Linux host or of the podman machine, host
	// that of the Windows or macOS computer, 0 when it cannot be read.
	total, host int64
	// given is this run's --memory or --dedicated, nil without either;
	// choice the one in effect.
	given  *budgetChoice
	choice budgetChoice
	// jobs is the memory the automatic count follows.
	jobs int64
	// slice is true when the slice applies the budget, with its unit file,
	// whether it must be written and its cgroup path.
	slice  bool
	text   string
	write  bool
	stored runners.HostSlice
	path   string
	// limits is the containerLimits setting.
	limits bool
	probe  hostProbe
}

// planBudget decides the budget from the host's probe, the slice as it is and
// this run's choice. It only reads.
func planBudget(ctx context.Context, h runnerHost, pr hostProbe, stored runners.HostSlice, given *budgetChoice) (budgetPlan, error) {
	b := budgetPlan{local: h.Local(), wsl: h.WSL(), total: pr.memKB << 10, given: given, stored: stored, probe: pr}
	if b.total <= 0 {
		return b, Errorf(CodeStationInstallFailed, "the memory of %s cannot be read", h.Describe())
	}
	delegated := func(c string) bool { return pr.cgroupRead && pr.controllers[c] }
	b.limits = !b.wsl && delegated("cpu") && delegated("pids")
	tooBig := func(total int64) error {
		if given != nil && total > 0 && given.bytes > total {
			return Errorf(CodeInvalidArgument, "--memory %s is above the computer's %s", gibText(given.bytes), gibText(total))
		}
		return nil
	}
	if !b.local {
		Checking(ctx, "computer memory")
		if n, err := h.TotalMemory(ctx); err == nil {
			b.host = n
		} else if ctx.Err() != nil {
			return b, Errorf(CodeCancelled, "cancelled")
		}
		if given != nil {
			b.choice = *given
		}
		b.jobs = b.total
		return b, tooBig(b.host)
	}
	if err := tooBig(b.total); err != nil {
		return b, err
	}
	// Without the memory and cpu controllers the budget cannot be applied,
	// so the options change nothing and the automatic count follows the
	// default budget on every run.
	if delegated("memory") && delegated("cpu") {
		if pr.uid == "" {
			return b, Errorf(CodeStationInstallFailed, "the user id on %s cannot be read", h.Describe())
		}
		b.slice = true
		if stored.Present {
			b.choice = storedChoice(stored.Text)
		}
		if given != nil {
			b.choice = *given
		}
		b.text = sliceText(b.choice, b.total)
		b.write = !stored.Present || stored.Text != b.text || stored.Active != "active"
		b.path = "/user.slice/user-" + pr.uid + ".slice/user@" + pr.uid + ".service/" + sliceName
	}
	b.jobs = b.choice.budgetBytes(b.total)
	return b, nil
}

// count is the automatic count of a station with verification jobs.
func (b budgetPlan) count(verification int) int { return defaultCount(b.jobs, verification) }

// apply sets the settings fields that follow the budget.
func (b budgetPlan) apply(set *runners.HostSettings) {
	if b.slice {
		set.Set(fieldCgroupSlice, jsonText(sliceName))
		set.Set(fieldCgroupPath, jsonText(b.path))
	} else {
		set.Delete(fieldCgroupSlice)
		set.Delete(fieldCgroupPath)
	}
	set.Set(fieldContainerLimits, []byte(strconv.FormatBool(b.limits)))
}

func jsonText(s string) []byte { return []byte(strconv.Quote(s)) }

// step is the item of the slice; ok is false when no slice applies.
func (b budgetPlan) step() (Step, bool) {
	if !b.slice {
		return Step{}, false
	}
	current := "absent"
	if b.stored.Present {
		current = describeSlice(storedChoice(b.stored.Text), b.total)
		if b.stored.Active != "active" {
			current += ", not active"
		}
	}
	return Step{ID: idBudget, Action: "set resource budget", Target: sliceName,
		Detail:  "memory limit, no swap, CPU weight below your programs; shared by every station of this user",
		Current: current, Next: describeSlice(b.choice, b.total), NoChange: !b.write}, true
}

// writeSlice writes and starts the slice.
func (b budgetPlan) writeSlice(ctx context.Context, n *nfHost) error {
	limit := "infinity"
	if !b.choice.dedicated {
		limit = strconv.FormatInt(b.choice.budgetBytes(b.total), 10)
	}
	_, err := n.script(ctx, CodeStationInstallFailed, "write and start "+sliceName, nfSliceScript, strings.NewReader(b.text), "", limit)
	return err
}

// readBack checks the slice's file, state and cgroup.
func (b budgetPlan) readBack(ctx context.Context, n *nfHost, checks *Checks) (bool, error) {
	step, ok := b.step()
	if !ok {
		return true, nil
	}
	out, err := n.script(ctx, CodeStationInstallFailed, "read the cgroup of "+sliceName, nfCgroupScript, nil, "", cgroupRoot+b.path)
	if err != nil {
		return false, err
	}
	s := n.inv.Slice
	state, good := "current, active", true
	switch {
	case !s.Present || s.Text != b.text:
		state, good = "absent or different", false
	case s.Active != "active":
		state, good = orUnknown(s.Active), false
	case strings.TrimSpace(out) != "present":
		state, good = "its cgroup does not exist", false
	}
	checks.Set(step, good, state, sliceName+": "+state)
	return good, nil
}

// cgroupPathPattern is a cgroup path as nibfin-host accepts it in the
// settings.
var cgroupPathPattern = regexp.MustCompile(`^(/[A-Za-z0-9:_.@-]+)+$`)

// budgetReport is the memory budget of h and its use, for status. m is the
// host's memory as just read; n is the gh user's nibfin-host, nil when it
// could not be read, with why in unread. It only reads.
func budgetReport(ctx context.Context, h runnerHost, n *nfHost, unread *Error, m MemoryReport) *BudgetReport {
	host := BudgetReport{Kind: BudgetNone, LimitKB: m.TotalKB, UsedKB: max(m.TotalKB-m.AvailableKB, 0)}
	if !h.Local() {
		// The probe ran inside the podman machine, which is the budget.
		host.Kind = BudgetMachine
		return &host
	}
	if n == nil {
		return &BudgetReport{Error: unread}
	}
	set, err := n.settings()
	if err != nil {
		return &BudgetReport{Error: AsError(err)}
	}
	if set == nil || set.Text(fieldCgroupPath) == "" {
		return &host
	}
	path := set.Text(fieldCgroupPath)
	r := &BudgetReport{Kind: BudgetSlice, Slice: set.Text(fieldCgroupSlice)}
	if !cgroupPathPattern.MatchString(path) || strings.Contains(path, "..") {
		r.Error = AsError(Errorf(CodeInvalidArgument, "%s/settings.json: %s %q is not a cgroup path", n.dir(), fieldCgroupPath, path))
		return r
	}
	out, err := n.script(ctx, CodePodmanFailed, "read the memory of the cgroup of "+sliceName, nfSliceMemoryScript, nil, "", cgroupRoot+path)
	if err != nil {
		r.Error = AsError(err)
		return r
	}
	values := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), " ")
		values[k] = v
	}
	used, err := strconv.ParseInt(values["current"], 10, 64)
	limit := values["max"]
	if err != nil || used < 0 || limit == "" || limit == "?" {
		r.Error = AsError(Errorf(CodePodmanFailed, "memory.current and memory.max of %s cannot be read", path))
		return r
	}
	r.UsedKB = used >> 10
	if v, err := strconv.ParseInt(limit, 10, 64); err == nil {
		r.LimitKB = v >> 10
	} else {
		// "max": the slice of a dedicated host has no limit of its own.
		r.Kind, r.LimitKB = BudgetDedicated, m.TotalKB
	}
	return r
}

// report is the budget as a result shows it.
func (b budgetPlan) report() map[string]any {
	name := ""
	if b.slice {
		name = sliceName
	}
	return map[string]any{"memory": b.jobs, "dedicated": b.slice && b.choice.dedicated, "slice": name, "applied": b.slice}
}

// notes are the non-blocking hints for a station with count concurrent jobs.
func (b budgetPlan) notes(count int) []string {
	out := []string{}
	if !b.local {
		if hint := b.vmHint(count); hint != "" {
			out = append(out, hint)
		}
		return out
	}
	if msg := b.delegationNote(); msg != "" {
		out = append(out, msg)
	}
	if !b.choice.dedicated && b.choice.bytes == 0 && b.total-reserve(b.total) < jobMemory {
		out = append(out, fmt.Sprintf("this host has %s, below what the reserve of %s and one job of 2 GiB need", gibText(b.total), gibText(reserve(b.total))))
	}
	return out
}

// delegationNote says what cannot be limited on a Linux host whose cgroup v2
// controllers are not delegated to the user, and how to delegate them; ""
// when they are.
func (b budgetPlan) delegationNote() string {
	var missing []string
	for _, c := range []string{"cpu", "memory", "pids"} {
		if !b.probe.controllers[c] {
			missing = append(missing, c)
		}
	}
	what := "the delegated cgroup controllers cannot be read"
	if b.probe.cgroupRead {
		if len(missing) == 0 {
			return ""
		}
		what = "the cgroup v2 controllers " + strings.Join(missing, ", ") + " are not delegated to this user"
	}
	if b.slice {
		what += ", so job containers get no process limit"
	} else {
		what += ", so no resource budget is applied and the memory check before each agent run is the only protection"
		if b.given != nil {
			what += "; --memory and --dedicated take effect only once the memory and cpu controllers are delegated, and are not kept"
		}
	}
	return what + ". Delegate them with /etc/systemd/system/user@.service.d/delegate.conf containing " +
		"\"[Service]\" and \"Delegate=cpu cpuset io memory pids\", then run sudo systemctl daemon-reload and log in again or reboot " +
		"(https://rootlesscontaine.rs/getting-started/common/cgroup2/)"
}

// vmHint is the size the podman machine should have, "" when its memory is
// within the budget and holds count jobs. Nothing is applied.
func (b budgetPlan) vmHint(count int) string {
	need := int64(count) * jobMemory
	above := b.host > 0 && b.total > b.host-reserve(b.host)
	if !above && b.total >= need {
		return ""
	}
	var size int64
	switch {
	case b.choice.bytes > 0:
		size = b.choice.bytes
	case b.host <= 0:
		size = need
	case b.choice.dedicated:
		size = b.host
	default:
		size = max(b.host-reserve(b.host), jobMemory)
	}
	whole := max(size/gib, 2)
	how := fmt.Sprintf("run podman machine stop, podman machine set --memory %d, then podman machine start", max(size>>20, 2048))
	if b.wsl {
		how = fmt.Sprintf("set [wsl2] memory=%dGB in %%UserProfile%%\\.wslconfig, then run wsl --shutdown", whole)
	}
	return fmt.Sprintf("the podman machine has %s of memory; the recommended size is %s for %d concurrent jobs (2 GiB each), "+
		"and every station on this machine shares it: %s", gibText(b.total), gibText(size), count, how)
}
